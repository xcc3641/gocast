package rex

import (
	"bytes"
	"strings"
	"testing"
)

// feedAll feeds b to f in pieces of n bytes, and returns the program's
// bytes and the messages, with "|" where each message was.
func feedAll(f *filter, b []byte, n int) (string, []string) {
	var out strings.Builder
	var msgs []string
	for len(b) > 0 {
		k := min(n, len(b))
		f.feed(b[:k], func(d []byte) { out.Write(d) }, func(m []byte) {
			out.WriteByte('|')
			msgs = append(msgs, string(m))
		})
		b = b[k:]
	}
	return out.String(), msgs
}

// The server's messages come out of the stream where they were, however
// the stream is cut, and the program's look-alikes, with another nonce or
// none, stay in it.
func TestFilterStripsMessages(t *testing.T) {
	stream := "a\x1b[31mb" +
		"\x1b_rex1;42;{\"type\":\"resize\",\"cols\":80,\"rows\":24}\x1b\\" +
		"c\x1b_rex1;43;{\"type\":\"fake\"}\x1b\\" +
		"\x1b_rex1;4;x\x1b\\" +
		"\x1b_other\x1b\\" +
		"d\x1b_rex1;42;{\"type\":\"child_exited\",\"exit_code\":3}\x1b\\\x1b"
	wantOut := "a\x1b[31mb|c\x1b_rex1;43;{\"type\":\"fake\"}\x1b\\\x1b_rex1;4;x\x1b\\\x1b_other\x1b\\d|"
	wantMsgs := []string{`{"type":"resize","cols":80,"rows":24}`, `{"type":"child_exited","exit_code":3}`}
	for n := 1; n <= len(stream); n++ {
		f := newFilter(42)
		out, msgs := feedAll(f, []byte(stream), n)
		// The ESC at the end may start a message: held until it does not.
		f.feed([]byte("e"), func(d []byte) { out += string(d) }, nil)
		if out != wantOut+"\x1be" || strings.Join(msgs, "\n") != strings.Join(wantMsgs, "\n") {
			t.Fatalf("pieces of %d: out %q msgs %q", n, out, msgs)
		}
	}
}

// A message with an ESC that does not end it, or too long to be the
// server's, is dropped, and the stream goes on after it.
func TestFilterDropsBrokenMessages(t *testing.T) {
	f := newFilter(7)
	out, msgs := feedAll(f, []byte("a\x1b_rex1;7;{\x1b[1mb\x1b_rex1;7;{\"type\":\"theme\"}\x1b\\c"), 3)
	if out != "a\x1b[1mb|c" || len(msgs) != 1 || msgs[0] != `{"type":"theme"}` {
		t.Errorf("out %q msgs %q", out, msgs)
	}
	f = newFilter(7)
	long := append([]byte("\x1b_rex1;7;"), bytes.Repeat([]byte("x"), maxMessage+10)...)
	long = append(long, "\x1b\\z"...)
	out, msgs = feedAll(f, long, 1<<16)
	if len(msgs) != 0 || !strings.HasSuffix(out, "z") {
		t.Errorf("long message: %d msgs, out ends %q", len(msgs), out[max(0, len(out)-4):])
	}
}

// The messages' fields are read, the theme's colors too.
func TestParseStreamEvent(t *testing.T) {
	ev, ok := parseStreamEvent([]byte(`{"type":"theme","foreground":"#d6deeb","palette":["1=ef5350"],"scheme":"dark"}`))
	if !ok || ev.Type != "theme" || ev.Foreground != "#d6deeb" || len(ev.Palette) != 1 || ev.Scheme != "dark" {
		t.Errorf("theme: %+v %v", ev, ok)
	}
	ev, ok = parseStreamEvent([]byte(`{"type":"resize","cols":100,"rows":30,"cell_width_px":8,"cell_height_px":16,"owner":null}`))
	if !ok || ev.Cols != 100 || ev.Rows != 30 || ev.CellWidth != 8 || ev.CellHeight != 16 {
		t.Errorf("resize: %+v %v", ev, ok)
	}
	if _, ok := parseStreamEvent([]byte(`not json`)); ok {
		t.Error("not json: parsed")
	}
}
