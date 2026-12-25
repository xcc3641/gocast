package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
	"gocast/locales"
)

// hotkeyPrefs is Settings on its Shortcuts page, over the search panel of
// hotkeyPanel (Terminal's hotkey ⌥⌘T), drawn by a tester.
func hotkeyPrefs(t *testing.T, locale string) (*prefsWindow, *ui.Tester, *fakeShortcuts) {
	t.Helper()
	l, _, f := hotkeyPanel(t, locale)
	g := l.g
	p := makePrefs(g)
	g.prefs = p
	p.enterShortcuts()
	tt := ui.NewTester(p.view, prefsWidth, prefsHeight)
	tt.Frame()
	return p, tt, f
}

// shownIDs are the IDs of the rows the list shows, without the groups'
// titles.
func shownIDs(p *prefsWindow) []string {
	var ids []string
	for _, ln := range p.hk.lines {
		if ln.row >= 0 {
			ids = append(ids, p.hk.rows[ln.row].id)
		}
	}
	return ids
}

// lineIDs are the lines the list shows: the rows' IDs, "[group]" for a
// group's title.
func lineIDs(p *prefsWindow) []string {
	var ids []string
	for _, ln := range p.hk.lines {
		if ln.row < 0 {
			ids = append(ids, "["+ln.group+"]")
			continue
		}
		ids = append(ids, p.hk.rows[ln.row].id)
	}
	return ids
}

// rowIndex is the line where the row with the ID shows, failing if it
// does not.
func rowIndex(t *testing.T, p *prefsWindow, id string) int {
	t.Helper()
	i := slices.Index(lineIDs(p), id)
	if i < 0 {
		t.Fatalf("no row %s in %q", id, lineIDs(p))
	}
	return i
}

func TestHotkeyPrefsRecording(t *testing.T) {
	p, tt, f := hotkeyPrefs(t, "en")
	safari := settings.Hotkey{App: "com.apple.Safari"}
	terminal := settings.Hotkey{App: "com.apple.Terminal"}
	record := func(id string) {
		t.Helper()
		p.startRecording(rowIndex(t, p, id))
		tt.Frame()
		tt.Frame()
		if !p.isRecording() || !p.g.suspended {
			t.Fatalf("not recording %s", id)
		}
	}

	// Return on the row chosen, from the search field, records it.
	p.chooseLine(rowIndex(t, p, "app:com.apple.Safari"))
	tt.Frame()
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.hk.rec.id != "app:com.apple.Safari" || !has(tt, locales.ShortcutRecordingHint()) || !has(tt, locales.ShortcutRecording()) {
		t.Fatalf("Return: recording %q, %q", p.hk.rec.id, tt.Texts())
	}
	if f.on["Cmd+Space"] || f.on["Alt+Cmd+T"] {
		t.Error("the global shortcuts are on while recording")
	}

	// Shift and a key alone: why, recording on.
	tt.Key(ui.Shift, ui.KeyS)
	tt.Frame()
	if p.hk.rec.problem != locales.HotkeyNeedsModifier() || !has(tt, locales.HotkeyNeedsModifier()) {
		t.Errorf("Shift-S: %q", p.hk.rec.problem)
	}

	// Gocast's own: refused, no Use Here.
	tt.Key(ui.Ctrl|ui.Cmd, ui.KeyV)
	tt.Frame()
	if want := locales.HotkeysUsedByGocast(locales.ShortcutClipboard()); p.hk.rec.problem != want || p.hk.rec.movable || has(tt, locales.HotkeysUseHere()) {
		t.Errorf("⌃⌘V: %q, movable %v", p.hk.rec.problem, p.hk.rec.movable)
	}

	// Another app's: Use Here, which Return presses.
	tt.Key(ui.Alt|ui.Cmd, ui.KeyT)
	tt.Frame()
	if want := locales.ShortcutUsedFor("Terminal"); p.hk.rec.problem != want || !p.hk.rec.movable || !has(tt, locales.HotkeysUseHere()) {
		t.Fatalf("⌥⌘T: %q, movable %v, %q", p.hk.rec.problem, p.hk.rec.movable, tt.Texts())
	}
	label := p.lineLabel(p.hk.lines[rowIndex(t, p, "app:com.apple.Safari")])
	if _, ok := tt.AccessNamed(label); !ok || !strings.Contains(label, "Terminal") {
		t.Errorf("label in conflict: %q, read %v", label, ok)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.isRecording() || p.g.suspended {
		t.Fatal("still recording after Use Here")
	}
	if p.g.settings.Hotkey(safari) != "Alt+Cmd+T" || p.g.settings.Hotkey(terminal) != "" || !f.on["Alt+Cmd+T"] || !f.on["Cmd+Space"] {
		t.Errorf("after Use Here: Safari %q, Terminal %q, %v", p.g.settings.Hotkey(safari), p.g.settings.Hotkey(terminal), f.on)
	}

	// Refused by the system: the in-use line, recording on.
	record("app:com.apple.Notes")
	f.refuse["Alt+Cmd+N"] = true
	tt.Key(ui.Alt|ui.Cmd, ui.KeyN)
	tt.Frame()
	if p.hk.rec.problem != locales.HotkeyInUse() || !p.g.suspended {
		t.Errorf("in use: %q, suspended %v", p.hk.rec.problem, p.g.suspended)
	}

	// A valid one: saved at once, the shortcuts on again.
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyN)
	tt.Frame()
	if p.isRecording() || p.g.settings.Hotkey(settings.Hotkey{App: "com.apple.Notes"}) != "Ctrl+Alt+N" || !f.on["Ctrl+Alt+N"] {
		t.Errorf("saved: recording %v, %q", p.isRecording(), p.g.settings.Hotkey(settings.Hotkey{App: "com.apple.Notes"}))
	}

	// Escape cancels, the old one kept; F13 alone is one.
	record("preset:p")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if p.isRecording() || p.g.suspended || p.g.settings.Hotkey(settings.Hotkey{Preset: "p"}) != "" {
		t.Error("Escape did not cancel")
	}
	record("preset:p")
	tt.CodeDown(0, ui.CodeF13)
	tt.Frame()
	if got := p.g.settings.Hotkey(settings.Hotkey{Preset: "p"}); got != "F13" {
		t.Errorf("F13: %q", got)
	}

	// Down is a key that needs a modifier; a click on another row
	// cancels.
	record("app:com.apple.finder")
	tt.Key(0, ui.KeyDown)
	tt.Frame()
	if p.hk.rec.id != "app:com.apple.finder" || p.hk.rec.problem != locales.HotkeyNeedsModifier() {
		t.Errorf("Down while recording: %q %q", p.hk.rec.id, p.hk.rec.problem)
	}
	if err := tt.Click("Safari"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.isRecording() || p.g.suspended {
		t.Errorf("a click on another row: recording %q", p.hk.rec.id)
	}
	if r := p.hkRowAt(p.hk.chosen); r == nil || r.id != "app:com.apple.Safari" {
		t.Errorf("chosen after the click: %v", r)
	}

	// A click on a recorder records its row; on the clear button, clears.
	if err := tt.Click(locales.HotkeysSetShortcut()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !p.isRecording() {
		t.Error("a click on Set Shortcut does not record")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	p.chooseLine(rowIndex(t, p, "app:com.apple.Notes"))
	tt.Frame()
	if err := tt.Click(locales.HotkeysRemoveFor("Notes")); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if p.isRecording() || p.g.settings.Hotkey(settings.Hotkey{App: "com.apple.Notes"}) != "" {
		t.Errorf("clear: recording %v, %q", p.isRecording(), p.g.settings.Hotkey(settings.Hotkey{App: "com.apple.Notes"}))
	}
}

// Gocast's own rows: Reset to Default, and Use Here from an app.
func TestHotkeyPrefsOwnRows(t *testing.T) {
	p, tt, f := hotkeyPrefs(t, "en")
	p.startRecording(rowIndex(t, p, "own:2"))
	tt.Frame()
	tt.Key(ui.Alt|ui.Cmd, ui.KeyT) // Terminal's
	tt.Frame()
	if !p.hk.rec.movable {
		t.Fatalf("own row in conflict with an app: %q", p.hk.rec.problem)
	}
	p.useHere()
	tt.Frame()
	if p.g.terminalKey != "Alt+Cmd+T" || p.g.settings.Hotkey(settings.Hotkey{App: "com.apple.Terminal"}) != "" || p.isRecording() {
		t.Fatalf("after Use Here: %q, %q", p.g.terminalKey, p.g.settings.Hotkey(settings.Hotkey{App: "com.apple.Terminal"}))
	}
	if _, ok := tt.AccessNamed(locales.ShortcutReset()); !ok {
		t.Error("no Reset to Default")
	}
	p.clearRow(p.hkRowAt(rowIndex(t, p, "own:2")))
	if p.g.terminalKey != settings.DefaultTerminalShortcut || !f.on[settings.DefaultTerminalShortcut] {
		t.Errorf("reset: %q", p.g.terminalKey)
	}
}

// An app's name is stored with its hotkey, set or moved there, for when
// the app is gone: what its row, its label and a conflict call it then.
// Only a hotkey of an older build, with none stored, shows the bundle ID.
func TestHotkeyPrefsStoredNames(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	g, l := p.g, p.g.launcher
	chat := settings.Hotkey{App: "com.example.Chat"} // no Mac has it: never installed for real
	safari := settings.Hotkey{App: "com.apple.Safari"}
	l.apps = append(l.apps, mygo.InstalledApp{Name: "微信", ID: chat.App, Path: "/Applications/Chat.app"})
	l.alts = append(l.alts, nil)
	l.places = append(l.places, "")

	if err := g.setHotkey(chat, "Alt+Cmd+W"); err != nil {
		t.Fatal(err)
	}
	if got := g.settings.AppHotkeyName(chat.App); got != "微信" {
		t.Fatalf("name stored on set: %q", got)
	}
	// Use Here: the name goes with the hotkey.
	if err := g.moveHotkey(chat, safari); err != nil {
		t.Fatal(err)
	}
	if a, b := g.settings.AppHotkeyName(chat.App), g.settings.AppHotkeyName(safari.App); a != "" || b != "Safari" {
		t.Fatalf("names after the move: %q, %q", a, b)
	}
	if err := g.moveHotkey(safari, chat); err != nil {
		t.Fatal(err)
	}
	if a, b := g.settings.AppHotkeyName(chat.App), g.settings.AppHotkeyName(safari.App); a != "微信" || b != "" {
		t.Fatalf("names after moving back: %q, %q", a, b)
	}

	// The app uninstalled: its row, label and conflicts use the name.
	l.apps, l.alts, l.places = l.apps[:len(l.apps)-1], l.alts[:len(l.alts)-1], l.places[:len(l.places)-1]
	p.enterShortcuts()
	tt.Frame()
	i := rowIndex(t, p, "app:com.example.Chat")
	if r := p.hkRowAt(i); r == nil || !r.missing || r.name != "微信" {
		t.Fatalf("the row of the app gone: %+v", r)
	}
	if got, want := p.hotkeyRowLabel(i), "微信, App, can’t find this app, shortcut Option Command W"; got != want {
		t.Errorf("label %q, want %q", got, want)
	}
	tt.Type("微信")
	tt.Frame()
	if got := shownIDs(p); !slices.Equal(got, []string{"app:com.example.Chat"}) {
		t.Errorf("searching its name: %q", got)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	p.startRecording(rowIndex(t, p, "app:com.apple.Notes"))
	tt.Frame()
	tt.Frame()
	tt.Key(ui.Alt|ui.Cmd, ui.KeyW)
	tt.Frame()
	if want := locales.ShortcutUsedFor("微信"); p.hk.rec.problem != want {
		t.Errorf("conflict: %q, want %q", p.hk.rec.problem, want)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	// Removed: the name too, the map left out of settings.json.
	g.removeHotkey(chat)
	if g.settings.AppHotkeyName(chat.App) != "" || g.settings.AppHotkeyNames != nil {
		t.Errorf("name kept after removing: %v", g.settings.AppHotkeyNames)
	}

	// Set by an older build: no name, the bundle ID.
	g.settings.SetHotkey(chat, "Alt+Cmd+W")
	if got := g.hotkeyLabel(chat); got != chat.App {
		t.Errorf("label with no name stored: %q", got)
	}
	// Set again as it was, the app installed: now stored.
	g.settings.SetHotkey(safari, "Alt+Cmd+S")
	g.hotkeyStates[safari] = g.registerHotkey(safari)
	if err := g.setHotkey(safari, "Alt+Cmd+S"); err != nil || g.settings.AppHotkeyName(safari.App) != "Safari" {
		t.Errorf("set again: %v, %q", err, g.settings.AppHotkeyName(safari.App))
	}
}
