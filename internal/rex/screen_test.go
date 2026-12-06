//go:build darwin

package rex

import (
	"strings"
	"testing"
)

// A screen tells whether the last columns of its last row show text, or
// the cursor: not under a prompt at the left, which a long command
// reaches, nor under a row cleared again; under a full-screen program's
// last row; after a resize, of the rows at the new size.
func TestScreenCorner(t *testing.T) {
	s, err := NewScreen()
	if err != nil {
		t.Skip("no libghostty-vt:", err)
	}
	defer s.Close()
	s.Resize(20, 5)
	s.Write([]byte("one\r\ntwo\r\nthree\r\nfour\r\n$ "))
	if s.Corner(4) {
		t.Error("a prompt at the left: covered")
	}
	s.Write([]byte("echo 1234567890"))
	if !s.Corner(4) {
		t.Error("the command reaches the corner: not covered")
	}
	if s.Corner(2) {
		t.Error("the corner past the command's end: covered")
	}
	s.Write([]byte("\r\x1b[K$ "))
	if s.Corner(4) {
		t.Error("the row cleared: covered")
	}
	// The cursor alone, at the end of the row, hidden or not.
	s.Write([]byte("\x1b[5;19H"))
	if !s.Corner(4) {
		t.Error("the cursor in the corner: not covered")
	}
	s.Write([]byte("\x1b[?25l"))
	if s.Corner(4) {
		t.Error("the cursor hidden: covered")
	}
	s.Write([]byte("\x1b[?25h\x1b[5;3H"))
	// A full-screen program on the alternate screen, its status line
	// full, then gone.
	s.Write([]byte("\x1b[?1049h\x1b[H\x1b[2J\x1b[1;1H~\x1b[5;1H" + strings.Repeat("x", 20) + "\x1b[1;1H"))
	if !s.Corner(4) {
		t.Error("a full last row: not covered")
	}
	s.Write([]byte("\x1b[?1049l"))
	if s.Corner(4) {
		t.Error("back on the main screen: covered")
	}
	s.Resize(30, 5)
	s.Write([]byte("\x1b[5;1H\x1b[K" + strings.Repeat("y", 22)))
	if s.Corner(4) {
		t.Error("30 wide: text to column 22 covers the last 4")
	}
	if !s.Corner(9) {
		t.Error("30 wide: text to column 22 not under the last 9")
	}
}
