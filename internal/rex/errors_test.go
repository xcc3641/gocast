package rex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Each error connecting to Rex is put down to the reason the user is
// told: the wrapped errors of every step, as they come.
func TestClassify(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want Kind
	}{
		{"no socket", &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.ENOENT)}, KindNotFound},
		{"no listener", fmt.Errorf("rex: connecting to s: %w", &net.OpError{Op: "dial", Net: "unix", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}), KindNotFound},
		{"stat", &os.PathError{Op: "stat", Path: "s", Err: syscall.ENOENT}, KindNotFound},
		{"forbidden", &Error{Code: "forbidden", Status: 403}, KindRefused},
		{"ticket refused", RejectError{Reason: 0x01}, KindRefused},
		{"stream gone", RejectError{Reason: 0x03}, KindLost},
		{"revision", &ConnError{Step: StepAuth, Kind: KindVersion, Err: errors.New("x")}, KindVersion},
		{"deadline", fmt.Errorf("rex: welcome: %w", context.DeadlineExceeded), KindTimeout},
		{"lost", fmt.Errorf("x: %w", ErrLost), KindLost},
		{"not sent", errUnsent, KindLost},
		{"eof", fmt.Errorf("rex: welcome: %w", io.EOF), KindLost},
		{"reset", &net.OpError{Op: "read", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, KindLost},
		{"server error", &Error{Code: "internal", Status: 500}, KindOther},
		{"anything", errors.New("rex: no block made"), KindOther},
	} {
		if got := Classify(tc.err); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
	// A ConnError keeps its step through Wrap, and still says what it wraps.
	err := Wrap(StepAttach, Wrap(StepData, fmt.Errorf("x: %w", ErrLost)))
	var ce *ConnError
	if !errors.As(err, &ce) || ce.Step != StepData || !errors.Is(err, ErrLost) {
		t.Errorf("wrapped twice: %#v", err)
	}
	if !IsNotFound(Wrap(StepAttach, &Error{Code: "not_found", Status: 404})) {
		t.Error("IsNotFound lost through Wrap")
	}
}

// Connecting, each way it can fail says its step and reason: no socket,
// a socket no server listens on, a server that shares no API revision,
// one that turns the client away.
func TestConnectErrors(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "rexerr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	check := func(what, sock string, step Step, kind Kind) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		c, err := Connect(ctx, sock, Options{})
		if err == nil {
			c.Close()
			t.Fatalf("%s: connected", what)
		}
		var ce *ConnError
		if !errors.As(err, &ce) || ce.Step != step || ce.Kind != kind {
			t.Errorf("%s: %v (%#v), want %s %v", what, err, ce, step, kind)
		}
	}
	check("no socket", filepath.Join(dir, "none.sock"), StepFindSocket, KindNotFound)

	stale := filepath.Join(dir, "stale.sock")
	ln, err := net.Listen("unix", stale)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	check("no listener", stale, StepConnect, KindNotFound)

	f := newFakeRex(t)
	f.close, f.closeReason = websocket.StatusPolicyViolation, "no common API revision: update the client"
	check("no revision in common", f.sock, StepAuth, KindVersion)
	f.closeReason = "go away"
	check("turned away", f.sock, StepAuth, KindRefused)
}

// Connect turns down a server whose version is denied, and tries one not
// listed, newer ones too, or one that doesn't say.
func TestVersionGate(t *testing.T) {
	old := deniedVersions
	t.Cleanup(func() { deniedVersions = old })
	deniedVersions = []string{"0.1.0-preview.9", "0.0.*"}
	for _, tc := range []struct {
		version string
		denied  bool
	}{
		{"0.1.0-preview.9", true},
		{"0.0.1780750825-g9a754d", true},
		{"0.1.0-preview.18", false},
		{"0.1.0-preview.90", false},
		{"", false},
	} {
		f := newFakeRex(t)
		f.version = tc.version
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		c, err := Connect(ctx, f.sock, Options{})
		cancel()
		var ce *ConnError
		switch {
		case tc.denied && (!errors.As(err, &ce) || ce.Kind != KindServerOld || ce.Step != StepConnect):
			t.Errorf("%q: %v, want it turned down", tc.version, err)
		case !tc.denied && err != nil:
			t.Errorf("%q: %v", tc.version, err)
		case !tc.denied && c.ServerVersion() != tc.version:
			t.Errorf("%q: version %q", tc.version, c.ServerVersion())
		}
		if c != nil {
			c.Close()
		}
	}
}

// What leaves the Mac in the diagnostics or the log has no tokens,
// tickets or IDs; the rest of the error stays readable.
func TestScrub(t *testing.T) {
	in := `rex: hello: {"type":"hello","reconnect_token":"rt_9f8e7d6c5b4a39281706f5e4d3c2b1a0"} ticket=AAAAAAAAAAAAAAAAAAAAAA session:01a24a97-703a-70c7-8bd8-1d90adcc7928 block:01a24a97-7048-7e9a-a190-64068b9acc28 dGhpcyBpcyBhIHNlY3JldCB0aGF0IGlzIHZlcnkgbG9uZw== dial unix /Users/hugo/Library/Application Support/rex/server.sock: connect: no such file or directory`
	out := Scrub(in)
	for _, secret := range []string{"rt_9f8e", "AAAAAAAA", "01a24a97", "dGhpcyBp"} {
		if strings.Contains(out, secret) {
			t.Errorf("%q left in %q", secret, out)
		}
	}
	for _, keep := range []string{"/Users/hugo/Library/Application Support/rex/server.sock", "connect: no such file or directory", "session:<id>"} {
		if !strings.Contains(out, keep) {
			t.Errorf("%q taken out of %q", keep, out)
		}
	}
}
