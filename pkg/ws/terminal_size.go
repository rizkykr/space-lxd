package ws

import (
	"encoding/binary"
	"strconv"
)

type TerminalSize struct {
	Cols uint16 `json:"cols"`
	Rows uint16 `json:"rows"`
}

func (s TerminalSize) Valid() bool {
	return s.Cols >= 2 && s.Cols <= 512 && s.Rows >= 1 && s.Rows <= 256
}

func ParseTerminalSize(cols, rows string) TerminalSize {
	c, _ := strconv.ParseUint(cols, 10, 16)
	r, _ := strconv.ParseUint(rows, 10, 16)
	size := TerminalSize{Cols: uint16(c), Rows: uint16(r)}
	if !size.Valid() {
		return TerminalSize{Cols: 80, Rows: 24}
	}
	return size
}

// Binary client frames carry geometry. Text frames remain shell input.
func DecodeTerminalResize(data []byte) (TerminalSize, bool) {
	if len(data) != 4 {
		return TerminalSize{}, false
	}
	size := TerminalSize{Cols: binary.BigEndian.Uint16(data), Rows: binary.BigEndian.Uint16(data[2:])}
	return size, size.Valid()
}
