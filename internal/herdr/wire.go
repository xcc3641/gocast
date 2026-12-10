package herdr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
)

// herdr's client protocol (src/protocol/wire.rs), the "direct terminal"
// part of it: a message is a frame, its length (u32, little-endian), then
// the message in bincode 2's standard encoding. An integer is a varint:
// under 251 a byte, else 251, 252 or 253 then a u16, u32 or u64
// (little-endian); an enum, its variant's index, a varint, then its
// fields in order; a string or bytes, their length then them; an Option,
// 0 for None or 1 then the value; a bool, a byte.
//
// A client says hello (TerminalHello, with ProtocolVersion, which the
// server must speak exactly) and the server welcomes it, or says why not;
// it then controls a terminal (ControlTerminal, a pane's ID), and gets its
// screen (Terminal), which herdr renders, full and then what changed, at
// the client's size, which the terminal takes (Resize). What it types
// (Input) goes to the program as it is.

// ProtocolVersion is the client protocol this package speaks, herdr's
// since 0.9.0 (PROTOCOL_VERSION).
const ProtocolVersion = 22

// maxFrame bounds a server message: herdr's own limit is 32 MiB, for a
// graphics message, 2 MiB for the others.
const maxFrame = 32 << 20

// maxCells is the most columns or rows a frame may say the terminal has:
// more, a terminal the view would size to millions of cells, is taken
// for this many.
const maxCells = 4096

// maxInput is the most a single Input carries: herdr closes a client
// that sends more, or turns down a bracketed paste (MAX_INPUT_PAYLOAD).
const maxInput = 1 << 20

// ClientMessage's variants, by index; they are never reordered.
const (
	cmTerminalHello   = 0
	cmInput           = 1
	cmResize          = 3
	cmDetach          = 4
	cmAttachScroll    = 6
	cmControlTerminal = 8
)

// ServerMessage's variants, by index.
const (
	smWelcome                        = 0
	smTerminal                       = 1
	smServerShutdown                 = 3
	smMouseCapture                   = 8
	smDirectTerminalKeyboardProtocol = 16
)

// Welcome's encodings: TerminalAnsi is a direct terminal's.
const encodingTerminalAnsi = 1

type encoder struct{ b []byte }

func (e *encoder) uint(v uint64) {
	switch {
	case v < 251:
		e.b = append(e.b, byte(v))
	case v <= math.MaxUint16:
		e.b = binary.LittleEndian.AppendUint16(append(e.b, 251), uint16(v))
	case v <= math.MaxUint32:
		e.b = binary.LittleEndian.AppendUint32(append(e.b, 252), uint32(v))
	default:
		e.b = binary.LittleEndian.AppendUint64(append(e.b, 253), v)
	}
}

func (e *encoder) bool(v bool) {
	if v {
		e.b = append(e.b, 1)
	} else {
		e.b = append(e.b, 0)
	}
}

func (e *encoder) bytes(p []byte) {
	e.uint(uint64(len(p)))
	e.b = append(e.b, p...)
}

// frame is the message as a frame, its length before it.
func (e *encoder) frame() []byte {
	b := binary.LittleEndian.AppendUint32(make([]byte, 0, 4+len(e.b)), uint32(len(e.b)))
	return append(b, e.b...)
}

func clamp16(v int) uint64 { return uint64(max(0, min(v, math.MaxUint16))) }
func clamp32(v int) uint64 { return uint64(max(0, min(v, math.MaxUint32))) }

// helloMsg is TerminalHello: the client's size, in cells and a cell's in
// pixels; no mouse reports in pixels.
func helloMsg(cols, rows, cellW, cellH int) []byte {
	var e encoder
	e.uint(cmTerminalHello)
	e.uint(ProtocolVersion)
	e.uint(clamp16(cols))
	e.uint(clamp16(rows))
	e.uint(clamp32(cellW))
	e.uint(clamp32(cellH))
	e.bool(false)
	return e.frame()
}

// controlMsg is ControlTerminal: the terminal of the pane target, its
// client taken over when takeover.
func controlMsg(target string, takeover bool) []byte {
	var e encoder
	e.uint(cmControlTerminal)
	e.bytes([]byte(target))
	e.bool(takeover)
	return e.frame()
}

func inputMsg(p []byte) []byte {
	var e encoder
	e.uint(cmInput)
	e.bytes(p)
	return e.frame()
}

func resizeMsg(cols, rows, cellW, cellH int) []byte {
	var e encoder
	e.uint(cmResize)
	e.uint(clamp16(cols))
	e.uint(clamp16(rows))
	e.uint(clamp32(cellW))
	e.uint(clamp32(cellH))
	e.bool(false)
	return e.frame()
}

func detachMsg() []byte {
	var e encoder
	e.uint(cmDetach)
	return e.frame()
}

// scrollMsg is AttachScroll of the mouse wheel, lines up or down at no
// cell in particular, with no modifiers: herdr scrolls its scrollback,
// or reports the wheel to a program that asked, as it would its own.
func scrollMsg(up bool, lines int) []byte {
	var e encoder
	e.uint(cmAttachScroll)
	e.uint(0) // AttachScrollSource::Wheel
	if up {
		e.uint(0)
	} else {
		e.uint(1)
	}
	e.uint(clamp16(lines))
	e.bool(false)        // column: None
	e.bool(false)        // row: None
	e.b = append(e.b, 0) // modifiers, a u8
	return e.frame()
}

// serverMsg is a ServerMessage, the fields of the variants a direct
// terminal uses.
type serverMsg struct {
	kind uint64

	// Welcome
	version  uint64
	encoding uint64
	err      *string
	// Terminal
	seq           uint64
	width, height int
	full          bool
	data          []byte
	// ServerShutdown
	reason *string
	// MouseCapture
	enabled bool
	// DirectTerminalKeyboardProtocol
	flags           uint64
	modifyOtherKeys byte
}

type decoder struct {
	b   []byte
	err error
}

func (d *decoder) take(n uint64) []byte {
	if d.err != nil {
		return nil
	}
	if uint64(len(d.b)) < n {
		d.err = io.ErrUnexpectedEOF
		return nil
	}
	v := d.b[:n:n]
	d.b = d.b[n:]
	return v
}

func (d *decoder) uint() uint64 {
	t := d.take(1)
	if t == nil {
		return 0
	}
	switch {
	case t[0] < 251:
		return uint64(t[0])
	case t[0] == 251:
		if b := d.take(2); b != nil {
			return uint64(binary.LittleEndian.Uint16(b))
		}
	case t[0] == 252:
		if b := d.take(4); b != nil {
			return uint64(binary.LittleEndian.Uint32(b))
		}
	case t[0] == 253:
		if b := d.take(8); b != nil {
			return binary.LittleEndian.Uint64(b)
		}
	default:
		d.err = fmt.Errorf("bad integer %#x", t[0])
	}
	return 0
}

// u8 is a byte: bincode writes no varint for one.
func (d *decoder) u8() byte {
	if t := d.take(1); t != nil {
		return t[0]
	}
	return 0
}

func (d *decoder) bool() bool { return d.u8() != 0 }

func (d *decoder) bytes() []byte { return d.take(d.uint()) }

func (d *decoder) optString() *string {
	if !d.bool() {
		return nil
	}
	s := string(d.bytes())
	return &s
}

// readMsg reads a server message from r. The variants a direct terminal
// doesn't use come back with their kind alone.
func readMsg(r io.Reader) (*serverMsg, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(hdr[:])
	if n > maxFrame {
		return nil, fmt.Errorf("herdr: a message of %d bytes", n)
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return decodeMsg(b)
}

func decodeMsg(b []byte) (*serverMsg, error) {
	d := &decoder{b: b}
	m := &serverMsg{kind: d.uint()}
	switch m.kind {
	case smWelcome:
		m.version = d.uint()
		m.encoding = d.uint()
		m.err = d.optString()
	case smTerminal:
		m.seq = d.uint()
		m.width = int(min(d.uint(), maxCells))
		m.height = int(min(d.uint(), maxCells))
		m.full = d.bool()
		m.data = d.bytes()
	case smServerShutdown:
		m.reason = d.optString()
	case smMouseCapture:
		m.enabled = d.bool()
		d.bool() // sgr_pixels
	case smDirectTerminalKeyboardProtocol:
		m.flags = d.uint()
		m.modifyOtherKeys = d.u8()
	default:
		return m, nil
	}
	if d.err != nil {
		return nil, fmt.Errorf("herdr: message %d: %w", m.kind, d.err)
	}
	return m, nil
}
