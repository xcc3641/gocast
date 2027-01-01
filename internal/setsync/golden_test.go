package setsync

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"gocast/internal/presets"
	"gocast/internal/settings"
)

// The golden files, testdata/*.golden, are what Gocast 0.6.1 made of the
// files beside them: what is written and synced must stay so to the byte, as
// Macs with older versions read it. v0.5.1.json and v0.6.0.json were written
// by those versions. They are not to be made again: where one of these tests
// fails, the code is wrong. A missing file is written, for a new case, and
// fails the test the first time.

// golden compares the sections, their names and contents in turn, with the
// golden file.
func golden(t *testing.T, name string, sections ...string) {
	t.Helper()
	var b strings.Builder
	for i := 0; i < len(sections); i += 2 {
		b.WriteString("-- " + sections[i] + " --\n" + sections[i+1])
	}
	path := filepath.Join("testdata", name+".golden")
	want, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s was not there: written now", path)
		err = os.WriteFile(path, []byte(b.String()), 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	if want != nil && b.String() != string(want) {
		t.Errorf("%s: what Gocast 0.6.1 made is\n%s\nand now\n%s", path, want, b.String())
	}
}

func goldenInput(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// goldenAll is all a Mac has with the settings and presets files.
func goldenAll(t *testing.T, name, presetsName string) (a All, loaded string) {
	t.Helper()
	s, err := settings.Load(filepath.Join("testdata", name))
	if loaded = "ok\n"; err != nil {
		loaded = err.Error() + "\n"
	}
	ps, err := presets.Load(filepath.Join("testdata", presetsName))
	if err != nil {
		t.Fatal(err)
	}
	a = All{Settings: s, Presets: ps, Here: Here{}}
	a.Here = a.Settled()
	return a, loaded
}

// saved is the file settings.json is saved as.
func saved(t *testing.T, s settings.Settings) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func spelled(t *testing.T, v any) string {
	t.Helper()
	data, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(data) + "\n"
}

var goldenCases = []string{"full", "nothing", "odd", "defaults", "wrong-type", "v0.5.1", "v0.6.0"}

// Each settings.json is saved, synced, and changed by another Mac as in
// 0.6.1, to the byte.
func TestGoldenFiles(t *testing.T) {
	other, _ := goldenAll(t, "other-mac.json", "other-mac-presets.json")
	later := Doc{}
	if err := json.Unmarshal(goldenInput(t, "later-gocast.doc.json"), &later); err != nil {
		t.Fatal(err)
	}
	for _, name := range goldenCases {
		t.Run(name, func(t *testing.T) {
			a, loaded := goldenAll(t, name+".json", "presets.json")
			sections := []string{"loaded", loaded, "saved", saved(t, a.Settings), "synced", spelled(t, a.Doc())}
			for _, from := range []struct {
				name string
				doc  Doc
			}{{"itself", a.Doc()}, {"another Mac", other.Doc()}, {"a later Gocast", later}, {"a Mac with nothing set", Doc{}}} {
				b, gone := a.With(from.doc, nil)
				sections = append(sections, "from "+from.name, saved(t, b.Settings),
					"presets from "+from.name, spelled(t, b.Presets), "here from "+from.name, spelled(t, b.Here), "gone from "+from.name, spelled(t, gone),
					"then synced", spelled(t, b.Doc()))
			}
			golden(t, name, sections...)
		})
	}
}

// A file that has every setting is saved again as it was.
func TestGoldenFullStays(t *testing.T) {
	a, _ := goldenAll(t, "full.json", "presets.json")
	if got := saved(t, a.Settings); got != string(goldenInput(t, "full.json")) {
		t.Errorf("saved as\n%s", got)
	}
}

// Two Macs sync as in 0.6.1: the files each writes to iCloud Drive, what it
// keeps of the sync, and its settings.
func TestGoldenSync(t *testing.T) {
	w := newWorld(t, 2)
	w.clock = time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC)
	a, b := w.macs[0], w.macs[1]
	a.a, _ = goldenAll(t, "full.json", "presets.json")
	b.a, _ = goldenAll(t, "other-mac.json", "other-mac-presets.json")
	for _, m := range w.macs {
		if err := os.WriteFile(m.s.o.File, []byte(`{"device": "mac-`+m.name+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sections := func() (s []string) {
		for _, name := range slices.Sorted(maps.Keys(w.d.files)) {
			s = append(s, name, string(w.d.files[name]))
		}
		for _, m := range w.macs {
			state, err := os.ReadFile(m.s.o.File)
			if err != nil {
				t.Fatal(err)
			}
			for _, k := range kinds() {
				if !slices.Contains(goldenKinds, k) { // a setting since
					state = bytes.ReplaceAll(state, []byte(`"`+k+`",`), nil)
				}
			}
			state = kindsIn.ReplaceAll(state, nil) // TestGoldenKinds
			var lines bytes.Buffer
			if err := json.Indent(&lines, state, "", " "); err != nil {
				t.Fatal(err)
			}
			s = append(s, m.name+": state", lines.String()+"\n", m.name+": settings", saved(t, m.a.Settings), m.name+": presets", spelled(t, m.a.Presets))
		}
		return s
	}
	w.goOut(a)
	w.settle()
	w.same()
	golden(t, "two-macs-joined", sections()...)
	a.a.Settings.FontSize, a.a.Settings.CalculatorOff, a.a.Settings.TerminalLook = 0, false, ""
	a.a.Settings.ClipboardShortcut = "Ctrl+Alt+6" // which Keep Awake has
	b.a.Settings.NotesZoom, b.a.Settings.SearchOnly = 200, false
	w.settle()
	w.same()
	golden(t, "two-macs-changed", sections()...)
}

var kindsIn = regexp.MustCompile(`"kinds":\[[^]]*\],`)

// goldenKinds are the keys 0.6.1 syncs, in its order.
var goldenKinds = strings.Fields(`shortcut/launcher shortcut/terminal shortcut/clipboard search/fieldOnly search/calculatorOff
	terminal/fontSize terminal/look terminal/position terminal/keepOnBlur clipboard/copyOnly notes/zoom awake/screenOff
	presets/order presets/default hotkey/app/ hotkey/preset/ hotkey/action/ hotkey/note/ hotkey/own/ hotkey/awake/ appname/
	hidden/item/ hidden/group/ hidden/shown/ clipboard/ignored/ preset/`)

// The keys 0.6.1 syncs are all there, in its order; there may be more.
func TestGoldenKinds(t *testing.T) {
	now := slices.DeleteFunc(kinds(), func(k string) bool { return !slices.Contains(goldenKinds, k) })
	if !slices.Equal(now, goldenKinds) {
		t.Errorf("the keys are %q", now)
	}
}
