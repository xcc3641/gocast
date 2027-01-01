package app

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gocast/internal/setsync"
	"gocast/internal/settings"
)

// goldenShortcut is what Gocast 0.6.1 had of one of its own shortcuts.
type goldenShortcut struct {
	Row, SearchItem  string
	Label            []string // its text's keys in the catalogs
	Default          string
	AfterFallback    string // its default once ⌥⇧Space was chosen over ⌘Space
	Spotlight        string // its default while Spotlight has ⌘Space
	OtherwiseTaken   string // what is registered where another app has the default
	SyncKey, Setting string // where it is kept
	SavedAsDefault   string // what settings.json has once the default is set again
	Registered       string // which field of gocast has it as registered
}

// Gocast's own shortcuts are those of 0.6.1, in its order: their defaults,
// texts, and keys in settings.json and the sync. There may be more after
// them. The golden file is not to be made again (setsync's golden_test.go).
func TestGoldenShortcuts(t *testing.T) {
	var got []goldenShortcut
	for row := 1; row <= 3; row++ {
		m := newSetMac(t)
		m.prefs.syncHotkeyRows()
		r := m.prefs.hkRowByID(ownRowID(row))
		s := goldenShortcut{Row: r.id, SearchItem: r.searchID, Label: textKeys(t, r.name), Default: m.prefs.ownDefault(row), SyncKey: setsync.KeyOf(row, settings.Hotkey{})}
		if back, h, ok := setsync.ShortcutOf(s.SyncKey); !ok || back != row || h != (settings.Hotkey{}) {
			t.Errorf("row %d: its key is that of %d, %v", row, back, h)
		}
		if accel := m.prefs.rowAccel(r); accel != s.Default || r.own != row || r.name != shortcutLabel(row) {
			t.Errorf("row %d: %q, %+v", row, accel, r)
		}
		m.settings.LauncherFallback = true
		s.AfterFallback = m.prefs.ownDefault(row)
		m.settings.LauncherFallback, m.spotlight = false, true
		s.Spotlight = m.prefs.ownDefault(row)
		m.spotlight = false

		// Another set, and the default again.
		for _, accel := range []string{"Ctrl+Alt+J", s.Default} {
			m.suspendShortcuts()
			if err := m.setShortcut(row, accel); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(m.settingsPath())
			if err != nil {
				t.Fatal(err)
			}
			var all map[string]any
			if err := json.Unmarshal(data, &all); err != nil {
				t.Fatal(err)
			}
			for name, v := range all {
				if v == "Ctrl+Alt+J" {
					s.Setting = name
				}
			}
			if v, ok := all[s.Setting]; ok && accel == s.Default {
				s.SavedAsDefault = v.(string)
			}
			if accel != s.Default {
				s.Registered = map[string]string{m.launcherKey: "launcher", m.terminalKey: "terminal", m.clipKey: "clipboard"}[accel]
			}
		}
		m.keys.refuse[s.Default] = true
		m.takeShortcuts()
		s.OtherwiseTaken = map[int]string{1: m.launcherKey, 2: m.terminalKey, 3: m.clipKey}[row]
		got = append(got, s)
	}
	data, err := json.MarshalIndent(got, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "own-shortcuts.golden.json")
	want, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s was not there: written now", path)
		err = os.WriteFile(path, append(data, '\n'), 0o644)
		want = append(data, '\n')
	}
	if err != nil {
		t.Fatal(err)
	}
	if string(data)+"\n" != string(want) {
		t.Errorf("Gocast 0.6.1 had\n%s\nand now\n%s", want, data)
	}
}

// textKeys are the keys of the English catalog's texts that are text.
func textKeys(t *testing.T, text string) []string {
	t.Helper()
	data, err := os.ReadFile("../../locales/en.json")
	if err != nil {
		t.Fatal(err)
	}
	var all map[string]any
	if err := json.Unmarshal(data, &all); err != nil {
		t.Fatal(err)
	}
	maps.DeleteFunc(all, func(_ string, v any) bool { return v != text })
	return slices.Sorted(maps.Keys(all))
}
