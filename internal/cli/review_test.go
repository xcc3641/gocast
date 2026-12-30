package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gocast/locales"
)

// The independent review's proofs: each fails for as long as what it
// describes is so.

// A Mac's disk doesn't tell Gocast from gocast: the shell runs the link for
// either, and it must be the command, not the app with its window.
func TestReviewOtherCase(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "Gocast.app", "Contents", "MacOS", "Gocast")
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, filepath.Join(dir, "gocast")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("gocast", filepath.Join(dir, "gc")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Gocast", "GOCAST", "gc"} {
		p := filepath.Join(dir, name)
		if _, err := os.Lstat(p); err != nil {
			t.Logf("%s: a disk that tells case: %v", name, err)
			continue
		}
		if _, ok := invokedAs(p); !ok {
			t.Errorf("%s, a link to the command, starts the app", name)
		}
	}
}

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, errors.New("no space left on device") }

// A note that could not be printed whole is no success.
func TestReviewOutputFails(t *testing.T) {
	path := filepath.Join(shortDir(t), SocketName)
	serve(t, path, func(Request) Reply { return Reply{Note: &Note{ID: "1", Text: "all of it"}} })
	for _, args := range [][]string{{"note", "show", "1"}, {"note", "show", "1", "--json"}} {
		var errs strings.Builder
		c := &Command{Args: args, Stdout: fullDisk{}, Stderr: &errs, Locale: "en", Gocast: &Gocast{Path: path}}
		if code := c.Run(); code == 0 {
			t.Errorf("%q: exit 0 with nothing written", args)
		}
	}
}

// A length far too long is refused, not wrapped around to another.
func TestReviewHugeDuration(t *testing.T) {
	for _, s := range []string{"99999999999999999999h", "307445734561825861m", "307445734561826m"} {
		if c, f := parse([]string{"awake", s}); f == nil {
			t.Errorf("%s: %d minutes", s, c.req.Minutes)
		}
	}
}

// A data folder that is a link to one elsewhere takes commands too.
func TestReviewLinkedFolder(t *testing.T) {
	dir := shortDir(t)
	real, link := filepath.Join(dir, "real"), filepath.Join(dir, "link")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	l, err := Listen(filepath.Join(link, SocketName))
	if err != nil {
		t.Fatal(err)
	}
	l.Close()
}

// A Gocast that relaunches and takes over 3 s to be gone is waited for.
func TestReviewSlowRelaunch(t *testing.T) {
	m, g := newMac(t)
	m.running, m.since = true, m.now.Add(-time.Hour)
	serve(t, g.Path, ok).Close(true)
	m.at[4*time.Second] = func() { m.running = false }
	m.at[6*time.Second] = func() { serve(t, g.Path, ok) }
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil {
		t.Errorf("%v after %v", err, m.slept)
	}
}

// A request that came as Gocast closed, and that it never took, is asked
// again: nothing was done of it.
func TestReviewNeverTaken(t *testing.T) {
	_, g := newMac(t)
	l, err := Listen(g.Path)
	if err != nil {
		t.Fatal(err)
	}
	g.Sleep = time.Sleep
	g.Now = time.Now
	back := make(chan struct{})
	go func() {
		defer close(back)
		time.Sleep(200 * time.Millisecond) // the request waits, not accepted
		l.Close()
		if _, err := Serve(g.Path, "2", ok); err != nil {
			t.Error(err)
		}
	}()
	defer func() { <-back }()
	if _, err := g.Ask(Request{Op: OpAppend, Note: "1", Text: "a"}); err != nil {
		t.Errorf("never taken: %v", err)
	}
}

// Two commands before Gocast ever ran open it once.
func TestReviewNoFolderOpensOnce(t *testing.T) {
	_, g := newMac(t)
	g.Lock = filepath.Join(filepath.Dir(g.Path), "none", "command.lock")
	first := g.lock()
	// The second command, a process of its own.
	if second := g.lock(); first && second && opening == nil {
		t.Error("with no data folder every command has the lock")
	}
}

// An ID is a file's name, which another program or Mac may have given: a
// line prints no control characters of it, as of a title.
func TestReviewIDControl(t *testing.T) {
	if l := noteLine(locales.In("en"), Note{ID: "a\x1b]0;x\x07", Title: "t"}); strings.ContainsAny(l, "\x1b\x07") {
		t.Errorf("%q", l)
	}
}

// Hundreds of commands at once are all answered, once each (passes).
func TestReviewCrowd(t *testing.T) {
	path := filepath.Join(shortDir(t), SocketName)
	var mu sync.Mutex
	n := 0
	serve(t, path, func(Request) Reply {
		mu.Lock()
		defer mu.Unlock()
		n++
		time.Sleep(time.Millisecond)
		return Reply{}
	})
	var wg sync.WaitGroup
	for range 600 {
		wg.Go(func() {
			g := &Gocast{Path: path, Running: func() (bool, time.Time) { return true, time.Now().Add(-time.Hour) }}
			if _, err := g.Ask(Request{Op: OpAppend, Note: "1", Text: "a"}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n != 600 {
		t.Errorf("carried out %d", n)
	}
}
