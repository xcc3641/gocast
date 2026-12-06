package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/termhost"
)

// rexForTest is Rex as a backend, connected to a Rex server of the test's
// own, never the user's: GOCAST_REX_TEST_SOCK names its socket (see
// package rex's integration tests). Its session starts empty.
func rexForTest(t *testing.T) (*termHost, *rexStore) {
	t.Helper()
	sock := os.Getenv("GOCAST_REX_TEST_SOCK")
	if sock == "" {
		t.Skip("GOCAST_REX_TEST_SOCK is not set")
	}
	old := sysRexConnect
	t.Cleanup(func() { sysRexConnect = old })
	sysRexConnect = func(ctx context.Context) (*rex.Client, error) {
		return rex.Connect(ctx, sock, rex.Options{Info: rex.ClientInfo{Kind: "app", Platform: "macos", Name: "Gocast test", Version: "0"}})
	}
	store := loadRexStore(filepath.Join(t.TempDir(), rexStoreName))
	h := newRexHost(store, "Gocast app test") // not package rex's tests'
	h.run = func(_ string, fn func()) { fn() }
	if err := h.do(false, func(c termBackend) error { return c.CloseAll() }); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		h.do(false, func(c termBackend) error {
			ctx, cancel := rexCtx()
			defer cancel()
			return c.(*rexBackend).s.Destroy(ctx)
		})
		h.mu.Lock()
		if h.c != nil {
			h.c.Close()
		}
		h.mu.Unlock()
	})
	return h, store
}

// rexOutput reads a block's stream till it holds want, or fails.
func rexOutput(t *testing.T, st termStream, want ...string) string {
	t.Helper()
	var mu sync.Mutex
	var out strings.Builder
	st.Bind(func(int, int) {})
	go func() {
		b := make([]byte, 32<<10)
		for {
			n, err := st.Read(b)
			mu.Lock()
			out.Write(b[:n])
			mu.Unlock()
			if err != nil {
				return
			}
		}
	}()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		s := out.String()
		mu.Unlock()
		ok := true
		for _, w := range want {
			ok = ok && strings.Contains(s, w)
		}
		if ok {
			return s
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	t.Fatalf("the block said %q, want %q", out.String(), want)
	return ""
}

// A preset's tab in Rex runs its command as the terminal host does: its
// environment set, its exit code said in the dim line, the title that
// says it ended; split, its window holds both blocks in their tab's
// place, as List gives them; ⌘W closes a block, then the window with its
// last, and the store keeps nothing of them once a view says so.
func TestRexBackend(t *testing.T) {
	inLocale(t, "en")
	h, store := rexForTest(t)
	pr := presets.Preset{ID: "p1", Name: "Fails", Command: `echo "v=$GOCAST_T"; exit 3`, Env: map[string]string{"GOCAST_T": "x y"}}
	meta, _ := json.Marshal(tabMeta{PresetID: "p1", Seq: 4})
	req := termhost.CreateRequest{Argv: pr.Argv("/bin/zsh", afterCommand(pr)), Dir: t.TempDir(), Env: pr.Environ(), Meta: meta, Cols: 80, Rows: 24}
	st, first, err := h.open(req, newPlace{Key: 1, Label: "Fails"}, "")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rexOutput(t, st, "v=x y", "exit code 3", "\x1b]2;"+presets.AfterTitle)

	meta2, _ := json.Marshal(tabMeta{Seq: 4})
	st2, second, err := h.open(termhost.CreateRequest{Meta: meta2, Cols: 40, Rows: 24}, newPlace{Key: 2, AnchorKey: 1, Down: true}, "")
	if err != nil {
		t.Fatal(err)
	}
	st2.Close()
	var list []termhost.Session
	if err := h.do(false, func(c termBackend) error { list, _, err = c.List(); return err }); err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != first || list[1].ID != second {
		t.Fatalf("listed %+v, want %s then %s", list, first, second)
	}
	m := readMeta(list[0].Meta)
	if m.Seq != 4 || m.Tab == "" || m.Split == nil || m.Split.Root.Dir != "down" || readMeta(list[1].Meta).Tab != m.Tab {
		t.Fatalf("the split tab's meta: %+v", m)
	}
	if m.PresetID != "p1" {
		t.Fatalf("the preset's meta: %+v, want what the store kept", m)
	}

	if err := h.do(false, func(c termBackend) error { return c.CloseTerminal(second) }); err != nil {
		t.Fatal(err)
	}
	if err := h.do(false, func(c termBackend) error { list, _, err = c.List(); return err }); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != first || readMeta(list[0].Meta).Split != nil {
		t.Fatalf("after closing the split, listed %+v", list)
	}
	if err := h.do(false, func(c termBackend) error { return c.CloseTerminal(first) }); err != nil {
		t.Fatal(err)
	}
	if err := h.do(false, func(c termBackend) error {
		b := c.(*rexBackend)
		ctx, cancel := rexCtx()
		defer cancel()
		v, err := b.s.View(ctx)
		if err == nil && len(v.Windows) != 0 {
			t.Errorf("after closing its last block, %d windows", len(v.Windows))
		}
		b.mu.Lock()
		if len(b.keys) != 0 {
			t.Errorf("the panes' keys kept: %v", b.keys)
		}
		b.mu.Unlock()
		if err == nil {
			store.settle(v)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if store.used() || len(store.closingIDs()) != 0 {
		t.Errorf("the store still keeps %+v, closing %q", store.st.Meta, store.closingIDs())
	}
}
