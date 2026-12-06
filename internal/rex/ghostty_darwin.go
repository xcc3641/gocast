//go:build darwin

package rex

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"runtime"
	"slices"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/plugins/terminal"
)

// The libghostty-vt the app's terminals use, the MyGo terminal plugin's
// (terminal.LibraryPath): opened again by its path, it is the same image
// the plugin loaded, not a second copy. The plugin binds no snapshot
// functions, and keeps its bindings to itself, so these are bound here.
var ghostty struct {
	mu     sync.Mutex
	loaded bool

	decoderNewBuf   func(alloc uintptr, out *uintptr, p *byte, n uintptr) int32
	decoderSet      func(d uintptr, opt int32, v unsafe.Pointer) int32
	decoderDecode   func(d uintptr, out *uintptr) int32
	decoderGet      func(d uintptr, data int32, out unsafe.Pointer) int32
	decoderFree     func(d uintptr)
	terminalGet     func(t uintptr, data int32, out unsafe.Pointer) int32
	terminalFree    func(t uintptr)
	continuation    func(t uintptr, alloc uintptr, out **byte, n *uintptr) int32
	formatterNew    func(alloc uintptr, out *uintptr, t uintptr, opts formatterOptions) int32
	formatterFormat func(f uintptr, alloc uintptr, out **byte, n *uintptr) int32
	formatterFree   func(f uintptr)
	free            func(alloc uintptr, p *byte, n uintptr)
	typeJSON        func() *byte // the library's types, for the tests; nil if it has none
}

// From snapshot.h, terminal.h and formatter.h.
const (
	snapOptRetainContinuation = 1
	snapDataSourceOffset      = 2

	termDataCols         = 1
	termDataRows         = 2
	termDataCursorX      = 3
	termDataCursorY      = 4
	termDataActiveScreen = 6
	termDataScrollbar    = 9

	formatVT = 1
)

// formatterOptions is a GhosttyFormatterTerminalOptions, with its extras
// (GhosttyFormatterTerminalExtra and GhosttyFormatterScreenExtra).
type formatterOptions struct {
	size      uintptr
	emit      int32
	unwrap    bool
	trim      bool
	extra     formatterExtra
	selection uintptr
}

type formatterExtra struct {
	size                                                     uintptr
	palette, modes, scrollingRegion, tabstops, pwd, keyboard bool
	screen                                                   struct {
		size                                                          uintptr
		cursor, style, hyperlink, protection, kittyKeyboard, charsets bool
	}
}

// loadGhostty binds the library, once it can: a failure (the library not
// downloaded yet, under go run) is tried again on the next call.
func loadGhostty() error {
	ghostty.mu.Lock()
	defer ghostty.mu.Unlock()
	if ghostty.loaded {
		return nil
	}
	path, err := terminal.LibraryPath()
	if err != nil {
		return err
	}
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return fmt.Errorf("rex: loading %s: %w", path, err)
	}
	g := &ghostty
	for _, f := range []struct {
		fn   any
		name string
	}{
		{&g.decoderNewBuf, "ghostty_snapshot_decoder_new_buf"},
		{&g.decoderSet, "ghostty_snapshot_decoder_set"},
		{&g.decoderDecode, "ghostty_snapshot_decoder_decode"},
		{&g.decoderGet, "ghostty_snapshot_decoder_get"},
		{&g.decoderFree, "ghostty_snapshot_decoder_free"},
		{&g.terminalGet, "ghostty_terminal_get"},
		{&g.terminalFree, "ghostty_terminal_free"},
		{&g.continuation, "ghostty_terminal_continuation_alloc"},
		{&g.formatterNew, "ghostty_formatter_terminal_new"},
		{&g.formatterFormat, "ghostty_formatter_format_alloc"},
		{&g.formatterFree, "ghostty_formatter_free"},
		{&g.free, "ghostty_free"},
	} {
		addr, err := purego.Dlsym(h, f.name)
		if err != nil {
			return fmt.Errorf("rex: %s has no snapshots: %w", path, err)
		}
		purego.RegisterFunc(f.fn, addr)
	}
	if addr, err := purego.Dlsym(h, "ghostty_type_json"); err == nil {
		purego.RegisterFunc(&g.typeJSON, addr)
	}
	g.loaded = true
	return nil
}

// terminalGet reads the terminal's data into out, logging a failure: out is left
// as it was (zero).
func terminalGet(t uintptr, data int32, out unsafe.Pointer) {
	if r := ghostty.terminalGet(t, data, out); r != 0 {
		log.Printf("rex: snapshot: terminal data %d: %d", data, r)
	}
}

// GhosttyDecoder decodes snapshots with libghostty-vt, the MyGo terminal
// plugin's.
type GhosttyDecoder struct{}

// errInvalid is GHOSTTY_INVALID_VALUE, which a decode of a snapshot cut
// short returns.
const errInvalid = -2

// Decode decodes the snapshot b starts with into a terminal, which the
// formatter writes out as escape sequences, as the plugin's
// Terminal.Snapshot does: the scrollback and the screen with their
// styles, the modes, the cursor; the palette left out, as the terminal it
// restores in has colors of its own. Then come the bytes of an escape
// sequence the snapshot's terminal was in the middle of, for the
// program's next bytes to finish.
func (GhosttyDecoder) Decode(b []byte) (Snapshot, int, error) {
	if err := loadGhostty(); err != nil {
		return Snapshot{}, 0, err
	}
	if len(b) == 0 {
		return Snapshot{}, 0, ErrIncomplete
	}
	g := &ghostty
	defer runtime.KeepAlive(b)
	var d uintptr
	if r := g.decoderNewBuf(0, &d, &b[0], uintptr(len(b))); r != 0 {
		return Snapshot{}, 0, fmt.Errorf("rex: snapshot decoder: %d", r)
	}
	defer g.decoderFree(d)
	retain := true
	if r := g.decoderSet(d, snapOptRetainContinuation, unsafe.Pointer(&retain)); r != 0 {
		// The escape sequence cut off at its end is lost: the program's next
		// bytes show as text.
		log.Printf("rex: snapshot decoder: retaining the continuation: %d", r)
	}
	var t uintptr
	if r := g.decoderDecode(d, &t); r != 0 {
		if r == errInvalid {
			return Snapshot{}, 0, ErrIncomplete
		}
		return Snapshot{}, 0, fmt.Errorf("rex: decoding a snapshot: %d", r)
	}
	defer g.terminalFree(t)
	var used uintptr
	if r := g.decoderGet(d, snapDataSourceOffset, unsafe.Pointer(&used)); r != 0 || int(used) > len(b) {
		return Snapshot{}, 0, errors.New("rex: snapshot decoder: no source offset")
	}
	var cols, rows uint16
	terminalGet(t, termDataCols, unsafe.Pointer(&cols))
	terminalGet(t, termDataRows, unsafe.Pointer(&rows))
	vt, err := formatVTOf(t)
	if err != nil {
		return Snapshot{}, 0, err
	}
	vt = padRows(t, vt, int(rows))
	var p *byte
	var n uintptr
	if g.continuation(t, 0, &p, &n) == 0 && p != nil {
		vt = append(vt, unsafe.Slice(p, n)...)
		g.free(0, p, n)
	}
	return Snapshot{VT: vt, Cols: int(cols), Rows: int(rows)}, int(used), nil
}

func formatVTOf(t uintptr) ([]byte, error) {
	g := &ghostty
	opts := formatterOptions{size: unsafe.Sizeof(formatterOptions{}), emit: formatVT}
	x := &opts.extra
	x.size = unsafe.Sizeof(opts.extra)
	x.modes, x.scrollingRegion, x.tabstops, x.pwd, x.keyboard = true, true, true, true, true
	x.screen.size = unsafe.Sizeof(opts.extra.screen)
	x.screen.cursor, x.screen.style, x.screen.hyperlink, x.screen.protection, x.screen.kittyKeyboard, x.screen.charsets = true, true, true, true, true, true
	var f uintptr
	if r := g.formatterNew(0, &f, t, opts); r != 0 {
		return nil, fmt.Errorf("rex: snapshot formatter: %d", r)
	}
	defer g.formatterFree(f)
	var p *byte
	var n uintptr
	if r := g.formatterFormat(f, 0, &p, &n); r != 0 {
		return nil, fmt.Errorf("rex: formatting a snapshot: %d", r)
	}
	if p == nil {
		return nil, nil
	}
	b := slices.Clone(unsafe.Slice(p, n))
	g.free(0, p, n)
	return b, nil
}

// padRows adds the blank rows at the end of the screen, which the
// formatter leaves out, as the plugin's Terminal.VT does: without them,
// fewer rows scroll into the scrollback of the terminal the snapshot
// restores in, and the cursor lands on the last row written.
func padRows(t uintptr, b []byte, rows int) []byte {
	var screen int32
	var sb struct{ total, offset, len uint64 }
	terminalGet(t, termDataActiveScreen, unsafe.Pointer(&screen))
	terminalGet(t, termDataScrollbar, unsafe.Pointer(&sb))
	if int(sb.total) <= rows || screen == 1 {
		return b
	}
	var cx, cy uint16
	terminalGet(t, termDataCursorX, unsafe.Pointer(&cx))
	terminalGet(t, termDataCursorY, unsafe.Pointer(&cy))
	end := bytes.LastIndex(b, fmt.Appendf(nil, "\x1b[%d;%dH", cy+1, cx+1))
	if end < 0 {
		return b
	}
	pad := int(sb.total) - (bytes.Count(b[:end], []byte("\r\n")) + 1)
	if pad <= 0 {
		return b
	}
	return slices.Concat(b[:end], bytes.Repeat([]byte("\r\n"), pad), b[end:])
}
