package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocast/internal/herdr"
	"gocast/internal/termhost"
)

// herdrForTest is a herdr server of the test's own, never the user's: in
// a folder of its own (short, for herdr's sockets), with a home and a
// configuration of its own, stopped as the test ends; the backend's
// server (sysHerdrServer) for the test. Run with GOCAST_HERDR_TEST=1 and
// herdr installed.
func herdrForTest(t *testing.T) *herdr.Server {
	t.Helper()
	if os.Getenv("GOCAST_HERDR_TEST") != "1" {
		t.Skip("GOCAST_HERDR_TEST is not 1")
	}
	t.Setenv(herdr.EnvAvailable, "")
	bin, err := herdr.Find()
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
	srv := &herdr.Server{
		Bin:        bin,
		ConfigHome: filepath.Join(xdg, "config"),
		Env: []string{
			"HOME=" + home, "SHELL=/bin/zsh", "PATH=/usr/bin:/bin:/usr/sbin:/sbin", "LANG=en_US.UTF-8",
			"XDG_STATE_HOME=" + filepath.Join(xdg, "state"), "XDG_DATA_HOME=" + filepath.Join(xdg, "data"),
			"XDG_CACHE_HOME=" + filepath.Join(xdg, "cache"),
		},
	}
	old := sysHerdrServer
	sysHerdrServer = func(session, logPath string) (*herdr.Server, error) {
		srv.Session, srv.Log = session, logPath
		return srv, nil
	}
	t.Cleanup(func() {
		sysHerdrServer = old
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Client().StopServer(ctx)
		for ctx.Err() == nil {
			if _, err := srv.Ping(ctx); err != nil {
				break
			}
			time.Sleep(50 * time.Millisecond)
		}
		if t.Failed() {
			t.Logf("left in %s", root)
			return
		}
		os.RemoveAll(root)
	})
	return srv
}

// herdrOutput reads the stream st till what it showed has each of want,
// or fails.
func herdrOutput(t *testing.T, st termStream, want ...string) {
	t.Helper()
	got := make(chan []byte, 64)
	go func() {
		buf := make([]byte, 32<<10)
		for {
			n, err := st.Read(buf)
			if n > 0 {
				got <- bytes.Clone(buf[:n])
			}
			if err != nil {
				close(got)
				return
			}
		}
	}()
	var seen []byte
	deadline := time.After(10 * time.Second)
	for {
		if !slices.ContainsFunc(want, func(w string) bool { return !bytes.Contains(seen, []byte(w)) }) {
			return
		}
		select {
		case b, ok := <-got:
			if !ok {
				t.Fatalf("the stream ended; it showed %q, want %q", seen, want)
			}
			seen = append(seen, b...)
		case <-deadline:
			t.Fatalf("it showed %q, want %q", seen, want)
		}
	}
}

// Gocast's backend in a herdr of its own: the server started as a tab
// first needs it; a tab, labeled, a split under it, a preset's tab;
// the workspace listed as tabs and splits, with Gocast's meta; a pane's
// terminal typed in and shown; the events followed; a pane closed, then
// all of them, the server going on.
func TestHerdrBackend(t *testing.T) {
	srv := herdrForTest(t)
	dir := t.TempDir()
	store := loadHerdrStore(filepath.Join(dir, herdrStoreName))
	if _, err := connectHerdr(store, "GocastTest", filepath.Join(dir, herdrLogName), false); herdr.Classify(err) != herdr.KindLost {
		t.Fatalf("not running, without starting it: %v", err)
	}
	c, err := connectHerdr(store, "GocastTest", filepath.Join(dir, herdrLogName), true)
	if err != nil {
		t.Fatal(err)
	}
	b := c.(*herdrBackend)
	defer b.Close()
	if srv.Session != "GocastTest" {
		t.Errorf("session %q", srv.Session)
	}
	views := make(chan herdrView, 64)
	if err := b.watch(func(v herdrView) { views <- v }, func(error) {}); err != nil {
		t.Fatal(err)
	}
	// A connection closed before it subscribed, a newer one in its place,
	// follows nothing.
	c, err = connectHerdr(store, "GocastTest", filepath.Join(dir, herdrLogName), false)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
	if err := c.(*herdrBackend).watch(func(herdrView) { t.Error("a closed connection followed") }, func(error) {}); err != nil || c.(*herdrBackend).sub != nil {
		t.Errorf("following a closed connection: %v", err)
	}

	home := t.TempDir()
	first, err := b.Create(termhost.CreateRequest{Dir: home, Meta: []byte(`{"seq":1}`)}, newPlace{Key: 1, Label: "Mine"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := b.Create(termhost.CreateRequest{Dir: home, Meta: []byte(`{"seq":1}`)}, newPlace{Key: 2, AnchorKey: 1, Down: true})
	if err != nil {
		t.Fatal(err)
	}
	preset, err := b.Create(termhost.CreateRequest{Dir: home, Argv: []string{"/bin/sh", "-c", "echo preset-ran; exec /bin/sh"}, Env: []string{"GOCAST_X=1"}, Meta: []byte(`{"seq":2}`)}, newPlace{Key: 3, Label: "Agent"})
	if err != nil {
		t.Fatal(err)
	}
	list, _, err := b.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, s := range list {
		ids = append(ids, s.ID)
	}
	if want := []string{first, second, preset}; !slices.Equal(ids, want) {
		t.Fatalf("listed %q, want %q", ids, want)
	}
	m := readMeta(list[0].Meta)
	if m.Seq != 1 || m.Tab == "" || m.Split == nil || m.Split.Root.Dir != "down" || readMeta(list[1].Meta).Tab != m.Tab {
		t.Errorf("the split tab: %+v", m)
	}
	if m := readMeta(list[2].Meta); m.Seq != 2 || m.Tab != "" {
		t.Errorf("the preset's tab: %+v", m)
	}
	ctx, cancel := herdrCtx()
	defer cancel()
	v, err := b.view(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Tabs) != 2 || v.Tabs[0].Label != "Mine" || v.Tabs[1].Label != "Agent" {
		t.Errorf("tabs %+v", v.Tabs)
	}

	st, err := b.Attach(preset)
	if err != nil {
		t.Fatal(err)
	}
	st.Bind(func(int, int) {})
	if err := st.ResizePixels(80, 24, 8, 16); err != nil {
		t.Fatal(err)
	}
	herdrOutput(t, st, "preset-ran")
	io.WriteString(st, "echo typed-$GOCAST_X\r")
	herdrOutput(t, st, "typed-1")
	st.Close()

	if err := b.labelWindow(v.Tabs[0].ID, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if err := b.CloseTerminal(second); err != nil {
		t.Fatal(err)
	}
	deadline := time.After(10 * time.Second)
	for done := false; !done; {
		select {
		case v := <-views:
			done = len(v.Tabs) == 2 && v.Tabs[0].Label == "Renamed" && slices.Equal(v.Tabs[0].Panes, []string{first})
		case <-deadline:
			t.Fatal("the events never told the rename and the close")
		}
	}
	// A split of the pane closed splits another of its tab; with none
	// left, it fails, and makes no tab.
	third, err := b.Create(termhost.CreateRequest{Dir: home}, newPlace{Key: 4, Anchor: second, Others: []string{first}})
	if err != nil {
		t.Fatalf("splitting another pane of the tab: %v", err)
	}
	if v, err := b.view(ctx); err != nil || len(v.Tabs) != 2 || !slices.Equal(v.Tabs[0].Panes, []string{first, third}) {
		t.Fatalf("after the split of a pane gone: %+v, %v", v.Tabs, err)
	}
	if _, err := b.Create(termhost.CreateRequest{Dir: home}, newPlace{Key: 5, Anchor: second}); !errors.Is(err, errHerdrSplitGone) {
		t.Fatalf("splitting a pane gone, none other: %v", err)
	}
	if v, _ := b.view(ctx); len(v.Tabs) != 2 {
		t.Fatalf("the split of a pane gone made a tab: %+v", v.Tabs)
	}
	// The first pane of a tab split before it was made, the split not
	// made yet, makes the tab; the split, made next, splits it.
	lone, err := b.Create(termhost.CreateRequest{Dir: home}, newPlace{Key: 6, AnchorKey: 7})
	if err != nil {
		t.Fatalf("the first pane of a tab split before it was made: %v", err)
	}
	split, err := b.Create(termhost.CreateRequest{Dir: home}, newPlace{Key: 7, AnchorKey: 6})
	if err != nil {
		t.Fatalf("its split: %v", err)
	}
	if v, err := b.view(ctx); err != nil || len(v.Tabs) != 3 || !slices.Equal(v.Tabs[2].Panes, []string{lone, split}) {
		t.Fatalf("a tab split before it was made: %+v, %v", v.Tabs, err)
	}
	for _, id := range []string{lone, split} {
		if err := b.CloseTerminal(id); err != nil {
			t.Fatal(err)
		}
	}

	// herdr started again brings the panes back with new terminals, which
	// go on with Gocast's meta; the old terminals' ids lead to them.
	b.store.setMeta(first, []byte(`{"seq":1,"name":"Kept"}`))
	if err := srv.Client().StopServer(ctx); err != nil {
		t.Fatal(err)
	}
	for ctx.Err() == nil {
		if _, err := srv.Ping(ctx); err != nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	c, err = connectHerdr(store, "GocastTest", filepath.Join(dir, herdrLogName), true)
	if err != nil {
		t.Fatal(err)
	}
	b = c.(*herdrBackend)
	defer b.Close()
	list, _, err = b.List()
	if err != nil || len(list) != 3 || herdrPane(list[0].ID) != herdrPane(first) || list[0].ID == first {
		t.Fatalf("after herdr started again: %+v, %v", list, err)
	}
	if m := readMeta(list[0].Meta); m.Name != "Kept" || m.Seq != 1 {
		t.Errorf("the meta, not kept: %+v", m)
	}
	if _, err := b.Attach(first); herdrRenewedID(err) != list[0].ID {
		t.Errorf("attaching the old terminal: %v", err)
	}

	if err := b.CloseAll(); err != nil {
		t.Fatal(err)
	}
	if list, _, err := b.List(); err != nil || len(list) != 0 {
		t.Errorf("after Close All: %+v, %v", list, err)
	}
	if _, err := srv.Ping(ctx); err != nil {
		t.Errorf("the server stopped with the workspace: %v", err)
	}
	if !strings.HasPrefix(first, "w") {
		t.Errorf("id %q", first)
	}
}
