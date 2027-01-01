package termhost

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
)

// Output with a hyperlink and many colors ended the terminal host, and every
// program in it, before MyGo 1.0.0-beta.20: the cursor moved with both onto a
// page of libghostty-vt's whose styles were just full, which read a null
// pointer. These 103 colors fill one; where a page begins is the library's
// own, so they start on every eighth row of more than a page.
func TestHyperlinkOntoFullPage(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skip("no libghostty-vt:", err)
	}
	// From an empty screen, the colors in its lower half; then the cursor
	// there from the first row, with a color of its own and a link.
	var b strings.Builder
	b.WriteString("\x1b[13;1H")
	for i := range 103 {
		fmt.Fprintf(&b, "\x1b[48;2;28;%d;%dmx", 232+(218+i)>>8, (218+i)&255)
	}
	b.WriteString("\x1b[0m\x1b[1;1H\x1b[1;38;2;28;233;65m\x1b]8;id=a;https://example.com/\x1b\\\x1b[24;1H\x1b]8;;\x1b\\")
	for rows := 0; rows < 1200; rows += 8 {
		r, w := io.Pipe()
		term, err := terminal.New(terminal.Options{Conn: struct {
			io.Reader
			io.Writer
			io.Closer
		}{r, io.Discard, r}})
		if err != nil {
			t.Fatal(err)
		}
		term.Resize(80, 24)
		term.Feed([]byte("\x1b[24;1H" + strings.Repeat("\n", rows) + b.String()))
		term.Feed([]byte("\x1b[0m\x1b[2J\x1b[Hafter"))
		if got := strings.TrimSpace(term.RowText(0)); got != "after" {
			t.Errorf("after %d rows the first shows %q", rows, got)
		}
		term.Close()
		w.Close()
	}
}
