package ws

import "testing"

func TestTerminalDimensions(t *testing.T) {
	initial := ParseTerminalSize("126", "39")
	resized, ok := DecodeTerminalResize([]byte{0, 126, 0, 39})
	if !ok || resized != initial || initial != (TerminalSize{Cols: 126, Rows: 39}) {
		t.Fatalf("initial=%+v resize=%+v valid=%t", initial, resized, ok)
	}
	if fallback := ParseTerminalSize("65536", "0"); fallback != (TerminalSize{Cols: 80, Rows: 24}) {
		t.Fatalf("unexpected fallback: %+v", fallback)
	}
	for _, bad := range [][]byte{{0, 80, 0}, {0, 1, 0, 24}, {3, 0, 0, 24}, {0, 80, 1, 1}} {
		if _, ok := DecodeTerminalResize(bad); ok {
			t.Fatalf("accepted invalid resize: %v", bad)
		}
	}
}
