package app

import (
	"errors"
	"image"
	"slices"
	"testing"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/uninstall"
	"gocast/locales"
)

// uninstallFakes are what Uninstall… asked of the system in a test.
type uninstallFakes struct {
	moleCalls int
	asked     []string // the apps the alert asked about
	confirm   bool
	trashed   []string
	trashErr  error
}

// useFakeUninstall stands in for Mole (mo at mo listing list; "" for none),
// the alert and the Trash.
func useFakeUninstall(t *testing.T, mo string, list []uninstall.Entry) *uninstallFakes {
	t.Helper()
	f := &uninstallFakes{}
	oldMole, oldConfirm, oldTrash, oldDry := sysMole, sysConfirmTrashApp, sysTrash, moleDryRun
	t.Cleanup(func() { sysMole, sysConfirmTrashApp, sysTrash, moleDryRun = oldMole, oldConfirm, oldTrash, oldDry })
	sysMole = func() (string, []uninstall.Entry) { f.moleCalls++; return mo, list }
	sysConfirmTrashApp = func(name string) bool { f.asked = append(f.asked, name); return f.confirm }
	sysTrash = func(path string) error {
		if f.trashErr != nil {
			return f.trashErr
		}
		f.trashed = append(f.trashed, path)
		return nil
	}
	moleDryRun = func() bool { return false }
	return f
}

// uninstallPanel is a search panel with a floating terminal, shown, on
// the row of the app with the ID, which typing q finds.
func uninstallPanel(t *testing.T, q, id string) *launcher {
	t.Helper()
	l, _ := panelTester(t)
	l.g.term = &termPanel{g: l.g, active: -1}
	pick(t, l, q, id)
	return l
}

// pick shows the panel again, types q and chooses the row of id.
func pick(t *testing.T, l *launcher, q, id string) {
	t.Helper()
	l.enterSearch(clipNow)
	typeQuery(l, q)
	chooseRow(t, l, id)
}

// Uninstall… is an app's, the menu's very last, after Hide from Search,
// marked danger (a separator over it, in red); not for the system's apps
// nor Apple's (Safari in /Applications too), nor a preset (design.md
// 2.5c).
func TestUninstallMenuItem(t *testing.T) {
	useFakeUninstall(t, "", nil)
	l := uninstallPanel(t, "zed", "app:dev.zed.Zed")
	labels := menuLabels(l)
	n := len(labels)
	if n < 2 || labels[n-2] != locales.ActionHideFromSearch() || labels[n-1] != locales.ActionUninstall() {
		t.Fatalf("Zed: %q", labels)
	}
	for i, a := range l.actions() {
		if a.danger != (i == n-1) {
			t.Errorf("%q danger %v", a.label, a.danger)
		}
	}
	for q, id := range map[string]string{"safari": "app:com.apple.Safari", "notes": "app:com.apple.Notes",
		"finder": "app:com.apple.finder", "xcode": "app:com.apple.dt.Xcode", "pi": "preset:p"} {
		pick(t, l, q, id)
		if slices.Contains(menuLabels(l), locales.ActionUninstall()) {
			t.Errorf("%s: %q", id, menuLabels(l))
		}
	}
}

// Without Mole: the panel hides and the alert asks; canceled, nothing
// moves; confirmed, the app goes to the Trash and leaves the search.
func TestUninstallToTrash(t *testing.T) {
	f := useFakeUninstall(t, "", nil)
	l := uninstallPanel(t, "zed", "app:dev.zed.Zed")
	runAction(t, l, locales.ActionUninstall())
	if l.shown || !slices.Equal(f.asked, []string{"Zed"}) || len(f.trashed) != 0 {
		t.Fatalf("canceled: shown %v, asked %q, trashed %q", l.shown, f.asked, f.trashed)
	}
	if !found(l, "zed", "app:dev.zed.Zed") {
		t.Fatal("canceled, and Zed is gone")
	}

	f.confirm = true
	pick(t, l, "zed", "app:dev.zed.Zed")
	runAction(t, l, locales.ActionUninstall())
	if !slices.Equal(f.trashed, []string{"/Applications/Zed.app"}) {
		t.Fatalf("confirmed: trashed %q", f.trashed)
	}
	if found(l, "zed", "app:dev.zed.Zed") {
		t.Error("in the Trash, Zed is still found")
	}
	if len(l.g.term.tabs) != 0 || l.notice != "" {
		t.Errorf("a tab or a notice: %d tabs, %q", len(l.g.term.tabs), l.notice)
	}
}

// An app the Trash won't take (another user's, root's): the panel shows
// again saying so, for 6 seconds, and the app stays found.
func TestUninstallTrashFails(t *testing.T) {
	f := useFakeUninstall(t, "", nil)
	f.confirm = true
	f.trashErr = errors.New("permission denied")
	l := uninstallPanel(t, "zed", "app:dev.zed.Zed")
	runAction(t, l, locales.ActionUninstall())
	if !l.shown || l.notice != locales.UninstallTrashFailed("Zed") || l.noticeAct == nil || !l.noticeAct.warning || !l.noticeAct.long {
		t.Fatalf("notice %q (%+v), shown %v", l.notice, l.noticeAct, l.shown)
	}
	if !found(l, "zed", "app:dev.zed.Zed") {
		t.Error("not trashed, and Zed is gone")
	}
}

// With Mole listing the app: a new tab of the floating terminal runs mo
// uninstall with the name Mole has for it, titled after the app; nothing
// asks, nothing goes to the Trash. Mole not listing it: the Trash, as
// without Mole.
func TestUninstallWithMole(t *testing.T) {
	list := []uninstall.Entry{
		{Name: "Reeder", UninstallName: "Reeder", Path: "/Applications/Reeder.app"},
		{Name: "Zed 编辑器", UninstallName: "Zed 编辑器", Path: "/Applications/Zed.app"},
	}
	f := useFakeUninstall(t, "/opt/homebrew/bin/mo", list)
	l := uninstallPanel(t, "zed", "app:dev.zed.Zed")
	inLocale(t, "zh-Hans")
	runAction(t, l, locales.ActionUninstall())
	tabs := l.g.term.tabs
	if len(tabs) != 1 || len(f.asked) != 0 || len(f.trashed) != 0 {
		t.Fatalf("%d tabs, asked %q, trashed %q", len(tabs), f.asked, f.trashed)
	}
	s := tabs[0].focus
	if s.plain() || s.title() != "卸载 Zed" || s.preset.Command != "/opt/homebrew/bin/mo uninstall 'Zed 编辑器'" {
		t.Errorf("tab %q runs %q", s.title(), s.preset.Command)
	}
	if l.shown {
		t.Error("the panel stays")
	}

	// Mole has no Reeder for Zed's path any more: the Trash.
	sysMole = func() (string, []uninstall.Entry) { return "/opt/homebrew/bin/mo", list[:1] }
	pick(t, l, "zed", "app:dev.zed.Zed") // asked again as the panel shows again
	runAction(t, l, locales.ActionUninstall())
	if len(l.g.term.tabs) != 1 || !slices.Equal(f.asked, []string{"Zed"}) {
		t.Errorf("not listed: %d tabs, asked %q", len(l.g.term.tabs), f.asked)
	}
}

// Mole is looked for once each time the panel shows, as the menu first
// opens on an app it may uninstall, not again as it opens again or as
// Uninstall… is chosen; not for an app it may not.
func TestUninstallFindsMoleOncePerShow(t *testing.T) {
	f := useFakeUninstall(t, "", nil)
	l := uninstallPanel(t, "safari", "app:com.apple.Safari")
	l.toggleMenu()
	l.closeMenu()
	if f.moleCalls != 0 {
		t.Fatalf("Safari: looked for Mole %d times", f.moleCalls)
	}
	pick(t, l, "zed", "app:dev.zed.Zed")
	l.toggleMenu()
	l.closeMenu()
	runAction(t, l, locales.ActionUninstall())
	if f.moleCalls != 1 {
		t.Errorf("one show: looked for Mole %d times", f.moleCalls)
	}
	pick(t, l, "zed", "app:dev.zed.Zed")
	l.toggleMenu()
	if f.moleCalls != 2 {
		t.Errorf("shown again: looked for Mole %d times", f.moleCalls)
	}
}

// The menu shows Uninstall… last, a separator between it and Hide from
// Search, its icon and name in the system's red (#FF3B30, dark #FF453A),
// its chosen row the usual gray; the menu's filter finds it, alone
// without the separator (design.md 2.5c).
func TestUninstallMenuLooks(t *testing.T) {
	useFakeUninstall(t, "", nil)
	for _, dark := range []bool{false, true} {
		l, tt := panelTester(t)
		tt.SetDark(dark)
		l.g.term = &termPanel{g: l.g, active: -1}
		pick(t, l, "zed", "app:dev.zed.Zed")
		l.toggleMenu()
		tt.Frame()
		_, ok1 := tt.Find(locales.ActionOpen())
		hide, ok2 := tt.Find(locales.ActionHideFromSearch())
		un, ok3 := tt.Find(locales.ActionUninstall())
		if !ok1 || !ok2 || !ok3 {
			t.Fatalf("dark %v: rows %v %v %v", dark, ok1, ok2, ok3)
		}
		// Rows 32 apart; the separator's 1 and 4 over and under it more.
		if d := (un.Y + un.H/2) - (hide.Y + hide.H/2); d != menuRowHeight+9 {
			t.Errorf("dark %v: Uninstall… %v under Hide from Search, want %v", dark, d, menuRowHeight+9)
		}
		want := tokensOf(dark, false).destructive
		if got := redOf(tt.Image(), un); got != want {
			t.Errorf("dark %v: Uninstall… in %v, want %v", dark, got, want)
		}
		if want := style.Hex(map[bool]string{false: "#FF3B30", true: "#FF453A"}[dark]); tokensOf(dark, false).destructive != want {
			t.Errorf("dark %v: destructive %v", dark, tokensOf(dark, false).destructive)
		}

		// Filtered to it alone: as far under the menu's field as Hide
		// from Search alone, with no line over it.
		under := func(q, label string) float32 {
			t.Helper()
			l.menuQuery = q
			l.filterMenu()
			tt.Frame()
			if len(l.menuShown) != 1 || l.menuItems[l.menuShown[0]].label != label {
				t.Fatalf("dark %v: %q finds %v", dark, q, l.menuShown)
			}
			field, ok1 := tt.Find(locales.ActionsPlaceholder())
			row, ok2 := tt.Find(label)
			if !ok1 || !ok2 {
				t.Fatalf("dark %v: %q: field %v, row %v", dark, q, ok1, ok2)
			}
			return (row.Y + row.H/2) - (field.Y + field.H/2)
		}
		if h, u := under("hide from", locales.ActionHideFromSearch()), under("unin", locales.ActionUninstall()); h != u {
			t.Errorf("dark %v: alone, Uninstall… %v under the field, Hide from Search %v", dark, u, h)
		}
	}
}

// redOf is the most saturated red of the text in r of img, at the scale
// the tester draws: the color its glyphs are drawn in.
func redOf(img *image.RGBA, r ui.Rect) style.Color {
	var best style.Color
	bestSat := -1
	for y := int(r.Y); y < int(r.Y+r.H); y++ {
		for x := int(r.X); x < int(r.X+r.W); x++ {
			c := img.RGBAAt(x, y)
			if sat := int(c.R) - int(c.G); sat > bestSat && c.A == 255 {
				bestSat, best = sat, style.RGB(c.R, c.G, c.B)
			}
		}
	}
	return best
}

func TestScreensUninstallMenu(t *testing.T) {
	dir := screensDir(t)
	useFakeUninstall(t, "", nil)
	for _, dark := range []bool{false, true} {
		for _, loc := range []string{"zh-Hans", "en"} {
			l, tt := panelTester(t)
			inLocale(t, loc)
			tt.SetScale(2)
			tt.SetDark(dark)
			l.g.term = &termPanel{g: l.g, active: -1}
			pick(t, l, "zed", "app:dev.zed.Zed")
			l.toggleMenu()
			mode := "light"
			if dark {
				mode = "dark"
			}
			saveScreen(t, tt, dir, "uninstall-menu-"+loc+"-"+mode, panelRect)
		}
	}
}
