//go:build darwin

package rex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/egoist/mygo/plugins/terminal"
)

// encodeSnapshot snapshots a cols×rows terminal fed vt, with
// libghostty-vt, as Rex does.
func encodeSnapshot(t *testing.T, cols, rows uint16, vt string) []byte {
	t.Helper()
	if err := loadGhostty(); err != nil {
		t.Skip("no libghostty-vt:", err)
	}
	path, _ := terminal.LibraryPath()
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		t.Fatal(err)
	}
	var (
		newTerm func(alloc uintptr, out *uintptr, cols, rows uint16) int32
		set     func(t uintptr, opt int32, v unsafe.Pointer) int32
		write   func(t uintptr, p *byte, n uintptr)
		encode  func(t uintptr, alloc uintptr, out **byte, n *uintptr) int32
	)
	purego.RegisterLibFunc(&newTerm, h, "ghostty_terminal_new")
	purego.RegisterLibFunc(&set, h, "ghostty_terminal_set")
	purego.RegisterLibFunc(&write, h, "ghostty_terminal_vt_write")
	purego.RegisterLibFunc(&encode, h, "ghostty_snapshot_encode_alloc")
	var term uintptr
	if r := newTerm(0, &term, cols, rows); r != 0 {
		t.Fatal("ghostty_terminal_new:", r)
	}
	defer ghostty.terminalFree(term)
	limit := uintptr(1 << 20)
	set(term, 31, unsafe.Pointer(&limit)) // GHOSTTY_TERMINAL_OPT_CONTINUATION_MAX_BYTES
	b := []byte(vt)
	write(term, &b[0], uintptr(len(b)))
	var p *byte
	var n uintptr
	if r := encode(term, 0, &p, &n); r != 0 {
		t.Fatal("ghostty_snapshot_encode_alloc:", r)
	}
	defer ghostty.free(0, p, n)
	return append([]byte(nil), unsafe.Slice(p, n)...)
}

// A snapshot decodes to what its terminal showed, at its size, ending
// with the escape sequence it was in the middle of, which the program's
// next bytes finish; one cut short is incomplete.
func TestGhosttyDecoder(t *testing.T) {
	snap := encodeSnapshot(t, 60, 12, "first line\r\n\x1b[31mred\x1b[0m text\r\n$ \x1b[3")
	stream := append(append([]byte(nil), snap...), "2mtail"...)
	got, n, err := GhosttyDecoder{}.Decode(stream)
	if err != nil {
		t.Fatal(err)
	}
	if n != len(snap) || got.Cols != 60 || got.Rows != 12 {
		t.Errorf("took %d of %d, size %d×%d", n, len(snap), got.Cols, got.Rows)
	}
	vt := string(got.VT)
	if !strings.Contains(vt, "first line") || !strings.Contains(vt, "red") || !strings.Contains(vt, "38;5;1m") || !strings.HasSuffix(vt, "\x1b[3") {
		t.Errorf("VT %q", vt)
	}
	if _, _, err := (GhosttyDecoder{}).Decode(snap[:len(snap)-5]); err != ErrIncomplete {
		t.Errorf("cut short: %v", err)
	}
	// Through the stream's reader, in pieces, as the server sends it.
	r := &snapReader{dec: GhosttyDecoder{}}
	for i := 0; i < len(stream); i += 100 {
		s, rest, done, err := r.feed(stream[i:min(i+100, len(stream))])
		if err != nil {
			t.Fatal(err)
		}
		if done {
			if string(s.VT) != vt || !strings.HasPrefix("2mtail", string(rest)) {
				t.Errorf("reader: VT %q rest %q", s.VT, rest)
			}
			return
		}
	}
	t.Error("reader: never done")
}

// The types and values the snapshot decoder and formatter are called
// with are the library's, as it describes them (ghostty_type_json): the
// formatter's options field by field, the enums' values.
func TestGhosttyLayouts(t *testing.T) {
	if err := loadGhostty(); err != nil {
		t.Skip("no libghostty-vt:", err)
	}
	if ghostty.typeJSON == nil {
		t.Skip("the library describes no types")
	}
	p := ghostty.typeJSON()
	if p == nil {
		t.Fatal("no type manifest")
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	var m struct {
		Types map[string]struct {
			Size   uintptr `json:"size"`
			Fields map[string]struct {
				Offset uintptr `json:"offset"`
				Size   uintptr `json:"size"`
			} `json:"fields"`
			Values map[string]int64 `json:"values"`
		} `json:"types"`
	}
	if err := json.Unmarshal(unsafe.Slice(p, n), &m); err != nil {
		t.Fatal(err)
	}
	var fo formatterOptions
	x := &fo.extra
	type field struct {
		name         string
		offset, size uintptr
	}
	for typ, want := range map[string]struct {
		size   uintptr
		fields []field
	}{
		"GhosttyFormatterTerminalOptions": {unsafe.Sizeof(fo), []field{
			{"size", 0, 8}, {"emit", unsafe.Offsetof(fo.emit), 4}, {"unwrap", unsafe.Offsetof(fo.unwrap), 1},
			{"trim", unsafe.Offsetof(fo.trim), 1}, {"extra", unsafe.Offsetof(fo.extra), unsafe.Sizeof(fo.extra)},
			{"selection", unsafe.Offsetof(fo.selection), 8},
		}},
		"GhosttyFormatterTerminalExtra": {unsafe.Sizeof(*x), []field{
			{"size", 0, 8}, {"palette", unsafe.Offsetof(x.palette), 1}, {"modes", unsafe.Offsetof(x.modes), 1},
			{"scrolling_region", unsafe.Offsetof(x.scrollingRegion), 1}, {"tabstops", unsafe.Offsetof(x.tabstops), 1},
			{"pwd", unsafe.Offsetof(x.pwd), 1}, {"keyboard", unsafe.Offsetof(x.keyboard), 1},
			{"screen", unsafe.Offsetof(x.screen), unsafe.Sizeof(x.screen)},
		}},
		"GhosttyFormatterScreenExtra": {unsafe.Sizeof(x.screen), []field{
			{"size", 0, 8}, {"cursor", unsafe.Offsetof(x.screen.cursor), 1}, {"style", unsafe.Offsetof(x.screen.style), 1},
			{"hyperlink", unsafe.Offsetof(x.screen.hyperlink), 1}, {"protection", unsafe.Offsetof(x.screen.protection), 1},
			{"kitty_keyboard", unsafe.Offsetof(x.screen.kittyKeyboard), 1}, {"charsets", unsafe.Offsetof(x.screen.charsets), 1},
		}},
		"GhosttyTerminalScrollbar": {24, []field{{"total", 0, 8}, {"offset", 8, 8}, {"len", 16, 8}}},
	} {
		got, ok := m.Types[typ]
		if !ok {
			t.Errorf("%s: not described", typ)
			continue
		}
		if got.Size != want.size || len(got.Fields) != len(want.fields) {
			t.Errorf("%s: %d bytes, %d fields; want %d, %d", typ, got.Size, len(got.Fields), want.size, len(want.fields))
		}
		for _, f := range want.fields {
			if g := got.Fields[f.name]; g.Offset != f.offset || g.Size != f.size {
				t.Errorf("%s.%s at %d, %d bytes; want %d, %d", typ, f.name, g.Offset, g.Size, f.offset, f.size)
			}
		}
	}
	for _, e := range []struct {
		typ, name string
		value     int64
	}{
		{"GhosttySnapshotDecoderOption", "RETAIN_CONTINUATION", snapOptRetainContinuation},
		{"GhosttySnapshotDecoderData", "SOURCE_OFFSET", snapDataSourceOffset},
		{"GhosttyTerminalData", "COLS", termDataCols},
		{"GhosttyTerminalData", "ROWS", termDataRows},
		{"GhosttyTerminalData", "CURSOR_X", termDataCursorX},
		{"GhosttyTerminalData", "CURSOR_Y", termDataCursorY},
		{"GhosttyTerminalData", "ACTIVE_SCREEN", termDataActiveScreen},
		{"GhosttyTerminalData", "SCROLLBAR", termDataScrollbar},
		{"GhosttyFormatterFormat", "VT", formatVT},
		{"GhosttyTerminalScreen", "ALTERNATE", 1},
	} {
		if got, ok := m.Types[e.typ].Values[e.name]; !ok || got != e.value {
			t.Errorf("%s %s is %d (%v), want %d", e.typ, e.name, got, ok, e.value)
		}
	}
}

// The library that could not be loaded (not there yet) is loaded on a
// later try, the failure not kept.
func TestGhosttyLoadRetries(t *testing.T) {
	if err := loadGhostty(); err != nil {
		t.Skip("no libghostty-vt:", err)
	}
	ghostty.mu.Lock()
	ghostty.loaded = false
	ghostty.mu.Unlock()
	t.Setenv("MYGO_GHOSTTY_VT", filepath.Join(t.TempDir(), "missing.dylib"))
	if err := loadGhostty(); err == nil {
		t.Fatal("a missing library loaded")
	}
	os.Unsetenv("MYGO_GHOSTTY_VT")
	if err := loadGhostty(); err != nil {
		t.Fatalf("loaded again: %v", err)
	}
}
