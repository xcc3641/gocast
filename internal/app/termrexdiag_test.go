package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/locales"
)

// fakeRexTimer stands in for the retries' timer and clock: the time is
// now, which the test moves; the timer set last waits for fire.
type fakeRexTimer struct {
	now     time.Time
	waits   []time.Duration // each timer's wait, in order
	pending func()
}

func useFakeRexTimer(t *testing.T) *fakeRexTimer {
	t.Helper()
	f := &fakeRexTimer{now: time.Date(2026, 12, 6, 18, 0, 51, 0, time.UTC)}
	oldAfter, oldNow := sysAfterFunc, rexNow
	t.Cleanup(func() { sysAfterFunc, rexNow = oldAfter, oldNow })
	rexNow = func() time.Time { return f.now }
	sysAfterFunc = func(d time.Duration, fn func()) func() bool {
		f.waits = append(f.waits, d)
		f.pending = fn
		return func() bool {
			f.pending = nil
			return true
		}
	}
	return f
}

// fire moves the time on by the last timer's wait and runs it.
func (f *fakeRexTimer) fire(t *testing.T) {
	t.Helper()
	if f.pending == nil {
		t.Fatal("no retry waiting")
	}
	f.now = f.now.Add(f.waits[len(f.waits)-1])
	fn := f.pending
	f.pending = nil
	fn()
}

// A tab of Rex's that could not start has Gocast try again by itself,
// 2 s, 5 s, 10 s, then every 30 s after, saying it is reconnecting from
// the first retry, with the last reason and Retry Now; back, it stops and
// the pill says so; Rex no longer chosen, it stops too.
func TestRexRetriesByItself(t *testing.T) {
	inLocale(t, "zh-Hans")
	clock := useFakeRexTimer(t)
	p, _, rexH, _ := rexPanel(t)
	down := &rex.ConnError{Step: rex.StepFindSocket, Kind: rex.KindNotFound, Err: os.ErrNotExist}
	tries := 0
	rexH.backend = func(string, bool) (termBackend, error) { tries++; return nil, down }
	s := &session{key: 1, host: rexH, rexOff: true}
	p.tabs = []*tab{newTabOf(1, s)}
	p.active = 0
	p.noteRexErr(rex.StepConnect, down)
	p.rexDropped(true)
	tt := ui.NewTester(func(c *ui.Context) { p.rexEmpty(c, tokensFor(c)) }, 600, 300)
	tt.Frame()
	for _, text := range []string{locales.TermRexUnreachable(), locales.TermRexReasonNotFound(), locales.TermRexRetry(), locales.TermRexCopyDiagnostics()} {
		if !tt.HasText(text) {
			t.Errorf("before the first retry, %q not shown: %q", text, tt.Texts())
		}
	}
	for range 5 {
		clock.fire(t)
	}
	if want := []time.Duration{2, 5, 10, 30, 30, 30}; fmt.Sprint(clock.waits) != fmt.Sprint(scaled(want)) {
		t.Errorf("waits %v, want %v", clock.waits, scaled(want))
	}
	if tries != 5 {
		t.Errorf("tried %d times, want 5", tries)
	}
	down = &rex.ConnError{Step: rex.StepConnect, Kind: rex.KindTimeout, Err: errors.New("rex: connecting: context deadline exceeded")}
	clock.fire(t)
	tt.Frame()
	for _, text := range []string{locales.TermRexReconnecting(), locales.TermRexReasonTimeout(), locales.TermRexRetryNow()} {
		if !tt.HasText(text) {
			t.Errorf("reconnecting, %q not shown: %q", text, tt.Texts())
		}
	}
	if tt.HasText(locales.TermRexUnreachable()) {
		t.Errorf("reconnecting, the words before still shown: %q", tt.Texts())
	}

	p.rexSaid = true
	rexH.backend = func(string, bool) (termBackend, error) { return fakeBackend{name: "rex", sent: new([]string)}, nil }
	clock.fire(t)
	if s.rexOff || p.rexDown || p.rexAuto.on || clock.pending != nil {
		t.Errorf("back: still waiting (off %v, down %v, retrying %v)", s.rexOff, p.rexDown, p.rexAuto.on)
	}
	if !p.rexPillShown(p.tabs[0], time.Now()) {
		t.Error("back: no pill")
	}

	rexH.mu.Lock()
	rexH.c = nil
	rexH.mu.Unlock()
	rexH.backend = func(string, bool) (termBackend, error) { tries++; return nil, down }
	tries = 0
	s.rexOff = true
	p.rexDropped(true)
	p.g.settings.SetTermBackend(settings.BackendGocast)
	clock.fire(t)
	if tries != 0 || p.rexAuto.on || clock.pending != nil {
		t.Errorf("Gocast chosen: tried %d times, retrying %v", tries, p.rexAuto.on)
	}
}

func scaled(ds []time.Duration) []time.Duration {
	out := make([]time.Duration, len(ds))
	for i, d := range ds {
		out[i] = d * time.Second
	}
	return out
}

// Copy Diagnostics copies what went wrong, out of the clipboard history,
// and says Copied, read out, for 2 s.
func TestRexCopyDiagnostics(t *testing.T) {
	inLocale(t, "zh-Hans")
	p, _, rexH, _ := rexPanel(t)
	var copied []string
	old := sysCopyTransient
	t.Cleanup(func() { sysCopyTransient = old })
	sysCopyTransient = func(_ *gocast, text string) error { copied = append(copied, text); return nil }
	p.tabs = []*tab{newTabOf(1, &session{key: 1, host: rexH, rexOff: true})}
	p.active = 0
	p.noteRexErr(rex.StepFindSocket, &rex.ConnError{Step: rex.StepFindSocket, Kind: rex.KindNotFound, Err: os.ErrNotExist})
	tt := ui.NewTester(func(c *ui.Context) { p.rexEmpty(c, tokensFor(c)) }, 600, 300)
	tt.Frame()
	if err := tt.Click(locales.TermRexCopyDiagnostics()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if len(copied) != 1 || !strings.Contains(copied[0], "Step: find socket") || !strings.Contains(copied[0], "Rex not found") {
		t.Fatalf("copied %q", copied)
	}
	if !tt.HasText(locales.TermRexCopied()) || tt.HasText(locales.TermRexCopyDiagnostics()) {
		t.Errorf("after the copy: %q", tt.Texts())
	}
	if p.rexCopiedSay {
		t.Error("Copied not read out")
	}
	tt.Advance(rexCopiedFor + 100*time.Millisecond)
	tt.Frame()
	if tt.HasText(locales.TermRexCopied()) || !tt.HasText(locales.TermRexCopyDiagnostics()) {
		t.Errorf("2 s later: %q", tt.Texts())
	}
}

// The diagnostics are the six lines copy.md 21.5 has, with no token,
// ticket or ID of the error in them, and only its first lines.
func TestRexDiagnostics(t *testing.T) {
	at := time.Date(2026, 12, 6, 18, 0, 51, 0, time.FixedZone("JST", 9*3600))
	e := &rex.ConnError{Step: rex.StepAuth, Kind: rex.KindOther, Err: errors.New(`rex: welcome: bad {"reconnect_token":"rt_0123456789abcdef0123456789abcdef","client_id":"client:01a24a97-7039-74f9-858b-98c9f975b5e1"}` + "\nsecond line\nthird line")}
	got := rexDiagnostics(e, at, "0.3.6", "15.1", "0.1.0-preview.18", "/Users/hugo/Library/Application Support/rex/server.sock")
	want := `Gocast 0.3.6 · macOS 15.1
Rex 0.1.0-preview.18
Socket: /Users/hugo/Library/Application Support/rex/server.sock
Step: auth
Error: rex: welcome: bad {"reconnect_token":"<redacted>","client_id":"client:<id>"}
second line
Time: 2026-12-06T18:00:51+09:00`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	nf := &rex.ConnError{Step: rex.StepFindSocket, Kind: rex.KindNotFound, Err: os.ErrNotExist}
	if got := rexDiagnostics(nf, at, "0.3.6", "15.1", "0.1.0-preview.18", "s"); !strings.Contains(got, "\nRex not found\n") {
		t.Errorf("no server: %q", got)
	}
	if got := rexReason(e); got != locales.TermRexReasonOther(`rex: welcome: bad {"reconnect_token":"<redacted>","client_id":"client:<id>"}`) {
		t.Errorf("the reason of another error: %q", got)
	}
}
