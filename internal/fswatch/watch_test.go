package fswatch

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// watching watches paths and returns a wait for the next call, or its
// absence.
func watching(t *testing.T, paths ...string) (next func(what string), none func(what string), stop func()) {
	t.Helper()
	calls := make(chan struct{}, 1000)
	stop, err := Watch(paths, 50*time.Millisecond, func() { calls <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	// quiet waits till the calls of the last change are over, but for one
	// of awaitFolders, which may come later.
	quiet := func() {
		for {
			select {
			case <-calls:
			case <-time.After(300 * time.Millisecond):
				return
			}
		}
	}
	// What made the folder may still be on its way.
	quiet()
	next = func(what string) {
		t.Helper()
		select {
		case <-calls:
		case <-time.After(10 * time.Second):
			t.Fatalf("no call after %s", what)
		}
		quiet()
	}
	none = func(what string) {
		t.Helper()
		select {
		case <-calls:
			t.Fatalf("a call after %s", what)
		case <-time.After(time.Second):
		}
	}
	return next, none, stop
}

func do(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Every kind of change in a folder, and in a folder in it, is told, till
// the watch stops.
func TestWatch(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, ".sub")
	do(t, os.Mkdir(sub, 0o755))
	next, none, stop := watching(t, dir)
	a, b := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	do(t, os.WriteFile(a, []byte("one"), 0o600))
	next("a new file")
	do(t, os.WriteFile(a, []byte("three"), 0o600))
	next("a write")
	do(t, os.Rename(a, b))
	next("a rename")
	do(t, os.WriteFile(filepath.Join(sub, "c.json"), nil, 0o600))
	next("a new file in the folder's folder")
	do(t, os.Remove(b))
	next("a removal")
	stop()
	stop()
	do(t, os.WriteFile(a, nil, 0o600))
	none("the stop")
}

// A folder that is not there when the watch begins is told once it
// appears, and so are the changes in it, whichever way it comes: made,
// moved into place, or in a folder that is moved into place.
func TestWatchAppears(t *testing.T) {
	for _, tc := range []struct {
		name string
		path string // of the watched folder, in the test's
		make func(dir, path string) error
	}{
		{"made", "new", func(_, path string) error { return os.Mkdir(path, 0o755) }},
		{"made with the folder above", "up/new", func(_, path string) error { return os.MkdirAll(path, 0o755) }},
		{"moved", "new", func(dir, path string) error {
			from := filepath.Join(dir, "old")
			if err := os.Mkdir(from, 0o755); err != nil {
				return err
			}
			return os.Rename(from, path)
		}},
		{"moved with the folder above", "up/new", func(dir, path string) error {
			from := filepath.Join(dir, "old")
			if err := os.MkdirAll(filepath.Join(from, "new"), 0o755); err != nil {
				return err
			}
			return os.Rename(from, filepath.Dir(path))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// t.TempDir is below /var, a symbolic link: FSEvents names the
			// changes by /private/var.
			dir := t.TempDir()
			path := filepath.Join(dir, tc.path)
			next, _, _ := watching(t, path)
			do(t, tc.make(dir, path))
			next("the folder appeared")
			do(t, os.WriteFile(filepath.Join(path, "a.md"), nil, 0o600))
			next("a new file in it")
		})
	}
}

// A change beside the watched folder is not told.
func TestWatchBeside(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in")
	do(t, os.Mkdir(path, 0o755))
	_, none, _ := watching(t, path)
	do(t, os.WriteFile(filepath.Join(dir, "in.md"), nil, 0o600))
	none("a change beside it")
}

// Many changes at once come as few calls, and those made while a call runs
// as one more after it, never two at a time.
func TestWatchTogether(t *testing.T) {
	dir := t.TempDir()
	var calls, running atomic.Int32
	hold := make(chan struct{})
	began := make(chan struct{}, 100)
	stop, err := Watch([]string{dir}, 50*time.Millisecond, func() {
		if running.Add(1) > 1 {
			t.Error("two calls at a time")
		}
		calls.Add(1)
		began <- struct{}{}
		<-hold
		running.Add(-1)
	})
	do(t, err)
	defer stop()
	do(t, os.WriteFile(filepath.Join(dir, "first"), nil, 0o600))
	<-began
	for i := range 100 {
		do(t, os.WriteFile(filepath.Join(dir, "n"+string(rune('0'+i%10))+string(rune('0'+i/10))), nil, 0o600))
		time.Sleep(2 * time.Millisecond)
	}
	time.Sleep(time.Second)
	if n := calls.Load(); n != 1 {
		t.Fatalf("%d calls while the first runs", n)
	}
	close(hold)
	<-began
	time.Sleep(time.Second)
	if n := calls.Load(); n > 3 {
		t.Errorf("%d calls for 101 changes", n)
	}
}

// changed may stop the watch itself.
func TestWatchStopsItself(t *testing.T) {
	dir := t.TempDir()
	stops := make(chan func(), 1)
	done := make(chan struct{})
	stop, err := Watch([]string{dir}, 0, func() {
		(<-stops)()
		close(done)
	})
	do(t, err)
	stops <- stop
	do(t, os.WriteFile(filepath.Join(dir, "a"), nil, 0o600))
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("stuck")
	}
}
