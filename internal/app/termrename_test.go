package app

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/termhost"
	"gocast/locales"
)

// renamePanel is a floating terminal showing, 1000×600 in English, with a
// tab of a preset for each title, the first showing, its panes in a fake
// terminal host (sent keeps what it was asked); each runs no program, and
// has a terminal where libghostty-vt is there. termFocused reports
// whether the keyboard is with the terminal showing, always true without
// libghostty-vt, where there is none; fieldFocused whether it is with the
// field of a tab being renamed.
func renamePanel(t *testing.T, titles ...string) (p *termPanel, tt *ui.Tester, sent *[]string, termFocused, fieldFocused func() bool) {
	t.Helper()
	inLocale(t, "en")
	old := startPane
	startPane = func(*termPanel, *session) {}
	t.Cleanup(func() { startPane = old })
	sent = new([]string)
	host := fakeHost("host", sent)
	g := &gocast{host: host}
	p = &termPanel{g: g, shown: true}
	g.term = p
	for i, title := range titles {
		p.keys++
		id := string(rune('a'+i)) + "1"
		pr := presets.Preset{ID: "p" + id, Name: title}
		g.presets = append(g.presets, pr)
		p.tabs = append(p.tabs, tabsOf(&session{key: p.keys, presetID: pr.ID, preset: pr, fontSize: 13, host: host, id: id})...)
	}
	tt = ui.NewTester(p.view, 1000, 600)
	tt.Frame()
	real := terminal.Load() == nil
	if real {
		for _, s := range p.sessions() {
			term, err := terminal.New(terminal.Options{
				Conn: newIdleConn(), Font: p.look.font(s.fontSize), Transparent: true, Theme: p.look.theme, DarkTheme: p.look.darkTheme,
				MinimumContrast: terminalContrast, Padding: terminal.Padding{X: -1, Y: -1}, NoExitMessage: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { term.Close() })
			s.term = term
		}
	}
	p.activate(0)
	settle(tt)
	termFocused = func() bool {
		s := p.current()
		return !real || s != nil && s.focus.el.Focused()
	}
	return p, tt, sent, termFocused, func() bool { return p.ren != nil && p.ren.input.Focused() }
}

// doubleClick double-clicks the element showing s: two clicks with no
// time between them, a while after any before, a frame passing while the
// second is held.
func doubleClick(t *testing.T, tt *ui.Tester, s string) {
	t.Helper()
	tt.Advance(time.Second)
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q among %q", s, tt.Texts())
	}
	tt.ClickCount(r.Center(), 1)
	tt.PressButton(r.Center(), 0, 2)
	tt.Frame()
	tt.ReleaseButton(r.Center(), 0)
	settle(tt)
}

// A double click on a tab not showing shows it with the first click and
// renames it with the second: what is typed replaces its title, all
// selected, Enter keeps it, in the host's meta of its pane, and the
// keyboard goes back to its terminal.
func TestRenameDoubleClick(t *testing.T) {
	p, tt, sent, termFocused, fieldFocused := renamePanel(t, "pi", "server")
	doubleClick(t, tt, "server")
	if p.active != 1 || !p.renaming(p.tabs[1]) || !fieldFocused() {
		t.Fatalf("after a double click: active %d, renaming %v, field %v", p.active, p.ren != nil, fieldFocused())
	}
	*sent = nil
	tt.Type("dev server")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	tb := p.tabs[1]
	if p.ren != nil || tb.title() != "dev server" || fieldFocused() {
		t.Fatalf("after Enter: renaming %v, title %q", p.ren != nil, tb.title())
	}
	if !slices.Contains(*sent, "host meta b1") || readMeta(tb.focus.meta()).Name != "dev server" {
		t.Errorf("the name not kept in the host: sent %q, meta %s", *sent, tb.focus.meta())
	}
	if !termFocused() {
		t.Error("the keyboard is not back with the terminal")
	}
	if !tt.HasText("dev server") {
		t.Error("the tab bar does not show the name")
	}
}

// The tab's context menu renames, and closes, the tab right-clicked,
// the tab showing staying, with the keyboard once the rename ends; a
// tab that closes while it is renamed ends the rename.
func TestRenameContextMenu(t *testing.T) {
	p, tt, _, termFocused, fieldFocused := renamePanel(t, "pi", "server", "logs")
	if err := tt.RightClick("server"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"Rename Tab", "-", "Close Tab"}; !slices.Equal(tt.Menu(), want) {
		t.Fatalf("menu %q, want %q", tt.Menu(), want)
	}
	if err := tt.ChooseMenuItem("Rename Tab"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if p.active != 0 || !p.renaming(p.tabs[1]) || !fieldFocused() {
		t.Fatalf("Rename Tab: active %d, renaming %v", p.active, p.ren != nil)
	}
	tt.Type("api")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if p.tabs[1].title() != "api" || p.active != 0 || !termFocused() {
		t.Fatalf("renamed: %q, active %d, terminal focused %v", p.tabs[1].title(), p.active, termFocused())
	}
	if err := tt.RightClick("logs"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Close Tab"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	var titles []string
	for _, tb := range p.tabs {
		titles = append(titles, tb.title())
	}
	if want := []string{"pi", "api"}; !slices.Equal(titles, want) || p.active != 0 {
		t.Fatalf("Close Tab: tabs %q, active %d", titles, p.active)
	}
	p.startRename(p.tabs[1])
	p.closeTab(p.tabs[1])
	if p.ren != nil {
		t.Error("the tab renamed closed, still renaming")
	}
}

// ⌘T, ⌘W and the other shortcuts keep the name typed first, then do
// what they do; a click elsewhere, or the window losing the keyboard,
// keeps it too.
func TestRenameShortcutsKeepName(t *testing.T) {
	p, tt, _, _, _ := renamePanel(t, "pi", "server")
	doubleClick(t, tt, "pi")
	tt.Type("one")
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyT)
	settle(tt)
	if p.tabs[0].name != "one" || len(p.tabs) != 3 || p.active != 2 || p.ren != nil {
		t.Fatalf("⌘T: name %q, %d tabs, active %d", p.tabs[0].name, len(p.tabs), p.active)
	}
	p.startRename(p.tabs[1])
	settle(tt)
	tt.Type("two")
	settle(tt)
	tt.Key(ui.Cmd, ui.KeyW) // closes the new tab, showing
	settle(tt)
	if p.tabs[1].name != "two" || len(p.tabs) != 2 || p.ren != nil {
		t.Fatalf("⌘W: name %q, %d tabs", p.tabs[1].name, len(p.tabs))
	}
	doubleClick(t, tt, "one") // not showing: the first click shows it
	if !p.renaming(p.tabs[0]) {
		t.Fatal("not renaming")
	}
	tt.Type("three")
	settle(tt)
	if err := tt.Click("two"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if p.tabs[0].name != "three" || p.active != 1 || p.ren != nil {
		t.Fatalf("a click on another tab: name %q, active %d", p.tabs[0].name, p.active)
	}
	doubleClick(t, tt, "three")
	tt.Type("four")
	settle(tt)
	tt.SetFocused(false)
	settle(tt)
	if p.tabs[0].name != "four" || p.ren != nil {
		t.Fatalf("the window lost the keyboard: name %q, renaming %v", p.tabs[0].name, p.ren != nil)
	}
}

// A tab's name comes back with it after a restart, a split tab's from
// the latest of its panes' trees, not from a pane's of before.
func TestRenameRestored(t *testing.T) {
	m := func(name, group string, rev int, ids ...string) json.RawMessage {
		tm := tabMeta{Name: name, Tab: group}
		if group != "" {
			tm.Split = &splitMeta{Rev: rev, Root: &nodeMeta{Dir: "right", Ratio: 0.5, A: &nodeMeta{ID: ids[0]}, B: &nodeMeta{ID: ids[1]}}}
		}
		b, _ := json.Marshal(tm)
		return b
	}
	var panes []restoredPane
	for _, ts := range []termhost.Session{
		{ID: "a", Meta: m("api", "", 0)},
		{ID: "b", Meta: m("old", "g", 1, "b", "c")},
		{ID: "c", Meta: m("new", "g", 2, "b", "c")},
		{ID: "d", Meta: m("", "", 0)},
	} {
		panes = append(panes, restoredPane{&session{id: ts.ID}, readMeta(ts.Meta)})
	}
	key := 0
	tabs := restoredTabs(panes, "", func() int { key++; return key })
	var names []string
	for _, tb := range tabs {
		names = append(names, tb.name)
	}
	if want := []string{"api", "new", ""}; !slices.Equal(names, want) {
		t.Fatalf("names %q, want %q", names, want)
	}
	s := &session{id: "x", fontSize: 13}
	tb := newTabOf(1, s)
	tb.name = "api"
	if readMeta(s.meta()).Name != "api" {
		t.Errorf("meta %s without the name", s.meta())
	}
}

// namingBackend is Rex, a fake one, which tells the windows the user
// named.
type namingBackend struct{ fakeBackend }

func (b namingBackend) setWindowName(win, name string) error {
	return b.tell("name " + win + " " + name)
}

// A tab of Rex's is named by its window's label in Rex, not kept as
// Gocast's (so that Gocast never labels over it); a view with the name
// keeps it; cleared, the window takes the automatic title as Gocast's
// label again. A name Rex.app gave while the tab was renamed here gives
// way to the one typed here.
func TestRenameRex(t *testing.T) {
	p, _, rexH, sent := rexPanel(t)
	rexH.backend = func(string, bool) (termBackend, error) {
		return namingBackend{fakeBackend{name: "rex", sent: sent}}, nil
	}
	inLocale(t, "en")
	p.shown = true
	p.tabs = tabsOf(&session{key: 1, host: rexH, id: "r1", fontSize: 13})
	p.active = 0
	tb := p.tabs[0]
	win := func(label string) rex.View {
		w := rexWin("w1", "r1")
		w.Label = label
		return rex.View{Windows: []rex.Window{w}}
	}
	p.syncRex(win(""))
	if tb.rexWindow != "w1" {
		t.Fatalf("window %q", tb.rexWindow)
	}
	tt := ui.NewTester(p.view, 1000, 600)
	settle(tt)
	doubleClick(t, tt, tb.title())
	tt.Type("build")
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if !slices.Contains(*sent, "rex name w1 build") || tb.title() != "build" || tb.name != "" {
		t.Fatalf("renamed: sent %q, title %q, name %q", *sent, tb.title(), tb.name)
	}
	if l := p.g.rexStore.label("w1"); l != "" {
		t.Errorf("kept as Gocast's label: %q", l)
	}
	p.syncRex(win("build"))
	p.labelTab(tb)
	if tb.title() != "build" {
		t.Errorf("after a view with the name: %q", tb.title())
	}

	*sent = nil
	doubleClick(t, tt, "build")
	tt.Type("mine")
	settle(tt)
	p.syncRex(win("theirs")) // renamed in Rex.app meanwhile
	tt.Key(0, ui.KeyEnter)
	settle(tt)
	if !slices.Contains(*sent, "rex name w1 mine") || tb.title() != "mine" {
		t.Fatalf("renamed in Rex.app meanwhile: sent %q, title %q", *sent, tb.title())
	}

	p.applyName(tb, "")
	if tb.rexTitle() != "" || tb.rexLabelSet != locales.TermTabDefault() || tb.title() != locales.TermTabDefault() {
		t.Errorf("cleared: title %q, Gocast's label %q", tb.title(), tb.rexLabelSet)
	}
}

// A tab just made in Rex, whose window a view had before its block's id
// came back (the view read as the block was made and joined), knows its
// window as the id comes, without another change of Rex's: renamed, its
// window is labeled.
func TestRenameRexJustMade(t *testing.T) {
	p, _, rexH, sent := rexPanel(t)
	rexH.backend = func(string, bool) (termBackend, error) {
		return namingBackend{fakeBackend{name: "rex", sent: sent}}, nil
	}
	inLocale(t, "en")
	p.rexReady = true
	s := &session{key: 1, host: rexH, fontSize: 13}
	p.tabs = tabsOf(s)
	p.active = 0
	tb := p.tabs[0]
	p.rexPending = 1 // being made (connect)
	p.syncRex(rex.View{Windows: []rex.Window{rexWin("w1", "r1")}})
	if len(p.tabs) != 1 || tb.rexWindow != "" {
		t.Fatalf("while made: tabs %q, window %q", tabIDs(p), tb.rexWindow)
	}
	s.id = "r1" // made
	p.rexPending = 0
	p.rexReplay()
	if len(p.tabs) != 1 || tb.rexWindow != "w1" || !p.rexSeen["r1"] {
		t.Fatalf("made: tabs %q, window %q, seen %v", tabIDs(p), tb.rexWindow, p.rexSeen["r1"])
	}
	p.applyName(tb, "build")
	if !slices.Contains(*sent, "rex name w1 build") || tb.title() != "build" {
		t.Errorf("renamed: sent %q, title %q", *sent, tb.title())
	}
}
