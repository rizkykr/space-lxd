package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"

	"lxd-manager-dashboard/pkg/bench"
	"lxd-manager-dashboard/pkg/config"
	"lxd-manager-dashboard/pkg/lxd"
	"lxd-manager-dashboard/pkg/ws"
)

var agentRevision = func() string {
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" && setting.Value != "" {
				return setting.Value
			}
		}
	}
	return "development"
}()

var agentUpdateMu sync.Mutex

func main() {
	if len(os.Args) == 2 && os.Args[1] == "--version" {
		fmt.Println("space-lxd-agent", agentRevision)
		return
	}
	cfg := config.LoadAgentConfig()
	log.Printf("🚀 Starting Enterprise LXD Manager Agent | Node ID: %s | Master: %s", cfg.NodeID, cfg.MasterURL)

	lxdClient := lxd.NewClient(cfg.LXDSocket)

	interrupt := make(chan os.Signal, 1)
	signal.Notify(interrupt, os.Interrupt, syscall.SIGTERM)

	// Exponential Backoff parameters: min 2s, max 60s
	minBackoff := 2 * time.Second
	maxBackoff := 60 * time.Second
	currentBackoff := minBackoff

	// LXD Socket Fail Count for Auto-Healing Watchdog
	lxdFailCount := 0

	for {
		err := runAgentLoop(cfg, lxdClient, interrupt, &lxdFailCount)
		if err != nil {
			// Calculate jittered exponential backoff
			jitter := time.Duration(rand.Intn(1000)) * time.Millisecond
			sleepDuration := currentBackoff + jitter

			log.Printf("⚠️ Agent connection lost: %v. Retrying in %v...", err, sleepDuration.Truncate(100*time.Millisecond))

			select {
			case <-time.After(sleepDuration):
			case <-interrupt:
				log.Println("👋 Agent stopping gracefully during backoff.")
				return
			}

			// Double the backoff for next time up to maxBackoff
			currentBackoff *= 2
			if currentBackoff > maxBackoff {
				currentBackoff = maxBackoff
			}
		} else {
			log.Println("👋 Agent stopping gracefully.")
			break
		}
	}
}

func runAgentLoop(cfg config.AgentConfig, lxdClient *lxd.Client, interrupt chan os.Signal, lxdFailCount *int) error {
	urls := parseMasterURLs(cfg.MasterURL)

	var conn *websocket.Conn
	for _, u := range urls {
		parsed, err := url.Parse(u)
		if err != nil {
			continue
		}

		wsScheme := "ws"
		if parsed.Scheme == "https" {
			wsScheme = "wss"
		}
		wsURL := fmt.Sprintf("%s://%s/ws/agent", wsScheme, parsed.Host)

		log.Printf("Connecting WebSocket to Master -> %s", wsURL)
		c, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
		if err == nil {
			conn = c
			break
		}
		log.Printf("⚠️ Failed to dial %s: %v", wsURL, err)
	}

	if conn == nil {
		return fmt.Errorf("all master endpoints unreachable: %v", urls)
	}
	defer conn.Close()

	// Mutex to serialize WebSocket writes (prevent concurrent write panic)
	var wsMu sync.Mutex

	// Ping/Pong Read Deadline Keepalive Configuration (Read timeout 60s)
	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
		return nil
	})

	// 1. Send Register Message
	regPayload, _ := json.Marshal(map[string]string{
		"secret_token": cfg.AgentSecret,
		"node_id":      cfg.NodeID,
		"node_name":    cfg.NodeName,
	})

	regMsg := ws.WSMessage{
		Type:    ws.MsgRegister,
		NodeID:  cfg.NodeID,
		Payload: regPayload,
	}

	wsMu.Lock()
	err := conn.WriteJSON(regMsg)
	wsMu.Unlock()
	if err != nil {
		return fmt.Errorf("failed to send register message: %w", err)
	}

	// 2. Telemetry & Ping Ticker Setup
	telemetryTicker := time.NewTicker(2 * time.Second)
	defer telemetryTicker.Stop()

	pingTicker := time.NewTicker(25 * time.Second)
	defer pingTicker.Stop()

	done := make(chan struct{})

	// Read loop from Master
	go func() {
		defer close(done)
		var terminals sync.Map
		defer terminals.Range(func(_, value any) bool {
			_ = value.(*os.File).Close()
			return true
		})
		for {
			var msg ws.WSMessage
			if err := conn.ReadJSON(&msg); err != nil {
				log.Printf("WebSocket read error: %v", err)
				return
			}
			// Reset read deadline on valid incoming RPC message
			_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
			handleMasterMessage(conn, &wsMu, &terminals, lxdClient, msg)
		}
	}()

	for {
		select {
		case <-telemetryTicker.C:
			// LXD Watchdog & Self-Healing Check
			hostStats := lxdClient.GetHostStats()
			instances, err := lxdClient.ListInstances()
			if err != nil {
				instances = nil
				*lxdFailCount++
				log.Printf("⚠️ [Watchdog] Failed to query local LXD daemon (%d/3): %v", *lxdFailCount, err)

				// Self-Healing Trigger: If LXD Socket fails 3 times in a row, auto-restart lxd service
				if *lxdFailCount >= 3 {
					log.Printf("🚨 [Self-Healing Watchdog] LXD daemon unresponsive for 3 cycles! Triggering auto-restart of lxd service...")
					func() {
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						// Snap installs run under snap.lxd.daemon, not lxd.
						unit := "lxd"
						if strings.HasPrefix(lxdClient.SocketPath, "/var/snap/") {
							unit = "snap.lxd.daemon"
						}
						_ = exec.CommandContext(ctx, "systemctl", "restart", unit).Run()
					}()
					*lxdFailCount = 0
				}
			} else {
				*lxdFailCount = 0 // Reset counter on success
			}

			hb := ws.HeartbeatPayload{
				HostStats:     hostStats,
				Instances:     instances,
				AgentRevision: agentRevision,
				AgentArch:     runtime.GOARCH,
			}
			hbBytes, _ := json.Marshal(hb)

			msg := ws.WSMessage{
				Type:    ws.MsgHeartbeat,
				NodeID:  cfg.NodeID,
				Payload: hbBytes,
			}

			wsMu.Lock()
			writeErr := conn.WriteJSON(msg)
			wsMu.Unlock()
			if writeErr != nil {
				return writeErr
			}

		case <-pingTicker.C:
			// Send WebSocket Ping control frame every 25 seconds
			wsMu.Lock()
			pingErr := conn.WriteMessage(websocket.PingMessage, nil)
			wsMu.Unlock()
			if pingErr != nil {
				return pingErr
			}

		case <-done:
			return fmt.Errorf("connection closed by server")

		case <-interrupt:
			wsMu.Lock()
			_ = conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""))
			wsMu.Unlock()
			return nil
		}
	}
}

func handleMasterMessage(conn *websocket.Conn, wsMu *sync.Mutex, terminals *sync.Map, lxdClient *lxd.Client, msg ws.WSMessage) {
	switch msg.Type {
	case ws.MsgUpdateAgent:
		var update ws.AgentUpdatePayload
		if err := json.Unmarshal(msg.Payload, &update); err != nil || !validAgentUpdate(update) || update.Arch != runtime.GOARCH {
			if err == nil {
				err = fmt.Errorf("invalid or incompatible agent update request")
			}
			writeAgentUpdateStatus(conn, wsMu, msg.NodeID, ws.AgentUpdateStatusPayload{Revision: update.Revision, Error: err.Error()})
			return
		}
		go applyAgentUpdate(conn, wsMu, msg.NodeID, update)

	case ws.MsgTermOpen, ws.MsgHostTermOpen:
		instName := msg.Action
		sessionID := msg.ReqID
		var cmd *exec.Cmd

		ctxTerm, cancelTerm := context.WithCancel(context.Background())
		var size ws.TerminalSize
		resizable := json.Unmarshal(msg.Payload, &size) == nil && size.Valid()
		if !resizable {
			size = ws.ParseTerminalSize("", "")
		}
		window := &pty.Winsize{Cols: size.Cols, Rows: size.Rows}
		if msg.Type == ws.MsgHostTermOpen {
			log.Printf("🖥️ [Agent Host Terminal Tunnel] Opening Host Shell for Node '%s' (session %s)", msg.NodeID, sessionID)
			cmd = exec.CommandContext(ctxTerm, "bash")
		} else {
			log.Printf("🖥️ [Agent LXD Terminal Tunnel] Opening terminal for LXD '%s' (session %s)", instName, sessionID)
			if !lxd.ValidInstanceName(instName) {
				cancelTerm()
				wsMu.Lock()
				_ = conn.WriteJSON(ws.WSMessage{Type: ws.MsgTermClose, NodeID: msg.NodeID, ReqID: sessionID, Error: "invalid instance name"})
				wsMu.Unlock()
				return
			}
			lxcBin := lxd.FindLXCBin()
			shellScript := "if [ -x /bin/bash ]; then exec /bin/bash; elif [ -x /usr/bin/bash ]; then exec /usr/bin/bash; elif [ -x /bin/ash ]; then exec /bin/ash; else exec /bin/sh; fi"
			cmd = exec.CommandContext(ctxTerm, lxcBin, "exec", instName, "--", "/bin/sh", "-c", shellScript)
		}
		cmd.Env = append(os.Environ(), "TERM=xterm-256color")

		ptmx, err := pty.StartWithSize(cmd, window)
		if err != nil {
			if msg.Type == ws.MsgHostTermOpen {
				cmd = exec.CommandContext(ctxTerm, "sh")
			} else {
				lxcBin := lxd.FindLXCBin()
				cmd = exec.CommandContext(ctxTerm, lxcBin, "exec", instName, "--", "sh")
			}
			cmd.Env = append(os.Environ(), "TERM=xterm-256color")
			ptmx, err = pty.StartWithSize(cmd, window)
		}

		if err != nil {
			cancelTerm()
			log.Printf("❌ Failed to open terminal for '%s': %v", instName, err)
			closeMsg := ws.WSMessage{
				Type:   ws.MsgTermClose,
				NodeID: msg.NodeID,
				ReqID:  sessionID,
				Error:  err.Error(),
			}
			wsMu.Lock()
			_ = conn.WriteJSON(closeMsg)
			wsMu.Unlock()
			return
		}

		terminals.Store(sessionID, ptmx)

		// Read PTY output -> Send to Master via WebSocket
		go func() {
			defer func() {
				_ = ptmx.Close()
				cancelTerm()
				_ = cmd.Wait()
				terminals.Delete(sessionID)
				closeMsg := ws.WSMessage{
					Type:   ws.MsgTermClose,
					NodeID: msg.NodeID,
					ReqID:  sessionID,
				}
				wsMu.Lock()
				_ = conn.WriteJSON(closeMsg)
				wsMu.Unlock()
			}()

			buf := make([]byte, 4096)
			for {
				n, err := ptmx.Read(buf)
				if n == 0 && err != nil {
					break
				}
				dataMsg := ws.WSMessage{
					Type:   ws.MsgTermData,
					NodeID: msg.NodeID,
					ReqID:  sessionID,
				}
				if resizable {
					dataMsg.Action = ws.TerminalBinaryOutput
					dataMsg.Payload, _ = json.Marshal(buf[:n])
				} else {
					dataMsg.Payload, _ = json.Marshal(string(buf[:n]))
				}
				wsMu.Lock()
				writeErr := conn.WriteJSON(dataMsg)
				wsMu.Unlock()
				if writeErr != nil || err != nil {
					break
				}
			}
		}()

	case ws.MsgTermData:
		sessionID := msg.ReqID
		if val, ok := terminals.Load(sessionID); ok {
			ptmx := val.(*os.File)
			var inputData []byte
			if err := json.Unmarshal(msg.Payload, &inputData); err == nil {
				_, _ = ptmx.Write(inputData)
			} else {
				_, _ = ptmx.Write([]byte(msg.Payload))
			}
		}

	case ws.MsgTermResize:
		var size ws.TerminalSize
		if json.Unmarshal(msg.Payload, &size) == nil && size.Valid() {
			if val, ok := terminals.Load(msg.ReqID); ok {
				_ = pty.Setsize(val.(*os.File), &pty.Winsize{Cols: size.Cols, Rows: size.Rows})
			}
		}

	case ws.MsgTermClose:
		sessionID := msg.ReqID
		if val, ok := terminals.LoadAndDelete(sessionID); ok {
			ptmx := val.(*os.File)
			_ = ptmx.Close()
		}

	case ws.MsgRPCReq:
		var req ws.RPCReqPayload
		_ = json.Unmarshal(msg.Payload, &req)

		log.Printf("📥 RPC Action '%s' for target '%s'", msg.Action, req.Name)

		respMsg := ws.WSMessage{
			Type:   ws.MsgRPCResp,
			NodeID: msg.NodeID,
			ReqID:  msg.ReqID,
			Action: msg.Action,
		}
		if msg.Action == "launch" {
			go func() {
				ramGB, cpuCores := req.RAMGB, req.CPUCores
				if ramGB == 0 {
					ramGB = 2
				}
				if cpuCores == 0 {
					cpuCores = 2
				}
				img, instType := req.Image, req.Type
				if img == "" {
					img = "ubuntu:lts"
				}
				if instType == "" {
					instType = "container"
				}
				err := lxdClient.LaunchInstance(lxd.LaunchOptions{
					Name: req.Name, Image: img, Type: instType, RAMGB: ramGB, CPUCores: cpuCores,
					DiskGB: req.DiskGB, Autostart: req.Autostart, SSHKey: req.SSHKey,
					TemplatePreset: req.TemplatePreset, StoragePool: req.StoragePool, Network: req.Network,
					Privileged: req.Privileged, Nesting: req.Nesting, CPUAllowance: req.CPUAllowance,
					MemorySwap: req.MemorySwap,
				})
				if err != nil {
					respMsg.Error = err.Error()
				} else {
					respMsg.Payload = json.RawMessage(`{"status":"ok"}`)
				}
				wsMu.Lock()
				_ = conn.WriteJSON(respMsg)
				wsMu.Unlock()
			}()
			return
		}

		if msg.Action == "benchmark" {
			go func() {
				result, err := bench.RunBenchmark()
				if err != nil {
					respMsg.Error = err.Error()
				} else {
					respMsg.Payload, _ = json.Marshal(result)
				}
				wsMu.Lock()
				_ = conn.WriteJSON(respMsg)
				wsMu.Unlock()
			}()
			return
		}

		var err error
		switch msg.Action {
		case "start":
			err = lxdClient.StartInstance(req.Name)
		case "stop":
			err = lxdClient.StopInstance(req.Name)
		case "delete":
			err = lxdClient.DeleteInstance(req.Name)
		case "create_snapshot":
			err = lxdClient.CreateSnapshot(req.Name, req.SnapName)
		case "restore_snapshot":
			err = lxdClient.RestoreSnapshot(req.Name, req.SnapName)
		case "delete_snapshot":
			err = lxdClient.DeleteSnapshot(req.Name, req.SnapName)
		case "update_snapshot_schedule":
			err = lxdClient.UpdateSnapshotSchedule(req.Name, req.SnapEnabled, req.SnapCron, req.RetentionDays)
		case "get_snapshots":
			snapData, snapErr := lxdClient.GetInstanceSnapshotsAndSchedule(req.Name)
			if snapErr != nil {
				err = snapErr
			} else {
				respPayload, _ := json.Marshal(snapData)
				respMsg.Payload = respPayload
			}
		case "get_hardware":
			log.Printf("🖥️ [Agent] Gathering hardware info for node '%s'...", msg.NodeID)
			hw := bench.GetHardwareInfo()
			payload, _ := json.Marshal(hw)
			respMsg.Payload = payload
		case "get_compatibility":
			log.Printf("🩺 [Agent] Running host compatibility check for node '%s'...", msg.NodeID)
			compat := lxdClient.GetCompatibility()
			compat.NodeID = msg.NodeID
			payload, _ := json.Marshal(compat)
			respMsg.Payload = payload
		default:
			err = fmt.Errorf("unknown action '%s'", msg.Action)
		}

		if err != nil {
			respMsg.Error = err.Error()
		} else if len(respMsg.Payload) == 0 {
			respMsg.Payload = json.RawMessage(`{"status":"ok"}`)
		}

		wsMu.Lock()
		_ = conn.WriteJSON(respMsg)
		wsMu.Unlock()
	}
}

func validAgentUpdate(update ws.AgentUpdatePayload) bool {
	if len(update.Revision) != 40 || len(update.SHA256) != 64 || (update.Arch != "amd64" && update.Arch != "arm64") {
		return false
	}
	_, revisionErr := hex.DecodeString(update.Revision)
	_, checksumErr := hex.DecodeString(update.SHA256)
	return revisionErr == nil && checksumErr == nil
}

func applyAgentUpdate(conn *websocket.Conn, wsMu *sync.Mutex, nodeID string, update ws.AgentUpdatePayload) {
	agentUpdateMu.Lock()
	defer agentUpdateMu.Unlock()

	const requestDir = "/var/lib/lxd-manager-agent-update"
	if err := os.MkdirAll(requestDir, 0o700); err != nil {
		writeAgentUpdateStatus(conn, wsMu, nodeID, ws.AgentUpdateStatusPayload{Revision: update.Revision, Error: err.Error()})
		return
	}
	request, err := os.CreateTemp(requestDir, ".update-*")
	if err == nil {
		_, err = fmt.Fprintf(request, "%s %s %s\n", update.Revision, update.SHA256, update.Arch)
		if closeErr := request.Close(); err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(request.Name(), filepath.Join(requestDir, "target"))
		}
		if err != nil {
			_ = os.Remove(request.Name())
		}
	}
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", "/usr/bin/systemd-run", "--quiet", "--wait", "--collect", "--unit=space-lxd-agent-upgrade", "--property=Type=oneshot", "/usr/local/sbin/space-lxd-agent-upgrade")
		var output strings.Builder
		cmd.Stdout = &output
		cmd.Stderr = &output
		err = cmd.Run()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil && output.Len() > 0 {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(output.String()))
		}
	}
	if err != nil {
		log.Printf("Worker agent update failed for revision %s: %v", update.Revision, err)
		writeAgentUpdateStatus(conn, wsMu, nodeID, ws.AgentUpdateStatusPayload{Revision: update.Revision, Error: err.Error()})
	}
}

func writeAgentUpdateStatus(conn *websocket.Conn, wsMu *sync.Mutex, nodeID string, status ws.AgentUpdateStatusPayload) {
	payload, _ := json.Marshal(status)
	wsMu.Lock()
	defer wsMu.Unlock()
	_ = conn.WriteJSON(ws.WSMessage{Type: ws.MsgUpdateStatus, NodeID: nodeID, Payload: payload})
}

func parseMasterURLs(masterURL string) []string {
	var out []string
	for _, u := range strings.Split(masterURL, ",") {
		u = strings.TrimSpace(u)
		if u != "" {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		out = append(out, "http://localhost:9090")
	}
	return out
}
