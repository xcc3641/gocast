package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/settings"
)

// closePanel is a floating terminal showing with n tabs, which run no
// program, the first showing, drawn by a tester.
func closePanel(t *testing.T, n int) (*termPanel, *ui.Tester) {
	t.Helper()
	inLocale(t, "en")
	g := &gocast{presets: []presets.Preset{{ID: "p", Name: "pi"}}}
	p := &termPanel{g: g, shown: true}
	g.term = p
	for range n {
		p.keys++
		p.tabs = append(p.tabs, tabsOf(&session{key: p.keys, fontSize: 13})...)
	}
	p.activate(0)
	tt := ui.NewTester(p.view, 1000, 600)
	tt.Frame()
	return p, tt
}

// ⌘W closes the current tab, the panel staying; pressed again within
// cmdWTwice it hides the panel instead, the other tabs open; shown
// again, the next ⌘W closes a tab, the press before forgotten.
func TestCmdWTwiceHides(t *testing.T) {
	p, tt := closePanel(t, 4)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 3 || !p.shown {
		t.Fatalf("⌘W: %d tabs, shown %v; want 3, shown", len(p.tabs), p.shown)
	}
	tt.Advance(cmdWTwice) // not within it: another tab closes
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 2 || !p.shown {
		t.Fatalf("⌘W %v later: %d tabs, shown %v; want 2, shown", cmdWTwice, len(p.tabs), p.shown)
	}
	tt.Advance(cmdWTwice - 33*time.Millisecond) // and the frames after the key and the wait, 16 ms each
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 2 || p.shown {
		t.Fatalf("⌘W twice: %d tabs, shown %v; want 2, hidden", len(p.tabs), p.shown)
	}
	p.shown = true // shown again at once
	tt.Advance(time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 1 || !p.shown {
		t.Fatalf("⌘W after showing again: %d tabs, shown %v; want 1, shown", len(p.tabs), p.shown)
	}
}

// ⌘W on the last tab closes it, and the panel hides with it.
func TestCmdWLastTabHides(t *testing.T) {
	p, tt := closePanel(t, 1)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 0 || p.shown {
		t.Fatalf("⌘W on the last tab: %d tabs, shown %v", len(p.tabs), p.shown)
	}
}

// The application menu's Close (⌘W), which has the key before the
// panel, closes the floating terminal's tab while it has the keyboard,
// and twice quickly hides it. MyGo's Close Window took ⌘W from the
// panel and hid it with all its tabs.
func TestAppMenuCloseInTerminal(t *testing.T) {
	p, _ := closePanel(t, 3)
	g := p.g
	termKey := true
	now := clipNow
	oldKey, oldNow := sysTermKey, sysNow
	sysTermKey = func(*termPanel) bool { return termKey }
	sysNow = func() time.Time { return now }
	t.Cleanup(func() { sysTermKey, sysNow = oldKey, oldNow })

	item := g.appMenu().ItemByID("close")
	if item == nil || item.Accelerator != "Cmd+W" {
		t.Fatalf("no ⌘W in the application menu: %+v", item)
	}
	item.Click(item, nil)
	if len(p.tabs) != 2 || !p.shown {
		t.Fatalf("⌘W: %d tabs, shown %v; want 2, shown", len(p.tabs), p.shown)
	}
	now = now.Add(200 * time.Millisecond)
	item.Click(item, nil)
	if len(p.tabs) != 2 || p.shown {
		t.Fatalf("⌘W twice: %d tabs, shown %v; want 2, hidden", len(p.tabs), p.shown)
	}
	// Another window having the keyboard, the terminal is left alone.
	p.shown, termKey = true, false
	now = now.Add(time.Second)
	item.Click(item, nil)
	if len(p.tabs) != 2 || !p.shown {
		t.Fatalf("⌘W elsewhere: %d tabs, shown %v; want 2, shown", len(p.tabs), p.shown)
	}
}

// menuClose is the application menu's Close (⌘W), the windows it closes
// noted rather than closed, at a time the test moves on (now), with the
// floating terminal having the keyboard while termKey and Settings while
// prefsKey.
func menuClose(t *testing.T, g *gocast) (click func(*mygo.Window), closed *[]*mygo.Window, now *time.Time, termKey, prefsKey *bool) {
	t.Helper()
	closed, now, termKey, prefsKey = new([]*mygo.Window), new(time.Time), new(bool), new(bool)
	*now = clipNow
	oldTerm, oldPrefs, oldClose, oldNow := sysTermKey, sysPrefsKey, sysCloseWindow, sysNow
	sysTermKey = func(*termPanel) bool { return *termKey }
	sysPrefsKey = func(*prefsWindow) bool { return *prefsKey }
	sysCloseWindow = func(w *mygo.Window) { *closed = append(*closed, w) }
	sysNow = func() time.Time { return *now }
	t.Cleanup(func() { sysTermKey, sysPrefsKey, sysCloseWindow, sysNow = oldTerm, oldPrefs, oldClose, oldNow })
	item := g.appMenu().ItemByID("close")
	return func(w *mygo.Window) { item.Click(item, w) }, closed, now, termKey, prefsKey
}

// A ⌘W soon after the one that hid the floating terminal (its last tab
// closed), or ⌘W held, leaves alone the window of Gocast's that got the
// keyboard; one later closes it. It used to close it: Settings, the
// notes, the clipboard history hid on a quick second press.
func TestCmdWAfterTerminalHidSparesOtherWindows(t *testing.T) {
	p, _ := closePanel(t, 1)
	click, closed, now, termKey, _ := menuClose(t, p.g)
	other := new(mygo.Window) // Settings, say

	*termKey = true
	click(nil)
	if len(p.tabs) != 0 || p.shown {
		t.Fatalf("⌘W on the last tab: %d tabs, shown %v", len(p.tabs), p.shown)
	}
	*termKey = false // the other window has the keyboard now
	for range 4 {    // pressed again, then held: repeating every 400 ms
		*now = now.Add(400 * time.Millisecond)
		click(other)
	}
	if len(*closed) != 0 {
		t.Fatalf("⌘W soon after the terminal hid closed %d windows", len(*closed))
	}
	*now = now.Add(cmdWTwice)
	click(other)
	if len(*closed) != 1 || (*closed)[0] != other {
		t.Fatalf("⌘W %v later: closed %v, want the window", cmdWTwice, *closed)
	}
	// Pressed twice, the terminal hides with tabs open: the same.
	p.shown, *termKey = true, true
	p.keys++
	p.tabs = append(p.tabs, tabsOf(&session{key: p.keys}, &session{key: p.keys + 1})...)
	p.activate(0)
	*now = now.Add(time.Second)
	click(nil)
	*now = now.Add(100 * time.Millisecond)
	click(nil)
	if p.shown || len(p.tabs) != 1 {
		t.Fatalf("⌘W twice: shown %v, %d tabs", p.shown, len(p.tabs))
	}
	*termKey = false
	*now = now.Add(100 * time.Millisecond)
	click(other)
	if len(*closed) != 1 {
		t.Fatalf("a third ⌘W closed the window that got the keyboard")
	}
}

// ⌘W while Settings records a shortcut is the shortcut recorded, as the
// recorder takes every key; it used to hide Settings mid-recording. With
// no window of Gocast's having the keyboard (a system panel has it), ⌘W
// does nothing.
func TestCmdWRecordedInSettings(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	click, closed, _, _, prefsKey := menuClose(t, p.g)
	win := new(mygo.Window) // Settings'
	safari := settings.Hotkey{App: "com.apple.Safari"}

	p.startRecording(rowIndex(t, p, "app:com.apple.Safari"))
	tt.Frame()
	*prefsKey = true
	click(win)
	if len(*closed) != 0 {
		t.Fatal("⌘W while recording closed Settings")
	}
	if got := p.g.settings.Hotkey(safari); got != "Cmd+W" || p.isRecording() {
		t.Fatalf("⌘W while recording: Safari's %q, recording %v; want Cmd+W, done", got, p.isRecording())
	}
	click(win) // not recording: Settings hides
	if len(*closed) != 1 {
		t.Fatalf("⌘W in Settings: closed %v", *closed)
	}
	*prefsKey = false
	click(nil)
	if len(*closed) != 1 {
		t.Fatalf("⌘W with no window having the keyboard: closed %v", *closed)
	}
}
