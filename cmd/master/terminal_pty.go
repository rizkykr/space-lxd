package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"time"

	"github.com/creack/pty"
	"github.com/gorilla/websocket"
	"lxd-manager-dashboard/pkg/ws"
)

func startTerminal(cmd *exec.Cmd, size ws.TerminalSize) (*os.File, error) {
	return pty.StartWithSize(cmd, &pty.Winsize{Cols: size.Cols, Rows: size.Rows})
}

func bridgeTerminal(conn *websocket.Conn, terminal *os.File, cmd *exec.Cmd, binaryOutput bool) {
	defer func() {
		_ = terminal.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	_ = conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})
	done := make(chan struct{})
	defer close(done)
	go func() {
		ticker := time.NewTicker(25 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					_ = conn.Close()
					return
				}
			case <-done:
				return
			}
		}
	}()

	go func() {
		defer conn.Close()
		kind := websocket.TextMessage
		if binaryOutput {
			kind = websocket.BinaryMessage
		}
		buf := make([]byte, 4096)
		for {
			n, err := terminal.Read(buf)
			if n > 0 {
				_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
				if conn.WriteMessage(kind, buf[:n]) != nil {
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()

	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		switch kind {
		case websocket.TextMessage:
			if _, err := terminal.Write(data); err != nil {
				return
			}
		case websocket.BinaryMessage:
			if size, ok := ws.DecodeTerminalResize(data); ok {
				_ = pty.Setsize(terminal, &pty.Winsize{Cols: size.Cols, Rows: size.Rows})
			}
		}
	}
}

func (s *Server) relayTerminalInput(conn *websocket.Conn, nodeID, sessionID string) {
	for {
		kind, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		message := ws.WSMessage{Type: ws.MsgTermData, NodeID: nodeID, ReqID: sessionID}
		switch kind {
		case websocket.TextMessage:
			message.Payload, _ = json.Marshal(data)
		case websocket.BinaryMessage:
			size, ok := ws.DecodeTerminalResize(data)
			if !ok {
				continue
			}
			message.Type = ws.MsgTermResize
			message.Payload, _ = json.Marshal(size)
		}
		if s.hub.SendWSMessage(nodeID, message) != nil {
			return
		}
	}
}
