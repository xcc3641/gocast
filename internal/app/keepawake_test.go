package app

import (
	"errors"
	"testing"
	"time"

	"gocast/internal/keepawake"
	"gocast/internal/settings"
)

// awakeGocast is a Gocast in dir with no window, opened at *now over fake
// assertions, as it is once ready: Keep Awake gone on with.
func awakeGocast(t *testing.T, dir string, now *time.Time, as *fakeAssertions) *gocast {
	t.Helper()
	oldPost, oldBridge := sysAwakePost, sysAwakeBridge
	t.Cleanup(func() { sysAwakePost, sysAwakeBridge = oldPost, oldBridge })
	sysAwakePost = func(_ *gocast, fn func()) { fn() }
	sysAwakeBridge = func(bool) { t.Error("kept the Mac awake past quitting") }
	g := &gocast{dir: dir, awakeNow: func() time.Time { return *now }}
	var err error
	if g.settings, err = settings.Load(g.settingsPath()); err != nil {
		t.Fatal(err)
	}
	g.newAwake(keepawake.Options{Backend: as, After: func(time.Duration) <-chan time.Time { return nil }})
	t.Cleanup(g.awake.Close)
	g.resumeAwake()
	return g
}

func newAssertions() *fakeAssertions {
	return &fakeAssertions{held: map[keepawake.Assertion]keepawake.AssertionType{}}
}

// A session goes on the next time Gocast opens, to its own end, until the
// user stops it (copy.md 18.6).
func TestAwakeGoesOn(t *testing.T) {
	for _, c := range []struct {
		name    string
		request keepawake.Request
		ends    time.Duration // after awakeNow; 0: never
	}{
		{"until stopped", keepawake.Request{Kind: keepawake.Forever}, 0},
		{"2 hours", keepawake.Request{Kind: keepawake.For, Duration: 2 * time.Hour}, 2 * time.Hour},
		{"until 17:30", keepawake.Request{Kind: keepawake.Until, Hour: 17, Minute: 30}, 150 * time.Minute},
	} {
		t.Run(c.name, func(t *testing.T) {
			inLocale(t, "en")
			dir, now, as := t.TempDir(), awakeNow, newAssertions()
			g := awakeGocast(t, dir, &now, as)
			if g.awakeActive() || g.settings.Awake != nil {
				t.Fatal("on, never started")
			}
			if !g.keepAwake(c.request) {
				t.Fatal("not started")
			}
			first := g.awake.State()
			for range 2 { // Gocast quit and opened again, twice
				g.closeAwake()
				if g.awakeActive() || len(as.held) != 0 {
					t.Fatalf("quit, %d assertions held", len(as.held))
				}
				now = now.Add(40 * time.Minute)
				g = awakeGocast(t, dir, &now, as)
				s := g.awake.State()
				if s.Kind != first.Kind || !s.Started.Equal(first.Started) || !s.Deadline.Equal(first.Deadline) || len(as.held) != 1 || !g.awakeOn {
					t.Fatalf("opened again: %+v, want %+v; %d assertions, shown %v", s, first, len(as.held), g.awakeOn)
				}
			}
			if c.ends != 0 { // it ends on time, for good
				now = awakeNow.Add(c.ends)
				g.awake.Check()
				if g.awakeActive() || savedSettings(t, g).Awake != nil {
					t.Fatalf("at its end: on %v, saved %+v", g.awakeActive(), savedSettings(t, g).Awake)
				}
				now = awakeNow
			}
			// Stopped, nothing brings it back, even a Gocast killed at once.
			if !g.keepAwake(c.request) {
				t.Fatal("not started")
			}
			g.stopAwake()
			if s := savedSettings(t, g); s.Awake != nil {
				t.Fatalf("stopped, saved %+v", s.Awake)
			}
			if g = awakeGocast(t, dir, &now, as); g.awakeActive() || len(as.held) != 0 {
				t.Error("on again after Stop")
			}
		})
	}
}

// A Gocast killed, not quit, goes on too: the session is written down as
// it starts, in place of the one before.
func TestAwakeGoesOnKilled(t *testing.T) {
	inLocale(t, "en")
	dir, now := t.TempDir(), awakeNow
	g := awakeGocast(t, dir, &now, newAssertions())
	g.keepAwake(keepawake.Request{Kind: keepawake.For, Duration: time.Hour})
	g.keepAwake(keepawake.Request{Kind: keepawake.Forever})
	now = now.Add(30 * 24 * time.Hour)
	if g = awakeGocast(t, dir, &now, newAssertions()); g.awake.State().Kind != keepawake.Forever {
		t.Errorf("%+v", g.awake.State())
	}
}

// A session whose end came while Gocast was not open is not started, and
// forgotten; so is one that makes no sense.
func TestAwakeOver(t *testing.T) {
	inLocale(t, "en")
	for name, s := range map[string]settings.AwakeSession{
		"over":               {Until: settings.AwakeLength, Started: awakeNow.Add(-2 * time.Hour), Ends: awakeNow},
		"no end":             {Until: settings.AwakeTime, Started: awakeNow},
		"forever, with one":  {Until: settings.AwakeForever, Ends: awakeNow.Add(time.Hour)},
		"clock set far back": {Until: settings.AwakeLength, Ends: awakeNow.Add(1000 * time.Hour)},
		"unknown":            {Until: "app"},
	} {
		dir, now, as := t.TempDir(), awakeNow, newAssertions()
		g := &gocast{dir: dir}
		g.settings.Awake = &s
		g.saveSettings()
		g = awakeGocast(t, dir, &now, as)
		if g.awakeActive() || len(as.held) != 0 || savedSettings(t, g).Awake != nil {
			t.Errorf("%s: on %v, saved %+v", name, g.awakeActive(), savedSettings(t, g).Awake)
		}
	}
}

// The system refusing the assertion, the session stays for the next time.
func TestAwakeRefused(t *testing.T) {
	inLocale(t, "en")
	dir, now, as := t.TempDir(), awakeNow, newAssertions()
	g := awakeGocast(t, dir, &now, as)
	g.keepAwake(keepawake.Request{Kind: keepawake.Forever})
	g.closeAwake()
	as.refuse = true
	if g = awakeGocast(t, dir, &now, as); g.awakeActive() || savedSettings(t, g).Awake == nil {
		t.Errorf("refused: on %v, saved %+v", g.awakeActive(), savedSettings(t, g).Awake)
	}
	if err := g.awake.Resume(keepawake.State{Kind: keepawake.Forever}); err == nil || errors.Is(err, keepawake.ErrInvalid) {
		t.Errorf("refused: %v", err)
	}
	as.refuse = false
	if g = awakeGocast(t, dir, &now, as); !g.awakeActive() {
		t.Error("not on the next time")
	}
}

// Keep Awake on does not hold an update back: Gocast relaunches by itself,
// the Mac kept awake meanwhile, and goes on with the session.
func TestAwakeRelaunch(t *testing.T) {
	g, f := updateGocast(t)
	now, as := awakeNow, newAssertions()
	a := awakeGocast(t, g.dir, &now, as)
	g.awake, g.awakeNow = a.awake, a.awakeNow
	bridged := 0
	sysAwakeBridge = func(screenOff bool) {
		bridged++
		if !screenOff || len(as.held) != 1 {
			t.Errorf("screen off %v, %d assertions held", screenOff, len(as.held))
		}
	}
	g.settings.AwakeScreenOff = true
	g.keepAwake(keepawake.Request{Kind: keepawake.Forever})
	f.idle = time.Hour
	f.ready("0.2.0")
	f.advance(autoEvery)
	if f.relaunches != 1 {
		t.Fatalf("%d relaunches", f.relaunches)
	}
	g.closeAwake()
	if bridged != 1 || len(as.held) != 0 {
		t.Errorf("bridged %d times, %d assertions held", bridged, len(as.held))
	}
	if next := awakeGocast(t, g.dir, &now, as); next.awake.State().Kind != keepawake.Forever || savedSettings(t, next).UpdatedTo != "0.2.0" {
		t.Errorf("%+v, updated to %q", next.awake.State(), savedSettings(t, next).UpdatedTo)
	}
}
