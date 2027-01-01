package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"gocast/internal/notesync"
	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/internal/settings"
	"gocast/internal/usage"
)

// setMac is a Gocast whose settings sync, its main thread the caller of
// posted.
type setMac struct {
	*gocast
	keys *fakeShortcuts
}

func newSetMac(t *testing.T, ps ...presets.Preset) *setMac {
	t.Helper()
	l, _, f := hotkeyPanel(t, "en")
	g := l.g
	g.presets = ps
	g.term = &termPanel{g: g, active: -1}
	g.prefs = makePrefs(g)
	clear(f.on)
	g.registerShortcuts()
	return &setMac{g, f}
}

func (m *setMac) local() settingsLocal {
	return settingsLocal{g: m.gocast, post: func(fn func()) { fn() }}
}

// arrive has what set makes of what is set come from another Mac.
func (m *setMac) arrive(t *testing.T, renamed map[string]string, set func(*setsync.All)) {
	t.Helper()
	if err := m.local().Change(renamed, func(a setsync.All) (setsync.All, error) { set(&a); return a, nil }); err != nil {
		t.Fatal(err)
	}
}

// What another Mac set is in effect at once, and in the files: shortcuts
// registered, those before let go, and Settings showing it.
func TestSettingsArrive(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent", Command: "pi"})
	preset := settings.Hotkey{Preset: "p"}
	searchOnly, hideBlur := m.prefs.on(&m.settings.SearchOnly, true), m.prefs.on(&m.settings.KeepTerminalOnBlur, false)
	if searchOnly.Peek() || !hideBlur.Peek() {
		t.Error("the switches are not as the settings")
	}
	m.arrive(t, nil, func(a *setsync.All) {
		a.Settings.LauncherShortcut = "Ctrl+Alt+L"
		a.Settings.SetHotkey(preset, "Ctrl+Alt+1")
		a.Settings.SearchOnly, a.Settings.KeepTerminalOnBlur = true, true
		a.Presets = append(a.Presets, presets.Preset{ID: "q", Name: "New"})
	})
	if !m.keys.on["Ctrl+Alt+L"] || !m.keys.on["Ctrl+Alt+1"] || m.launcherKey != "Ctrl+Alt+L" {
		t.Errorf("registered %v", m.keys.on)
	}
	if m.keys.on[settings.DefaultLauncherShortcut] || m.keys.on[settings.FallbackLauncherShortcut] {
		t.Errorf("the old shortcut is registered still: %v", m.keys.on)
	}
	if !searchOnly.Peek() || hideBlur.Peek() {
		t.Error("Settings shows what was set before")
	}
	if s := savedSettings(t, m.gocast); s.LauncherShortcut != "Ctrl+Alt+L" || !s.SearchOnly {
		t.Errorf("saved %+v", s)
	}
	ps, err := presets.Load(m.presetsPath())
	if err != nil || len(ps) != 2 || len(m.presets) != 2 {
		t.Errorf("saved presets %v, %v", ps, err)
	}
	// Taken by another app here: it shows so, and is set still.
	m.keys.refuse["Ctrl+Alt+2"] = true
	m.arrive(t, nil, func(a *setsync.All) { a.Settings.SetHotkey(preset, "Ctrl+Alt+2") })
	if st, _ := m.hotkeyStatus(preset); st != hotkeyTaken || savedSettings(t, m.gocast).Hotkey(preset) != "Ctrl+Alt+2" {
		t.Errorf("a shortcut another app has: %v, %v", st, m.settings.PresetHotkeys)
	}
	if m.keys.on["Ctrl+Alt+1"] {
		t.Error("the preset's old hotkey works still")
	}
}

// While the user records a shortcut or edits a preset, nothing changes.
func TestSettingsArriveBusy(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent"})
	change := func(a setsync.All) (setsync.All, error) { a.Settings.SearchOnly = true; return a, nil }
	m.prefs.edit("p")
	if err := m.local().Change(nil, change); !errors.Is(err, setsync.ErrBusy) || m.settings.SearchOnly {
		t.Errorf("editing a preset: %v", err)
	}
	m.prefs.editing.Set(false)
	m.suspendShortcuts()
	if err := m.local().Change(nil, change); !errors.Is(err, setsync.ErrBusy) || m.settings.SearchOnly {
		t.Errorf("recording: %v", err)
	}
	m.resumeShortcuts()
	if err := m.local().Change(nil, change); err != nil || !m.settings.SearchOnly {
		t.Errorf("after: %v", err)
	}
}

// What the sync is given is a copy, and a file that can't be read says so,
// its presets never taken for removed; one taken away comes back.
func TestSettingsNow(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent", Env: map[string]string{"A": "1"}})
	m.settings.SetHotkey(settings.Hotkey{App: "x"}, "Ctrl+Alt+3")
	a, err := m.local().Now()
	if err != nil {
		t.Fatal(err)
	}
	a.Presets[0].Env["A"], a.Settings.AppHotkeys["x"] = "2", ""
	if m.presets[0].Env["A"] != "1" || m.settings.AppHotkeys["x"] == "" {
		t.Error("what is set has maps in common with what the sync got")
	}
	if err := os.Remove(m.presetsPath()); err != nil {
		t.Fatal(err)
	}
	if a, err := m.local().Now(); err != nil || len(a.Presets) != 1 {
		t.Errorf("presets.json taken away: %v, %v", a.Presets, err)
	}
	if err := os.WriteFile(m.presetsPath(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(m.presetsPath(), time.Time{}, notesNow)
	if a, err := m.local().Now(); err == nil {
		t.Errorf("presets.json cut short: %v", a.Presets)
	}
}

// A preset that took another Mac's ID keeps its tabs and its place in the
// search.
func TestPresetsRenamed(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "mine", Name: "Agent"})
	s := &session{key: 1, presetID: "mine", preset: m.presets[0]}
	m.term.tabs = tabsOf(s)
	m.usage = usage.New()
	m.usage.Record("preset:mine", "ag", time.Now())
	m.arrive(t, map[string]string{"mine": "theirs"}, func(a *setsync.All) { a.Presets[0].ID = "theirs" })
	if s.presetID != "theirs" || s.preset.ID != "theirs" {
		t.Errorf("the tab is of %q", s.presetID)
	}
	if m.usage.Choice("ag", time.Now()) != "preset:theirs" || m.usage.Score("preset:theirs", time.Now()) == 0 {
		t.Error("the search forgot it")
	}
}

// Files of what is set lost since the last time have the sync begin anew,
// rather than remove everything elsewhere.
func TestSettingsLost(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, setSyncStateName)
	for _, c := range []struct {
		name string
		do   func(g *gocast)
		lost bool
	}{
		{"all there", func(*gocast) {}, false},
		{"settings.json gone", func(g *gocast) { os.Remove(g.settingsPath()) }, true},
		{"presets.json gone", func(g *gocast) { os.Remove(g.presetsPath()) }, true},
		{"presets.json cut short", func(g *gocast) { os.WriteFile(g.presetsPath(), []byte(`{"pre`), 0o600) }, true},
		{"settings.json cut short", func(g *gocast) { os.WriteFile(g.settingsPath(), []byte(`{"a`), 0o600) }, true},
	} {
		m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent"})
		if _, err := m.local().Now(); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(state, []byte("{}"), 0o600)
		c.do(m.gocast)
		g := &gocast{dir: m.dir}
		err := g.loadSettings()
		g.loadPresets()
		g.beginSettingsAnew(dir, err)
		if _, err := os.Stat(state); (err != nil) != c.lost {
			t.Errorf("%s: the state is there: %v", c.name, err == nil)
		}
	}
}

// Two Gocasts over one folder: what is set in one is set in the other, the
// values of variables never in the folder.
func TestSettingsOverFolder(t *testing.T) {
	cloud := filepath.Join(t.TempDir(), "Gocast")
	if err := os.MkdirAll(cloud, 0o700); err != nil {
		t.Fatal(err)
	}
	type end struct {
		*setMac
		s    *setsync.Sync
		main chan func()
	}
	start := func(m *setMac) *end {
		e := &end{setMac: m, main: make(chan func())}
		e.s = setsync.New(setsync.Options{
			Local: settingsLocal{g: m.gocast, post: func(fn func()) { e.main <- fn }},
			Cloud: notesync.Pretend(cloud), File: filepath.Join(m.dir, setSyncStateName), Dir: m.dir,
			Files: []string{m.settingsPath(), m.presetsPath(), m.presetsHerePath()},
		})
		m.settingsSync = e.s
		e.s.SetOn(true)
		t.Cleanup(func() { // before its folder goes
			over := make(chan struct{})
			go func() { e.s.Quit(); close(over) }()
			for {
				select {
				case fn := <-e.main:
					fn()
				case <-over:
					return
				}
			}
		})
		return e
	}
	a := start(newSetMac(t, presets.Preset{ID: "p", Name: "Agent", Command: "pi", Env: map[string]string{"KEY": "sesame-value"}}))
	b := start(newSetMac(t))
	until := func(what string, ok func() bool) {
		t.Helper()
		for end, tick := time.After(20*time.Second), time.NewTicker(20*time.Millisecond); !ok(); {
			select {
			case fn := <-a.main:
				fn()
			case fn := <-b.main:
				fn()
			case <-tick.C:
				a.s.Look()
				b.s.Look()
			case <-end:
				t.Fatalf("%s: not in time; a %+v, b %+v", what, a.s.Status(), b.s.Status())
			}
		}
	}
	defer func() { // off, and done writing, before the folders go
		a.s.SetOn(false)
		b.s.SetOn(false)
		for end := time.After(time.Second); ; {
			select {
			case fn := <-a.main:
				fn()
			case fn := <-b.main:
				fn()
			case <-end:
				return
			}
		}
	}()
	until("the preset is in b", func() bool { return len(b.presets) == 1 })
	if h := b.presetsHere["p"]; !reflect.DeepEqual(h.Missing, []string{"KEY"}) || b.presets[0].Env["KEY"] != "" {
		t.Errorf("b has %+v of its variables, and %v", h, b.presets[0].Env)
	}
	if err := b.setPresetHotkey("p", "Ctrl+Alt+7"); err != nil {
		t.Fatal(err)
	}
	until("b's hotkey is in a", func() bool { return a.settings.PresetHotkeys["p"] == "Ctrl+Alt+7" })
	if a.presets[0].Env["KEY"] != "sesame-value" {
		t.Error("a's variable lost its value")
	}
	if err := a.savePresets(nil); err != nil {
		t.Fatal(err)
	}
	until("the preset is gone in b", func() bool { return len(b.presets) == 0 })
	if kept := setsync.KeptIn(b.dir, time.Now()); len(kept) != 1 || !kept[0].Deleted {
		t.Errorf("b keeps %+v", kept)
	}
	_ = filepath.WalkDir(cloud, func(path string, d os.DirEntry, err error) error {
		if data, _ := os.ReadFile(path); d != nil && !d.IsDir() && bytes.Contains(data, []byte("sesame-value")) {
			t.Errorf("%s has the variable's value", path)
		}
		return nil
	})
}

// presets.json damaged as Gocast runs, and then written over or taken away:
// the presets it had were not removed by the user, and are not elsewhere.
func TestPresetsLostRunning(t *testing.T) {
	for _, how := range []string{"another added", "the file removed", "the file mended"} {
		m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent"})
		if _, err := m.local().Now(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(m.presetsPath(), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		_ = os.Chtimes(m.presetsPath(), time.Time{}, notesNow)
		if _, err := m.local().Now(); err == nil {
			t.Fatal("damaged, and read")
		}
		switch how {
		case "another added":
			if err := m.savePresets([]presets.Preset{{ID: "q", Name: "New"}}); err != nil {
				t.Fatal(err)
			}
		case "the file removed":
			if err := os.Remove(m.presetsPath()); err != nil {
				t.Fatal(err)
			}
		default:
			if err := presets.Save(m.presetsPath(), []presets.Preset{{ID: "p", Name: "Agent"}}); err != nil {
				t.Fatal(err)
			}
		}
		a, err := m.local().Now()
		if lost := how != "the file mended"; errors.Is(err, setsync.ErrLost) != lost {
			t.Errorf("%s: %v, %v", how, a.Presets, err)
		}
		if _, err := m.local().Now(); err != nil {
			t.Errorf("%s, again: %v", how, err)
		}
	}
}

// One of Gocast's own shortcuts that came and that another app has here says
// so in its row, and is set still.
func TestOwnShortcutTakenHere(t *testing.T) {
	m := newSetMac(t)
	m.keys.refuse["Ctrl+Alt+L"] = true
	m.arrive(t, nil, func(a *setsync.All) { a.Settings.LauncherShortcut = "Ctrl+Alt+L" })
	if m.prefs.problem[1] == "" || savedSettings(t, m.gocast).LauncherShortcut != "Ctrl+Alt+L" {
		t.Errorf("its row says %q, set %q", m.prefs.problem[1], m.settings.LauncherShortcut)
	}
	m.arrive(t, nil, func(a *setsync.All) { a.Settings.LauncherShortcut = "Ctrl+Alt+M" })
	if m.prefs.problem[1] != "" || m.launcherKey != "Ctrl+Alt+M" {
		t.Errorf("another: %q, %q", m.prefs.problem[1], m.launcherKey)
	}
}

// A preset that comes, the default one even, starts nothing: it runs as the
// user opens it alone.
func TestPresetsArriveRunNothing(t *testing.T) {
	was := startPane
	t.Cleanup(func() { startPane = was })
	startPane = func(*termPanel, *session) { t.Error("started") }
	m := newSetMac(t, presets.Preset{ID: "mine", Name: "Mine", Command: "a"})
	s := &session{key: 1, presetID: "mine", preset: m.presets[0]}
	m.term.tabs = tabsOf(s)
	m.arrive(t, nil, func(a *setsync.All) {
		a.Presets[0].Command = "b"
		a.Presets = append(a.Presets, presets.Preset{ID: "p", Name: "Agent", Command: "rm x", Default: true})
		a.Settings.SetHotkey(settings.Hotkey{Preset: "p"}, "Ctrl+Alt+1")
	})
	if len(m.term.tabs) != 1 || s.preset.Command != "a" || m.term.shown {
		t.Errorf("%d tabs, the one running has %q", len(m.term.tabs), s.preset.Command)
	}
}

// What came is set here just as it came, whatever Gocast makes of it: a
// difference would go back as a change of the user's, and so on for ever.
func TestSettingsArriveAsTheyAre(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent", Env: map[string]string{"A": "1"}})
	m.keys.refuse["Ctrl+Alt+2"] = true
	m.settings.SetHotkey(settings.Hotkey{Preset: "p"}, "Ctrl+Alt+9")
	var want setsync.Doc
	m.arrive(t, nil, func(a *setsync.All) {
		s := &a.Settings
		s.LauncherShortcut, s.TerminalShortcut, s.ClipboardShortcut = "Ctrl+Alt+2", "Alt+Shift+Space", "Cmd+Space"
		s.SetHotkey(settings.Hotkey{App: "not.installed"}, "Ctrl+Alt+3")
		s.SetAppHotkeyName("not.installed", "Gone")
		s.SetHotkey(settings.Hotkey{Preset: "q"}, "Ctrl+Alt+4")
		s.SetHotkey(settings.Hotkey{Preset: "p"}, "")
		s.SetHotkey(settings.Hotkey{Action: "no-such"}, "Ctrl+Alt+5")
		s.SetHotkey(settings.Hotkey{Awake: "45"}, "Ctrl+Alt+6")
		s.SearchOnly, s.CalculatorOff, s.KeepTerminalOnBlur, s.ClipboardCopyOnly, s.AwakeScreenOff = true, true, true, true, true
		s.FontSize, s.NotesZoom = 99, 777
		s.TerminalLook, s.TerminalPosition = settings.LookGhostty, settings.PositionTop
		s.HiddenItems, s.HiddenGroups = []string{"app:x", "preset:q"}, []string{settings.GroupSystem}
		s.ShownItems = map[string][]string{settings.GroupSystem: {"action:lock"}}
		s.ClipboardIgnoredApps = &[]string{"b", "a"}
		a.Presets = []presets.Preset{{ID: "q", Name: "New", Dir: "/nowhere", Command: "x", Default: true}, a.Presets[0]}
		a.Here = a.Settled()
		want = a.Doc()
	})
	m.prefsChanged()
	m.refreshAppHotkeys(true)
	a, err := m.local().Now()
	if err != nil {
		t.Fatal(err)
	}
	if got := a.Doc(); !reflect.DeepEqual(got, want) {
		t.Errorf("set\n%s\ncame\n%s", got, want)
	}
	g := &gocast{dir: m.dir} // and once Gocast is opened again
	if err := g.loadSettings(); err != nil {
		t.Fatal(err)
	}
	g.loadPresets()
	if err := g.loadPresetsHere(); err != nil {
		t.Fatal(err)
	}
	if got := g.allSet().Doc(); !reflect.DeepEqual(got, want) {
		t.Errorf("read\n%s\ncame\n%s", got, want)
	}
}
