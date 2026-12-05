package ws

import (
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestRPCRespOnlyFromTargetNode(t *testing.T) {
	h := NewHub()
	// register a waiter for req sent to "worker"
	ch := make(chan WSMessage, 1)
	h.rpcWaiters.Store("req_x", &rpcWaiter{ch: ch, nodeID: "worker"})

	// a different node tries to answer
	rogue := &AgentConnection{NodeID: "rogue", Conn: nil}
	h.HandleAgentMessage(rogue, WSMessage{Type: MsgRPCResp, ReqID: "req_x", Payload: []byte(`{"status":"ok"}`)})
	select {
	case <-ch:
		t.Fatal("RPC_RESP from wrong node must be rejected")
	default:
	}

	// the correct node answers
	worker := &AgentConnection{NodeID: "worker", Conn: nil}
	h.HandleAgentMessage(worker, WSMessage{Type: MsgRPCResp, ReqID: "req_x", Payload: []byte(`{"status":"ok"}`)})
	select {
	case <-ch:
	default:
		t.Fatal("RPC_RESP from correct node should be delivered")
	}
}

func TestAgentUpdateRetryIsThrottled(t *testing.T) {
	agent := &AgentConnection{}
	now := time.Now()
	if !agent.RequestUpdate("a", now) || agent.RequestUpdate("a", now) {
		t.Fatal("update should be requested once per connection")
	}
	agent.UpdateFailed("a", now)
	if agent.RequestUpdate("a", now.Add(59*time.Second)) {
		t.Fatal("failed update should wait before retry")
	}
	if !agent.RequestUpdate("a", now.Add(time.Minute)) {
		t.Fatal("failed update should retry after one minute")
	}
	if !agent.RequestUpdate("b", now.Add(time.Minute)) {
		t.Fatal("a new target revision should be requested immediately")
	}
}

func TestTermDataOnlyFromOwningNode(t *testing.T) {
	h := NewHub()
	// can't easily create a *websocket.Conn; verify rejection path with nil conn via session
	h.termSessions.Store("sess", &termSession{conn: nil, nodeID: "worker"})
	rogue := &AgentConnection{NodeID: "rogue"}
	// should not panic / not call write on nil because node mismatch returns
	h.HandleAgentMessage(rogue, WSMessage{Type: MsgTermData, ReqID: "sess", Payload: []byte(`"x"`)})
	// session still present
	if _, ok := h.termSessions.Load("sess"); !ok {
		t.Fatal("session should remain")
	}
}

func TestUnregisterOnlyRemovesOwnConn(t *testing.T) {
	h := NewHub()
	// construct two conns is hard without a pipe; verify nil conn path doesn't evict non-nil
	agent := &AgentConnection{NodeID: "n", Conn: &websocket.Conn{}}
	h.Agents.Store("n", agent)
	h.UnregisterAgentConn("n", &websocket.Conn{}) // different conn
	if _, ok := h.GetAgent("n"); !ok {
		t.Fatal("stale conn must not evict registered agent")
	}
}

func TestSnapshotPreservesEmptyHeartbeatInventory(t *testing.T) {
	hub := NewHub()
	agent := &AgentConnection{NodeID: "worker"}
	heartbeat, received := agent.Snapshot()
	if heartbeat.Instances != nil || received {
		t.Fatal("a new connection must wait for its first heartbeat")
	}
	hub.HandleAgentMessage(agent, WSMessage{Type: MsgHeartbeat, Payload: []byte(`{"instances":[],"agent_revision":"aabbcc"}`)})
	heartbeat, received = agent.Snapshot()
	if heartbeat.Instances == nil || len(heartbeat.Instances) != 0 || !received || heartbeat.AgentRevision != "aabbcc" {
		t.Fatal("a worker with zero instances must publish an empty inventory")
	}
}
