//go:build darwin

package rex

import (
	"errors"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/plugins/terminal"
)

// Screen is a copy of the screen of a terminal a stream feeds: fed the
// same bytes and sizes as the terminal the view shows (libghostty-vt's
// too), it tells what shows on its rows, which the plugin's Terminal
// keeps to itself. Its methods are safe from any goroutine.
type Screen struct {
	mu sync.Mutex
	t  uintptr // nil once closed
}

// screenScrollback is about how many bytes of rows a Screen keeps above
// its screen: enough for a screen that grows to pull its rows back down,
// as the view's terminal does.
const screenScrollback = 256 << 10

// The bindings a Screen needs, past loadGhostty's, from terminal.h and
// grid_ref.h.
var screenLib struct {
	once      sync.Once
	err       error
	newTerm   func(alloc uintptr, out *uintptr, cols, rows uint16) int32
	set       func(t uintptr, opt int32, v unsafe.Pointer) int32
	write     func(t uintptr, p *byte, n uintptr)
	resize    func(t uintptr, cols, rows uint16, cellW, cellH uint32) int32
	gridRef   func(t uintptr, p point, out *gridRef) int32
	graphemes func(ref *gridRef, buf *uint32, n uintptr, out *uintptr) int32
}

const (
	termOptScrollbackMaxBytes = 27
	termDataMode              = 37
	modeCursorVisible         = 25 // DECTCEM
	pointViewport             = 1
)

// point is a GhosttyPoint of a coordinate.
type point struct {
	tag int32
	_   int32
	x   uint16
	_   uint16
	y   uint32
	_   uint64
}

// gridRef is a GhosttyGridRef: a cell, valid until the terminal changes.
type gridRef struct {
	size uintptr
	node uintptr
	x, y uint16
}

// modeConfig is a GhosttyTerminalModeConfig.
type modeConfig struct {
	mode  uint16
	value bool
}

func loadScreen() error {
	screenLib.once.Do(func() {
		if err := loadGhostty(); err != nil {
			screenLib.err = err
			return
		}
		path, err := terminal.LibraryPath()
		if err != nil {
			screenLib.err = err
			return
		}
		h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
		if err != nil {
			screenLib.err = err
			return
		}
		l := &screenLib
		for _, f := range []struct {
			fn   any
			name string
		}{
			{&l.newTerm, "ghostty_terminal_new"},
			{&l.set, "ghostty_terminal_set"},
			{&l.write, "ghostty_terminal_vt_write"},
			{&l.resize, "ghostty_terminal_resize"},
			{&l.gridRef, "ghostty_terminal_grid_ref"},
			{&l.graphemes, "ghostty_grid_ref_graphemes"},
		} {
			addr, err := purego.Dlsym(h, f.name)
			if err != nil {
				screenLib.err = err
				return
			}
			purego.RegisterFunc(f.fn, addr)
		}
	})
	return screenLib.err
}

// NewScreen makes a screen of 80×24, which the stream's first size
// changes; it fails without libghostty-vt.
func NewScreen() (*Screen, error) {
	if err := loadScreen(); err != nil {
		return nil, err
	}
	var t uintptr
	if r := screenLib.newTerm(0, &t, 80, 24); r != 0 || t == 0 {
		return nil, errors.New("rex: ghostty_terminal_new failed")
	}
	limit := uintptr(screenScrollback)
	screenLib.set(t, termOptScrollbackMaxBytes, unsafe.Pointer(&limit))
	return &Screen{t: t}, nil
}

// Write takes what the stream gave the terminal.
func (s *Screen) Write(p []byte) {
	if len(p) == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.t != 0 {
		screenLib.write(s.t, &p[0], uintptr(len(p)))
	}
}

// Resize takes the size the stream gave the terminal.
func (s *Screen) Resize(cols, rows int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.t != 0 && cols > 0 && rows > 0 {
		screenLib.resize(s.t, uint16(min(cols, 0xFFFF)), uint16(min(rows, 0xFFFF)), 1, 1)
	}
}

// Corner reports whether the last row of the screen shows text in any
// of its last n columns, or the cursor, shown, is in one of them.
func (s *Screen) Corner(n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.t == 0 || n <= 0 {
		return false
	}
	var cols, rows, cx, cy uint16
	ghostty.terminalGet(s.t, termDataCols, unsafe.Pointer(&cols))
	ghostty.terminalGet(s.t, termDataRows, unsafe.Pointer(&rows))
	if cols == 0 || rows == 0 {
		return false
	}
	from := max(int(cols)-n, 0)
	last := int(rows) - 1
	ghostty.terminalGet(s.t, termDataCursorX, unsafe.Pointer(&cx))
	ghostty.terminalGet(s.t, termDataCursorY, unsafe.Pointer(&cy))
	if int(cy) == last && int(cx) >= from {
		m := modeConfig{mode: modeCursorVisible}
		if ghostty.terminalGet(s.t, termDataMode, unsafe.Pointer(&m)) != 0 || m.value {
			return true
		}
	}
	var buf [16]uint32
	for x := from; x < int(cols); x++ {
		ref := gridRef{size: unsafe.Sizeof(gridRef{})}
		if screenLib.gridRef(s.t, point{tag: pointViewport, x: uint16(x), y: uint32(last)}, &ref) != 0 {
			continue
		}
		var got uintptr
		r := screenLib.graphemes(&ref, &buf[0], uintptr(len(buf)), &got)
		if r != 0 {
			if got > 0 {
				return true // more than buf holds: text
			}
			continue
		}
		for _, cp := range buf[:min(int(got), len(buf))] {
			if cp > ' ' && cp != 0xA0 {
				return true
			}
		}
	}
	return false
}

// Close frees the screen.
func (s *Screen) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.t != 0 {
		ghostty.terminalFree(s.t)
		s.t = 0
	}
}
