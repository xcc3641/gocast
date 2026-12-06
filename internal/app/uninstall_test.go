package app

import (
	"errors"
	"slices"
	"testing"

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

// Uninstall… is an app's, after its other actions and before Hide from
// Search; not for the system's apps nor Apple's (Safari in /Applications
// too), nor a preset (design.md 2.5c).
func TestUninstallMenuItem(t *testing.T) {
	useFakeUninstall(t, "", nil)
	l := uninstallPanel(t, "zed", "app:dev.zed.Zed")
	labels := menuLabels(l)
	n := len(labels)
	if n < 2 || labels[n-2] != locales.ActionUninstall() || labels[n-1] != locales.ActionHideFromSearch() {
		t.Fatalf("Zed: %q", labels)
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
