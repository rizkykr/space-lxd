package main

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"lxd-manager-dashboard/pkg/ws"
)

func TestTerminalUsesBrowserDimensionsAndResizes(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		cmd := exec.Command("sh", "-c", "stty size; IFS= read -r line; stty size")
		size := ws.ParseTerminalSize(r.URL.Query().Get("cols"), r.URL.Query().Get("rows"))
		terminal, err := startTerminal(cmd, size)
		if err != nil {
			t.Errorf("start terminal: %v", err)
			return
		}
		bridgeTerminal(conn, terminal, cmd, true)
	}))
	defer server.Close()

	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"?cols=43&rows=19", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	readUntil := func(expected string) {
		t.Helper()
		var output strings.Builder
		for !strings.Contains(output.String(), expected) {
			kind, data, err := conn.ReadMessage()
			if err != nil || kind != websocket.BinaryMessage {
				t.Fatalf("expected %q, got %q (frame=%d, err=%v)", expected, output.String(), kind, err)
			}
			output.Write(data)
		}
	}

	readUntil("19 43")
	resize := binary.BigEndian.AppendUint16(nil, 97)
	resize = binary.BigEndian.AppendUint16(resize, 31)
	if err := conn.WriteMessage(websocket.BinaryMessage, resize); err != nil {
		t.Fatal(err)
	}
	if err := conn.WriteMessage(websocket.TextMessage, []byte("\n")); err != nil {
		t.Fatal(err)
	}
	readUntil("31 97")
}
