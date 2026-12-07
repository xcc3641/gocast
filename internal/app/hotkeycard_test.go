package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/settings"
	"gocast/internal/usage"
	"gocast/locales"
)

// hotkeyPanel is the search panel with Terminal, Safari, Finder and
// Notes, and a preset, drawn by a tester, the global shortcuts a fake:
// Gocast's own registered, Terminal's hotkey ⌥⌘T.
func hotkeyPanel(t *testing.T, locale string) (*launcher, *ui.Tester, *fakeShortcuts) {
	t.Helper()
	inLocale(t, locale)
	f := useFakeShortcuts(t)
	u := usage.New()
	g := &gocast{dir: t.TempDir(), usage: u, presets: []presets.Preset{{ID: "p", Name: "gocast", Dir: "~/Projects/gocast", Command: "go test"}}}
	l := &launcher{g: g, icons: newIconCache(), filtered: noQuery}
	g.launcher = l
	zh := strings.HasPrefix(locale, "zh")
	name := func(en, cn string) string {
		if zh {
			return cn
		}
		return en
	}
	for _, a := range []mygo.InstalledApp{
		{Name: name("Terminal", "终端"), ID: "com.apple.Terminal", Path: "/System/Applications/Utilities/Terminal.app"},
		{Name: name("Safari", "Safari 浏览器"), ID: "com.apple.Safari", Path: "/Applications/Safari.app"},
		{Name: name("Finder", "访达"), ID: "com.apple.finder", Path: "/System/Library/CoreServices/Finder.app"},
		{Name: name("Notes", "备忘录"), ID: "com.apple.Notes", Path: "/System/Applications/Notes.app"},
	} {
		l.apps = append(l.apps, a)
		l.alts = append(l.alts, nil)
		l.places = append(l.places, "")
	}
	g.launcherKey, g.terminalKey, g.clipKey = "Cmd+Space", "Ctrl+`", "Ctrl+Cmd+V"
	for _, k := range []string{g.launcherKey, g.terminalKey, g.clipKey} {
		f.on[k] = true
	}
	g.settings.SetHotkey(settings.Hotkey{App: "com.apple.Terminal"}, "Alt+Cmd+T")
	g.registerHotkeys()
	l.clip = newClipView(l)
	g.clip = &clipService{g: g, noAX: true}
	// Opened most: Terminal, Safari, Finder, Notes.
	for i, id := range []string{"app:com.apple.Terminal", "app:com.apple.Safari", "app:com.apple.finder", "app:com.apple.Notes"} {
		for range 8 - 2*i {
			u.Record(id, "", clipNow)
		}
	}
	l.rebuild()
	tt := ui.NewTester(l.view, windowWidth, windowHeight)
	l.enterSearch(clipNow)
	tt.Frame()
	return l, tt, f
}

// has reports whether the frame has the text s, whole.
func has(tt *ui.Tester, s string) bool { return slices.Contains(tt.Texts(), s) }

// chooseRow chooses the row of the item with the ID.
func chooseRow(t *testing.T, l *launcher, id string) {
	t.Helper()
	for i := range l.rows {
		if r := l.rows[i]; !r.calc && r.own < 0 && l.items[r.item].ID == id {
			l.choose(i)
			return
		}
	}
	t.Fatalf("no row of %s in %q", id, shown(l))
}

// menuLabels are the labels of the Cmd-K menu's actions.
func menuLabels(l *launcher) []string {
	var out []string
	for _, a := range l.actions() {
		out = append(out, a.label)
	}
	return out
}

// runAction runs the Cmd-K menu's action of the label.
func runAction(t *testing.T, l *launcher, label string) {
	t.Helper()
	l.toggleMenu()
	for i, ai := range l.menuShown {
		if l.menuItems[ai].label == label {
			l.runMenu(i)
			return
		}
	}
	t.Fatalf("no %q in %q", label, menuLabels(l))
}

func TestHotkeyRecorder(t *testing.T) {
	l, tt, f := hotkeyPanel(t, "en")
	safari := settings.Hotkey{App: "com.apple.Safari"}
	chooseRow(t, l, "app:com.apple.Safari")
	runAction(t, l, "Set Shortcut…")
	tt.Frame()
	if !l.rec.on || !has(tt, "Press the new shortcut") || !l.g.suspended || f.on["Cmd+Space"] {
		t.Fatalf("recording: %v, %q, suspended %v, %v", l.rec.on, tt.Texts(), l.g.suspended, f.on)
	}
	if !has(tt, "Safari") || !has(tt, "Press esc to cancel") {
		t.Errorf("card: %q", tt.Texts())
	}

	// Shift alone: refused, recording on.
	tt.Key(ui.Shift, ui.KeyS)
	tt.Frame()
	if !l.rec.on || !has(tt, locales.HotkeyNeedsModifier()) {
		t.Fatalf("Shift+S: %q", tt.Texts())
	}
	// Gocast's own: refused, says which.
	tt.Key(ui.Ctrl|ui.Cmd, ui.KeyV)
	tt.Frame()
	if want := locales.ShortcutUsedFor(locales.ShortcutClipboard()); !l.rec.on || !has(tt, want) {
		t.Fatalf("⌃⌘V: %q", tt.Texts())
	}
	// Another app's.
	tt.Key(ui.Alt|ui.Cmd, ui.KeyT)
	tt.Frame()
	if want := locales.ShortcutUsedFor("Terminal"); !has(tt, want) {
		t.Fatalf("⌥⌘T: %q", tt.Texts())
	}
	// Refused by the system: the shortcuts stay off.
	f.refuse["Alt+Cmd+X"] = true
	tt.Key(ui.Alt|ui.Cmd, ui.KeyX)
	tt.Frame()
	if !has(tt, locales.HotkeyInUse()) || !l.g.suspended || f.on["Cmd+Space"] {
		t.Fatalf("taken: %q, suspended %v", tt.Texts(), l.g.suspended)
	}
	// Cmd-K is a shortcut like another: saved, the card closed, the panel
	// on, the shortcuts back.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Frame()
	if l.rec.on || l.menuOpen || l.g.settings.Hotkey(safari) != "Cmd+K" || !f.on["Cmd+K"] || !f.on["Cmd+Space"] || l.g.suspended {
		t.Fatalf("⌘K: recording %v, menu %v, %q, %v", l.rec.on, l.menuOpen, l.g.settings.Hotkey(safari), f.on)
	}
	if !has(tt, locales.HotkeySetTo("⌘K")) {
		t.Errorf("no notice: %q", tt.Texts())
	}
	// The row chosen shows its keys; its label says them.
	if !has(tt, "⌘") || !has(tt, "K") {
		t.Errorf("no keycaps: %q", tt.Texts())
	}
	if got := l.rowLabel(l.chosen); got != "Safari, App, shortcut Command K" {
		t.Errorf("label %q", got)
	}

	// Escape cancels, back to the list, not the menu.
	runAction(t, l, "Change Shortcut…")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if l.rec.on || l.menuOpen || l.g.suspended || l.g.settings.Hotkey(safari) != "Cmd+K" {
		t.Errorf("escape: recording %v, menu %v", l.rec.on, l.menuOpen)
	}

	// Remove: at once, with a notice.
	runAction(t, l, "Remove Shortcut")
	tt.Frame()
	if l.g.settings.Hotkey(safari) != "" || f.on["Cmd+K"] || !has(tt, locales.HotkeyRemoved()) {
		t.Errorf("removed: %q, %v, %q", l.g.settings.Hotkey(safari), f.on, tt.Texts())
	}
}

// Modifiers held show as they are, before the key comes.
func TestHotkeyRecorderModifiers(t *testing.T) {
	l, tt, _ := hotkeyPanel(t, "en")
	chooseRow(t, l, "app:com.apple.Safari")
	runAction(t, l, "Set Shortcut…")
	tt.Frame()
	tt.CodeDown(ui.Alt, ui.CodeAltLeft)
	tt.CodeDown(ui.Alt|ui.Cmd, ui.CodeSuperLeft)
	tt.Frame()
	if !has(tt, "⌥") || !has(tt, "⌘") || has(tt, "Press the new shortcut") {
		t.Errorf("held: %q", tt.Texts())
	}
	tt.CodeUp(ui.Alt, ui.CodeSuperLeft)
	tt.CodeUp(0, ui.CodeAltLeft)
	tt.Frame()
	if !has(tt, "Press the new shortcut") {
		t.Errorf("let go: %q", tt.Texts())
	}
	// Hiding the panel voids the recording.
	l.leave(clipNow)
	if l.rec.on || l.g.suspended {
		t.Error("still recording, hidden")
	}
}
