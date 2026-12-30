package cli

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// mac is a Mac with a clock of its own, where Gocast runs or not.
type mac struct {
	now     time.Time
	running bool
	since   time.Time
	opens   int
	// open is what opening Gocast does, at events what happens at a time.
	open func() error
	at   map[time.Duration]func()
	// slept is how long the command waited.
	slept time.Duration
}

// newMac is a mac, and the client of a command run on it.
func newMac(t *testing.T) (*mac, *Gocast) {
	t.Helper()
	dir := shortDir(t)
	m := &mac{now: time.Now(), at: map[time.Duration]func(){}}
	t.Cleanup(func() {
		if opening != nil { // the lock, held until the command exits
			opening.Close()
			opening = nil
		}
	})
	return m, &Gocast{
		Path:    filepath.Join(dir, SocketName),
		Lock:    dir,
		Running: func() (bool, time.Time) { return m.running, m.since },
		Open: func() error {
			m.opens++
			if m.open != nil {
				return m.open()
			}
			return nil
		},
		Now: func() time.Time { return m.now },
		Sleep: func(d time.Duration) {
			m.slept += d
			m.now = m.now.Add(d)
			for at, fn := range m.at {
				if m.slept >= at {
					delete(m.at, at)
					fn()
				}
			}
		},
		answer: 5 * time.Second,
	}
}

func ok(Request) Reply { return Reply{} }

// With no Gocast running, a command opens it once, and waits until it
// answers.
func TestAskOpens(t *testing.T) {
	m, g := newMac(t)
	m.open = func() error {
		m.at[m.slept+7*time.Second] = func() { serve(t, g.Path, ok) }
		m.at[m.slept+time.Second] = func() { m.running, m.since = true, m.now }
		return nil
	}
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil || m.opens != 1 {
		t.Fatalf("%v, opened %d times", err, m.opens)
	}
}

// While another command opens Gocast, this one waits for the same.
func TestAskWaitsForOther(t *testing.T) {
	m, g := newMac(t)
	other, err := os.Open(g.Lock)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if err := syscall.Flock(int(other.Fd()), syscall.LOCK_EX); err != nil {
		t.Fatal(err)
	}
	m.at[3*time.Second] = func() { serve(t, g.Path, ok) }
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil || m.opens != 0 {
		t.Fatalf("%v, opened %d times", err, m.opens)
	}
}

// Gocast may have been opened, and the lock be free again, since this
// command looked for it: it looks again before it opens it, which would
// show the search panel.
func TestAskLocksLate(t *testing.T) {
	m, g := newMac(t)
	looked := 0
	g.Running = func() (bool, time.Time) {
		if looked++; looked == 2 { // not there yet, and there right after
			m.at[m.slept+time.Second] = func() { serve(t, g.Path, ok) }
			defer func() { m.running, m.since = true, m.now }()
		}
		return m.running, m.since
	}
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil || m.opens != 0 {
		t.Fatalf("%v, opened %d times", err, m.opens)
	}
}

// A Gocast that just started is waited for; one that has long run and
// takes no command is one from before the command, to relaunch.
func TestAskSilentGocast(t *testing.T) {
	m, g := newMac(t)
	m.running, m.since = true, m.now.Add(-time.Second)
	m.at[8*time.Second] = func() { serve(t, g.Path, ok) }
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil || m.opens != 0 {
		t.Errorf("starting: %v, opened %d times", err, m.opens)
	}

	m, g = newMac(t)
	m.running, m.since = true, m.now.Add(-time.Hour)
	if _, err := g.Ask(Request{Op: OpAdd}); !errors.Is(err, errUpdated) || m.opens != 0 {
		t.Errorf("old: %v, opened %d times", err, m.opens)
	}
}

// A command run while Gocast relaunches to update waits for it, and opens
// it only when it doesn't come back.
func TestAskRelaunching(t *testing.T) {
	m, g := newMac(t)
	serve(t, g.Path, ok).Close(true)
	m.at[6*time.Second] = func() { serve(t, g.Path, ok) }
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil || m.opens != 0 {
		t.Errorf("back: %v, opened %d times", err, m.opens)
	}

	m, g = newMac(t)
	serve(t, g.Path, ok).Close(true)
	m.open = func() error { serve(t, g.Path, ok); return nil }
	if _, err := g.Ask(Request{Op: OpAdd}); err != nil || m.opens != 1 || m.slept < relaunchWait {
		t.Errorf("not back: %v, opened %d times after %v", err, m.opens, m.slept)
	}
}

// A command gives up when Gocast doesn't open, and a development build's,
// which opens none, at once.
func TestAskCantOpen(t *testing.T) {
	m, g := newMac(t)
	m.open = func() error { return errors.New("open failed") }
	if _, err := g.Ask(Request{Op: OpList}); !errors.Is(err, errCantOpen) || m.opens != openTries {
		t.Errorf("open fails: %v, tried %d times", err, m.opens)
	}

	m, g = newMac(t)
	if _, err := g.Ask(Request{Op: OpList}); !errors.Is(err, errCantOpen) || m.slept > openWait+time.Second {
		t.Errorf("never listens: %v after %v", err, m.slept)
	}

	m, g = newMac(t)
	g.Running = nil
	if _, err := g.Ask(Request{Op: OpList}); !errors.Is(err, errCantOpen) || m.opens != 0 || m.slept != 0 {
		t.Errorf("development build: %v, opened %d times after %v", err, m.opens, m.slept)
	}
}

// A request that Gocast got and didn't answer is never sent again when it
// writes, or a line would be appended twice; one that only reads is.
func TestAskUnanswered(t *testing.T) {
	// The first times requests go unanswered, as Gocast quits.
	quitting := func(t *testing.T, path string, begins bool, times int32) *atomic.Int32 {
		l, err := Listen(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		var got atomic.Int32
		go func() {
			for {
				c, err := l.Accept()
				if err != nil {
					return
				}
				var req Request
				if readMessage(c, &req) != nil {
					continue
				}
				if begins {
					_ = writeMessage(c, Reply{Protocol: Protocol, Begun: true})
				}
				if got.Add(1) > times {
					_ = writeMessage(c, Reply{Protocol: Protocol})
				}
				c.Close()
			}
		}()
		return &got
	}
	_, g := newMac(t)
	got := quitting(t, g.Path, true, 2)
	if _, err := g.Ask(Request{Op: OpAppend, Note: "1", Text: "a"}); !errors.Is(err, errNoAnswer) || got.Load() != 1 {
		t.Errorf("append: %v, sent %d times", err, got.Load())
	}
	_, g = newMac(t)
	got = quitting(t, g.Path, true, 2)
	if _, err := g.Ask(Request{Op: OpList}); err != nil || got.Load() != 3 {
		t.Errorf("list: %v, sent %d times", err, got.Load())
	}

	_, g = newMac(t)
	got = quitting(t, g.Path, false, 2)
	if _, err := g.Ask(Request{Op: OpAppend, Note: "1", Text: "a"}); err != nil || got.Load() != 3 {
		t.Errorf("append, not begun: %v, sent %d times", err, got.Load())
	}

	_, g = newMac(t)
	g.answer = 50 * time.Millisecond
	done := make(chan struct{})
	defer close(done)
	serve(t, g.Path, func(Request) Reply { <-done; return Reply{} })
	if _, err := g.Ask(Request{Op: OpAppend, Note: "1", Text: "a"}); !errors.Is(err, errNoAnswer) {
		t.Errorf("stuck: %v", err)
	}
}

// Between a command and a Gocast of different protocols nothing is
// carried out, and the user is told to relaunch.
func TestAskOtherProtocol(t *testing.T) {
	_, g := newMac(t)
	l, err := Listen(g.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		var req Request
		_ = readMessage(c, &req)
		_ = writeMessage(c, map[string]any{"protocol": Protocol + 1, "error": 7})
	}()
	if _, err := g.Ask(Request{Op: OpAdd}); !errors.Is(err, errUpdated) {
		t.Errorf("newer Gocast: %v", err)
	}

	_, g = newMac(t)
	serve(t, g.Path, func(Request) Reply { t.Error("carried out"); return Reply{} })
	c, err := net.Dial("unix", g.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := writeMessage(c, map[string]any{"protocol": Protocol + 1, "op": 7}); err != nil {
		t.Fatal(err)
	}
	var rep Reply
	if err := readMessage(c, &rep); err != nil || rep.Error != CodeProtocol {
		t.Errorf("newer command: %+v, %v", rep, err)
	}
}

// Gocast takes the place of a socket left by one that died, but not of
// one that answers, and only in a folder of the user's alone.
func TestListen(t *testing.T) {
	dir := shortDir(t)
	path := filepath.Join(dir, SocketName)
	l, err := Listen(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("socket: %v, %v", fi.Mode(), err)
	}
	if second, err := Listen(path); err == nil {
		second.Close()
		t.Error("two listen at one path")
	}
	l.Close() // as when it dies: the socket stays
	if l, err = Listen(path); err != nil {
		t.Fatalf("over a socket nobody listens at: %v", err)
	}
	l.Close()

	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if l, err := Listen(path); !errors.Is(err, errForeign) {
		if err == nil {
			l.Close()
		}
		t.Errorf("in a folder open to others: %v", err)
	}
}

// A command talks to nothing but a socket: not to what a link in its
// place leads to.
func TestAskThroughLink(t *testing.T) {
	m, g := newMac(t)
	real := filepath.Join(filepath.Dir(g.Path), "real.sock")
	serve(t, real, func(Request) Reply { t.Error("asked"); return Reply{} })
	if err := os.Symlink(real, g.Path); err != nil {
		t.Fatal(err)
	}
	if _, err := g.Ask(Request{Op: OpAdd}); !errors.Is(err, errCantOpen) || m.opens != 0 {
		t.Errorf("%v, opened %d times", err, m.opens)
	}
}

// A data folder with a path too long for a socket has a socket elsewhere,
// one of its own.
func TestSocketPathLong(t *testing.T) {
	tmp := shortDir(t)
	long := "/" + strings.Repeat("a", 120)
	p := socketPathIn(long, tmp)
	if p == socketPathIn(long+"b", tmp) {
		t.Error("two data folders share a socket")
	}
	l, err := Listen(p)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c, err := dial(p)
	if err != nil {
		t.Fatal(err)
	}
	c.Close()
}
