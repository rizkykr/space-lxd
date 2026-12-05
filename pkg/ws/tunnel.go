package ws

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"slices"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"lxd-manager-dashboard/pkg/lxd"
)

// WSReadLimit caps a single websocket message size.
const WSReadLimit = 4 << 20 // 4 MiB

const TerminalBinaryOutput = "binary"

type MessageType string

const (
	MsgRegister     MessageType = "REGISTER"
	MsgHeartbeat    MessageType = "HEARTBEAT"
	MsgUpdateAgent  MessageType = "UPDATE_AGENT"
	MsgUpdateStatus MessageType = "UPDATE_AGENT_STATUS"
	MsgRPCReq       MessageType = "RPC_REQ"
	MsgRPCResp      MessageType = "RPC_RESP"
	MsgTermOpen     MessageType = "TERM_OPEN"
	MsgHostTermOpen MessageType = "HOST_TERM_OPEN"
	MsgTermData     MessageType = "TERM_DATA"
	MsgTermClose    MessageType = "TERM_CLOSE"
	MsgTermResize   MessageType = "TERM_RESIZE"
)

type WSMessage struct {
	Type    MessageType     `json:"type"`
	NodeID  string          `json:"node_id,omitempty"`
	ReqID   string          `json:"req_id,omitempty"`
	Action  string          `json:"action,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   string          `json:"error,omitempty"`
}

type HeartbeatPayload struct {
	HostStats     lxd.HostStats  `json:"host_stats"`
	Instances     []lxd.Instance `json:"instances"`
	AgentRevision string         `json:"agent_revision,omitempty"`
	AgentArch     string         `json:"agent_arch,omitempty"`
}

type AgentUpdatePayload struct {
	Revision string `json:"revision"`
	SHA256   string `json:"sha256"`
	Arch     string `json:"arch"`
}

type AgentUpdateStatusPayload struct {
	Revision string `json:"revision"`
	Error    string `json:"error,omitempty"`
}

type RPCReqPayload struct {
	Name           string `json:"name,omitempty"`
	Image          string `json:"image,omitempty"`
	Type           string `json:"type,omitempty"`
	RAMGB          int    `json:"ram_gb,omitempty"`
	CPUCores       int    `json:"cpu_cores,omitempty"`
	DiskGB         int    `json:"disk_gb,omitempty"`
	Autostart      bool   `json:"autostart,omitempty"`
	SSHKey         string `json:"ssh_key,omitempty"`
	TemplatePreset string `json:"template_preset,omitempty"`
	StoragePool    string `json:"storage_pool,omitempty"`
	Network        string `json:"network,omitempty"`
	Privileged     bool   `json:"privileged,omitempty"`
	Nesting        bool   `json:"nesting,omitempty"`
	CPUAllowance   string `json:"cpu_allowance,omitempty"`
	MemorySwap     bool   `json:"memory_swap,omitempty"`
	SnapName       string `json:"snap_name,omitempty"`
	SnapEnabled    bool   `json:"snap_enabled,omitempty"`
	SnapCron       string `json:"snap_cron,omitempty"`
	RetentionDays  int    `json:"retention_days,omitempty"`
}

type AgentConnection struct {
	NodeID            string
	NodeName          string
	Conn              *websocket.Conn
	LastSeen          time.Time
	heartbeat         HeartbeatPayload
	heartbeatReceived bool
	updateRequested   string
	updateRetryAt     time.Time
	mu                sync.Mutex // guards writes to Conn AND HostStats/Instances/LastSeen
}

func (a *AgentConnection) RequestUpdate(revision string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updateRequested == revision {
		if a.updateRetryAt.IsZero() || now.Before(a.updateRetryAt) {
			return false
		}
	}
	a.updateRequested = revision
	a.updateRetryAt = time.Time{}
	return true
}

func (a *AgentConnection) UpdateFailed(revision string, now time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.updateRequested == revision {
		a.updateRetryAt = now.Add(time.Minute)
	}
}

// Snapshot returns the latest heartbeat and an independent inventory slice.
func (a *AgentConnection) Snapshot() (HeartbeatPayload, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	heartbeat := a.heartbeat
	heartbeat.Instances = slices.Clone(heartbeat.Instances)
	return heartbeat, a.heartbeatReceived
}

type rpcWaiter struct {
	ch     chan WSMessage
	nodeID string
}

type termSession struct {
	conn   *websocket.Conn
	nodeID string
	mu     sync.Mutex // gorilla: one concurrent writer
}

func (t *termSession) write(kind int, msg []byte) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	_ = t.conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	return t.conn.WriteMessage(kind, msg)
}

type Hub struct {
	Agents       sync.Map // string (NodeID) -> *AgentConnection
	rpcWaiters   sync.Map // string (ReqID) -> *rpcWaiter
	termSessions sync.Map // string (ReqID) -> *termSession
}

func randomID(prefix string) string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand on linux effectively never fails; don't fall back to predictable
		panic("crypto/rand unavailable")
	}
	return prefix + hex.EncodeToString(b)
}

func (h *Hub) RegisterTermSession(sessionID string, conn *websocket.Conn, nodeID string) {
	conn.SetReadLimit(WSReadLimit)
	h.termSessions.Store(sessionID, &termSession{conn: conn, nodeID: nodeID})
}

func (h *Hub) UnregisterTermSession(sessionID string) {
	h.termSessions.Delete(sessionID)
}

func (h *Hub) SendWSMessage(nodeID string, msg WSMessage) error {
	agent, ok := h.GetAgent(nodeID)
	if !ok {
		return fmt.Errorf("node agent '%s' is not connected", nodeID)
	}
	agent.mu.Lock()
	defer agent.mu.Unlock()
	return agent.Conn.WriteJSON(msg)
}

func NewHub() *Hub {
	return &Hub{}
}

func (h *Hub) RegisterAgentConn(nodeID, nodeName string, conn *websocket.Conn) *AgentConnection {
	conn.SetReadLimit(WSReadLimit)
	agent := &AgentConnection{
		NodeID:   nodeID,
		NodeName: nodeName,
		Conn:     conn,
		LastSeen: time.Now(),
	}
	// Replace any existing conn for this node; close the old one (real agent reconnect).
	if old, ok := h.Agents.Load(nodeID); ok {
		old.(*AgentConnection).Conn.Close()
	}
	h.Agents.Store(nodeID, agent)
	log.Printf("🔌 Agent connected & registered -> Node ID: %s (%s)", nodeID, nodeName)
	return agent
}

// UnregisterAgentConn removes nodeID only if `conn` is the currently registered
// connection (prevents a stale/duplicate conn from evicting the real agent).
func (h *Hub) UnregisterAgentConn(nodeID string, conn *websocket.Conn) {
	if val, ok := h.Agents.Load(nodeID); ok {
		agent := val.(*AgentConnection)
		if conn != nil && agent.Conn != conn {
			return
		}
		if h.Agents.CompareAndDelete(nodeID, agent) {
			agent.Conn.Close()
			log.Printf("🔌 Agent disconnected -> Node ID: %s", nodeID)
		}
	}
}

func (h *Hub) GetAgent(nodeID string) (*AgentConnection, bool) {
	val, ok := h.Agents.Load(nodeID)
	if !ok {
		return nil, false
	}
	return val.(*AgentConnection), true
}

func (h *Hub) SendRPC(nodeID string, action string, payload RPCReqPayload, timeout time.Duration) (*WSMessage, error) {
	agent, ok := h.GetAgent(nodeID)
	if !ok {
		return nil, fmt.Errorf("node agent '%s' is not connected", nodeID)
	}

	reqID := randomID("req_")
	payloadBytes, _ := json.Marshal(payload)

	msg := WSMessage{
		Type:    MsgRPCReq,
		NodeID:  nodeID,
		ReqID:   reqID,
		Action:  action,
		Payload: payloadBytes,
	}

	ch := make(chan WSMessage, 1)
	h.rpcWaiters.Store(reqID, &rpcWaiter{ch: ch, nodeID: nodeID})
	defer h.rpcWaiters.Delete(reqID)

	agent.mu.Lock()
	err := agent.Conn.WriteJSON(msg)
	agent.mu.Unlock()

	if err != nil {
		return nil, fmt.Errorf("failed to send command to agent: %w", err)
	}

	select {
	case resp := <-ch:
		if resp.Error != "" {
			return nil, fmt.Errorf("%s", resp.Error)
		}
		return &resp, nil
	case <-time.After(timeout):
		return nil, fmt.Errorf("agent RPC request timed out")
	}
}

func (h *Hub) HandleAgentMessage(agent *AgentConnection, msg WSMessage) {
	agent.mu.Lock()
	agent.LastSeen = time.Now()
	agent.mu.Unlock()

	switch msg.Type {
	case MsgHeartbeat:
		var hb HeartbeatPayload
		if err := json.Unmarshal(msg.Payload, &hb); err == nil {
			agent.mu.Lock()
			agent.heartbeat = hb
			agent.heartbeatReceived = true
			agent.mu.Unlock()
		}

	case MsgRPCResp:
		if chVal, ok := h.rpcWaiters.Load(msg.ReqID); ok {
			w := chVal.(*rpcWaiter)
			// Only accept a response from the node the request was sent to.
			if w.nodeID == agent.NodeID {
				select {
				case w.ch <- msg:
				default:
				}
			}
		}

	case MsgUpdateStatus:
		var status AgentUpdateStatusPayload
		if json.Unmarshal(msg.Payload, &status) == nil && status.Error != "" {
			agent.UpdateFailed(status.Revision, time.Now())
			log.Printf("Worker agent update failed -> Node ID: %s, revision: %s, error: %s", agent.NodeID, status.Revision, status.Error)
		}

	case MsgTermData, MsgTermClose:
		if termVal, ok := h.termSessions.Load(msg.ReqID); ok {
			term := termVal.(*termSession)
			// Only the agent the session was opened on can drive/close it.
			if term.nodeID != agent.NodeID {
				return
			}
			if msg.Type == MsgTermClose {
				term.conn.Close()
				h.termSessions.Delete(msg.ReqID)
			} else if msg.Action == TerminalBinaryOutput {
				var decodedData []byte
				if err := json.Unmarshal(msg.Payload, &decodedData); err == nil {
					_ = term.write(websocket.BinaryMessage, decodedData)
				}
			} else {
				var decodedData string
				if err := json.Unmarshal(msg.Payload, &decodedData); err == nil {
					_ = term.write(websocket.TextMessage, []byte(decodedData))
				} else {
					_ = term.write(websocket.TextMessage, msg.Payload)
				}
			}
		}

	default:
		log.Printf("Received message type '%s' from node %s", msg.Type, agent.NodeID)
	}
}

// NewSessionID returns an unguessable session id.
func NewSessionID(prefix string) string { return randomID(prefix) }
