package main

import (
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/gorilla/websocket"
)

// TestWebSocketUpgradeSurvivesFiberAdaptor proves the WebSocket upgrade path
// still works after the net/http -> Fiber v3 migration. Fiber runs on fasthttp,
// and gorilla/websocket needs an http.ResponseWriter that can hijack the
// connection. If the adaptor cannot hijack, every realtime feature of the
// dashboard (cluster live state, agent tunnel, terminal) dies silently.
func TestWebSocketUpgradeSurvivesFiberAdaptor(t *testing.T) {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool { return true },
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ws/test", func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("hello-fiber"))
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	})

	// Same wiring as cmd/master/main.go: net/http handler behind Fiber's adaptor.
	app := fiber.New()
	app.All("/*", adaptor.HTTPHandler(mux))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen failed: %v", err)
	}
	go func() { _ = app.Listener(ln) }()
	t.Cleanup(func() { _ = app.Shutdown() })
	waitForListener(t, ln.Addr().String())

	conn, resp, err := websocket.DefaultDialer.Dial("ws://"+ln.Addr().String()+"/ws/test", nil)
	if err != nil {
		t.Fatalf("websocket dial through Fiber adaptor failed: %v", err)
	}
	defer conn.Close()

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, msg, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read after upgrade failed: %v", err)
	}
	if string(msg) != "hello-fiber" {
		t.Fatalf("got %q, want %q", msg, "hello-fiber")
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("got status %d, want 101", resp.StatusCode)
	}
}

func waitForListener(t *testing.T, addr string) {
	t.Helper()
	for i := 0; i < 100; i++ {
		c, err := (&net.Dialer{Timeout: 200 * time.Millisecond}).Dial("tcp", addr)
		if err == nil {
			_ = c.Close()
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("listener %s never became ready", addr)
}
