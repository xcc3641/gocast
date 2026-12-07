package app

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/internal/clipboard"
	"gocast/internal/settings"
	"gocast/internal/sysact"
	"gocast/locales"
)

// fakeSystem stands for macOS as the system actions ask of it: it notes
// what was asked, and fails with errs[the call].
type fakeSystem struct {
	calls  []string
	volume float64
	muted  bool
	empty  bool // the Trash
	hidden bool // Finder shows hidden files
	disks  int
	busy   []string
	errs   map[string]error
}

func (f *fakeSystem) do(name string) error {
	f.calls = append(f.calls, name)
	return f.errs[name]
}

func (f *fakeSystem) LockScreen() error       { return f.do("LockScreen") }
func (f *fakeSystem) Sleep() error            { return f.do("Sleep") }
func (f *fakeSystem) SleepDisplays() error    { return f.do("SleepDisplays") }
func (f *fakeSystem) StartScreenSaver() error { return f.do("StartScreenSaver") }
func (f *fakeSystem) Restart() error          { return f.do("Restart") }
func (f *fakeSystem) ShutDown() error         { return f.do("ShutDown") }
func (f *fakeSystem) LogOut() error           { return f.do("LogOut") }
func (f *fakeSystem) Volume() (float64, bool, error) {
	return f.volume, f.muted, f.errs["Volume"]
}

func (f *fakeSystem) SetVolume(v float64) error {
	if err := f.do(fmt.Sprintf("SetVolume %.4g", v)); err != nil {
		return err
	}
	f.volume = v
	return nil
}

func (f *fakeSystem) SetMuted(m bool) error {
	if err := f.do(fmt.Sprintf("SetMuted %v", m)); err != nil {
		return err
	}
	f.muted = m
	return nil
}

func (f *fakeSystem) ToggleAppearance() (bool, error) { return true, f.do("ToggleAppearance") }
func (f *fakeSystem) ShowDesktop() error              { return f.do("ShowDesktop") }
func (f *fakeSystem) HideOthers(pid int) error        { return f.do(fmt.Sprintf("HideOthers %d", pid)) }
func (f *fakeSystem) UnhideAll() error                { return f.do("UnhideAll") }
func (f *fakeSystem) QuitAll() error                  { return f.do("QuitAll") }
func (f *fakeSystem) OpenTrash() error                { return f.do("OpenTrash") }
func (f *fakeSystem) TrashEmpty() (bool, error)       { return f.empty, f.errs["TrashEmpty"] }
func (f *fakeSystem) EmptyTrash() error               { return f.do("EmptyTrash") }
func (f *fakeSystem) EjectAll() (int, []string, error) {
	return f.disks, f.busy, f.do("EjectAll")
}

func (f *fakeSystem) ToggleHiddenFiles() (bool, error) {
	if err := f.do("ToggleHiddenFiles"); err != nil {
		return f.hidden, err
	}
	f.hidden = !f.hidden
	return f.hidden, nil
}

// fakeWindows stands for the windows of other apps: one each by pid.
type fakeWindows struct {
	trusted bool
	screens []sysact.Screen
	wins    map[int]*fakeWindow
}

func (f *fakeWindows) Trusted() bool            { return f.trusted }
func (f *fakeWindows) Screens() []sysact.Screen { return f.screens }
func (f *fakeWindows) Focused(pid int) (sysact.Window, error) {
	if w, ok := f.wins[pid]; ok {
		return w, nil
	}
	return nil, sysact.ErrNoWindow
}

type fakeWindow struct {
	key   string
	frame sysact.Rect
}

func (w *fakeWindow) Key() string                 { return w.key }
func (w *fakeWindow) Frame() (sysact.Rect, error) { return w.frame, nil }
func (w *fakeWindow) SetFrame(r sysact.Rect) error {
	w.frame = r
	return nil
}
func (w *fakeWindow) Release() {}

// The display of the fake windows: 1440×900, the menu bar 25 high.
var testScreen = sysact.Screen{
	Frame:   sysact.Rect{X: 0, Y: 0, W: 1440, H: 900},
	Visible: sysact.Rect{X: 0, Y: 25, W: 1440, H: 875},
}

// testPID is the app that was in front as the search panel showed, with
// a window, testWindow's frame at first.
const testPID = 42

var testWindow = sysact.Rect{X: 200, Y: 200, W: 700, H: 500}

// actionFakes are the fakes the actions run on in a test.
type actionFakes struct {
	sys       *fakeSystem
	wins      *fakeWindows
	win       *fakeWindow
	asked     []string // the actions confirmAction asked for
	terminals bool     // what it was told last
	yes       bool     // what the user answers
	opened    []string // the URLs opened
}

// useFakeActions puts fakes in place of the system and the windows for
// the test: the volume 50%, Gocast allowed to arrange windows, a window
// in testPID, the Trash full; confirmations answered no.
func useFakeActions(t *testing.T) *actionFakes {
	t.Helper()
	f := &actionFakes{
		sys:  &fakeSystem{volume: 0.5, disks: 2, errs: map[string]error{}},
		win:  &fakeWindow{key: "42:1", frame: testWindow},
		wins: &fakeWindows{trusted: true, screens: []sysact.Screen{testScreen}},
	}
	f.wins.wins = map[int]*fakeWindow{testPID: f.win}
	oldSys, oldWins, oldConfirm, oldOpen := sysActions, sysWindows, sysConfirmAction, sysOpenURL
	sysActions, sysWindows = f.sys, f.wins
	sysConfirmAction = func(id string, terminals bool) bool {
		f.asked, f.terminals = append(f.asked, id), terminals
		return f.yes
	}
	sysOpenURL = func(url string) error {
		f.opened = append(f.opened, url)
		return nil
	}
	t.Cleanup(func() { sysActions, sysWindows, sysConfirmAction, sysOpenURL = oldSys, oldWins, oldConfirm, oldOpen })
	return f
}

// actionPanel is hotkeyPanel with the actions on fakes, the panel shown
// over testPID's window.
func actionPanel(t *testing.T, locale string) (*launcher, *ui.Tester, *actionFakes) {
	t.Helper()
	f := useFakeActions(t)
	l, tt, _ := hotkeyPanel(t, locale)
	l.target = pasteTarget{app: clipboard.App{BundleID: "com.apple.Notes", PID: testPID}}
	return l, tt, f
}

// rowIDs are the IDs of the items of the panel's rows, in order.
func rowIDs(l *launcher) []string {
	var out []string
	for _, r := range l.rows {
		if !r.calc && r.own < 0 {
			out = append(out, l.items[r.item].ID)
		}
	}
	return out
}

// runRow chooses the row of the action id, by a query, and presses Return.
func runRow(t *testing.T, l *launcher, query, id string) {
	t.Helper()
	typeQuery(l, query)
	chooseRow(t, l, actionPrefix+id)
	l.primary()
}

// What each system action does from the panel: the panel hides before
// those seen done, asking nothing, saying nothing.
func TestActionRunsHidden(t *testing.T) {
	for id, call := range map[string]string{
		sysact.LockScreen:       "LockScreen",
		sysact.Sleep:            "Sleep",
		sysact.SleepDisplays:    "SleepDisplays",
		sysact.ScreenSaver:      "StartScreenSaver",
		sysact.ToggleAppearance: "ToggleAppearance",
		sysact.ShowDesktop:      "ShowDesktop",
		sysact.HideOthers:       fmt.Sprintf("HideOthers %d", testPID),
		sysact.UnhideAll:        "UnhideAll",
		sysact.OpenTrash:        "OpenTrash",
	} {
		l, _, f := actionPanel(t, "en")
		l.g.runAction(id, fromPanel, testPID)
		if !slices.Equal(f.sys.calls, []string{call}) || l.shown || l.notice != "" || len(f.asked) > 0 {
			t.Errorf("%s: %q, shown %v, notice %q, asked %q", id, f.sys.calls, l.shown, l.notice, f.asked)
		}
	}
}

// Restart, Shut Down, Log Out, Quit All Apps and Empty Trash ask first,
// the panel hidden, from a hotkey too (copy.md 15.3).
func TestActionConfirms(t *testing.T) {
	for id, call := range map[string]string{
		sysact.Restart:    "Restart",
		sysact.ShutDown:   "ShutDown",
		sysact.LogOut:     "LogOut",
		sysact.QuitAll:    "QuitAll",
		sysact.EmptyTrash: "EmptyTrash",
	} {
		for _, src := range []actionSource{fromPanel, fromHotkey} {
			l, _, f := actionPanel(t, "en")
			l.g.runAction(id, src, testPID) // Cancel
			if !slices.Equal(f.asked, []string{id}) || len(f.sys.calls) > 0 || l.shown {
				t.Errorf("%s, cancelled: asked %q, %q, shown %v", id, f.asked, f.sys.calls, l.shown)
			}
			f.yes = true
			l.g.runAction(id, src, testPID)
			if !slices.Equal(f.sys.calls, []string{call}) || l.notice != "" {
				t.Errorf("%s: %q, notice %q", id, f.sys.calls, l.notice)
			}
		}
	}
}

// A window action arranges the window that was in front as the panel
// showed, the panel hiding; Restore puts it back; what can't be done
// is said, the panel staying.
func TestActionArranges(t *testing.T) {
	l, tt, f := actionPanel(t, "en")
	runRow(t, l, "left half", sysact.LeftHalf)
	if want := (sysact.Rect{X: 0, Y: 25, W: 720, H: 875}); f.win.frame != want || l.shown {
		t.Fatalf("Left Half: %v, shown %v", f.win.frame, l.shown)
	}
	l.enterSearch(clipNow)
	runRow(t, l, "restore", sysact.Restore)
	if f.win.frame != testWindow || l.shown {
		t.Errorf("Restore: %v", f.win.frame)
	}
	for _, c := range []struct {
		query, id, text string
	}{
		{"restore", sysact.Restore, "This window hasn’t been moved yet"},
		{"next display", sysact.NextDisplay, "Only one display is connected"},
	} {
		l.enterSearch(clipNow)
		l.g.arranger = nil // forgotten
		runRow(t, l, c.query, c.id)
		tt.Frame()
		if !l.shown || l.notice != c.text || !l.noticeAct.warning || l.noticeAct.icon != "exclamationmark.triangle" {
			t.Errorf("%s: shown %v, %q", c.id, l.shown, l.notice)
		}
	}
	l.target.app = clipboard.App{} // the desktop, or Gocast alone
	runRow(t, l, "maximize", sysact.Maximize)
	if !l.shown || l.notice != "No window to arrange" {
		t.Errorf("no window: %q", l.notice)
	}
}

// An action's hotkey runs it, the panel hidden or not: the window of the
// app in front, or the one the panel showed over.
func TestActionHotkeys(t *testing.T) {
	l, _, f := actionPanel(t, "en")
	g := l.g
	h := actionHotkey(sysact.Maximize)
	if err := g.setHotkey(h, "Ctrl+Alt+Return"); err != nil {
		t.Fatal(err)
	}
	if st, _ := g.hotkeyStatus(h); st != hotkeyOn {
		t.Fatalf("state %v", st)
	}
	if got := g.hotkeyLabel(h); got != "Maximize" {
		t.Errorf("label %q", got)
	}
	if !slices.ContainsFunc(g.hotkeyItems(), func(it hotkeyItem) bool { return it.item == h && it.accel != "" }) {
		t.Error("not among the hotkey items")
	}
	// Over the panel: the window it showed over.
	g.hotkeyFunc(h)()
	if want := testScreen.Visible; f.win.frame != want || l.shown {
		t.Errorf("Maximize: %v, shown %v", f.win.frame, l.shown)
	}
	// The panel hidden: the app in front.
	other := &fakeWindow{key: "7:1", frame: testWindow}
	f.wins.wins[7] = other
	clipFrontmost = func() clipboard.App { return clipboard.App{PID: 7} }
	t.Cleanup(func() { clipFrontmost = clipboard.FrontmostApp })
	g.hotkeyFunc(h)()
	if other.frame != testScreen.Visible || l.shown {
		t.Errorf("hidden: %v, shown %v", other.frame, l.shown)
	}
	// Another's shortcut: refused, naming the action.
	err := g.setHotkey(settings.Hotkey{App: "com.apple.Safari"}, "Ctrl+Alt+Return")
	if got := g.hotkeyProblem(err); got != locales.ShortcutUsedFor("Maximize") {
		t.Errorf("conflict: %q", got)
	}
}
