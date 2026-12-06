package rex

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The tests below run against a Rex server of their own, never the
// user's: GOCAST_REX_TEST_SOCK names its socket, as started with
//
//	rex server run --listen unix:///private/tmp/rextest/s.sock \
//		--state-dir /private/tmp/rextest/state --restore=false
//
// They skip when it is unset.
func testSock(t *testing.T) string {
	t.Helper()
	sock := os.Getenv("GOCAST_REX_TEST_SOCK")
	if sock == "" {
		t.Skip("GOCAST_REX_TEST_SOCK is not set")
	}
	return sock
}

func testClient(t *testing.T, sock string) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Connect(ctx, sock, Options{Info: ClientInfo{Kind: "app", Platform: "macos", Name: "Gocast test", Version: "0"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// reader reads a stream into a buffer, noting each resize.
type reader struct {
	st      *Stream
	mu      sync.Mutex
	out     strings.Builder
	resizes [][2]int
	eof     chan struct{}
}

func readStream(st *Stream) *reader {
	r := &reader{st: st, eof: make(chan struct{})}
	st.Bind(func(cols, rows int) {
		r.mu.Lock()
		r.resizes = append(r.resizes, [2]int{cols, rows})
		r.mu.Unlock()
	})
	go func() {
		defer close(r.eof)
		b := make([]byte, 32<<10)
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

func (r *reader) text() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.out.String()
}

func (r *reader) lastResize() [2]int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.resizes) == 0 {
		return [2]int{}
	}
	return r.resizes[len(r.resizes)-1]
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// changes collects a session's changes.
type changes struct {
	mu   sync.Mutex
	list []Change
}

func (c *changes) add(ch Change) {
	c.mu.Lock()
	c.list = append(c.list, ch)
	c.mu.Unlock()
}

func (c *changes) lastView() *View {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i := len(c.list) - 1; i >= 0; i-- {
		if c.list[i].View != nil {
			return c.list[i].View
		}
	}
	return nil
}

func (c *changes) has(f func(Change) bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, ch := range c.list {
		if f(ch) {
			return true
		}
	}
	return false
}

// A tab's life in the Gocast session: a window with a shell in a folder,
// streamed from a snapshot at the size asked, typed and pasted in,
// resized, split and its split closed, relabeled from another client (as
// from Rex.app) with the change coming back, its stream and the control
// connection cut and continued, and its shell exiting, which closes it.
func TestIntegrationTab(t *testing.T) {
	sock := testSock(t)
	c := testClient(t, sock)
	ctx := ctxT(t)

	s, err := c.EnsureSession(ctx, SessionLabel)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Destroy(context.Background()) })
	again, err := c.EnsureSession(ctx, SessionLabel)
	if err != nil || again.ID != s.ID {
		t.Fatalf("EnsureSession again: %v, %v (first %s)", again, err, s.ID)
	}
	var ch changes
	defer s.Watch(ch.add)()

	dir := t.TempDir()
	win, block, err := s.NewWindow(ctx, "", Shell{Dir: dir, Size: Size{Cols: 60, Rows: 12}}, true)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new window in the view", func() bool {
		v := ch.lastView()
		if v == nil {
			return false
		}
		w, ok := v.Window(win)
		return ok && len(w.Blocks()) == 1 && w.Blocks()[0].ID == block
	})

	var evMu sync.Mutex
	var events []StreamEvent
	st, err := s.Attach(ctx, block, StreamOptions{OnEvent: func(ev StreamEvent) {
		evMu.Lock()
		events = append(events, ev)
		evMu.Unlock()
	}})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := readStream(st)
	waitFor(t, "the snapshot's size", func() bool { return r.lastResize() == [2]int{60, 12} })

	if _, err := st.Write([]byte("printf 'typed-%s\\n' ok\r")); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "typed output", func() bool { return strings.Contains(r.text(), "typed-ok") })
	// Pasted, bracketed or not, then run: the Enter typed after it
	// reaches the shell after it.
	if err := st.Paste("printf 'pasted-%s\\n' ok"); err != nil {
		t.Fatal(err)
	}
	st.Write([]byte("\r"))
	waitFor(t, "pasted output", func() bool { return strings.Contains(r.text(), "pasted-ok") })
	if strings.Contains(r.text(), "rex1;") {
		t.Error("a message of the server's reached the terminal")
	}

	if err := st.Resize(Size{Cols: 70, Rows: 14, CellWidth: 8, CellHeight: 16}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the new size", func() bool { return r.lastResize() == [2]int{70, 14} })
	evMu.Lock()
	var resized bool
	for _, ev := range events {
		resized = resized || (ev.Type == "resize" && ev.Cols == 70 && ev.CellWidth == 8)
	}
	evMu.Unlock()
	if !resized {
		t.Error("no resize event with the cell's size")
	}

	want, _ := filepath.EvalSymlinks(dir)
	waitFor(t, "the shell's folder", func() bool {
		cwd, err := s.Cwd(ctx, block)
		got, _ := filepath.EvalSymlinks(cwd)
		return err == nil && got == want
	})

	split, err := s.Split(ctx, block, true, false, 0, Shell{Dir: dir}, true)
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the split in the view", func() bool {
		v := ch.lastView()
		w, ok := v.Window(win)
		return ok && len(w.Blocks()) == 2 && w.Layers[0].Layout.Split != nil && w.Layers[0].Layout.Split.Direction == "horizontal"
	})
	if err := s.CloseBlock(ctx, split); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the split closed", func() bool {
		w, ok := ch.lastView().Window(win)
		return ok && len(w.Blocks()) == 1 && ch.has(func(c Change) bool { return c.Event.Type == "block_closed" && c.Event.BlockID == split })
	})

	// Another client, as Rex.app, relabels the window.
	other := testClient(t, sock)
	os2, err := other.AttachSession(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os2.SetWindowLabel(ctx, win, "from rex"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the label from the other client", func() bool {
		w, ok := ch.lastView().Window(win)
		return ok && w.Label == "from rex"
	})

	// A second stream, from the other client, starts from a snapshot of
	// what the terminal shows.
	st2, err := os2.Attach(ctx, block, StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r2 := readStream(st2)
	waitFor(t, "the snapshot of the output", func() bool { return strings.Contains(r2.text(), "pasted-ok") })
	st2.Close()

	// The stream's connection drops: it resumes where it was.
	st.mu.Lock()
	conn := st.conn
	st.mu.Unlock()
	before := len(r.text())
	conn.CloseNow()
	st.Write([]byte("printf 'after-%s\\n' drop\r"))
	waitFor(t, "output after the drop", func() bool { return strings.Contains(r.text(), "after-drop") })
	if rest := r.text()[before:]; strings.Contains(rest, "\x1bc") || strings.Contains(rest, "typed-ok") {
		t.Errorf("the stream started over after the drop: %q", rest)
	}

	// One the server will not resume starts over, from a snapshot of a
	// reset terminal.
	st.mu.Lock()
	conn = st.conn
	st.token = [16]byte{}
	st.mu.Unlock()
	before = len(r.text())
	conn.CloseNow()
	waitFor(t, "a new snapshot", func() bool {
		rest := r.text()[before:]
		i := strings.Index(rest, "\x1bc")
		return i >= 0 && strings.Contains(rest[i:], "after-drop")
	})

	// The control connection drops: the client continues itself.
	c.mu.Lock()
	cc := c.conn
	c.mu.Unlock()
	cc.CloseNow()
	waitFor(t, "the client rejoined", func() bool {
		return ch.has(func(c Change) bool { return c.Event.Type == EventRejoined && c.View != nil })
	})
	var p struct{ Resumed bool }
	ch.has(func(c Change) bool {
		if c.Event.Type == EventRejoined {
			json.Unmarshal(c.Event.Payload, &p)
		}
		return false
	})
	if !p.Resumed {
		t.Error("the client was not resumed")
	}
	if _, err := s.Title(ctx, block); err != nil {
		t.Fatal("a request after rejoining:", err)
	}

	// The shell exits: its block, and the window, close. (The code is
	// login's, which runs the shell on macOS: 0.)
	st.Write([]byte("exit 3\r"))
	select {
	case <-r.eof:
	case <-time.After(15 * time.Second):
		t.Fatal("the stream did not end")
	}
	exited, code, closed, lost, err := st.Ended()
	if !exited || !closed || lost || err != nil {
		t.Errorf("Ended: exited %v code %d closed %v lost %v err %v", exited, code, closed, lost, err)
	}
	waitFor(t, "the window closed", func() bool {
		_, ok := ch.lastView().Window(win)
		return !ok
	})
}

// A session destroyed elsewhere (in Rex.app) is told to the watcher.
func TestIntegrationSessionDestroyed(t *testing.T) {
	sock := testSock(t)
	c := testClient(t, sock)
	ctx := ctxT(t)
	s, err := c.EnsureSession(ctx, "gocast-test-destroyed")
	if err != nil {
		t.Fatal(err)
	}
	var ch changes
	defer s.Watch(ch.add)()
	other := testClient(t, sock)
	os2, err := other.AttachSession(ctx, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := os2.Destroy(ctx); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the session destroyed", func() bool { return ch.has(func(c Change) bool { return c.Destroyed }) })
	if _, ok, err := c.FindSession(ctx, "gocast-test-destroyed"); ok || err != nil {
		t.Errorf("FindSession after destroy: %v, %v", ok, err)
	}
}
