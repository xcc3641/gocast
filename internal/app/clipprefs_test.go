package app

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/clipboard"
	"gocast/locales"
)

// clipPrefs are Settings open at Clipboard, with the apps named, ID "x."
// and the name, ignored and installed, after one that is not installed.
func clipPrefs(t *testing.T, locale string, names ...string) (*prefsWindow, *ui.Tester) {
	t.Helper()
	p, tt, _ := hotkeyPrefs(t, locale)
	l, ids := p.g.launcher, []string{"x.gone"}
	for _, name := range names {
		l.apps = append(l.apps, mygo.InstalledApp{Name: name, ID: "x." + name, Path: "/Applications/" + name + ".app"})
		l.alts, l.places = append(l.alts, nil), append(l.places, "")
		ids = append(ids, "x."+name)
	}
	l.loaded = true
	p.g.clip.setIgnoredApps(ids)
	p.goTo(pageClipboard)
	tt.Advance(time.Second)
	return p, tt
}

func clipTile(t *testing.T, tt *ui.Tester, name string) ui.Rect {
	t.Helper()
	a, ok := tt.AccessByRole(ui.RoleListItem, name)
	if !ok {
		t.Fatalf("no tile of %s", name)
	}
	return a.Bounds
}

// How long items are kept is chosen in a menu of the system's.
func TestClipRetentionMenu(t *testing.T) {
	p, tt := clipPrefs(t, "en")
	tt.SetSystemMenus(true)
	b, ok := tt.AccessByRole(ui.RolePopUpButton, locales.ClipRetention())
	if !ok || b.Value != locales.ClipRetentionMonth() {
		t.Fatalf("the button: %+v, %v", b, ok)
	}
	tt.ClickAt(b.Bounds.Center())
	tt.Frame()
	if tt.SystemMenu() == nil || len(tt.Menu()) != len(clipboard.Retentions) {
		t.Fatalf("the menu: %q", tt.Menu())
	}
	for i, it := range tt.SystemMenu().Items {
		if it.Checked != (clipboard.Retentions[i] == clipboard.RetainMonth) {
			t.Errorf("%s checked: %v", it.Label, it.Checked)
		}
	}
	if err := tt.ChooseMenuItem(locales.ClipRetentionWeek()); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	b, _ = tt.AccessByRole(ui.RolePopUpButton, locales.ClipRetention())
	if p.g.clip.retention() != clipboard.RetainWeek || b.Value != locales.ClipRetentionWeek() || !has(tt, locales.ClipRetentionWeek()) {
		t.Errorf("chosen: %v, the button says %q", p.g.clip.retention(), b.Value)
	}
}

// The ignored apps stand five in a row, the tile adding to them last.
func TestClipTilesWrap(t *testing.T) {
	var names []string
	for i := range 6 {
		names = append(names, fmt.Sprintf("App %d", i))
	}
	_, tt := clipPrefs(t, "en", names...)
	first, fifth, sixth := clipTile(t, tt, names[0]), clipTile(t, tt, names[4]), clipTile(t, tt, names[5])
	if first.Y != fifth.Y || first.H != clipTileHeight || sixth.X != first.X || sixth.Y <= first.Y+first.H {
		t.Errorf("the 1st is at %v, the 5th at %v, the 6th at %v", first, fifth, sixth)
	}
	add, ok := tt.AccessByRole(ui.RoleButton, locales.ClipAddApp())
	if !ok || add.Bounds.Y != sixth.Y || add.Bounds.X <= sixth.X {
		t.Errorf("the tile adding is at %v, %v", add.Bounds, ok)
	}
	if got, want := fifth.X+fifth.W, first.X+pageWidth; got < want-1 || got > want+1 {
		t.Errorf("a row ends at %v, want %v", got, want)
	}
}

// An app is removed by its tile's ×, or by ⌫; those not installed stay.
func TestClipTilesRemove(t *testing.T) {
	p, tt := clipPrefs(t, "en", "A", "B", "C", "D")
	check := func(what string, want ...string) {
		t.Helper()
		tt.Frame()
		if got := p.g.clip.ignoredApps(); !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	// A click on a tile removes nothing; one on its × does.
	a := clipTile(t, tt, "A")
	tt.MoveTo(a.Center())
	tt.ClickAt(a.Center())
	check("a click", "x.gone", "x.A", "x.B", "x.C", "x.D")
	tt.ClickAt(ui.Point{X: a.X + a.W - 6 - 9, Y: a.Y + 6 + 9})
	check("the ×", "x.gone", "x.B", "x.C", "x.D")

	// ⌫, the focus going on to the next tile, at the end to the one before.
	if err := tt.Focus("C"); err != nil {
		t.Fatal(err)
	}
	tt.Key(0, ui.KeyBackspace)
	check("⌫", "x.gone", "x.B", "x.D")
	if !tt.Focused("D") {
		t.Error("the focus did not go on to D")
	}
	tt.Key(0, ui.KeyBackspace)
	check("⌫ at the end", "x.gone", "x.B")
	if !tt.Focused("B") {
		t.Error("the focus did not go back to B")
	}
	// The ×, by the keyboard; then there is the tile adding.
	tt.Key(0, ui.KeyTab)
	tt.Frame()
	if !tt.Focused(locales.ClipRemoveApp()) {
		t.Fatal("Tab does not reach the ×")
	}
	tt.Key(0, ui.KeyEnter)
	check("the × by Return", "x.gone")
	if !tt.Focused(locales.ClipAddApp()) {
		t.Error("the focus did not go to the tile adding")
	}
	tt.Key(0, ui.KeyBackspace)
	check("⌫ on the tile adding", "x.gone")
}

// The Clipboard page shows that the search panel's banner turned pasting on
// Return off, since the page was last on screen.
func TestClipPasteTurnedOffElsewhere(t *testing.T) {
	p, tt := clipPrefs(t, "en")
	paste := func() ui.AccessInfo {
		a, ok := tt.AccessByRole(ui.RoleSwitch, locales.ClipPasteOnEnter())
		if !ok {
			t.Fatal("no switch")
		}
		return a
	}
	before := paste()
	p.goTo(pageGeneral)
	p.g.clip.setPasteOnReturn(false)
	p.goTo(pageClipboard)
	tt.Advance(time.Second)
	if after := paste(); before.Checked == after.Checked {
		t.Errorf("the switch is as before: %v", after.Checked)
	}
}
