package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"

	"gocast/internal/keepawake"
	"gocast/internal/settings"
)

// withSystemApps adds Calendar and Chess, of /System/Applications, to the
// search panel's apps, named in Chinese with zh; with more, Maps and
// Photos too.
func withSystemApps(l *launcher, zh, more bool) {
	apps := []mygo.InstalledApp{
		{Name: "Calendar", ID: "com.apple.iCal", Path: "/System/Applications/Calendar.app"},
		{Name: "Chess", ID: "com.apple.Chess", Path: "/System/Applications/Chess.app"},
	}
	if more {
		apps = append(apps,
			mygo.InstalledApp{Name: "Maps", ID: "com.apple.Maps", Path: "/System/Applications/Maps.app"},
			mygo.InstalledApp{Name: "Photos", ID: "com.apple.Photos", Path: "/System/Applications/Photos.app"})
	}
	cn := map[string]string{"Calendar": "日历", "Chess": "国际象棋", "Maps": "地图", "Photos": "照片"}
	for _, a := range apps {
		if zh {
			a.Name = cn[a.Name]
		}
		l.apps = append(l.apps, a)
		l.alts = append(l.alts, nil)
		l.places = append(l.places, "")
	}
	l.rebuild()
}

// found reports whether typing q finds the item with the ID.
func found(l *launcher, q, id string) bool {
	typeQuery(l, q)
	return slices.Contains(rowIDs(l), id)
}

// An item hidden is not found by typing, nor suggested, at once; shown
// again, it is back at once, as the next key typed.
func TestSearchLeavesOutHidden(t *testing.T) {
	l, _, _ := hotkeyPanel(t, "en")
	g := l.g
	const safari = "app:com.apple.Safari"
	typeQuery(l, "")
	if !slices.Contains(rowIDs(l), safari) {
		t.Fatalf("not suggested before: %q", shown(l))
	}
	g.setSearchHidden(safari, settings.GroupOtherApps, true)
	if found(l, "saf", safari) || found(l, "safari", safari) {
		t.Errorf("Safari hidden, found: %q", shown(l))
	}
	typeQuery(l, "")
	if slices.Contains(rowIDs(l), safari) {
		t.Errorf("Safari hidden, suggested: %q", shown(l))
	}
	if !slices.Contains(rowIDs(l), "app:com.apple.finder") {
		t.Errorf("the next suggestion did not come up: %q", shown(l))
	}
	g.setSearchHidden(safari, settings.GroupOtherApps, false)
	if !found(l, "saf", safari) {
		t.Errorf("Safari shown again, not found: %q", shown(l))
	}
	// Kept in settings.json.
	if s, err := settings.Load(g.settingsPath()); err != nil || len(s.HiddenItems) != 0 {
		t.Errorf("saved: %v, %v", s.HiddenItems, err)
	}
}

// System Apps hidden whole, Calendar shown alone: only Calendar of them
// is found; the group shown again, all but Chess (hidden before) are,
// Calendar too (design.md 4.4).
func TestSearchHiddenGroup(t *testing.T) {
	l, _, _ := hotkeyPanel(t, "en")
	withSystemApps(l, false, false)
	g := l.g
	const (
		cal   = "app:com.apple.iCal"
		chess = "app:com.apple.Chess"
		notes = "app:com.apple.Notes"
		term  = "app:com.apple.Terminal" // in Utilities
	)
	g.setSearchHidden(chess, settings.GroupSystemApps, true)
	g.setGroupHidden(settings.GroupSystemApps, true)
	g.setSearchHidden(cal, settings.GroupSystemApps, false)
	for q, id := range map[string]string{"notes": notes, "terminal": term, "chess": chess} {
		if found(l, q, id) {
			t.Errorf("group off: %s found", id)
		}
	}
	if !found(l, "calendar", cal) || !found(l, "safari", "app:com.apple.Safari") {
		t.Errorf("group off: Calendar or Safari not found")
	}
	typeQuery(l, "")
	if ids := rowIDs(l); slices.Contains(ids, notes) || slices.Contains(ids, term) {
		t.Errorf("group off: suggested %q", ids)
	}

	g.setGroupHidden(settings.GroupSystemApps, false)
	for q, id := range map[string]string{"notes": notes, "terminal": term, "calendar": cal} {
		if !found(l, q, id) {
			t.Errorf("group on: %s not found", id)
		}
	}
	if found(l, "chess", chess) {
		t.Error("group on: Chess found")
	}
}

// Hidden items keep their hotkeys: an app's, the floating terminal's,
// registered still, and run as before.
func TestHiddenKeepsHotkeys(t *testing.T) {
	l, _, f := hotkeyPanel(t, "en")
	g := l.g
	term := settings.Hotkey{App: "com.apple.Terminal"}
	g.setSearchHidden("app:com.apple.Terminal", settings.GroupSystemApps, true)
	g.setSearchHidden(termItemID, settings.GroupGocast, true)
	g.setGroupHidden(settings.GroupSystemApps, true)
	if !f.on["Alt+Cmd+T"] || !f.on["Ctrl+`"] {
		t.Errorf("registered: %v", f.on)
	}
	if st, ok := g.hotkeyStatus(term); !ok || st != hotkeyOn {
		t.Errorf("Terminal's hotkey: %v, %v", st, ok)
	}
	// Set while hidden: registered too.
	if err := g.setHotkey(settings.Hotkey{App: "com.apple.Notes"}, "Ctrl+Alt+N"); err != nil || !f.on["Ctrl+Alt+N"] {
		t.Errorf("Notes' hotkey set while hidden: %v", err)
	}
}

// Keep Awake's hotkey starts it until stopped, and stops it whatever runs;
// a length's starts it for that long, in place of what runs (design.md
// 4.4).
func TestAwakeHotkeys(t *testing.T) {
	l, _, fk := awakePanel(t, "en")
	g := l.g
	toggle := settings.Hotkey{Awake: settings.AwakeToggle}
	hour := settings.Hotkey{Awake: "60"}
	if err := g.setHotkey(toggle, "Ctrl+Alt+K"); err != nil {
		t.Fatal(err)
	}
	if err := g.setHotkey(hour, "Ctrl+Alt+H"); err != nil {
		t.Fatal(err)
	}
	// Hidden in the search: the hotkey works as before.
	g.setSearchHidden(awakeToggleID, settings.GroupSystem, true)
	press := func(h settings.Hotkey) { g.hotkeyFunc(h)() }

	press(toggle)
	if s := g.awake.State(); s.Kind != keepawake.Forever || len(fk.as.held) != 1 {
		t.Fatalf("toggle: %v, held %v", s.Kind, fk.as.held)
	}
	press(toggle)
	if g.awakeActive() || len(fk.as.held) != 0 {
		t.Fatalf("toggle again: still on")
	}
	press(hour)
	if s := g.awake.State(); s.Kind != keepawake.For || s.Deadline.Sub(*fk.now) != time.Hour {
		t.Fatalf("1 hour: %v until %v", s.Kind, s.Deadline)
	}
	fk.advance(g, 10*time.Minute)
	press(hour) // again: from now
	if s := g.awake.State(); s.Deadline.Sub(*fk.now) != time.Hour || len(fk.as.held) != 1 {
		t.Errorf("1 hour again: until %v, held %v", s.Deadline, fk.as.held)
	}
	press(toggle) // stops a length too
	if g.awakeActive() {
		t.Error("toggle did not stop the length")
	}
	if l.shown && l.notice != "" {
		t.Errorf("a hotkey said %q", l.notice)
	}
}
