package app

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notesync"
	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/internal/settings"
	"gocast/locales"
)

// fakeSetSync stands for the sync of the settings: it stands as st, has news
// to say, and keeps what it was asked in did.
type fakeSetSync struct {
	st   notesync.State
	news setsync.News
	did  []string
}

func (f *fakeSetSync) Status() notesync.Status { return notesync.Status{State: f.st} }
func (f *fakeSetSync) News() setsync.News {
	n := f.news
	n.Taken = slices.Clone(n.Taken)
	return n
}
func (f *fakeSetSync) SetOn(on bool) { f.did = append(f.did, fmt.Sprint("on ", on)) }
func (f *fakeSetSync) Look()         {}
func (f *fakeSetSync) Check()        { f.did = append(f.did, "check") }
func (f *fakeSetSync) Dismiss(key string) {
	f.news.Taken = slices.DeleteFunc(f.news.Taken, func(t setsync.Taken) bool { return t.Key == key })
}
func (f *fakeSetSync) Said(taken []setsync.Taken) {
	for i := range f.news.Taken {
		for _, t := range taken {
			if t.Key == f.news.Taken[i].Key {
				f.news.Taken[i].Said = true
			}
		}
	}
}
func (f *fakeSetSync) ReplacedSeen() { f.news.Replaced = 0 }

// TestStatusLines is the card's lines by how both stand: what stops both
// alone, each one's failure on its own, Synced only of both.
func TestStatusLines(t *testing.T) {
	p, _, f := prefsOn(t, pageSync)
	s := &fakeSetSync{}
	p.g.settingsSync = s
	missing, trouble := locales.SyncMissing(3), locales.SyncSettingsFailed()
	const off = notesync.Off
	for _, c := range []struct {
		notes, set notesync.State
		want       []string
	}{
		{off, off, nil},
		{notesync.Synced, off, []string{locales.SyncSynced()}},
		{off, notesync.Synced, []string{locales.SyncSynced()}},
		{notesync.Synced, notesync.Synced, []string{locales.SyncSynced()}},
		{notesync.Synced, notesync.Syncing, []string{locales.SyncSyncing()}},
		{notesync.Syncing, notesync.Synced, []string{locales.SyncSyncing()}},
		{notesync.Synced, notesync.Offline, []string{locales.SyncOffline()}},
		{notesync.NoDrive, notesync.NoDrive, []string{locales.SyncNoDrive()}},
		{notesync.NoDrive, notesync.Failed, []string{locales.SyncNoDrive()}},
		{notesync.Failed, notesync.NoPermission, []string{locales.SyncNoPermission()}},
		{notesync.Lost, notesync.Lost, []string{locales.SyncLost()}},
		{notesync.Synced, notesync.Lost, []string{locales.SyncLost()}},
		{notesync.Lost, notesync.NoPermission, []string{locales.SyncLost()}},
		{notesync.Full, notesync.Synced, []string{locales.SyncFull()}},
		{notesync.Failed, notesync.Synced, []string{locales.SyncFailed()}},
		{notesync.Synced, notesync.Failed, []string{trouble}},
		{notesync.Offline, notesync.Failed, []string{trouble}},
		{notesync.Failed, notesync.Failed, []string{locales.SyncFailed(), trouble}},
		{notesync.Missing, notesync.Failed, []string{missing, trouble}},
		{notesync.Missing, notesync.Synced, []string{missing}},
		{off, notesync.Missing, []string{locales.SyncSyncing()}},
	} {
		p.g.settings.SyncNotes, p.g.settings.SyncSettings = c.notes != off, c.set != off
		s.st = c.set
		f.say(c.notes, 3)
		f.advance(10 * time.Second)
		var got []string
		for _, l := range p.g.statusLines() {
			got = append(got, l.text)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("notes %v, settings %v: %q, want %q", c.notes, c.set, got, c.want)
		}
	}
}

// Relaunch Gocast asks first only where it ends commands, those of terminals
// that run in Gocast itself; and where iCloud Drive can't be read after it
// either, the button is gone.
func TestReopenToRead(t *testing.T) {
	p, tt, f := prefsOn(t, pageSync)
	asked, opened, yes, again := 0, 0, false, false
	oldAsk, oldOpen, oldAgain := sysConfirmReopen, sysReopenToRead, sysReopenedToRead
	t.Cleanup(func() { sysConfirmReopen, sysReopenToRead, sysReopenedToRead = oldAsk, oldOpen, oldAgain })
	sysConfirmReopen = func() bool { asked++; return yes }
	sysReopenToRead = func() { opened++ }
	sysReopenedToRead = func() bool { return again }
	notesOn(p)
	say := func(st notesync.State) {
		f.say(st, 0)
		f.advance(10 * time.Second)
		tt.Frame()
	}
	say(notesync.Lost)
	for _, c := range []struct {
		name          string
		tabs          []*tab
		yes           bool
		asked, opened int
	}{
		{"no terminal", nil, false, 0, 1},
		{"one of the host's", []*tab{{root: &pane{s: &session{term: new(terminal.Terminal), conn: new(hostConn)}}}}, false, 0, 1},
		{"one of its own, no", []*tab{{root: &pane{s: &session{term: new(terminal.Terminal)}}}}, false, 1, 0},
		{"one of its own, yes", []*tab{{root: &pane{s: &session{term: new(terminal.Terminal)}}}}, true, 1, 1},
	} {
		asked, opened, yes = 0, 0, c.yes
		p.g.term = &termPanel{g: p.g, tabs: c.tabs}
		click(t, tt, locales.SyncReopen())
		if asked != c.asked || opened != c.opened {
			t.Errorf("%s: asked %d times, opened %d times", c.name, asked, opened)
		}
	}
	p.g.term = nil
	again = true
	say(notesync.NoPermission)
	if !tt.HasText(locales.SyncStillLost()) || tt.HasText(locales.SyncReopen()) {
		t.Errorf("%q", tt.Texts())
	}
}

// The second tile's switch turns the sync of the settings on and off, and is
// kept; a click beside it, on the drawing, turns nothing.
func TestSettingsSwitch(t *testing.T) {
	p, tt, _ := prefsOn(t, pageSync)
	s := &fakeSetSync{}
	p.g.settingsSync = s
	sw, ok := tt.AccessByRole(ui.RoleSwitch, locales.SyncSettingsLabel())
	if !ok {
		t.Fatal("no switch")
	}
	tt.ClickAt(ui.Point{X: sw.Bounds.X - 60, Y: sw.Bounds.Y - syncArtHeight/2})
	tt.Frame()
	if p.g.settings.SyncSettings || len(s.did) != 0 {
		t.Fatalf("the drawing turned it on: %q", s.did)
	}
	for _, on := range []bool{true, false} {
		click(t, tt, locales.SyncSettingsLabel())
		if saved := savedSettings(t, p.g); p.g.settings.SyncSettings != on || saved.SyncSettings != on || saved.SyncNotes {
			t.Errorf("want %v: %v, saved %v", on, p.g.settings.SyncSettings, saved.SyncSettings)
		}
	}
	if !slices.Equal(s.did, []string{"on true", "on false"}) {
		t.Errorf("asked %q", s.did)
	}
}

// What iCloud's settings replaced is said till the page is left, with the
// folder of what was here.
func TestReplacedSaid(t *testing.T) {
	old := sysReveal
	t.Cleanup(func() { sysReveal = old })
	var shown []string
	sysReveal = func(path string) { shown = append(shown, path) }
	for _, how := range []string{"another page", "hidden"} {
		p, tt, f := prefsOn(t, pageSync)
		s := &fakeSetSync{st: notesync.Synced, news: setsync.News{Replaced: 5, Backup: "/before"}}
		p.g.settingsSync = s
		p.g.settings.SyncSettings = true
		f.say(notesync.Off, 0)
		tt.Frame()
		if !tt.HasText(locales.SyncReplaced(5)) || !tt.HasText(locales.SyncSynced()) {
			t.Fatalf("not said: %q", tt.Texts())
		}
		shown = nil
		click(t, tt, locales.ActionShowInFinder())
		if !slices.Equal(shown, []string{"/before"}) || s.news.Replaced != 5 {
			t.Errorf("Show in Finder: %q, %d", shown, s.news.Replaced)
		}
		if how == "hidden" {
			p.leftPage(true)
		} else {
			p.goTo(pageAbout)
			p.goTo(pageSync)
		}
		tt.Advance(time.Second)
		if s.news.Replaced != 0 || tt.HasText(locales.SyncReplaced(5)) {
			t.Errorf("%s: said still", how)
		}
	}
}

// Another app has a shortcut here: its row says so, what is set stays, and
// it works again once the app is gone.
func TestTakenHereRow(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent"})
	h := settings.Hotkey{Preset: "p"}
	m.keys.refuse["Ctrl+Alt+1"], m.keys.refuse["Ctrl+Alt+L"] = true, true
	m.arrive(t, nil, func(a *setsync.All) {
		a.Settings.SetHotkey(h, "Ctrl+Alt+1")
		a.Settings.TerminalShortcut = "Ctrl+Alt+L"
	})
	m.settings.SyncSettings = true
	p := m.prefs
	p.enterShortcuts()
	for _, id := range []string{"preset:p", "own:2"} {
		if n := p.rowNote(p.hkRowByID(id)); !n.warn || n.dismiss || n.text != locales.HotkeyTakenHere() || n.tip != locales.HotkeyTakenHereTip() {
			t.Errorf("%s says %+v", id, n)
		}
	}
	if p.standing(2) != "" {
		t.Errorf("said twice: %q", p.standing(2))
	}
	a, err := m.local().Now()
	if err != nil || a.Settings.Hotkey(h) != "Ctrl+Alt+1" || a.Settings.TerminalShortcut != "Ctrl+Alt+L" {
		t.Errorf("what is set changed: %q, %q, %v", a.Settings.Hotkey(h), a.Settings.TerminalShortcut, err)
	}
	clear(m.keys.refuse)
	m.retryOwnShortcuts()
	if p.problem[2] != "" || m.terminalKey != "Ctrl+Alt+L" || p.rowNote(p.hkRowByID("own:2")).text != "" {
		t.Errorf("the app gone: %q, %q", p.problem[2], m.terminalKey)
	}
}

// tookKey has Notes' shortcut go to Calendar, say, on another Mac.
func tookKey() []setsync.Taken {
	return []setsync.Taken{{Key: setsync.KeyOf(0, settings.Hotkey{App: "com.apple.Notes"}), Accel: "Ctrl+Alt+C", By: setsync.KeyOf(0, settings.Hotkey{App: "com.apple.Safari"})}}
}

// A shortcut that went to another says so in its row, till its × or another
// is set.
func TestGivenRow(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	s := &fakeSetSync{news: setsync.News{Taken: tookKey()}}
	p.g.settingsSync = s
	p.changed()
	tt.Frame()
	r := p.hkRowByID("app:com.apple.Notes")
	if n := p.rowNote(r); n.warn || !n.dismiss || n.text != locales.HotkeyGiven("⌃⌥C", "Safari") {
		t.Fatalf("says %+v", n)
	}
	if id := p.revealShortcut(0, r.item); id != r.id {
		t.Errorf("shows %q", id)
	}
	tt.Advance(time.Second)
	if y := p.scrollOf(pageShortcuts).Y(); y == 0 || p.hk.flash != r.id {
		t.Errorf("not pointed out: scrolled to %v, %q", y, p.hk.flash)
	}
	tt.Advance(2 * time.Second)
	click(t, tt, dismissLabel())
	if len(s.news.Taken) != 0 || p.rowNote(p.hkRowByID(r.id)).text != "" {
		t.Errorf("dismissed: %v", s.news.Taken)
	}
}

// The search panel says it once; its button opens Settings at the row.
func TestGivenCapsule(t *testing.T) {
	l, tt, _ := hotkeyPanel(t, "en")
	g := l.g
	g.prefs = makePrefs(g)
	g.prefs.page = pageGeneral
	old := sysShowSettings
	t.Cleanup(func() { sysShowSettings = old })
	sysShowSettings = func(p *prefsWindow, page string) { p.page = page }
	s := &fakeSetSync{news: setsync.News{Taken: tookKey()}}
	g.settingsSync = s
	said := locales.HotkeyGivenSaid("⌃⌥C", "Safari", "Notes")
	show := func() {
		l.enterSearch(time.Now())
		l.input.Focus()
		tt.Frame()
		tt.Type("n")
		tt.Frame()
		tt.Frame()
	}
	show()
	if !tt.HasText(said) || !s.news.Taken[0].Said {
		t.Fatalf("not said: %q", tt.Texts())
	}
	click(t, tt, locales.HotkeyGivenSet())
	if g.prefs.page != pageShortcuts || g.prefs.hk.reveal != "app:com.apple.Notes" || l.shown {
		t.Errorf("Set Shortcut: page %q, row %q, the panel %v", g.prefs.page, g.prefs.hk.reveal, l.shown)
	}
	l.leave(time.Now())
	show()
	if tt.HasText(said) {
		t.Error("said again")
	}
}

// What comes waits while the search panel's recorder listens, or changes to
// a preset are neither saved nor canceled.
func TestArriveWaits(t *testing.T) {
	m := newSetMac(t, presets.Preset{ID: "p", Name: "Agent"})
	m.launcher.startRecorder(settings.Hotkey{Preset: "p"}, "Agent", entry{})
	if !m.settingNow() {
		t.Error("recording in the search panel: not busy")
	}
	m.launcher.stopRecorder()
	p := m.prefs
	p.edit("p")
	p.draftName.Set("Mine")
	p.editing.Set(false) // Escape, before the editor shows again
	if !m.settingNow() {
		t.Error("changes unsaved: not busy")
	}
	p.endEdit()
	if m.settingNow() {
		t.Error("canceled: busy")
	}
	m.arrive(t, nil, func(a *setsync.All) { a.Settings.SearchOnly = true })
	if !m.settings.SearchOnly {
		t.Error("did not arrive after")
	}
}

// TestNewsPictures draws what the sync shows into the folder GOCAST_NEWS
// names.
func TestNewsPictures(t *testing.T) {
	dir := newsPictures(t)
	save := func(tt *ui.Tester, name string) {
		t.Helper()
		tt.Advance(3 * time.Second)
		savePicture(t, tt, filepath.Join(dir, name+".png"))
	}
	settingsOn := func(locale, page string) (*prefsWindow, *ui.Tester) {
		p, tt, _ := hotkeyPrefs(t, locale)
		useFakeUpdater(t, p.g)
		f := useFakeSync(t, p.g)
		p.g.term = &termPanel{g: p.g, active: -1}
		p.g.settingsSync = &fakeSetSync{st: notesync.Synced}
		p.g.settings.SyncNotes, p.g.settings.SyncSettings = true, true
		p.on(&p.g.settings.SyncNotes, true).Set(true)
		p.on(&p.g.settings.SyncSettings, true).Set(true)
		f.say(notesync.Synced, 0)
		p.goTo(page)
		tt.SetScale(2)
		return p, tt
	}
	_, tt := settingsOn("zh-Hans", pageSync)
	save(tt, "sync")
	tt.SetDark(true)
	save(tt, "sync-dark")
	_, tt = settingsOn("en", pageSync)
	save(tt, "sync-en")

	p, tt := settingsOn("zh-Hans", pageShortcuts)
	p.g.settingsSync.(*fakeSetSync).news.Taken = tookKey()
	p.changed()
	p.revealShortcut(0, settings.Hotkey{App: "com.apple.Notes"})
	tt.Advance(100 * time.Millisecond)
	tt.Advance(300 * time.Millisecond)
	savePicture(t, tt, filepath.Join(dir, "clash.png"))

	p, tt = settingsOn("zh-Hans", pagePresets)
	p.g.presets = []presets.Preset{{ID: "p", Name: "api · 日志", Dir: "~/Projects/api", Command: "tail -f log/development.log"}}
	p.g.presetsHere = setsync.Here{"p": {Names: []string{"API_KEY", "LOG_LEVEL"}, Missing: []string{"API_KEY", "LOG_LEVEL"}}}
	p.edit("p")
	save(tt, "editor")

	m := newWaitMac(t)
	inLocale(t, "zh-Hans")
	m.presets = []presets.Preset{{ID: "f", Name: "my-app · pi", Dir: "~/Projects/my-app", Command: "pi"}}
	m.term.readConf()
	m.term.applyLook(m.term.prefs)
	m.tt.SetScale(2)
	m.open("f")
	m.frames()
	save(m.tt, "nofolder")
}
