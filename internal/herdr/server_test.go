package herdr

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// useFakeStart replaces what starts the server: start runs in its place,
// and `herdr --version` says version.
func useFakeStart(t *testing.T, version string, start func(argv, env []string, out *os.File) (*os.Process, error)) {
	t.Helper()
	s, v := sysStart, sysVersion
	t.Cleanup(func() { sysStart, sysVersion = s, v })
	sysStart = start
	sysVersion = func(context.Context, string) (string, error) { return "herdr " + version + "\n", nil }
}

// sleeper is a process of the test's own that runs till the test ends,
// standing for a server started.
func sleeper(t *testing.T) *os.Process {
	t.Helper()
	p, err := os.StartProcess("/bin/sleep", []string{"sleep", "60"}, &os.ProcAttr{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Kill() })
	return p
}

// A server that runs is used as it is; one that speaks another protocol
// is a VersionError, and no other is started; Ping never starts one.
func TestEnsureRunning(t *testing.T) {
	f := newFakeHerdr(t)
	f.listen(t)
	started := false
	useFakeStart(t, "0.9.5", func([]string, []string, *os.File) (*os.Process, error) {
		started = true
		return nil, errors.New("no")
	})
	s := f.server()
	if p, err := s.Ensure(ctxT(t)); err != nil || p.Protocol != ProtocolVersion {
		t.Fatalf("pong %+v, %v", p, err)
	}
	f.mu.Lock()
	f.protocol = 23
	f.mu.Unlock()
	_, err := s.Ensure(ctxT(t))
	var ve *VersionError
	if !errors.As(err, &ve) || ve.Server != 23 || Classify(err) != KindVersion {
		t.Fatalf("protocol 23: %v", err)
	}
	if started {
		t.Fatal("a server started")
	}
	if _, err := s.Ping(ctxT(t)); Classify(err) != KindVersion {
		t.Fatalf("ping, protocol 23: %v", err)
	}
	f.stop()
	if _, err := s.Ping(ctxT(t)); Classify(err) != KindLost || started {
		t.Fatalf("ping, none running: %v (started %v)", err, started)
	}
}

// With no server, Ensure starts herdr's session "Gocast" in the
// configuration folder it was given, without what points herdr at
// another session, and waits for it to answer.
func TestEnsureStarts(t *testing.T) {
	f := newFakeHerdr(t)
	var argv, env []string
	useFakeStart(t, "0.9.5", func(a, e []string, out *os.File) (*os.Process, error) {
		argv, env = a, e
		f.listen(t)
		return sleeper(t), nil
	})
	s := f.server()
	s.Env = []string{"HOME=/Users/u", "HERDR_SESSION=work", "HERDR_SOCKET_PATH=/Users/u/.config/herdr/herdr.sock",
		"XDG_CONFIG_HOME=/Users/u/.xdg", "MYGO_AUTOMATION=1", "LANG=en_US.UTF-8"}
	if _, err := s.Ensure(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(argv, []string{"/bin/sleep", "--session", "Gocast", "server"}) {
		t.Fatalf("argv %q", argv)
	}
	slices.Sort(env)
	if want := []string{"HOME=/Users/u", "LANG=en_US.UTF-8", "XDG_CONFIG_HOME=" + f.home}; !slices.Equal(env, want) {
		t.Fatalf("env %q", env)
	}
}

// A herdr older than 0.9.0 isn't started; one that exits at once is a
// StartError with what it wrote.
func TestEnsureFails(t *testing.T) {
	f := newFakeHerdr(t)
	var mu sync.Mutex
	started := 0
	start := func([]string, []string, *os.File) (*os.Process, error) {
		mu.Lock()
		started++
		mu.Unlock()
		return nil, errors.New("no")
	}
	useFakeStart(t, "0.8.2", start)
	s := f.server()
	_, err := s.Ensure(ctxT(t))
	var ve *VersionError
	if !errors.As(err, &ve) || ve.Version != "0.8.2" || started != 0 {
		t.Fatalf("0.8.2: %v, started %d", err, started)
	}

	useFakeStart(t, "0.9.5", func(_, _ []string, out *os.File) (*os.Process, error) {
		out.WriteString("error: config.toml: bad key\n")
		return os.StartProcess("/usr/bin/true", []string{"true"}, &os.ProcAttr{})
	})
	s.Log = f.home + "/server.log"
	_, err = s.Ensure(ctxT(t))
	var se *StartError
	if !errors.As(err, &se) || !strings.Contains(se.Log, "bad key") || Classify(err) != KindStart {
		t.Fatalf("exited: %v", err)
	}

	s.Bin = f.home + "/gone/herdr"
	if _, err := s.Ensure(ctxT(t)); Classify(err) != KindNotInstalled {
		t.Fatalf("uninstalled: %v", err)
	}
}

// Two Servers of a session ensuring it at once, as Gocast connecting and
// Settings trying herdr, start one server, the other waiting for it.
func TestEnsureOnce(t *testing.T) {
	f := newFakeHerdr(t)
	var mu sync.Mutex
	started := 0
	useFakeStart(t, "0.9.5", func([]string, []string, *os.File) (*os.Process, error) {
		mu.Lock()
		started++
		mu.Unlock()
		time.Sleep(100 * time.Millisecond) // the server starting
		f.listen(t)
		return sleeper(t), nil
	})
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.server().Ensure(ctxT(t)) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("%d: %v", i, err)
		}
	}
	if started != 1 {
		t.Errorf("%d servers started", started)
	}
}
