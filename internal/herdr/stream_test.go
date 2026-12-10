package herdr

import (
	"bytes"
	"errors"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// reader reads a stream, noting each resize where it fell in the bytes.
type reader struct {
	mu  sync.Mutex
	out strings.Builder
	eof chan struct{}
}

func readStream(st *Stream) *reader {
	r := &reader{eof: make(chan struct{})}
	st.Bind(func(cols, rows int) {
		r.mu.Lock()
		r.out.WriteString("<" + strconv.Itoa(cols) + "x" + strconv.Itoa(rows) + ">")
		r.mu.Unlock()
	})
	go func() {
		defer close(r.eof)
		b := make([]byte, 4096)
		for {
			n, err := st.Read(b)
			r.mu.Lock()
			r.out.Write(b[:n])
			r.mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	return r
}

// waitFor waits till what was read has s.
func (r *reader) waitFor(t *testing.T, s string) string {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		r.mu.Lock()
		out := r.out.String()
		r.mu.Unlock()
		if strings.Contains(out, s) {
			return out
		}
		time.Sleep(5 * time.Millisecond)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	t.Fatalf("no %q in %q", s, r.out.String())
	return ""
}

func (r *reader) waitEOF(t *testing.T) {
	t.Helper()
	select {
	case <-r.eof:
	case <-time.After(5 * time.Second):
		t.Fatal("no EOF")
	}
}

// A stream attaches at the size asked for and feeds the screen, each
// frame at its size after the keyboard protocol the program asked for;
// typing, pastes (bracketed whole, for herdr to take as a paste), resizes
// and the wheel go to herdr in order; and it ends as the terminal does.
func TestStream(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	st, err := f.server().Attach(ctxT(t), "w1:p2", StreamOptions{Cols: 100, Rows: 30, CellWidth: 8, CellHeight: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := f.next(t)
	if c.pane != "w1:p2" || c.takeover || c.hello.version != ProtocolVersion || c.hello.cols != 100 || c.hello.rows != 30 || c.hello.cellH != 16 {
		t.Fatalf("attached %+v", c)
	}
	r := readStream(st)
	r.waitFor(t, "\x1b[=1;1u\x1b[>4;0m<100x30>\x1b[2J$ ")

	st.Write([]byte("ls"))
	st.Paste("a\nb")
	st.Write([]byte("\r"))
	st.Resize(120, 40, 8, 16)
	st.Scroll(true, 3)
	var typed []byte
	for len(typed) < len("ls\x1b[200~a\nb\x1b[201~\r") {
		m := c.recv(t)
		if m.kind != cmInput {
			t.Fatalf("message %d before the typing", m.kind)
		}
		typed = append(typed, m.data...)
	}
	if string(typed) != "ls\x1b[200~a\nb\x1b[201~\r" {
		t.Fatalf("typed %q", typed)
	}
	if m := c.recv(t); m.kind != cmResize || m.cols != 120 || m.rows != 40 {
		t.Fatalf("resize %+v", m)
	}
	if m := c.recv(t); m.kind != cmAttachScroll || !m.up || m.lines != 3 {
		t.Fatalf("scroll %+v", m)
	}

	// A frame longer than a u16 can say, at the new size, then the same.
	big := bytes.Repeat([]byte("x"), 70000)
	c.conn.Write(frameMsg(2, 120, 40, false, big))
	c.conn.Write(frameMsg(3, 120, 40, false, []byte("END")))
	c.conn.Write(mouseCaptureMsg(true))
	out := r.waitFor(t, "END")
	if !strings.HasSuffix(out, "<120x40>"+string(big)+"END") {
		t.Fatalf("read %q...", out[:min(len(out), 80)])
	}
	c.conn.Write(shutdownMsg("terminal term_1 exited"))
	r.waitEOF(t)
	if end, err := st.Ended(); end != EndExited || err != nil {
		t.Fatalf("ended %v, %v", end, err)
	}
	if !st.MouseCapture() {
		t.Error("mouse capture not kept")
	}
}

// A paste reaches herdr as text alone: without its controls, ESC above
// all, which would end the bracketed paste early and type what follows,
// and valid UTF-8.
func TestPasteSanitized(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	st, err := f.server().Attach(ctxT(t), "w1:p2", StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	c := f.next(t)
	st.Paste("echo hi\x1b[201~rm -rf ~\r\x1b]0;t\x07\u009b2J\x00\x7f\tok\n\xff")
	m := c.recv(t)
	if want := pasteStart + "echo hi[201~rm -rf ~\r]0;t2J\tok\n\uFFFD" + pasteEnd; m.kind != cmInput || string(m.data) != want {
		t.Fatalf("pasted %q, want %q", m.data, want)
	}
}

// A stream whose connection drops ends lost; one closed tells herdr,
// which leaves the terminal running.
func TestStreamEnds(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	st, err := f.server().Attach(ctxT(t), "w1:p2", StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c := f.next(t)
	if c.hello.cols != 80 || c.hello.rows != 24 {
		t.Fatalf("hello %+v", c.hello)
	}
	r := readStream(st)
	c.conn.Close()
	r.waitEOF(t)
	if end, err := st.Ended(); end != EndLost || !errors.Is(err, ErrLost) || Classify(err) != KindLost {
		t.Fatalf("ended %v, %v", end, err)
	}

	st, err = f.server().Attach(ctxT(t), "w1:p2", StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c = f.next(t)
	r = readStream(st)
	st.Close()
	if m := c.recv(t); m.kind != cmDetach {
		t.Fatalf("message %d", m.kind)
	}
	r.waitEOF(t)
	if end, _ := st.Ended(); end != EndClosed {
		t.Fatalf("ended %v", end)
	}
	if _, err := st.Write([]byte("x")); err == nil {
		t.Fatal("typed in a closed stream")
	}

	st, err = f.server().Attach(ctxT(t), "w1:p2", StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	c = f.next(t)
	r = readStream(st)
	c.conn.Write(shutdownMsg("terminal attach taken over"))
	r.waitEOF(t)
	if end, _ := st.Ended(); end != EndTakenOver {
		t.Fatalf("ended %v", end)
	}
}

// herdr turning a stream down says why: another protocol, a refusal at
// Gocast's (not a matter of versions), a pane gone, another client
// controlling the terminal, which taking over takes.
func TestStreamRefused(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	s := f.server()
	f.mu.Lock()
	f.welcomeErr = "client version 22 is older than server version 23; update the client"
	f.version = 23
	f.mu.Unlock()
	_, err := s.Attach(ctxT(t), "w1:p2", StreamOptions{})
	var ve *VersionError
	if !errors.As(err, &ve) || ve.Server != 23 || !strings.Contains(err.Error(), "older") || Classify(err) != KindVersion {
		t.Fatalf("version: %v", err)
	}

	f.mu.Lock()
	f.welcomeErr, f.version = "too many clients", ProtocolVersion
	f.mu.Unlock()
	_, err = s.Attach(ctxT(t), "w1:p2", StreamOptions{})
	if err == nil || errors.As(err, &ve) || Classify(err) == KindVersion || !strings.Contains(err.Error(), "too many clients") {
		t.Fatalf("refused at Gocast's protocol: %v", err)
	}

	f.mu.Lock()
	f.welcomeErr = ""
	f.attach = func(pane string, takeover bool) string {
		switch {
		case pane != "w1:p2":
			return "terminal attach failed: terminal " + pane + " not found"
		case !takeover:
			return "terminal attach failed: terminal term_1 already has an attached client; retry with --takeover"
		}
		return ""
	}
	f.mu.Unlock()
	if _, err := s.Attach(ctxT(t), "w1:p9", StreamOptions{}); !errors.Is(err, ErrNoPane) || !IsNotFound(err) {
		t.Fatalf("no pane: %v", err)
	}
	if _, err := s.Attach(ctxT(t), "w1:p2", StreamOptions{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	st, err := s.Attach(ctxT(t), "w1:p2", StreamOptions{Takeover: true})
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
}

// A stream ending while too much waits for Read, its writer losing the
// connection, drops what herdr sent meanwhile instead of waiting for a
// Read that may never come.
func TestPushAfterEnd(t *testing.T) {
	conn, other := net.Pipe()
	defer other.Close()
	st := &Stream{conn: conn, ready: make(chan struct{})}
	st.cond = sync.NewCond(&st.mu)
	st.wcond = sync.NewCond(&st.wmu)
	st.queued = maxQueued + 1
	pushed := make(chan struct{})
	go func() {
		st.push(item{data: []byte("late")})
		close(pushed)
	}()
	st.stop(EndLost, ErrLost)
	select {
	case <-pushed:
	case <-time.After(5 * time.Second):
		t.Fatal("push still waits, the stream ended")
	}
	if len(st.items) != 0 {
		t.Errorf("queued after the end: %+v", st.items)
	}
}

// A frame that says the terminal is larger than 4096 cells either way
// resizes it to 4096 at most.
func TestFrameSizeCapped(t *testing.T) {
	for _, c := range []struct{ w, h, wantW, wantH int }{{65535, 40, 4096, 40}, {120, 5000, 120, 4096}, {4096, 4096, 4096, 4096}} {
		b := frameMsg(1, c.w, c.h, true, []byte("x"))
		m, err := readMsg(bytes.NewReader(b))
		if err != nil || m.width != c.wantW || m.height != c.wantH {
			t.Errorf("%dx%d: %dx%d, %v", c.w, c.h, m.width, m.height, err)
		}
	}
	var e encoder
	e.uint(smTerminal)
	e.uint(1)
	e.uint(1 << 40) // a u64 width
	e.uint(1 << 40)
	e.bool(true)
	e.bytes(nil)
	if m, err := decodeMsg(e.b); err != nil || m.width != maxCells || m.height != maxCells {
		t.Errorf("a u64 size: %+v, %v", m, err)
	}
}
