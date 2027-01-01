package app

import (
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/cli"
	"gocast/internal/ghosttyconf"
	"gocast/internal/herdr"
	"gocast/internal/keepawake"
	"gocast/internal/presets"
	"gocast/internal/running"
	"gocast/internal/termhost"
	"gocast/internal/uninstall"
	"gocast/internal/usage"
)

// fakeAppPaths are the apps the tests have installed, by bundle ID, as
// Launch Services would find them (spelled any way): those of the
// tests' search panels. Any other is not installed.
var fakeAppPaths = map[string]string{
	"com.apple.terminal": "/System/Applications/Utilities/Terminal.app",
	"com.apple.safari":   "/Applications/Safari.app",
	"com.apple.finder":   "/System/Library/CoreServices/Finder.app",
	"com.apple.notes":    "/System/Applications/Notes.app",
}

// TestMain stands in for the running apps: no test asks the system of
// them or acts on them (a CI runner with no login session crashes, and
// a test must not open, hide or quit the user's apps). None runs, none
// is in front.
func TestMain(m *testing.M) {
	// The gocast command, as a test runs it (commandTest): this binary,
	// through a link of that name, as the app's is.
	if exe, ok := cli.Invoked(); ok {
		os.Exit(runCommand(exe, os.Args[1:]))
	}
	sysIsRunning = func(string) bool { return false }
	sysAppPath = func(id string) string { return fakeAppPaths[strings.ToLower(id)] }
	sysFrontmost = func() (string, bool) { return "", false }
	sysHide = func(string) bool { return false }
	sysOpen = func(id string) error {
		if sysAppPath(id) == "" {
			return running.ErrNotInstalled
		}
		return nil
	}
	sysQuit = func(string) bool { return false }
	// Nor of MyGo's updater: no test checks, downloads or relaunches
	// (useFakeUpdater stands in for it).
	sysUpdatesEnabled = func() bool { return false }
	sysDevBuild = func() bool { return true }
	sysCheckUpdate = func(context.Context) (*foundUpdate, error) { return nil, errors.New("no checks in tests") }
	sysRelaunch = func() { panic("relaunched in a test") }
	// Nor asks the system how long the Mac has been left alone: someone
	// is at it (useFakeUpdater sets how long).
	sysIdleTime = func() time.Duration { return 0 }
	sysModal = func() bool { return false }
	// Nor whether Spotlight has ⌘Space, which differs between Macs: it is
	// free.
	sysSpotlight = func() bool { return false }
	// Nor of the system's displays, the pointer and icons, which need the
	// main loop.
	sysLocale = func() string { return "en" }
	sysMaxScale = func() float64 { return 2 }
	sysPointer = func() (mygo.Point, mygo.Rectangle, float64) {
		return mygo.Point{X: 700, Y: 300}, mygo.Rectangle{Y: 33, Width: 1512, Height: 949}, 2
	}
	sysFileIcon = func(string, int) ([]byte, error) { return nil, errors.New("no icons in tests") }
	sysTypeIcon = sysFileIcon
	// Nor of the terminal host: no test starts one, or connects to the
	// user's; the terminals run in Gocast. Nor asks before closing them.
	sysTermHost = func(string, bool) (*termhost.Client, error) { return nil, errors.New("no terminal host in tests") }
	sysConfirmCloseAll = func() bool { return false }
	// Nor of Rex: no test connects to the user's (rexForTest uses a
	// server of its own), copies its diagnostics to the real pasteboard,
	// or waits for a retry's timer (fakeRexTimer stands in for it).
	sysRexTestConnect = func() error { return errors.New("no Rex in tests") }
	sysCopyTransient = func(*gocast, string) error { return errors.New("no pasteboard in tests") }
	sysAfterFunc = func(time.Duration, func()) func() bool { return func() bool { return true } }
	sysMacOSVersion = func() string { return "15.1" }
	// Nor of herdr: no test finds the user's, starts its server or
	// connects to it (herdrForTest starts one of its own).
	os.Setenv(herdr.EnvAvailable, "0")
	sysHerdrServer = func(string, string) (*herdr.Server, error) { return nil, errors.New("no herdr in tests") }
	sysHerdrTestConnect = func(*gocast) error { return errors.New("no herdr in tests") }
	// Nor of the actions: no test locks, sleeps or restarts the Mac, sets
	// its volume or moves a window (useFakeActions); none asks, and what
	// they wait for runs at once.
	sysActions = &fakeSystem{}
	sysWindows = &fakeWindows{}
	sysConfirmAction = func(string, bool) bool { return false }
	sysOpenURL = func(string) error { return errors.New("no System Settings in tests") }
	sysBackground = func(_ *gocast, work func() func()) { work()() }
	// Nor of the notes: no note goes to the user's Trash (useFakeTrash),
	// no alert asks before quitting, and a note is written at once.
	sysTrash = func(string) error { return errors.New("no Trash in tests") }
	sysConfirmQuitUnsaved = func() bool { return false }
	// Nor of Uninstall…: no Mole is looked for, no alert asks, and no app
	// goes to the Trash (sysTrash above; useFakeUninstall).
	sysMole = func() (string, []uninstall.Entry) { return "", nil }
	sysConfirmTrashApp = func(string) bool { return false }
	// Nor of the notes' sync: its status waits on no timer (useFakeSync).
	sysSyncNow = func() time.Time { return notesNow }
	sysSyncAfter = func(time.Duration, func()) func() { return func() {} }
	sysNotesBackground = func(_ *notesWindow, work func() func()) { work()() }
	sysAppQuit = func() {} // no test quits the test binary's app
	sysNotesKey = func(*notesWindow) bool { return false }
	sysPanelKey = func(*launcher) bool { return false }
	sysTermKey = func(*termPanel) bool { return false }
	sysPrefsKey = func(*prefsWindow) bool { return false }
	sysCloseWindow = func(*mygo.Window) {}
	// The cached icons' files are looked at at once (iconCache.shown).
	sysIconCheck = func(work func() func()) { work()() }
	// Nor the user's Ghostty config: a home folder with none
	// (useGhosttyConfig gives a test one).
	noHome, err := os.MkdirTemp("", "gocast-ghostty")
	if err != nil {
		panic(err)
	}
	sysGhosttyEnv = func() ghosttyconf.Env { return ghosttyconf.Env{Home: noHome} }
	code := m.Run()
	os.RemoveAll(noHome)
	os.Exit(code)
}

// fakeShortcuts stands for MyGo's global shortcuts: it refuses the
// shortcuts of refuse, as the system does those another app has.
type fakeShortcuts struct {
	on     map[string]bool
	refuse map[string]bool
}

func (f *fakeShortcuts) Register(accel string, fn func()) error {
	if f.refuse[accel] || f.on[accel] {
		return errShortcutTaken
	}
	f.on[accel] = true
	return nil
}

func (f *fakeShortcuts) Unregister(accel string) { delete(f.on, accel) }

// useFakeShortcuts puts a fakeShortcuts in place of the global shortcuts
// for the test.
func useFakeShortcuts(t *testing.T) *fakeShortcuts {
	f := &fakeShortcuts{on: map[string]bool{}, refuse: map[string]bool{}}
	old := globalShortcuts
	globalShortcuts = f
	t.Cleanup(func() { globalShortcuts = old })
	return f
}

// fakeUpdater stands for MyGo's updater, and for the update service's
// clock, timers and main thread: a check finds found ("" for none) or
// fails with checkErr, an install fails with installErr; what the
// checks and installs post waits in posted until next runs it, and the
// timers fire as advance moves the clock.
type fakeUpdater struct {
	t      *testing.T
	u      *updateService
	now    time.Time
	timers []*fakeTimer
	posted chan func()

	found                string
	checkErr, installErr error
	dev                  bool // a development build, once Check says updates are off

	checks     int      // the checks begun
	installs   []string // the versions installed, or begun
	relaunches int

	// What relaunching by itself waits on: how long the Mac has been left
	// alone, whether a window of Gocast's shows, whether an alert or a
	// menu of its is open.
	idle           time.Duration
	showing, modal bool
}

// fakeTimer is a timer of the fake clock: f runs at at, unless stopped.
type fakeTimer struct {
	at      time.Time
	f       func()
	stopped bool
}

// updateNow is when the tests' Gocast launched.
var updateNow = time.Date(2026, 11, 13, 9, 0, 0, 0, time.Local)

// useFakeUpdater gives g an update service over a fakeUpdater, launched
// at updateNow, its settings in a temporary directory; it does not start
// it (start asks the system of sleep and quits): schedule does.
func useFakeUpdater(t *testing.T, g *gocast) *fakeUpdater {
	t.Helper()
	f := &fakeUpdater{t: t, now: updateNow, posted: make(chan func(), 16)}
	old := []any{sysUpdatesEnabled, sysDevBuild, sysCheckUpdate, sysRelaunch, sysIdleTime, sysWindowShowing, sysModal}
	t.Cleanup(func() {
		sysUpdatesEnabled = old[0].(func() bool)
		sysDevBuild = old[1].(func() bool)
		sysCheckUpdate = old[2].(func(context.Context) (*foundUpdate, error))
		sysRelaunch = old[3].(func())
		sysIdleTime = old[4].(func() time.Duration)
		sysWindowShowing = old[5].(func(*gocast) bool)
		sysModal = old[6].(func() bool)
	})
	sysIdleTime = func() time.Duration { return f.idle }
	sysWindowShowing = func(*gocast) bool { return f.showing }
	sysModal = func() bool { return f.modal }
	sysUpdatesEnabled = func() bool { return true }
	sysDevBuild = func() bool { return f.dev }
	sysCheckUpdate = func(context.Context) (*foundUpdate, error) {
		f.checks++
		if f.checkErr != nil || f.found == "" {
			return nil, f.checkErr
		}
		v, err := f.found, f.installErr
		return &foundUpdate{version: v, install: func(context.Context) error {
			f.installs = append(f.installs, v)
			return err
		}}, nil
	}
	sysRelaunch = func() { f.relaunches++ }
	if g.dir == "" {
		g.dir = t.TempDir()
	}
	f.u = newUpdateService(g, updateNow)
	f.u.post = func(fn func()) { f.posted <- fn }
	f.u.after = func(d time.Duration, fn func()) func() {
		tm := &fakeTimer{at: f.now.Add(d), f: fn}
		f.timers = append(f.timers, tm)
		return func() { tm.stopped = true }
	}
	f.u.now = func() time.Time { return f.now }
	g.updates = f.u
	return f
}

// next runs what a check or an install posted next, failing if none
// comes.
func (f *fakeUpdater) next() {
	f.t.Helper()
	select {
	case fn := <-f.posted:
		fn()
	case <-time.After(5 * time.Second):
		f.t.Fatal("nothing posted")
	}
}

// settle runs what the check under way posts until it ended, downloaded
// or not.
func (f *fakeUpdater) settle() {
	f.t.Helper()
	for f.u.phase != updateIdle {
		f.next()
	}
}

// advance moves the clock by d, firing the timers due as it does.
func (f *fakeUpdater) advance(d time.Duration) {
	end := f.now.Add(d)
	for {
		var due *fakeTimer
		for _, tm := range f.timers {
			if !tm.stopped && !tm.at.After(end) && (due == nil || tm.at.Before(due.at)) {
				due = tm
			}
		}
		if due == nil {
			break
		}
		due.stopped = true
		f.now = due.at
		due.f()
	}
	f.now = end
	f.timers = slices.DeleteFunc(f.timers, func(tm *fakeTimer) bool { return tm.stopped })
}

// nextTimer is when the next timer fires, or the zero time.
func (f *fakeUpdater) nextTimer() time.Time {
	var at time.Time
	for _, tm := range f.timers {
		if !tm.stopped && (at.IsZero() || tm.at.Before(at)) {
			at = tm.at
		}
	}
	return at
}

// ready makes version ready, as a check that found and installed it.
func (f *fakeUpdater) ready(version string) {
	f.t.Helper()
	f.found = version
	f.u.check(false)
	f.settle()
	if f.u.ready != version {
		f.t.Fatalf("not ready: %q", f.u.ready)
	}
}

// --- Shared by several test files ---

// idleConn is the other end of a terminal in a test: nothing comes from
// it until it closes, and what is typed goes nowhere.
type idleConn struct {
	r *io.PipeReader
	w *io.PipeWriter
}

func newIdleConn() *idleConn {
	r, w := io.Pipe()
	return &idleConn{r, w}
}

func (c *idleConn) Read(b []byte) (int, error)  { return c.r.Read(b) }
func (c *idleConn) Write(b []byte) (int, error) { return len(b), nil }
func (c *idleConn) Close() error                { return c.w.Close() }

func typeQuery(l *launcher, q string) {
	l.query.Set(q)
	l.filter()
}

// testLauncher is a search panel without its window, with apps and
// presets, and usage as given.
func testLauncher(t *testing.T, u *usage.Store, ps []presets.Preset) *launcher {
	t.Helper()
	g := &gocast{usage: u, presets: ps}
	l := makeLauncher(g)
	for _, a := range []mygo.InstalledApp{
		{Name: "Finder", ID: "com.apple.finder", Path: "/System/Library/CoreServices/Finder.app"},
		{Name: "Notes", ID: "com.apple.Notes", Path: "/System/Applications/Notes.app"},
		{Name: "Safari", ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		{Name: "Xcode", ID: "com.apple.dt.Xcode", Path: "/Applications/Xcode.app"},
		{Name: "Zed", ID: "dev.zed.Zed", Path: "/Applications/Zed.app"},
	} {
		l.apps = append(l.apps, a)
		l.alts = append(l.alts, nil)
		l.places = append(l.places, "")
	}
	l.rebuild()
	return l
}

// shown spells the panel's rows by their keys, the chosen one marked.
func shown(l *launcher) []string {
	var out []string
	for i := range l.rows {
		s := l.rowKey(i)
		if i == l.chosen {
			s = "> " + s
		}
		out = append(out, s)
	}
	return out
}

// panelTester draws the search panel as its window does, the tester
// standing in for the window: hidden at first, as it is created.
func panelTester(t *testing.T) (*launcher, *ui.Tester) {
	t.Helper()
	inLocale(t, "en")
	l := testLauncher(t, usage.New(), []presets.Preset{{ID: "p", Name: "pi", Dir: "~"}})
	l.clip = newClipView(l)
	l.g.clip = &clipService{g: l.g, noAX: true}
	return l, ui.NewTester(l.view, windowWidth, windowHeight)
}

// fakeAssertions stands for the system's power assertions: it holds
// them by number, refusing them all while refuse is set.
type fakeAssertions struct {
	held   map[keepawake.Assertion]keepawake.AssertionType
	next   keepawake.Assertion
	refuse bool
}

func (f *fakeAssertions) Create(t keepawake.AssertionType, _ string) (keepawake.Assertion, error) {
	if f.refuse {
		return 0, errors.New("refused")
	}
	f.next++
	f.held[f.next] = t
	return f.next, nil
}

func (f *fakeAssertions) Release(a keepawake.Assertion) error {
	delete(f.held, a)
	return nil
}

// awakeNow is when the tests' Keep Awake starts: 15:00.
var awakeNow = time.Date(2026, 11, 20, 15, 0, 0, 0, time.Local)

// awakeFakes are a Keep Awake panel's clock and assertions.
type awakeFakes struct {
	now *time.Time
	as  *fakeAssertions
}

// advance moves the clock by d and has the Keeper check it, as it does
// every few seconds.
func (f awakeFakes) advance(g *gocast, d time.Duration) {
	*f.now = f.now.Add(d)
	g.awake.Check()
}

// awakePanel is the search panel with Keep Awake, over fake assertions,
// at awakeNow on a 24-hour clock; its changes shown at once, its own
// goroutine never checking.
func awakePanel(t *testing.T, locale string) (*launcher, *ui.Tester, awakeFakes) {
	t.Helper()
	l, tt, _ := actionPanel(t, locale)
	oldPost, oldClock := sysAwakePost, sysClock
	t.Cleanup(func() { sysAwakePost, sysClock = oldPost, oldClock })
	sysAwakePost = func(_ *gocast, fn func()) { fn() }
	sysClock = func(t time.Time, _ string) string { return t.Format("15:04") }
	now := awakeNow
	f := awakeFakes{now: &now, as: &fakeAssertions{held: map[keepawake.Assertion]keepawake.AssertionType{}}}
	l.g.awakeNow = func() time.Time { return *f.now }
	l.g.newAwake(keepawake.Options{Backend: f.as, After: func(time.Duration) <-chan time.Time { return nil }})
	t.Cleanup(l.g.awake.Close)
	l.rebuild()
	return l, tt, f
}
