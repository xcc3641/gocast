package herdr

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The tests below start a herdr server of their own, as Gocast does,
// with a HOME and XDG folders of their own under /private/tmp, never the
// user's: they run when GOCAST_HERDR_TEST is 1, with herdr installed
// (GOCAST_HERDR_BIN names another), and stop the server at the end.
func testServer(t *testing.T) *Server {
	t.Helper()
	if os.Getenv("GOCAST_HERDR_TEST") != "1" {
		t.Skip("GOCAST_HERDR_TEST is not 1")
	}
	bin, err := Find()
	if err != nil {
		t.Skip(err)
	}
	root, err := os.MkdirTemp("/private/tmp", "gh")
	if err != nil {
		t.Fatal(err)
	}
	home, xdg := filepath.Join(root, "home"), filepath.Join(root, "x")
	files := map[string]string{
		filepath.Join(home, ".zshrc"): "PS1='%# '\nunsetopt PROMPT_SP\n",
		filepath.Join(xdg, "config", "herdr", "config.toml"): "onboarding = false\n" +
			"[update]\nversion_check = false\nmanifest_check = false\n" +
			"[terminal]\ndefault_shell = \"/bin/zsh\"\n",
	}
	for name, data := range files {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{
		Bin:        bin,
		ConfigHome: filepath.Join(xdg, "config"),
		Env: []string{
			"HOME=" + home, "SHELL=/bin/zsh", "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8",
			"XDG_STATE_HOME=" + filepath.Join(xdg, "state"), "XDG_DATA_HOME=" + filepath.Join(xdg, "data"),
			"XDG_CACHE_HOME=" + filepath.Join(xdg, "cache"),
		},
		Log: filepath.Join(root, "server.log"),
	}
	t.Cleanup(func() {
		s.mu.Lock()
		pid := s.started
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		s.Client().StopServer(ctx)
		for pid != 0 && syscall.Kill(pid, 0) == nil {
			if ctx.Err() != nil {
				t.Logf("herdr %d didn't stop: killed", pid)
				syscall.Kill(pid, syscall.SIGKILL)
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if t.Failed() {
			b, _ := os.ReadFile(s.Log)
			t.Logf("server output:\n%s", b)
			t.Logf("left in %s", root)
			return
		}
		os.RemoveAll(root)
	})
	return s
}

// Gocast starts the session's server, makes a workspace with tabs and
// panes in it, and drives their terminals: typing, pasting, resizing,
// scrolling, the keyboard protocol, a terminal another client has, one
// that ends, one closed; and follows it all in herdr's events.
func TestIntegration(t *testing.T) {
	s := testServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	p, err := s.Ensure(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("herdr %s, protocol %d, pid %d", p.Version, p.Protocol, s.started)
	pid := s.started
	if _, err := s.Ensure(ctx); err != nil || s.started != pid {
		t.Fatalf("again: %v, pid %d → %d", err, pid, s.started)
	}

	c := s.Client()
	events := make(chan Event, 256)
	sub, err := c.Subscribe(ctx, SyncEvents, func(ev Event) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	waitEvent := func(typ string, match func(Event) bool) {
		t.Helper()
		for {
			select {
			case ev := <-events:
				if ev.Type == typ && match(ev) {
					return
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("no %s", typ)
			}
		}
	}

	ws, tab, pane, err := c.CreateWorkspace(ctx, "Gocast", NewPane{})
	if err != nil {
		t.Fatal(err)
	}
	if ws.ID == "" || tab.ID == "" || pane.ID == "" || pane.TerminalID == "" {
		t.Fatalf("workspace %+v, tab %+v, pane %+v", ws, tab, pane)
	}

	st, err := s.Attach(ctx, pane.ID, StreamOptions{Cols: 100, Rows: 30, CellWidth: 8, CellHeight: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := readStream(st)
	r.waitFor(t, "<100x30>")
	st.Write([]byte("echo SIZE-$(stty size | tr ' ' x)\r"))
	r.waitFor(t, "SIZE-30x100")
	st.Resize(120, 40, 8, 16)
	r.waitFor(t, "<120x40>")
	st.Write([]byte("echo SIZE-$(stty size | tr ' ' x)\r"))
	r.waitFor(t, "SIZE-40x120")
	st.Paste("echo PASTED-$((6*7))")
	st.Write([]byte("\r"))
	r.waitFor(t, "PASTED-42")
	st.Write([]byte("printf '\\033[>1u'; echo KITTY\r"))
	r.waitFor(t, "\x1b[=1;1u")

	// The wheel scrolls herdr's scrollback.
	st.Write([]byte("seq 1 200\r"))
	r.waitFor(t, "200")
	st.Scroll(true, 50)
	deadline := time.Now().Add(5 * time.Second)
	for {
		var got struct {
			Pane struct {
				Scroll struct {
					Offset int `json:"offset_from_bottom"`
				} `json:"scroll"`
			} `json:"pane"`
		}
		if err := c.Call(ctx, "pane.get", map[string]any{"pane_id": pane.ID}, &got); err != nil {
			t.Fatal(err)
		}
		if got.Pane.Scroll.Offset == 50 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("scrolled %d", got.Pane.Scroll.Offset)
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Another client is turned away, unless it takes over.
	if _, err := s.Attach(ctx, pane.ID, StreamOptions{}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second client: %v", err)
	}
	if _, err := s.Attach(ctx, "w9:p9", StreamOptions{}); !IsNotFound(err) {
		t.Fatalf("no pane: %v", err)
	}

	right, err := c.Split(ctx, pane.ID, false, NewPane{Cwd: "/private/tmp"})
	if err != nil {
		t.Fatal(err)
	}
	if right.TabID != tab.ID {
		t.Fatalf("split into %s, not %s", right.TabID, tab.ID)
	}
	layout, err := c.TabLayout(ctx, tab.ID)
	if err != nil {
		t.Fatal(err)
	}
	if l := layout.Root; l.Type != "split" || l.Direction != "right" || l.First.PaneID != pane.ID || l.Second.PaneID != right.ID {
		t.Fatalf("layout %+v", l)
	}
	st2, err := s.Attach(ctx, right.ID, StreamOptions{Cols: 50, Rows: 40})
	if err != nil {
		t.Fatal(err)
	}
	r2 := readStream(st2)
	st2.Write([]byte("echo HERE-$(pwd)\r"))
	r2.waitFor(t, "HERE-/private/tmp")

	tab2, _, err := c.CreateTab(ctx, ws.ID, NewPane{Label: "two"})
	if err != nil {
		t.Fatal(err)
	}
	waitEvent("tab_created", func(ev Event) bool { tb, _ := TabOf(ev); return tb.ID == tab2.ID })
	if err := c.RenameTab(ctx, tab2.ID, "logs"); err != nil {
		t.Fatal(err)
	}
	waitEvent("tab_renamed", func(ev Event) bool { tb, _ := TabOf(ev); return tb.ID == tab2.ID && tb.Label == "logs" })
	tabs, err := c.Tabs(ctx, ws.ID)
	if err != nil || len(tabs) != 2 || tabs[1].Label != "logs" {
		t.Fatalf("tabs %+v, %v", tabs, err)
	}

	// A terminal whose program exits ends; so does one closed.
	st.Write([]byte("exit\r"))
	r.waitEOF(t)
	if end, err := st.Ended(); end != EndExited {
		t.Fatalf("exit: %v, %v", end, err)
	}
	waitEvent("pane_exited", func(ev Event) bool { p, _ := PaneOf(ev); return p.ID == pane.ID })
	if err := c.ClosePane(ctx, right.ID); err != nil {
		t.Fatal(err)
	}
	r2.waitEOF(t)
	if end, err := st2.Ended(); end != EndExited {
		t.Fatalf("closed: %v, %v", end, err)
	}
	if err := c.ClosePane(ctx, right.ID); !IsNotFound(err) {
		t.Fatalf("closed twice: %v", err)
	}

	// A stream left open loses its server.
	panes, err := c.Panes(ctx, ws.ID)
	if err != nil || len(panes) != 1 {
		t.Fatalf("panes %+v, %v", panes, err)
	}
	st3, err := s.Attach(ctx, panes[0].ID, StreamOptions{})
	if err != nil {
		t.Fatal(err)
	}
	r3 := readStream(st3)
	if err := c.StopServer(ctx); err != nil {
		t.Fatal(err)
	}
	r3.waitEOF(t)
	if end, err := st3.Ended(); end != EndLost || !strings.Contains(err.Error(), "shutting down") {
		t.Fatalf("stopped: %v, %v", end, err)
	}
	select {
	case <-sub.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("subscription goes on")
	}
}

// A session of another name keeps a folder of its own; a preset's tab is
// a layout run in place of the tab a new workspace comes with, its
// command with its environment, the title it sets read back from the
// pane; the frames draw on the main screen, a full-screen program's too,
// for the wheel to scroll herdr's scrollback; closing the workspace says
// so.
func TestIntegrationLayouts(t *testing.T) {
	s := testServer(t)
	s.Session = "Gocast-test"
	if filepath.Base(s.Dir()) != "Gocast-test" {
		t.Fatalf("dir %s", s.Dir())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if _, err := s.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.APISocket()); err != nil {
		t.Fatal(err)
	}
	c := s.Client()
	events := make(chan Event, 256)
	sub, err := c.Subscribe(ctx, SyncEvents, func(ev Event) { events <- ev })
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	ws, tab, _, err := c.CreateWorkspace(ctx, "Gocast", NewPane{})
	if err != nil {
		t.Fatal(err)
	}
	l, err := c.ReplaceLayout(ctx, tab.ID, "Agent", LayoutNode{
		Type: "pane", Cwd: "/private/tmp", Env: map[string]string{"GOCAST_X": "forty two"},
		Command: []string{"/bin/sh", "-c", `printf '\033]2;gocast:x\007'; echo "X=$GOCAST_X"; exec /bin/sh`},
	})
	if err != nil {
		t.Fatal(err)
	}
	id := l.Root.FirstPane()
	tabs, err := c.Tabs(ctx, ws.ID)
	if err != nil || len(tabs) != 1 || tabs[0].ID != l.TabID || tabs[0].Label != "Agent" || id == "" {
		t.Fatalf("tabs %+v (%v), layout %+v", tabs, err, l)
	}
	st, err := s.Attach(ctx, id, StreamOptions{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	r := readStream(st)
	r.waitFor(t, "X=forty two")
	deadline := time.Now().Add(5 * time.Second)
	for {
		p, err := c.Pane(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if p.TerminalTitle == "gocast:x" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("title %q", p.TerminalTitle)
		}
		time.Sleep(50 * time.Millisecond)
	}
	st.Write([]byte("printf '\\033[?1049h'; echo FULL; sleep 1; printf '\\033[?1049l'; echo BACK\r"))
	out := r.waitFor(t, "BACK")
	for _, mode := range []string{"\x1b[?47h", "\x1b[?1047h", "\x1b[?1049h"} {
		if strings.Contains(out, mode) {
			t.Errorf("frames switch screens (%q): %q", mode, out)
		}
	}

	if err := c.CloseWorkspace(ctx, ws.ID); err != nil {
		t.Fatal(err)
	}
	for {
		select {
		case ev := <-events:
			if ev.Type == "workspace_closed" {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no workspace_closed")
		}
	}
}
