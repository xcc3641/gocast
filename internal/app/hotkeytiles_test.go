package app

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
	"gocast/locales"
)

// The search panel's own shortcut has a tile, and a row only as it is
// searched for; a group counts the rows it has.
func TestHotkeyTilesRows(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	if slices.Contains(lineIDs(p), "own:1") {
		t.Error("the search panel's shortcut is in the list")
	}
	if n, _ := p.groupCounts(settings.GroupGocast); n != len(ownShortcuts)+5 {
		t.Errorf("Gocast's rows: %d, want %d", n, len(ownShortcuts)+5)
	}
	p.hk.filter.Set(hkFilterSet)
	p.filterHotkeys(true)
	if ids := shownIDs(p); slices.Contains(ids, "own:1") || !slices.Contains(ids, "own:2") {
		t.Errorf("with a shortcut: %q", ids)
	}
	p.hk.filter.Set(hkFilterAll)
	p.filterHotkeys(true)
	tt.Frame()
	tt.Type("open search")
	tt.Frame()
	if ids := shownIDs(p); !slices.Contains(ids, "own:1") {
		t.Errorf("searched for: %q", ids)
	}
}

// A click on a tile records, as its row in the list does; what is wrong
// shows under the tiles alone.
func TestHotkeyTilesRecording(t *testing.T) {
	// ⌘Space is free, whatever the Mac this runs on has it for.
	entry := filepath.Join(t.TempDir(), "spotlight.json")
	if err := os.WriteFile(entry, []byte(`{"enabled":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCAST_SPOTLIGHT_ENTRY", entry)
	p, tt, f := hotkeyPrefs(t, "en")
	tile := func(row int) ui.AccessInfo {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleButton, shortcutLabel(row)+hotkeySpoken(p.rowAccel(&hkRow{own: row})))
		if !ok {
			t.Fatalf("no tile %d", row)
		}
		return a
	}
	terminal := settings.Hotkey{App: "com.apple.Terminal"}

	if got := tile(1).Name; got != "Open search panel, shortcut Command Space" {
		t.Errorf("the tile reads %q", got)
	}
	tt.ClickAt(tile(1).Bounds.Center())
	tt.Frame()
	if p.hk.rec.id != "own:1" || !p.hk.rec.tile || !p.g.suspended || !has(tt, locales.ShortcutRecordingHint()) {
		t.Fatalf("a click: %+v, %q", p.hk.rec, tt.Texts())
	}
	tt.Key(ui.Alt|ui.Cmd, ui.KeyT) // Terminal's
	tt.Advance(time.Second)
	why, ok := tt.Find(locales.ShortcutUsedFor("Terminal"))
	if !ok || !p.hk.rec.movable {
		t.Fatalf("⌥⌘T: %+v, %q", p.hk.rec, tt.Texts())
	}
	search := p.hk.search.Bounds()
	if why.Y < hkTileHeight+pageTop || why.Y+why.H > search.Y {
		t.Errorf("why is at %v, the search field at %v", why, search)
	}
	click(t, tt, locales.HotkeysUseHere())
	if p.isRecording() || p.g.launcherKey != "Alt+Cmd+T" || p.g.settings.Hotkey(terminal) != "" || !f.on["Alt+Cmd+T"] {
		t.Fatalf("Use Here: %q, %q", p.g.launcherKey, p.g.settings.Hotkey(terminal))
	}

	// Another's: reset from the tile's corner, by the keyboard too.
	tt.MoveTo(tile(1).Bounds.Center())
	tt.Frame()
	if err := tt.Focus(tile(1).Name); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused(locales.ShortcutReset()) {
		t.Fatal("Tab does not reach Reset to Default")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if p.g.launcherKey != settings.DefaultLauncherShortcut {
		t.Errorf("reset: %q", p.g.launcherKey)
	}

	// The terminal's tile and row are one; neither says what the other's
	// place does.
	tt.ClickAt(tile(2).Bounds.Center())
	tt.Advance(time.Second)
	tt.Key(ui.Shift, ui.KeyS)
	tt.Advance(time.Second)
	if n := countText(tt, locales.HotkeyNeedsModifier()); n != 1 || p.rowHeight(p.hkRowByID("own:2")) != hkRowHeight {
		t.Errorf("from the tile: said %d times, its row %v high", n, p.rowHeight(p.hkRowByID("own:2")))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if p.isRecording() || p.g.suspended || p.g.terminalKey != settings.DefaultTerminalShortcut {
		t.Error("Escape did not cancel")
	}
	p.startRecording(rowIndex(t, p, "own:2"))
	tt.Advance(time.Second)
	tt.Key(ui.Shift, ui.KeyS)
	tt.Advance(time.Second)
	if n := countText(tt, locales.HotkeyNeedsModifier()); n != 1 || p.tilesProblem().text != "" || p.rowHeight(p.hkRowByID("own:2")) == hkRowHeight {
		t.Errorf("from the row: said %d times", n)
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyJ)
	tt.Frame()
	if got := tile(2).Name; p.g.terminalKey != "Ctrl+Alt+J" || got != "Show or hide floating terminal, shortcut Control Option J" {
		t.Errorf("set in the row: %q, the tile reads %q", p.g.terminalKey, got)
	}
}

// The place clicked alone records, the tile or the row in the list: the
// other shows the shortcut as it is, and a click there records there.
func TestHotkeyTilesRecordOnePlace(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	r := p.hkRowByID("own:2")
	recording := r.name + listSep() + locales.HotkeysRecordingSpoken()
	list := func() string { return p.hotkeyRowLabel(rowIndex(t, p, "own:2")) }
	tile := func() ui.AccessInfo {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && strings.HasPrefix(a.Name, r.name) {
				return a
			}
		}
		t.Fatal("no tile")
		return ui.AccessInfo{}
	}
	rest := list()

	tt.ClickAt(tile().Bounds.Center())
	tt.Advance(time.Second)
	if n := countText(tt, locales.ShortcutRecording()); n != 1 || tile().Name != recording || list() != rest {
		t.Fatalf("the tile clicked: %d record, the tile %q, the row %q", n, tile().Name, list())
	}

	// Its recorder in the list.
	b := p.hk.boxes["own:2"].Bounds()
	tt.ClickAt(ui.Point{X: b.X + b.W - hkRowPad - hkSwitchW - hkSwitchGap - hkRecWidth/2, Y: b.Y + hkRowHeight/2})
	tt.Advance(time.Second)
	if n := countText(tt, locales.ShortcutRecording()); n != 1 || !p.g.suspended || tile().Name == recording || list() != recording {
		t.Fatalf("the row clicked: %d record, the tile %q, the row %q", n, tile().Name, list())
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyJ)
	tt.Advance(time.Second)
	if p.isRecording() || p.g.terminalKey != "Ctrl+Alt+J" || !strings.HasSuffix(tile().Name, hotkeySpoken("Ctrl+Alt+J")) || !strings.HasSuffix(list(), hotkeySpoken("Ctrl+Alt+J")) {
		t.Errorf("recorded %q: the tile %q, the row %q", p.g.terminalKey, tile().Name, list())
	}
}

// The list is as high as its rows as one grows to record, and as it is
// done: it does not scroll in itself, with a bar over the switches.
func TestHotkeysListHeight(t *testing.T) {
	for _, still := range []bool{false, true} {
		p, tt, _ := hotkeyPrefs(t, "en")
		tt.SetPreferences(ui.Preferences{ReduceMotion: still})
		tt.Advance(time.Second)
		fits := func(what string) {
			t.Helper()
			for range 12 {
				tt.Advance(16 * time.Millisecond)
				if list, rows := p.hk.list.Bounds().H, p.hk.list.ContentHeight(); max(list-rows, rows-list) > 0.1 {
					t.Fatalf("%s, less motion %v: the list is %v high, its rows %v", what, still, list, rows)
				}
			}
		}
		fits("at rest")
		p.startRecording(rowIndex(t, p, "own:3"))
		fits("recording")
		p.startRecording(rowIndex(t, p, "own:2"))
		fits("recording another")
		tt.Key(0, ui.KeyEscape)
		fits("canceled")
	}
}

// As the page opens, no row is chosen, and Return does nothing; Down
// chooses the first, as typing does the first found, and Tab to the list,
// where the focus shows.
func TestHotkeysNoneChosen(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	chosen := func(what string, want int) {
		t.Helper()
		tt.Frame()
		key := ""
		if want >= 0 {
			key = p.lineKey(want)
		}
		if p.hk.chosen != want || p.hk.sel.Peek() != key {
			t.Errorf("%s: line %d, %q", what, p.hk.chosen, p.hk.sel.Peek())
		}
	}
	again := func() {
		p.goTo(pageAbout)
		tt.Frame()
		p.goTo(pageShortcuts)
		tt.Advance(time.Second)
	}
	chosen("opened", -1)
	tt.Key(0, ui.KeyEnter)
	if chosen("Return", -1); p.isRecording() {
		t.Error("Return records")
	}
	tt.Key(0, ui.KeyDown)
	chosen("Down", 0)
	tt.Key(0, ui.KeyDown)
	chosen("Down again", 1)
	again()
	chosen("opened again", -1)
	tt.Type("Safari")
	chosen("typing", 0)
	again()
	tt.Key(0, ui.KeyTab) // the filter
	tt.Key(0, ui.KeyTab)
	chosen("Tab to the list", 0)
}

func countText(tt *ui.Tester, s string) int {
	n := 0
	for _, x := range tt.Texts() {
		if x == s {
			n++
		}
	}
	return n
}

// manyApps puts n more apps in the list.
func manyApps(p *prefsWindow, n int) {
	l := p.g.launcher
	for i := range n {
		l.apps = append(l.apps, mygo.InstalledApp{Name: fmt.Sprintf("App %03d", i), ID: fmt.Sprintf("com.example.app%d", i), Path: fmt.Sprintf("/Applications/App%d.app", i)})
		l.alts = append(l.alts, nil)
		l.places = append(l.places, "")
	}
	p.enterShortcuts()
}

// The page scrolls as a whole, the search field staying at the top; only
// the rows about what shows are made; the line chosen stays in view.
func TestHotkeysScroll(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	manyApps(p, 400)
	tt.Advance(time.Second)
	s := p.scrollOf(pageShortcuts)
	field := func() float32 { return p.hk.search.Bounds().Center().Y }
	at := field()
	if s.Y() != 0 || at < 190 {
		t.Fatalf("opened scrolled to %v, the field at %v", s.Y(), at)
	}
	made := 0
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "App ") && len(x) == len("App 000") {
			made++
		}
	}
	if made > 20 {
		t.Errorf("%d rows made out of sight", made)
	}

	tt.Scroll(ui.Point{X: 500, Y: 400}, 0, 60)
	tt.Advance(time.Second)
	if got := field(); got != at-60 || p.stuck() {
		t.Errorf("scrolled by 60: the field at %v, was %v", got, at)
	}
	const stays = hkStuck + hkSearchHeight/2
	tt.Scroll(ui.Point{X: 500, Y: 400}, 0, 3000)
	tt.Advance(time.Second)
	if got := field(); got != stays || !p.stuck() {
		t.Errorf("scrolled far: the field at %v, want %v", got, stays)
	}
	made = 0
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "App ") && len(x) == len("App 000") {
			made++
		}
	}
	if made == 0 || made > 80 {
		t.Errorf("%d rows made in the middle", made)
	}

	// A click on a row at the edge scrolls nothing.
	y := s.Y()
	tt.ClickAt(ui.Point{X: 400, Y: prefsHeight - 4})
	tt.Advance(time.Second)
	if s.Y() != y {
		t.Errorf("a click scrolled from %v to %v", y, s.Y())
	}

	// Searching keeps the field there, the list from its start, whatever
	// is left of it.
	p.hk.search.Focus()
	tt.Frame()
	tt.Type("Safari")
	tt.Advance(time.Second)
	if got := field(); got != stays {
		t.Errorf("searching: the field at %v, want %v", got, stays)
	}
	if r, ok := tt.Find("Safari"); !ok || r.Y > 200 {
		t.Errorf("the row found is at %v, %v", r, ok)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Advance(time.Second)

	// Down and up, from the field and in the list, by one and by many.
	visible := func(what string) {
		t.Helper()
		tt.Advance(time.Second)
		i := p.hk.chosen
		at, sure := p.lineAt(i)
		top := at - s.Y()
		if !sure || top < hkListTop || top+p.lineHeight(i) > prefsHeight {
			t.Errorf("%s: line %d is at %v", what, i, top)
		}
		if r := p.hkRowAt(i); r != nil {
			if b, ok := tt.Find(r.name); !ok || b.Y < top || b.Y+b.H > top+p.lineHeight(i) {
				t.Errorf("%s: %s is at %v (%v), its line at %v", what, r.name, b, ok, top)
			}
		}
	}
	for range 30 {
		tt.Key(0, ui.KeyDown)
		tt.Frame()
	}
	visible("down")
	tt.Key(0, ui.KeyTab) // the filter
	tt.Key(0, ui.KeyTab)
	tt.Advance(time.Second)
	visible("the list focused")
	tt.Key(0, ui.KeyDown)
	visible("down in the list")
	tt.Key(0, ui.KeyEnd)
	if p.hk.chosen != len(p.hk.lines)-1 {
		t.Errorf("End: line %d of %d", p.hk.chosen, len(p.hk.lines))
	}
	visible("the end")
	tt.Key(0, ui.KeyPageUp)
	visible("a page up")
	tt.Key(0, ui.KeyHome)
	visible("home")
	if p.hk.chosen != 0 {
		t.Errorf("Home: line %d", p.hk.chosen)
	}

	// Recording goes on with its row scrolled away.
	p.startRecording(rowIndex(t, p, "app:com.example.app3"))
	tt.Advance(time.Second)
	visible("recording")
	tt.Scroll(ui.Point{X: 500, Y: 400}, 0, 5000)
	tt.Advance(time.Second)
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyJ)
	tt.Frame()
	if got := p.g.settings.Hotkey(settings.Hotkey{App: "com.example.app3"}); got != "Ctrl+Alt+J" || p.isRecording() {
		t.Errorf("recorded out of sight: %q", got)
	}

	// Opened again, from the top.
	p.goTo(pageAbout)
	tt.Frame()
	p.goTo(pageShortcuts)
	tt.Advance(time.Second)
	if s.Y() != 0 || field() != at || !tt.Focused(locales.HotkeysSearch()) {
		t.Errorf("opened again: scrolled to %v, the field at %v", s.Y(), field())
	}
}

// A row asked for from elsewhere shows in the middle, pointed out for a
// while, its group expanded and nothing filtered out.
func TestHotkeysReveal(t *testing.T) {
	for _, from := range []string{pageAbout, pageShortcuts} {
		for _, still := range []bool{false, true} {
			p, tt, _ := hotkeyPrefs(t, "en")
			tt.SetPreferences(ui.Preferences{ReduceMotion: still})
			manyApps(p, 60)
			p.g.settings.SetCollapsed(settings.GroupOtherApps, true)
			p.goTo(from)
			tt.Advance(time.Second)
			p.hk.filter.Set(hkFilterHidden)
			p.goTo(pageShortcuts)
			p.revealRow("app:com.example.app30")
			tt.Advance(50 * time.Millisecond)
			tt.Advance(50 * time.Millisecond)
			r, ok := tt.Find("App 030")
			if mid := r.Center().Y; !ok || mid < 300 || mid > 420 {
				t.Fatalf("from %s: the row is at %v, %v", from, r, ok)
			}
			if p.hk.flash == "" || p.hk.glow.Peek() != 1 || p.g.settings.Collapsed(settings.GroupOtherApps) {
				t.Errorf("from %s: glows %v", from, p.hk.glow.Peek())
			}
			tt.Advance(1150 * time.Millisecond)
			if glow := p.hk.glow.Peek(); still && glow != 1 || !still && (glow <= 0 || glow >= 1) {
				t.Errorf("from %s, less motion %v: glows %v on its way", from, still, glow)
			}
			tt.Advance(time.Second)
			if p.hk.glow.Peek() != 0 {
				t.Errorf("from %s: glows %v after", from, p.hk.glow.Peek())
			}
			p.revealRow("own:1")
			tt.Advance(100 * time.Millisecond)
			if p.scrollOf(pageShortcuts).Y() != 0 || p.hk.flash != "own:1" {
				t.Errorf("the search panel's: scrolled to %v", p.scrollOf(pageShortcuts).Y())
			}
		}
	}
}

// What a row says of a shortcut that does not work as set: read out, and
// dismissed by its ×, by the keyboard too.
func TestHotkeyNotes(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	given := map[string]bool{"own:3": true, "note:" + settings.NoteItems[0]: true}
	p.hk.notes = func(r *hkRow) hkNote {
		switch {
		case given[r.id]:
			return hkNote{text: "given", spoken: "given", dismiss: true}
		case r.id == "own:2":
			return hkNote{text: "taken", tip: "why", spoken: "taken here", warn: true}
		}
		return hkNote{}
	}
	p.hk.dismiss = func(r *hkRow) { delete(given, r.id) }
	p.changed()
	tt.Advance(time.Second)
	want := "Show or hide floating terminal, shortcut Control Backtick, taken here"
	if got := p.rowLabel(p.hkRowByID("own:2")); !strings.HasSuffix(got, ", taken here") || strings.Contains(got, "Gocast") {
		t.Errorf("the row reads %q, want %q", got, want)
	}
	if n := countText(tt, "taken"); n != 2 { // the tile's and the row's
		t.Errorf("taken shows %d times", n)
	}
	if n := countText(tt, "given"); n != 3 {
		t.Errorf("given shows %d times", n)
	}
	x, ok := tt.AccessByRole(ui.RoleButton, dismissLabel())
	if !ok {
		t.Fatal("no ×")
	}
	tt.ClickAt(x.Bounds.Center())
	tt.Advance(time.Second)
	if given["own:3"] {
		t.Error("the tile's × did not dismiss it")
	}
	// The row's, from the list, by Tab.
	p.hk.search.Focus()
	tt.Frame()
	for range 20 {
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if tt.Focused(dismissLabel()) {
			tt.Key(0, ui.KeyEnter)
			tt.Frame()
			break
		}
	}
	if len(given) != 0 {
		t.Error("Tab and Return did not dismiss the row's")
	}
}
