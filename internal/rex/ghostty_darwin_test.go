//go:build darwin

package rex

import (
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
