package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/internal/termhost"
	"gocast/locales"
)

// A tab's terminal in Rex starts as the terminal host starts it: a
// preset's command run directly, its environment through env(1), as Rex
// passes none, at the view's size; a plain terminal, Rex's login shell;
// either closing its block as it ends.
func TestRexShell(t *testing.T) {
	plain := rexShell(termhost.CreateRequest{Dir: "/tmp"}, "Terminal")
	if plain.Direct || plain.Command != nil || plain.Dir != "/tmp" || plain.Label != "Terminal" || !plain.CloseOnExit {
		t.Errorf("a plain terminal: %+v", plain)
	}
	argv := []string{"/bin/zsh", "-lic", "pi"}
	sh := rexShell(termhost.CreateRequest{Argv: argv, Env: []string{"A=1", "B=x y"}, Cols: 80, Rows: 24, CellW: 8, CellH: 17}, "Agent")
	want := []string{"/usr/bin/env", "A=1", "B=x y", "/bin/zsh", "-lic", "pi"}
	if !sh.Direct || !slices.Equal(sh.Command, want) || sh.Size != (rex.Size{Cols: 80, Rows: 24, CellWidth: 8, CellHeight: 17}) {
		t.Errorf("a preset: %+v, want %q", sh, want)
	}
	if sh := rexShell(termhost.CreateRequest{Env: []string{"A=1"}}, ""); !sh.Direct || len(sh.Command) != 4 || sh.Command[2] != presets.UserShell() || sh.Command[3] != "-l" {
		t.Errorf("an environment alone: %+v, want the user's login shell through env", sh)
	}
}

// The session's windows list as the host lists its terminals: in their
// windows' order, a window of two a split tab in its tab's place, with
// what Gocast keeps of each block; a window made in Rex.app, which Gocast
// never placed, after them; a preset's block done once its command ended.
func TestRexSessions(t *testing.T) {
	store := loadRexStore(filepath.Join(t.TempDir(), rexStoreName))
	meta, _ := json.Marshal(tabMeta{PresetID: "p1", Preset: &presets.Preset{ID: "p1", Command: "pi"}, Seq: 3, Dir: "/tmp/a"})
	store.setMeta("a", meta)
	term := func(id string) rex.Block { return rex.Block{ID: id, Label: "shell", Flavor: rex.ShellFlavor} }
	v := rex.View{Windows: []rex.Window{
		{ID: "w1", FocusedBlockID: "b", Layers: []rex.Layer{{Kind: "tiled", Blocks: []rex.Block{term("a"), term("b")}, Layout: &rex.Node{Split: &rex.Split{
			Direction: "vertical", Ratio: 0.25, Before: rex.Node{BlockID: "a"}, After: rex.Node{BlockID: "b"},
		}}}}},
		{ID: "w2", Layers: []rex.Layer{{Kind: "tiled", Blocks: []rex.Block{term("c"), {ID: "web", Flavor: "com.example.web"}}, Layout: &rex.Node{BlockID: "c"}}}},
	}}
	list := rexSessions(v, store, func(id string) bool { return id == "a" })
	if len(list) != 3 || list[0].ID != "a" || list[1].ID != "b" || list[2].ID != "c" {
		t.Fatalf("listed %+v", list)
	}
	a, b, c := readMeta(list[0].Meta), readMeta(list[1].Meta), readMeta(list[2].Meta)
	if a.Seq != 3 || b.Seq != 3 || a.Tab != "w1" || b.Tab != "w1" || a.Dir != "/tmp/a" || a.PresetID != "p1" {
		t.Errorf("the split window's blocks: %+v, %+v", a, b)
	}
	if s := a.Split; s == nil || s.Root.Dir != "down" || s.Root.Ratio != 0.25 || s.Root.A.ID != "a" || s.Root.B.ID != "b" || s.Focus != "b" {
		t.Errorf("the split: %+v", s)
	}
	if !list[0].Done || list[1].Done {
		t.Errorf("done: %v %v, want the preset's ended only", list[0].Done, list[1].Done)
	}
	if c.Seq <= a.Seq || c.Tab != "" || c.Split != nil {
		t.Errorf("Rex.app's window: %+v, want after the others, a tab alone", c)
	}
	if rexWindowLabel(rex.Window{ID: "0123456789abcdef", Label: "Window 89abcdef"}) != "" || rexWindowLabel(rex.Window{ID: "0123456789abcdef", Label: "Mine"}) != "Mine" {
		t.Error("a window's own label from Rex, or the user's")
	}
}

// Only the Gocast installed runs its tabs in Rex's session "Gocast"; a
// dev or unbundled build, whose terminal host has a folder of its own,
// has a session of its own too, never the installed one's.
func TestRexSessionFor(t *testing.T) {
	dir := t.TempDir()
	if got := rexSessionFor(termHostDir(dir, "com.hugo.gocast", false), dir); got != rex.SessionLabel {
		t.Fatalf("installed: %q", got)
	}
	seen := map[string]bool{}
	for _, c := range []struct {
		id  string
		dev bool
	}{{"com.hugo.gocast", true}, {"com.hugo.gocast.dev", false}, {"", false}} {
		got := rexSessionFor(termHostDir(dir, c.id, c.dev), dir)
		if got == rex.SessionLabel || !strings.HasPrefix(got, rex.SessionLabel+" (") || seen[got] {
			t.Errorf("%+v: %q", c, got)
		}
		seen[got] = true
	}
	if got := rexSessionFor(filepath.Join(dir, "dev-terminals", "unbundled"), dir); got != "Gocast (unbundled)" {
		t.Errorf("go build: %q", got)
	}
}

// What Gocast keeps of its blocks in Rex lasts from one Gocast to the
// next, in its tabs' order; blocks and windows gone from the session go
// from it.
func TestRexStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), rexStoreName)
	s := loadRexStore(path)
	if s.used() {
		t.Fatal("a new store keeps something")
	}
	m := func(seq int) json.RawMessage { b, _ := json.Marshal(tabMeta{Seq: seq}); return b }
	s.setMeta("b", m(5))
	s.setMeta("a", m(2))
	s.setLabel("w1", "Agent")
	s.setLabel("w9", "Gone")
	s.setActive("b")
	s = loadRexStore(path)
	list, active := s.stored()
	if len(list) != 2 || list[0].ID != "a" || list[1].ID != "b" || active != "b" || s.label("w1") != "Agent" {
		t.Fatalf("read back %+v, active %q", list, active)
	}
	s.keep(rex.View{Windows: []rex.Window{{ID: "w1", Layers: []rex.Layer{{Kind: "tiled", Blocks: []rex.Block{{ID: "a"}}}}}}})
	s = loadRexStore(path)
	if list, _ := s.stored(); len(list) != 1 || list[0].ID != "a" || s.label("w9") != "" || s.label("w1") != "Agent" {
		t.Errorf("after keep: %+v, labels %+v", list, s.st.Labels)
	}
	s.drop("a")
	if s.used() {
		t.Error("dropped, still used")
	}
}

// rexPanel is a panel whose new tabs open in Rex, a fake one, beside a
// fake terminal host.
func rexPanel(t *testing.T) (p *termPanel, host, rexH *termHost, sent *[]string) {
	t.Helper()
	t.Setenv(rex.EnvAvailable, "1")
	sent = new([]string)
	host, rexH = fakeHost("host", sent), fakeHost("rex", sent)
	g := &gocast{host: host, rexHost: rexH, rexStore: loadRexStore(filepath.Join(t.TempDir(), rexStoreName))}
	g.settings.SetTermBackend(settings.BackendRex)
	p = &termPanel{g: g, active: -1}
	g.term = p
	return p, host, rexH, sent
}

// Settings choosing Rex, a new tab opens there, its splits too; choosing
// Gocast again, the next opens in the terminal host.
func TestNewTabInRex(t *testing.T) {
	p, host, rexH, _ := rexPanel(t)
	p.newTab(nil)
	if s := p.tabs[0].focus; s.host != rexH || !p.isRexTab(p.tabs[0]) {
		t.Fatalf("the new tab runs in %p, want Rex's %p", s.host, rexH)
	}
	p.split(splitDown)
	if s := p.tabs[0].focus; s.host != rexH || s.splitFrom == nil || !s.splitDown {
		t.Errorf("its split: %+v", s)
	}
	p.g.settings.SetTermBackend(settings.BackendGocast)
	p.newTab(nil)
	if s := p.tabs[1].focus; s.host != host || p.isRexTab(p.tabs[1]) {
		t.Errorf("Gocast chosen again, the new tab runs in %p, want %p", s.host, host)
	}
	p.g.settings.SetTermBackend(settings.BackendRex)
	t.Setenv(rex.EnvAvailable, "0") // Rex.app removed since
	p.newTab(nil)
	if s := p.tabs[2].focus; s.host != host {
		t.Errorf("Rex chosen but gone, the new tab runs in %p, want Gocast's %p", s.host, host)
	}
}

// The tabs of both backends come back in the order they had, whichever
// answers first, before a tab opened meanwhile.
func TestRestoredTabsOfBothBackends(t *testing.T) {
	p, host, rexH, _ := rexPanel(t)
	m := func(seq int) json.RawMessage { b, _ := json.Marshal(tabMeta{Seq: seq}); return b }
	p.tabs = tabsOf(&session{key: 99, host: host})
	p.tabs[0].seq = 1
	p.active = 0
	p.addRestored(rexH, []termhost.Session{{ID: "r2", Meta: m(2)}, {ID: "r4", Meta: m(4)}}, "r4")
	p.addRestored(host, []termhost.Session{{ID: "h1", Meta: m(1)}, {ID: "h3", Meta: m(3)}}, "")
	var ids []string
	for _, t := range p.tabs {
		ids = append(ids, t.focus.id)
	}
	if want := []string{"h1", "r2", "h3", "r4", ""}; !slices.Equal(ids, want) {
		t.Fatalf("tabs %q, want %q", ids, want)
	}
	if p.active != 4 {
		t.Errorf("active %d, want the tab opened meanwhile", p.active)
	}
	if !p.isRexTab(p.tabs[1]) || p.isRexTab(p.tabs[2]) {
		t.Error("each tab in its own backend")
	}
}

// Rex out of reach, its tabs keep their terminals for the grace, then say
// so in their place; a pane that could not start says so at once; the
// terminal host's tabs never do; Rex back, the pill says so for its time.
func TestRexCovers(t *testing.T) {
	p, host, rexH, _ := rexPanel(t)
	rt := newTabOf(1, &session{key: 1, host: rexH, id: "r"})
	ht := newTabOf(2, &session{key: 2, host: host, id: "h"})
	now := time.Now()
	p.rexDropped(false)
	if p.rexCovers(rt, now) {
		t.Error("covered at once")
	}
	if !p.rexCovers(rt, now.Add(rexGrace+time.Millisecond)) || p.rexCovers(ht, now.Add(time.Hour)) {
		t.Error("after the grace: Rex's tab not covered, or the host's covered")
	}
	p.rexUp()
	if p.rexCovers(rt, now.Add(time.Hour)) || p.rexPillShown(rt, time.Now()) {
		t.Error("back before it was said: still covered, or the pill shown")
	}
	rt.focus.rexOff = true
	if !p.rexCovers(rt, now) {
		t.Error("a pane that could not start not covered")
	}
	p.rexDropped(true)
	p.rexSaid = true // shown
	p.rexUp()
	if !p.rexPillShown(rt, time.Now()) || p.rexPillShown(rt, time.Now().Add(rexPillFor)) || p.rexPillShown(ht, time.Now()) {
		t.Error("the pill: not for its time over Rex's tab alone")
	}
}

// Over a tab of Rex's out of reach the panel says so, with Try Again and
// Open Settings, read out once; the tab bar stays.
func TestRexEmptyState(t *testing.T) {
	inLocale(t, "zh-Hans")
	p, _, rexH, _ := rexPanel(t)
	s := &session{key: 1, host: rexH, id: "r", rexOff: true}
	p.tabs = []*tab{newTabOf(1, s)}
	p.active = 0
	tt := ui.NewTester(func(c *ui.Context) { p.rexEmpty(c, tokensFor(c)) }, 600, 300)
	tt.Frame()
	for _, text := range []string{locales.TermRexUnreachable(), locales.TermRexRetry(), locales.TermRexOpenSettings()} {
		if !tt.HasText(text) {
			t.Errorf("%q not shown: %q", text, tt.Texts())
		}
	}
	if !p.rexAnnounced || !p.rexSaid {
		t.Error("not read out")
	}
}

// 终端运行在 shows first on the terminal's page only with Rex installed,
// or chosen; switching, it says for a while that open tabs stay, then
// what the option does, or, Rex chosen out of reach, that it can't be
// reached.
func TestPrefsBackendRow(t *testing.T) {
	for _, avail := range []string{"0", "1"} {
		t.Run(avail, func(t *testing.T) {
			t.Setenv(rex.EnvAvailable, avail)
			old := sysRexTestConnect
			t.Cleanup(func() { sysRexTestConnect = old })
			var connErr error
			sysRexTestConnect = func() error { return connErr }
			p, tt := prefsWindowTester(t, "zh-Hans", pagePresets, nil)
			p.checkRex()
			tt.Frame()
			if tt.HasText(locales.GeneralTermBackend()) != (avail == "1") {
				t.Fatalf("Rex installed %s: the row shown %v", avail, !(avail == "1"))
			}
			if avail == "0" {
				return
			}
			if !tt.HasText(locales.GeneralTermBackendGocastHint()) {
				t.Errorf("no note for Gocast: %q", tt.Texts())
			}
			sel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.GeneralTermBackend())
			if !ok {
				t.Fatalf("no select: %+v", tt.AccessAll())
			}
			tt.ClickAt(sel.Bounds.X+sel.Bounds.W/2, sel.Bounds.Y+sel.Bounds.H/2)
			tt.Frame()
			if err := tt.Click(locales.GeneralTermBackendRex()); err != nil {
				t.Fatal(err)
			}
			tt.Frame()
			if p.g.settings.TermBackend() != settings.BackendRex {
				t.Fatalf("chose %q", p.g.settings.TermBackend())
			}
			if s, err := settings.Load(p.g.settingsPath()); err != nil || s.TermBackend() != settings.BackendRex {
				t.Errorf("saved %q, %v", s.TerminalBackend, err)
			}
			if !tt.HasText(locales.GeneralTermBackendToRex()) {
				t.Errorf("no note of the switch: %q", tt.Texts())
			}
			tt.Advance(backendNoteFor + time.Second)
			connErr = &rex.ConnError{Step: rex.StepFindSocket, Kind: rex.KindNotFound, Err: os.ErrNotExist}
			p.checkRex() // Settings to the front, Rex quit meanwhile
			tt.Frame()
			if tt.HasText(locales.GeneralTermBackendToRex()) || !tt.HasText(locales.GeneralTermBackendUnreachableReason(locales.TermRexReasonNotFound())) {
				t.Errorf("after the note, Rex out of reach: %q", tt.Texts())
			}
			connErr = nil
			p.checkRex() // Settings to the front
			tt.Frame()
			if !tt.HasText(locales.GeneralTermBackendRexHint()) {
				t.Errorf("Rex in reach: %q", tt.Texts())
			}
			t.Setenv(rex.EnvAvailable, "0") // removed, still chosen
			p.checkRex()
			tt.Frame()
			if !tt.HasText(locales.GeneralTermBackend()) {
				t.Error("Rex removed while chosen: the row went")
			}
		})
	}
}

// The session's view coming before the tabs Gocast had in Rex are back
// makes no tabs of them, which would land at the end, out of their
// places; once back, a window made in Rex.app meanwhile is a tab at the
// end, and a block closed there leaves its tab.
func TestRexSyncWaitsForRestore(t *testing.T) {
	p, host, rexH, _ := rexPanel(t)
	term := func(id string) rex.Block { return rex.Block{ID: id, Flavor: rex.ShellFlavor} }
	win := func(id string, blocks ...string) rex.Window {
		var bs []rex.Block
		for _, b := range blocks {
			bs = append(bs, term(b))
		}
		return rex.Window{ID: id, Layers: []rex.Layer{{Kind: "tiled", Blocks: bs, Layout: &rex.Node{BlockID: blocks[0]}}}}
	}
	m := func(seq int) json.RawMessage { b, _ := json.Marshal(tabMeta{Seq: seq}); return b }
	p.syncRex(rex.View{Windows: []rex.Window{win("w1", "r1"), win("w3", "r3")}})
	if len(p.tabs) != 0 {
		t.Fatalf("%d tabs before the restore", len(p.tabs))
	}
	p.addRestored(host, []termhost.Session{{ID: "h2", Meta: m(2)}}, "")
	p.rexReady = true
	p.addRestored(rexH, []termhost.Session{{ID: "r1", Meta: m(1)}, {ID: "r3", Meta: m(3)}}, "")
	p.syncRex(*p.rexView)
	ids := func() (out []string) {
		for _, t := range p.tabs {
			out = append(out, t.focus.id)
		}
		return out
	}
	if want := []string{"r1", "h2", "r3"}; !slices.Equal(ids(), want) {
		t.Fatalf("tabs %q, want %q", ids(), want)
	}
	p.syncRex(rex.View{Windows: []rex.Window{win("w1", "r1"), win("w3", "r3"), win("w9", "r9")}})
	if want := []string{"r1", "h2", "r3", "r9"}; !slices.Equal(ids(), want) {
		t.Fatalf("a window made in Rex.app: tabs %q, want %q", ids(), want)
	}
	p.syncRex(rex.View{Windows: []rex.Window{win("w3", "r3"), win("w9", "r9")}})
	if want := []string{"h2", "r3", "r9"}; !slices.Equal(ids(), want) {
		t.Fatalf("a window closed in Rex.app: tabs %q, want %q", ids(), want)
	}
}

// rexWin is a window of Rex's with a terminal block each of blocks, the
// first alone in its layout.
func rexWin(id string, blocks ...string) rex.Window {
	var bs []rex.Block
	for _, b := range blocks {
		bs = append(bs, rex.Block{ID: b, Flavor: rex.ShellFlavor})
	}
	return rex.Window{ID: id, Layers: []rex.Layer{{Kind: "tiled", Blocks: bs, Layout: &rex.Node{BlockID: blocks[0]}}}}
}

func tabIDs(p *termPanel) (out []string) {
	for _, t := range p.tabs {
		out = append(out, t.focus.id)
	}
	return out
}

// lostCloses is Rex out of reach: a block's close fails.
type lostCloses struct{ fakeBackend }

func (b lostCloses) CloseTerminal(id string) error {
	b.tell("close " + id)
	return rex.ErrLost
}

// A tab of Rex's closed stays closed: a view read before the close
// reached Rex makes no tab of it, nor does one after Rex was out of
// reach as it closed; the close is made again once Rex is back, and
// Gocast started again lists the block no more, till a view without it
// says it closed.
func TestRexClosedTabStaysClosed(t *testing.T) {
	p, _, rexH, sent := rexPanel(t)
	rexH.backend = func(string, bool) (termBackend, error) { return lostCloses{fakeBackend{name: "rex", sent: sent}}, nil }
	store := p.g.rexStore
	m := func(seq int) json.RawMessage { b, _ := json.Marshal(tabMeta{Seq: seq}); return b }
	store.setMeta("r1", m(1))
	store.setMeta("r2", m(2))
	p.rexReady = true
	p.addRestored(rexH, []termhost.Session{{ID: "r1", Meta: m(1)}, {ID: "r2", Meta: m(2)}}, "")
	both := rex.View{Revision: 1, Windows: []rex.Window{rexWin("w1", "r1"), rexWin("w2", "r2")}}
	p.syncRex(both)
	p.closePane(p.tabs[0].focus)
	if !slices.Contains(*sent, "rex close r1") || !store.isClosing("r1") || store.meta("r1") != nil {
		t.Fatalf("closing r1: sent %q, closing %v", *sent, store.isClosing("r1"))
	}
	p.syncRex(both) // read before the close, or Rex out of reach since
	if want := []string{"r2"}; !slices.Equal(tabIDs(p), want) {
		t.Fatalf("after a view that still has r1: tabs %q, want %q", tabIDs(p), want)
	}
	if list := rexSessions(both, store, nil); len(list) != 1 || list[0].ID != "r2" {
		t.Errorf("listed as Gocast starts again: %+v", list)
	}
	*sent = nil
	p.rexChanged(rex.Change{Event: rex.Event{Type: rex.EventRejoined}})
	if !slices.Contains(*sent, "rex close r1") {
		t.Errorf("Rex back: sent %q, want r1 closed again", *sent)
	}
	p.syncRex(rex.View{Revision: 2, Windows: []rex.Window{rexWin("w2", "r2")}})
	if store.isClosing("r1") || len(store.closingIDs()) != 0 {
		t.Errorf("closed in a view, still closing: %q", store.closingIDs())
	}
	if want := []string{"r2"}; !slices.Equal(tabIDs(p), want) {
		t.Errorf("tabs %q, want %q", tabIDs(p), want)
	}

	old := sysConfirmCloseAll
	t.Cleanup(func() { sysConfirmCloseAll = old })
	sysConfirmCloseAll = func() bool { return true }
	p.closeAll()
	if !store.isClosing("r2") {
		t.Error("Close All Terminals: r2 not closing")
	}
	p.syncRex(rex.View{Revision: 3, Windows: []rex.Window{rexWin("w2", "r2")}})
	if len(p.tabs) != 0 {
		t.Errorf("after Close All, a view of before: tabs %q", tabIDs(p))
	}
}

// After a restart the tab shown is the one the user last had, of either
// backend, whichever answers first: a tab of Rex's last, the terminal
// host's own idea of its active terminal, of before, counts for nothing.
func TestRexActiveAfterRestart(t *testing.T) {
	m := func(seq int) json.RawMessage { b, _ := json.Marshal(tabMeta{Seq: seq}); return b }
	hostList := []termhost.Session{{ID: "h1", Meta: m(1)}, {ID: "h3", Meta: m(3)}}
	rexList := []termhost.Session{{ID: "r2", Meta: m(2)}, {ID: "r4", Meta: m(4)}}
	for _, rexFirst := range []bool{false, true} {
		p, host, rexH, _ := rexPanel(t)
		p.g.rexStore.setMeta("r2", m(2))
		p.g.rexStore.setMeta("r4", m(4))
		p.g.rexStore.setActive("r2")
		if rexFirst {
			p.addRestored(rexH, rexList, "r2")
			p.addRestored(host, hostList, "h3")
		} else {
			p.addRestored(host, hostList, "h3")
			p.addRestored(rexH, rexList, "r2")
		}
		if got := p.currentTab().focus.id; got != "r2" {
			t.Errorf("Rex first %v: showing %q, want r2", rexFirst, got)
		}
	}
	// A tab of the host's last (the store's active "" or gone): the host's.
	p, host, rexH, _ := rexPanel(t)
	p.g.rexStore.setMeta("r2", m(2))
	p.g.rexStore.setActive("gone")
	p.addRestored(rexH, rexList, "")
	p.addRestored(host, hostList, "h3")
	if got := p.currentTab().focus.id; got != "h3" {
		t.Errorf("the host's tab last: showing %q, want h3", got)
	}
}

// A window made in Rex.app while the panel made a block waits, and is a
// tab once the block is made, without another change of Rex's; a block
// closing never is.
func TestRexReplayAfterPending(t *testing.T) {
	p, _, _, _ := rexPanel(t)
	p.rexReady = true
	p.rexPending = 1
	p.g.rexStore.closing("r8")
	p.syncRex(rex.View{Windows: []rex.Window{rexWin("w8", "r8"), rexWin("w9", "r9")}})
	if len(p.tabs) != 0 {
		t.Fatalf("tabs %q while a block is made", tabIDs(p))
	}
	p.rexPending = 0
	p.rexReplay()
	if want := []string{"r9"}; !slices.Equal(tabIDs(p), want) {
		t.Errorf("tabs %q, want %q", tabIDs(p), want)
	}
}

// A pane whose stream keeps ending without its block, each soon after the
// one before, joins again twice, then waits for Try Again; one that ends
// now and then joins again each time.
func TestRexGiveUp(t *testing.T) {
	s := &session{}
	now := time.Now()
	for i, want := range []bool{false, false, true} {
		if got := s.rexGiveUp(now.Add(time.Duration(i) * 10 * time.Second)); got != want {
			t.Errorf("end %d, 10 s apart: gave up %v", i+1, got)
		}
	}
	s = &session{}
	for i := range 5 {
		if s.rexGiveUp(now.Add(time.Duration(i) * time.Minute)) {
			t.Errorf("end %d, a minute apart: gave up", i+1)
		}
	}
}

// Rex chosen, Settings connects to it for real, off the main thread,
// saying so meanwhile; then says why it couldn't, Rex not running in the
// words it had; an answer after the user chose again is let be.
func TestPrefsRexTestConnect(t *testing.T) {
	t.Setenv(rex.EnvAvailable, "1")
	old, oldGo := sysRexTestConnect, rexTestGo
	t.Cleanup(func() { sysRexTestConnect, rexTestGo = old, oldGo })
	var connErr error
	sysRexTestConnect = func() error { return connErr }
	var held []func()
	rexTestGo = func(_ *prefsWindow, test func() error, done func(error)) {
		held = append(held, func() { done(test()) })
	}
	answer := func() {
		t.Helper()
		if len(held) == 0 {
			t.Fatal("no test connection")
		}
		f := held[0]
		held = held[1:]
		f()
	}
	p, tt := prefsWindowTester(t, "zh-Hans", pagePresets, nil)
	p.g.settings.SetTermBackend(settings.BackendRex)
	p.checkRex()
	tt.Frame()
	if !tt.HasText(locales.GeneralTermBackendConnecting()) || tt.HasText(locales.GeneralTermBackendRexHint()) {
		t.Fatalf("while connecting: %q", tt.Texts())
	}
	connErr = &rex.ConnError{Step: rex.StepConnect, Kind: rex.KindTimeout, Err: errors.New("rex: welcome: context deadline exceeded")}
	answer()
	tt.Frame()
	if want := locales.GeneralTermBackendUnreachableReason(locales.TermRexReasonTimeout()); !tt.HasText(want) {
		t.Errorf("timed out: %q, want %q", tt.Texts(), want)
	}
	if p.g.settings.TermBackend() != settings.BackendRex {
		t.Error("the choice changed")
	}

	connErr = &rex.ConnError{Step: rex.StepFindSocket, Kind: rex.KindNotFound, Err: os.ErrNotExist}
	p.checkRex() // to the front again
	answer()
	tt.Frame()
	if want := locales.GeneralTermBackendUnreachableReason(locales.TermRexReasonNotFound()); !tt.HasText(want) || tt.HasText("连不上 Rex，请先打开 Rex。") {
		t.Errorf("not running: %q, want %q", tt.Texts(), want)
	}

	connErr = &rex.ConnError{Step: rex.StepAuth, Kind: rex.KindRefused, Err: errors.New("x")}
	p.checkRex()
	p.g.settings.SetTermBackend(settings.BackendGocast) // chosen again meanwhile
	p.checkRex()
	answer() // the stale one
	tt.Frame()
	if tt.HasText(locales.GeneralTermBackendUnreachableReason(locales.TermRexReasonRefused())) || !tt.HasText(locales.GeneralTermBackendGocastHint()) {
		t.Errorf("a stale answer shown: %q", tt.Texts())
	}

	connErr = nil
	p.g.settings.SetTermBackend(settings.BackendRex)
	p.checkRex()
	answer()
	tt.Frame()
	if !tt.HasText(locales.GeneralTermBackendRexHint()) || tt.HasText(locales.GeneralTermBackendConnecting()) {
		t.Errorf("connected: %q", tt.Texts())
	}
}
