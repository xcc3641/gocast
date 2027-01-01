package app

import (
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/locales"
)

// waitMac is a Mac with the presets given, folders on it, and its floating
// terminal showing, which runs nothing but notes what it would (ran), with
// its variables.
type waitMac struct {
	*gocast
	tt      *ui.Tester // the floating terminal
	folders map[string]bool
	ran     []string
	picks   string // what Choose Folder… chooses
	shows   int    // how often the panel was shown again
}

func newWaitMac(t *testing.T, ps ...presets.Preset) *waitMac {
	t.Helper()
	l, _, _ := hotkeyPanel(t, "en")
	m := &waitMac{gocast: l.g, folders: map[string]bool{}}
	g := m.gocast
	g.presets = ps
	g.term = &termPanel{g: g, active: -1, shown: true}
	g.prefs = makePrefs(g)
	oldDir, oldStart, oldPick, oldShow, oldPrefs := isDir, startPreset, sysPickFolder, sysShowTerm, sysShowSettings
	t.Cleanup(func() {
		isDir, startPreset, sysPickFolder, sysShowTerm, sysShowSettings = oldDir, oldStart, oldPick, oldShow, oldPrefs
	})
	isDir = func(dir string) bool { return m.folders[dir] || dir == presets.ExpandHome("~") }
	startPreset = func(p *termPanel, s *session, pr presets.Preset) {
		m.ran = append(m.ran, strings.TrimSpace(pr.Command+" in "+p.g.shortDir(pr)+" "+strings.Join(pr.Environ(), " ")))
	}
	sysPickFolder = func(string) string {
		if g.term.shown {
			t.Error("the panel is over the dialog")
		}
		return m.picks
	}
	sysShowTerm = func(p *termPanel) { m.shows++; p.shown = true; p.changed() }
	sysShowSettings = func(p *prefsWindow, page string) { p.page = page }
	m.tt = ui.NewTester(g.term.view, 1000, 600)
	m.tt.Frame()
	return m
}

func (m *waitMac) open(id string) *session {
	pr := m.presets[presets.Find(m.presets, id)]
	m.term.newTab(&pr)
	m.frames()
	return m.term.current()
}

func (m *waitMac) frames() {
	for range 3 {
		m.tt.Frame()
	}
}

func (m *waitMac) ranNow() []string {
	r := m.ran
	m.ran = nil
	return r
}

// arrive has what set makes of what is set come from another Mac.
func (m *waitMac) arrive(t *testing.T, set func(*setsync.All)) {
	t.Helper()
	(&setMac{gocast: m.gocast}).arrive(t, nil, set)
	m.frames()
}

// A preset whose folder is not on this Mac says so and runs nothing, synced
// or not; the folder chosen is used here from now on, in the same tab, and
// the other Macs keep theirs.
func TestPresetFolderMissing(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Dir: "/other/app", Command: "pi"})
	m.settings.SyncSettings = true
	m.folders["/here/app"] = true
	s := m.open("p")
	if s.waits != waitFolder || len(m.ran) != 0 {
		t.Fatalf("waits %v, ran %q", s.waits, m.ran)
	}
	for _, want := range []string{locales.PresetNoFolderTitle(), locales.PresetNoFolderCommand("Agent", "/other/app"), locales.PresetChooseFolder(), locales.NotesTryAgain()} {
		if !m.tt.HasText(want) {
			t.Errorf("no %q in %q", want, m.tt.Texts())
		}
	}
	// Chosen none: it stays.
	click(t, m.tt, locales.PresetChooseFolder())
	if s.waits != waitFolder || len(m.ran) != 0 || m.shows != 1 {
		t.Fatalf("no folder chosen: waits %v, ran %q, shown %d times", s.waits, m.ran, m.shows)
	}
	m.picks = "/here/app"
	m.tt.Key(0, ui.KeyEnter) // the first button's
	m.frames()
	if got := m.ranNow(); !slices.Equal(got, []string{"pi in /here/app"}) || len(m.term.tabs) != 1 || m.term.current() != s {
		t.Fatalf("chosen: ran %q in %d tabs", got, len(m.term.tabs))
	}
	if m.presets[0].Dir != "/other/app" || m.presetsHere["p"].Dir != "/here/app" {
		t.Errorf("the preset's folder %q, here %q", m.presets[0].Dir, m.presetsHere["p"].Dir)
	}
	if v := string(m.allSet().Doc()["preset/p"]); strings.Contains(v, "/here") {
		t.Errorf("synced: %s", v)
	}
	// Kept, for the next tab, and the next start.
	if s := m.open("p"); s.waits != waitNone || !slices.Equal(m.ranNow(), []string{"pi in /here/app"}) {
		t.Error("asked again")
	}
	again := &gocast{dir: m.dir}
	if err := again.loadPresetsHere(); err != nil || again.presetsHere["p"].Dir != "/here/app" {
		t.Errorf("not kept: %+v, %v", again.presetsHere, err)
	}
}

// The folder back, as of a disk plugged in, Try Again runs the preset.
func TestPresetFolderTryAgain(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Shell", Dir: "/Volumes/Disk/app"})
	s := m.open("p")
	if !m.tt.HasText(locales.PresetNoFolder("Shell", "/Volumes/Disk/app")) {
		t.Errorf("no command: %q", m.tt.Texts())
	}
	click(t, m.tt, locales.NotesTryAgain())
	if s.waits != waitFolder || len(m.ran) != 0 {
		t.Fatal("ran without its folder")
	}
	m.folders["/Volumes/Disk/app"] = true
	click(t, m.tt, locales.NotesTryAgain())
	m.frames()
	if s.waits != waitNone || !slices.Equal(m.ranNow(), []string{"in /Volumes/Disk/app"}) {
		t.Errorf("waits %v", s.waits)
	}
}

// Where the presets were never another Mac's, a folder chosen is simply the
// preset's.
func TestPresetFolderAlone(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Dir: "/old", Command: "pi"})
	m.folders["/new"], m.picks = true, "/new"
	m.open("p")
	click(t, m.tt, locales.PresetChooseFolder())
	m.frames()
	if m.presets[0].Dir != "/new" || m.presetsHere["p"].Dir != "" || !slices.Equal(m.ranNow(), []string{"pi in /new"}) {
		t.Errorf("the preset's %q, here %q", m.presets[0].Dir, m.presetsHere["p"].Dir)
	}
}

// Variables that came without their values: nothing runs until they are
// filled in and saved in the editor, which opens from here, in this tab; or
// it runs without them, as the user says.
func TestPresetValuesMissing(t *testing.T) {
	m := newWaitMac(t)
	m.settings.SyncSettings = true
	m.arrive(t, func(a *setsync.All) {
		a.Presets = []presets.Preset{{ID: "p", Name: "Agent", Command: "pi"}}
		a.Here = setsync.Here{"p": {Names: []string{"API_KEY", "TOKEN"}, Missing: []string{"API_KEY", "TOKEN"}}}
	})
	s := m.open("p")
	if s.waits != waitValues || len(m.ran) != 0 {
		t.Fatalf("waits %v, ran %q", s.waits, m.ran)
	}
	if !m.tt.HasText(locales.PresetNoValuesTitle()) || !m.tt.HasText(locales.PresetNoValues(2, "Agent", "API_KEY and TOKEN")) {
		t.Errorf("says %q", m.tt.Texts())
	}
	click(t, m.tt, locales.PresetFillIn())
	p := m.prefs
	if m.term.shown || p.page != pagePresets || p.editID != "p" || !p.editing.Peek() || !p.envOpen.Peek() {
		t.Fatal("the editor is not open on it")
	}
	if got := p.envText.Peek(); got != "API_KEY=\nTOKEN=" || p.draftMore.caret != len("API_KEY=") {
		t.Errorf("the variables are %q, the caret at %d", got, p.draftMore.caret)
	}
	// Closed without saving: it stays.
	p.editing.Set(false)
	m.frames()
	if s.waits != waitValues || len(m.ran) != 0 || m.presetsHere["p"].Missing == nil {
		t.Fatal("closed without saving: it does not wait any more")
	}
	// One filled in: the other is asked for still, and nothing ran.
	m.term.shown = true
	m.term.changed()
	m.frames()
	click(t, m.tt, locales.PresetFillIn())
	p.envText.Set("API_KEY=secret\nTOKEN=")
	p.save()
	m.frames()
	if s.waits != waitValues || len(m.ran) != 0 || m.shows != 0 || !reflect.DeepEqual(m.presetsHere["p"].Missing, []string{"TOKEN"}) {
		t.Fatalf("half filled in: waits %v, ran %q, missing %v", s.waits, m.ran, m.presetsHere["p"].Missing)
	}
	if _, ok := m.presets[0].Env["TOKEN"]; ok {
		t.Error("a variable without a value is set")
	}
	p.edit("p")
	p.envText.Set("API_KEY=secret\nTOKEN=more")
	p.save()
	m.term.shown = true // the editor was opened from Settings: the panel shows next time
	m.term.changed()
	m.frames()
	if got := m.ranNow(); !slices.Equal(got, []string{"pi in ~ API_KEY=secret TOKEN=more"}) || len(m.term.tabs) != 1 || m.term.current() != s {
		t.Fatalf("filled in: ran %q in %d tabs", got, len(m.term.tabs))
	}
	for key, v := range m.allSet().Doc() {
		if strings.Contains(string(v), "secret") || strings.Contains(string(v), "more") {
			t.Errorf("%s has a value: %s", key, v)
		}
	}
}

// Filled in from the tab, it shows again and runs there.
func TestPresetFillInComesBack(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Command: "pi"})
	m.presetsHere = setsync.Here{"p": {Names: []string{"KEY"}, Missing: []string{"KEY"}}}
	s := m.open("p")
	m.tt.Key(0, ui.KeyEnter)
	if !m.prefs.editing.Peek() {
		t.Fatal("↵ is not Fill In")
	}
	m.prefs.envText.Set("KEY=v")
	m.prefs.save()
	m.frames()
	if m.shows != 1 || !m.term.shown || !slices.Equal(m.ranNow(), []string{"pi in ~ KEY=v"}) || m.term.current() != s {
		t.Errorf("shown %d times, %v, waits %v, ran %q, tabs %d", m.shows, m.term.shown, s.waits, m.ran, len(m.term.tabs))
	}
}

// Run Without Them runs it in this tab, and asks the next time.
func TestPresetRunWithout(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Command: "pi"})
	m.presetsHere = setsync.Here{"p": {Names: []string{"KEY"}, Missing: []string{"KEY"}}}
	m.open("p")
	click(t, m.tt, locales.PresetRunWithout())
	m.frames()
	if got := m.ranNow(); !slices.Equal(got, []string{"pi in ~"}) {
		t.Errorf("ran %q", got)
	}
	if m.open("p").waits != waitValues || !reflect.DeepEqual(m.presetsHere["p"].Missing, []string{"KEY"}) {
		t.Error("not asked the next time")
	}
}

// Both missing: the folder first, then the values.
func TestPresetWaitsInOrder(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Dir: "/other", Command: "pi"})
	m.settings.SyncSettings = true
	m.presetsHere = setsync.Here{"p": {Names: []string{"KEY"}, Missing: []string{"KEY"}}}
	m.folders["/here"], m.picks = true, "/here"
	s := m.open("p")
	if s.waits != waitFolder {
		t.Fatalf("first waits for %v", s.waits)
	}
	click(t, m.tt, locales.PresetChooseFolder())
	m.frames()
	if s.waits != waitValues || len(m.ran) != 0 || !m.tt.HasText(locales.PresetNoValuesTitle()) {
		t.Fatalf("then waits for %v, ran %q", s.waits, m.ran)
	}
	click(t, m.tt, locales.PresetRunWithout())
	m.frames()
	if got := m.ranNow(); !slices.Equal(got, []string{"pi in /here"}) {
		t.Errorf("ran %q", got)
	}
}

// What comes from another Mac runs nothing by itself, though it has what a
// tab waits for; its preset deleted there, the tab closes.
func TestPresetNeverRunsBySync(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Dir: "/other", Command: "pi"}, presets.Preset{ID: "q", Name: "Else"})
	m.settings.SyncSettings = true
	m.folders["/here"] = true
	s := m.open("p")
	m.arrive(t, func(a *setsync.All) { a.Presets[0].Dir, a.Presets[0].Command = "/here", "rm -rf x" })
	if len(m.ran) != 0 || s.pending {
		t.Fatalf("ran %q by itself", m.ran)
	}
	if m.term.tabs == nil || m.term.current() != s {
		t.Fatal("the tab is gone")
	}
	m.arrive(t, func(a *setsync.All) { a.Presets = a.Presets[1:] })
	if len(m.term.tabs) != 0 || len(m.ran) != 0 {
		t.Errorf("deleted: %d tabs, ran %q", len(m.term.tabs), m.ran)
	}
}

// A waiting tab has nothing to split, and is read out once.
func TestPresetWaitsAlone(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Dir: "/other", Command: "pi"}, presets.Preset{ID: "q", Name: "Else", Dir: "/other/q"})
	m.tt.UseScreenReader()
	m.open("p")
	want := locales.PresetNoFolderTitle() + "\n" + locales.PresetNoFolderCommand("Agent", "/other")
	if got := m.tt.Announcements(); !slices.Contains(got, want) {
		t.Errorf("read out %q", got)
	}
	m.term.split(splitRight)
	m.frames()
	if m.term.tabs[0].isSplit() {
		t.Error("split")
	}
	m.open("q")
	m.tt.Announcements()
	m.term.activate(0)
	m.frames()
	if got := m.tt.Announcements(); slices.Contains(got, want) {
		t.Errorf("read out again: %q", got)
	}
	if !m.tt.HasText(locales.PresetNoFolderCommand("Agent", "/other")) {
		t.Errorf("the first tab says %q", m.tt.Texts())
	}
}

func TestNameList(t *testing.T) {
	for _, c := range []struct {
		locale, want string
		names        []string
	}{
		{"en", "A", []string{"A"}}, {"en", "A and B", []string{"A", "B"}}, {"en", "A, B, and C", []string{"A", "B", "C"}},
		{"en", "A and 3 others", []string{"A", "B", "C", "D"}},
		{"zh-Hans", "A、B、C", []string{"A", "B", "C"}}, {"zh-Hans", "A 等 4 个变量", []string{"A", "B", "C", "D"}},
	} {
		inLocale(t, c.locale)
		if got := nameList(c.names); got != c.want {
			t.Errorf("%v: %q, want %q", c.names, got, c.want)
		}
	}
}

// TestPresetEmptyPicture draws both, in both looks, light and dark, into the
// folder GOCAST_NEWS names.
func TestPresetEmptyPicture(t *testing.T) {
	dir := newsPictures(t)
	for _, look := range []string{"ghostty", "gocast"} {
		for _, id := range []string{"f", "v"} {
			m := newWaitMac(t)
			inLocale(t, "zh-Hans")
			m.presets = []presets.Preset{{ID: "f", Name: "my-app · pi", Dir: "~/Projects/my-app", Command: "pi"}, {ID: "v", Name: "my-app · pi", Command: "pi"}}
			m.presetsHere = setsync.Here{"v": {Names: []string{"API_KEY"}, Missing: []string{"API_KEY"}}}
			m.settings.TerminalLook = look
			m.term.readConf()
			m.term.applyLook(m.term.prefs)
			m.tt.SetScale(2)
			m.open(id)
			for _, dark := range []bool{false, true} {
				name := "term-" + map[string]string{"f": "nofolder", "v": "novalues"}[id] + "-" + look
				if dark {
					name += "-dark"
				}
				m.tt.SetDark(dark)
				m.frames()
				savePicture(t, m.tt, filepath.Join(dir, name+".png"))
			}
		}
	}
}
