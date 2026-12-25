package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gocast/internal/herdr"
	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/internal/termhost"
	"gocast/locales"
)

// Only the Gocast installed runs its tabs in herdr's session "Gocast"; a
// dev or unbundled build has a session of its own, named as herdr takes.
func TestHerdrSessionFor(t *testing.T) {
	dir := t.TempDir()
	if got := herdrSessionFor(termHostDir(dir, "com.hugo.gocast", false), dir); got != herdr.SessionName {
		t.Fatalf("installed: %q", got)
	}
	seen := map[string]bool{}
	for _, c := range []struct {
		id  string
		dev bool
	}{{"com.hugo.gocast", true}, {"com.hugo.gocast.dev", false}, {"", false}} {
		got := herdrSessionFor(termHostDir(dir, c.id, c.dev), dir)
		if got == herdr.SessionName || !strings.HasPrefix(got, herdr.SessionName+"-") || seen[got] {
			t.Errorf("%+v: %q", c, got)
		}
		if strings.ContainsFunc(got, func(r rune) bool {
			return !(r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z')
		}) {
			t.Errorf("%+v: %q has what herdr refuses", c, got)
		}
		seen[got] = true
	}
}

// herdrSplitView is a workspace of a tab split in two, down, the second
// focused, then a tab alone made in herdr.
func herdrSplitView() herdrView {
	split := herdrLayout(herdr.Layout{FocusedPaneID: "w1:p2", Root: herdr.LayoutNode{
		Type: "split", Direction: "down", Ratio: 0.25,
		First:  &herdr.LayoutNode{Type: "pane", PaneID: "w1:p1"},
		Second: &herdr.LayoutNode{Type: "pane", PaneID: "w1:p2"},
	}}, map[string]string{"w1:p1": "w1:p1/t1", "w1:p2": "w1:p2/t2"})
	return herdrView{Workspace: "w1", Tabs: []herdrTab{
		{ID: "w1:t1", Label: "Agent", Panes: []string{"w1:p1/t1", "w1:p2/t2"}, Split: split, Focused: "w1:p2/t2", Ended: map[string]bool{"w1:p1/t1": true}},
		{ID: "w1:t2", Panes: []string{"w1:p3/t3"}, Focused: "w1:p3/t3", Ended: map[string]bool{}},
	}}
}

// herdr's layout is a split tree of Gocast's ids; the workspace's panes
// list as the host lists its terminals: a tab of two a split tab in its
// place, with what Gocast keeps of each pane; a tab made in herdr after
// them; a preset's pane done once its command ended; a pane closing not
// at all.
func TestHerdrSessions(t *testing.T) {
	v := herdrSplitView()
	if s := v.Tabs[0].Split; s == nil || s.Root.Dir != "down" || s.Root.Ratio != 0.25 || s.Root.A.ID != "w1:p1/t1" || s.Root.B.ID != "w1:p2/t2" || s.Focus != "w1:p2/t2" {
		t.Fatalf("the split: %+v", s)
	}
	if herdrLayout(herdr.Layout{Root: herdr.LayoutNode{Type: "pane", PaneID: "w1:p1"}}, nil) != nil {
		t.Error("a pane alone is split")
	}
	store := loadHerdrStore(filepath.Join(t.TempDir(), herdrStoreName))
	meta, _ := json.Marshal(tabMeta{PresetID: "p1", Preset: &presets.Preset{ID: "p1", Command: "pi"}, Seq: 3, Dir: "/tmp/a"})
	store.setMeta("w1:p1/t1", meta)
	list := herdrSessions(v, store)
	if len(list) != 3 || list[0].ID != "w1:p1/t1" || list[1].ID != "w1:p2/t2" || list[2].ID != "w1:p3/t3" {
		t.Fatalf("listed %+v", list)
	}
	a, b, c := readMeta(list[0].Meta), readMeta(list[1].Meta), readMeta(list[2].Meta)
	if a.Seq != 3 || b.Seq != 3 || a.Tab != "w1:t1" || b.Tab != "w1:t1" || a.Split == nil || a.Dir != "/tmp/a" || a.PresetID != "p1" {
		t.Errorf("the split tab's panes: %+v, %+v", a, b)
	}
	if !list[0].Done || list[1].Done {
		t.Errorf("done: %v %v, want the preset's ended only", list[0].Done, list[1].Done)
	}
	if c.Seq <= a.Seq || c.Tab != "" || c.Split != nil {
		t.Errorf("herdr's tab: %+v, want after the others, a tab alone", c)
	}
	store.closing("w1:p2/t2")
	if list := herdrSessions(v, store); len(list) != 2 || readMeta(list[0].Meta).Split != nil {
		t.Errorf("one closing: %+v, want the other alone, unsplit", list)
	}
	if herdrTabLabel(herdr.Tab{Number: 2, Label: "2"}) != "" || herdrTabLabel(herdr.Tab{Number: 2, Label: "Mine"}) != "Mine" {
		t.Error("a tab's own label from herdr, or the user's")
	}
	if herdrPane("w1:p2/t2") != "w1:p2" || herdrID(herdr.Pane{ID: "w1:p2", TerminalID: "t2"}) != "w1:p2/t2" {
		t.Error("ids")
	}
}

// What Gocast keeps of its panes in herdr lasts from one Gocast to the
// next; panes and tabs gone from the workspace go from it, and a pane
// closing is forgotten once a view no longer has it.
func TestHerdrStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), herdrStoreName)
	s := loadHerdrStore(path)
	m := func(seq int) json.RawMessage { b, _ := json.Marshal(tabMeta{Seq: seq}); return b }
	s.setMeta("w1:p1/t1", m(1))
	s.setMeta("w1:p9/t9", m(2))
	s.setLabel("w1:t1", "Agent")
	s.setLabel("w1:t9", "Gone")
	s.closing("w1:p3/t3")
	s.closing("w1:p8/t8")
	s = loadHerdrStore(path)
	s.keep(herdrSplitView())
	s = loadHerdrStore(path)
	if list, _ := s.stored(); len(list) != 1 || list[0].ID != "w1:p1/t1" || s.label("w1:t9") != "" || s.label("w1:t1") != "Agent" {
		t.Errorf("after keep: %+v, labels %+v", list, s.st.Labels)
	}
	if s.isClosing("w1:p8/t8") || !s.isClosing("w1:p3/t3") {
		t.Error("a pane closing that the view no longer has still closing, or one it has not")
	}
}

// Gocast's workspace in herdr is the one it made, by its ID, whatever
// its label there, or, none kept, the one labeled "Gocast"; a view of
// none, the workspace not found, forgets nothing Gocast keeps.
func TestHerdrWorkspace(t *testing.T) {
	wss := []herdr.Workspace{{ID: "w1", Label: "Gocast"}, {ID: "w2", Label: "Renamed"}}
	for _, c := range []struct{ kept, want string }{{"w2", "w2"}, {"", "w1"}, {"w9", "w1"}} {
		if got := herdrWorkspaceOf(wss, c.kept); got != c.want {
			t.Errorf("kept %q: %q, want %q", c.kept, got, c.want)
		}
	}
	if got := herdrWorkspaceOf(wss[1:], ""); got != "" {
		t.Errorf("none kept, none labeled Gocast: %q", got)
	}
	path := filepath.Join(t.TempDir(), herdrStoreName)
	s := loadHerdrStore(path)
	s.setMeta("w1:p1/t1", json.RawMessage(`{"seq":1}`))
	s.setLabel("w1:t1", "Agent")
	s.closing("w1:p2/t2")
	s.setWorkspace("w2")
	s.keep(herdrView{})
	s.settle(herdrView{})
	s = loadHerdrStore(path)
	if s.meta("w1:p1/t1") == nil || s.label("w1:t1") != "Agent" || !s.isClosing("w1:p2/t2") || s.workspace() != "w2" {
		t.Errorf("after a view of no workspace: %+v", s.st)
	}
}

// herdr started again, its panes come back with new terminals: what
// Gocast keeps of each goes on as the new terminal's, its tab's place,
// name and font size, a preset's pane done, the tab last had and a pane
// closing too; a pane that had its new terminal's meta already keeps it.
func TestHerdrStoreRenew(t *testing.T) {
	path := filepath.Join(t.TempDir(), herdrStoreName)
	s := loadHerdrStore(path)
	m := func(seq int, name string, preset bool) json.RawMessage {
		meta := tabMeta{Seq: seq, Name: name, FontSize: 15}
		if preset {
			meta.PresetID, meta.Preset = "p1", &presets.Preset{ID: "p1", Command: "pi"}
		}
		b, _ := json.Marshal(meta)
		return b
	}
	s.setMeta("w1:p1/old1", m(2, "Build", true))
	s.setMeta("w1:p2/old2", m(2, "", false))
	s.setMeta("w1:p3/old3", m(1, "Logs", false))
	s.setMeta("w1:p3/t3", m(7, "Mine", false))
	s.setActive("w1:p2/old2")
	s.closing("w1:p4/old4")
	v := herdrSplitView() // w1:p1/t1 and w1:p2/t2 split, w1:p3/t3 alone
	v.Tabs[1].Panes = append(v.Tabs[1].Panes, "w1:p4/t4")
	s.keep(v)
	s = loadHerdrStore(path)
	a, b, c := readMeta(s.meta("w1:p1/t1")), readMeta(s.meta("w1:p2/t2")), readMeta(s.meta("w1:p3/t3"))
	if a.Seq != 2 || a.Name != "Build" || a.FontSize != 15 || a.PresetID != "p1" || !a.Done {
		t.Errorf("the preset's pane: %+v", a)
	}
	if b.Seq != 2 || b.Done {
		t.Errorf("the plain pane: %+v", b)
	}
	if c.Seq != 7 || c.Name != "Mine" {
		t.Errorf("a pane with its own meta: %+v", c)
	}
	if s.meta("w1:p1/old1") != nil || s.meta("w1:p3/old3") != nil || s.active() != "w1:p2/t2" {
		t.Errorf("the old terminals kept, or the tab last had not moved: %q", s.active())
	}
	if !s.isClosing("w1:p4/t4") || s.isClosing("w1:p4/old4") {
		t.Error("the pane closing, not closing with its new terminal")
	}
	moved := fmt.Errorf("attaching: %w", &herdrMoved{id: "w1:p1/t1"})
	if !herdr.IsNotFound(moved) || herdrRenewedID(moved) != "w1:p1/t1" || herdrRenewedID(herdr.ErrNoPane) != "" {
		t.Error("a pane with a new terminal: not the old one's ErrNoPane, or without the new one")
	}
}

// herdr started again while Gocast runs, a tab's panes go on with their
// new terminals, in their place, with their names; a pane gone for good
// still leaves.
func TestHerdrSyncRenewed(t *testing.T) {
	p, _, herdrH, _ := herdrPanel(t)
	m, _ := json.Marshal(tabMeta{PresetID: "p1", Preset: &presets.Preset{ID: "p1", Name: "Agent", Command: "pi"}, Seq: 1, Name: "Build"})
	p.addRestored(herdrH, []termhost.Session{{ID: "w1:p1/old1", Meta: m}, {ID: "w1:p3/old3"}, {ID: "w1:p9/old9"}}, "")
	p.herdrReady = true
	for _, s := range p.sessions() {
		p.herdrSeenID(s.id)
	}
	if len(p.tabs) != 3 {
		t.Fatalf("restored %d tabs", len(p.tabs))
	}
	var first, second *tab
	for _, t := range p.tabs {
		switch t.focus.id {
		case "w1:p1/old1":
			first = t
		case "w1:p3/old3":
			second = t
		}
	}
	order := slices.Clone(p.tabs)
	v := herdrSplitView()
	v.Tabs[0].Panes, v.Tabs[0].Split = v.Tabs[0].Panes[:1], nil // w1:p1/t1 alone, w1:p3/t3
	p.syncHerdr(v)
	if want := slices.DeleteFunc(order, func(t *tab) bool { return t != first && t != second }); !slices.Equal(p.tabs, want) {
		t.Fatalf("tabs %d, want the two renewed, in their place", len(p.tabs))
	}
	if s := first.focus; s.id != "w1:p1/t1" || first.name != "Build" || !s.done {
		t.Errorf("the first: %q, named %q, done %v", s.id, first.name, s.done)
	}
	if second.focus.id != "w1:p3/t3" || !p.herdrSeen["w1:p3/t3"] || p.herdrSeen["w1:p3/old3"] {
		t.Errorf("the second: %q, seen %v", second.focus.id, p.herdrSeen)
	}
	if readMeta(p.g.herdrStore.meta("w1:p1/t1")).Name != "Build" || p.g.herdrStore.meta("w1:p1/old1") != nil {
		t.Error("the store, not following")
	}
}

// A preset's command ending in herdr says so without its exit code, which
// herdr tells none of (copy.md 23.4).
func TestHerdrAfterCommand(t *testing.T) {
	pr := presets.Preset{Name: "Agent", Command: "pi"}
	a := herdrAfterCommand(pr)
	if !a.NoCode || a.Failed[0] != locales.TermEnded("Agent") || a.Failed[1] != "" || a.Ended != presets.AfterTitle {
		t.Errorf("after: %+v", a)
	}
}

// herdrPanel is a panel whose new tabs open in herdr, a fake one, beside
// a fake terminal host.
func herdrPanel(t *testing.T) (p *termPanel, host, herdrH *termHost, sent *[]string) {
	t.Helper()
	t.Setenv(herdr.EnvAvailable, "1")
	sent = new([]string)
	host, herdrH = fakeHost("host", sent), fakeHost("herdr", sent)
	g := &gocast{host: host, herdrHost: herdrH, herdrStore: loadHerdrStore(filepath.Join(t.TempDir(), herdrStoreName))}
	g.settings.SetTermBackend(settings.BackendHerdr)
	p = &termPanel{g: g, active: -1}
	g.term = p
	return p, host, herdrH, sent
}

// Settings choosing herdr, a new tab opens there, its splits too, and
// says so to assistive technology; herdr uninstalled since, the next
// opens in the terminal host.
func TestNewTabInHerdr(t *testing.T) {
	p, host, herdrH, _ := herdrPanel(t)
	p.newTab(nil)
	if s := p.tabs[0].focus; s.host != herdrH || !p.isHerdrTab(p.tabs[0]) || p.isRexTab(p.tabs[0]) {
		t.Fatalf("the new tab runs in %p, want herdr's %p", s.host, herdrH)
	}
	if got := p.tabLabel(p.tabs[0], "Terminal"); got != locales.TermTabInHerdr("Terminal") {
		t.Errorf("label %q", got)
	}
	if p.badgeShown(p.tabs[0], false, false) != herdrBadgeText || p.badgeShown(p.tabs[0], true, false) != "" {
		t.Error("the badge: not herdr's, or over the hint card")
	}
	p.split(splitDown)
	if s := p.tabs[0].focus; s.host != herdrH || s.splitFrom == nil || !s.splitDown {
		t.Errorf("its split: %+v", s)
	}
	t.Setenv(herdr.EnvAvailable, "0")
	p.newTab(nil)
	if s := p.tabs[1].focus; s.host != host || p.badgeShown(p.tabs[1], false, false) != "" {
		t.Errorf("herdr chosen but gone, the new tab runs in %p, want Gocast's %p", s.host, host)
	}
}

// A split names the pane it splits and the tab's others, for herdr to
// split one of them where that one went meanwhile; a tab of its own
// splits none; a tab split before its first pane was made, the first
// names the split, by its key alone, and no other.
func TestHerdrSplitPlace(t *testing.T) {
	p, _, _, _ := herdrPanel(t)
	p.newTab(nil)
	first := p.tabs[0].focus
	if at := p.placeOf(first); at.Anchor != "" || at.AnchorKey != 0 || len(at.Others) != 0 {
		t.Errorf("a tab: %+v", at)
	}
	p.split(splitRight)
	if at := p.placeOf(first); at.Anchor != "" || at.AnchorKey != p.tabs[0].focus.key || len(at.Others) != 0 {
		t.Errorf("the first pane, split before it was made: %+v", at)
	}
	first.id = "w1:p1/t1"
	p.tabs[0].focus.id = "w1:p2/t2"
	p.split(splitDown)
	at := p.placeOf(p.tabs[0].focus)
	if at.Anchor != "w1:p2/t2" || !at.Down || !slices.Equal(at.Others, []string{"w1:p1/t1"}) {
		t.Errorf("the second split: %+v", at)
	}
}

// herdr out of reach, its tabs keep their terminals for the grace, then
// say so in their place; a pane that could not start says so at once;
// the terminal host's tabs never do; herdr back, the pill says so for
// its time.
func TestHerdrCovers(t *testing.T) {
	p, host, herdrH, _ := herdrPanel(t)
	ht := newTabOf(1, &session{key: 1, host: herdrH, id: "w1:p1/t1"})
	ot := newTabOf(2, &session{key: 2, host: host, id: "h"})
	now := time.Now()
	p.herdrDropped(false)
	if p.herdrCovers(ht, now) {
		t.Error("covered at once")
	}
	if !p.herdrCovers(ht, now.Add(rexGrace+time.Millisecond)) || p.herdrCovers(ot, now.Add(time.Hour)) {
		t.Error("after the grace: herdr's tab not covered, or the host's covered")
	}
	p.herdrUp()
	if p.herdrCovers(ht, now.Add(time.Hour)) || p.herdrPillShown(ht, time.Now()) {
		t.Error("back before it was said: still covered, or the pill shown")
	}
	ht.focus.herdrOff = true
	if !p.herdrCovers(ht, now) {
		t.Error("a pane that could not start not covered")
	}
	p.herdrDropped(true)
	p.herdrSaid = true // shown
	p.herdrUp()
	if !p.herdrPillShown(ht, time.Now()) || p.herdrPillShown(ht, time.Now().Add(rexPillFor)) || p.herdrPillShown(ot, time.Now()) {
		t.Error("the pill: not for its time over herdr's tab alone")
	}
	if herdrReason(nil) != "" || herdrReason(herdr.ErrNotInstalled) != locales.TermHerdrReasonNotFound() {
		t.Error("reasons")
	}
}

// The workspace's view coming before the tabs Gocast had in herdr are
// back makes no tabs; once back, a tab made in herdr meanwhile is a tab
// at the end, split as herdr splits it and called by its label there; a
// preset's pane whose command ended is a plain terminal; a pane closed
// in herdr leaves its tab; a pane the user closed never comes back.
func TestHerdrSync(t *testing.T) {
	p, _, herdrH, _ := herdrPanel(t)
	v := herdrSplitView()
	p.syncHerdr(v)
	if len(p.tabs) != 0 {
		t.Fatalf("before the restore: %d tabs", len(p.tabs))
	}
	m, _ := json.Marshal(tabMeta{PresetID: "p1", Preset: &presets.Preset{ID: "p1", Name: "Agent", Command: "pi"}, Seq: 1})
	p.addRestored(herdrH, []termhost.Session{{ID: "w1:p1/t1", Meta: m}}, "")
	p.herdrReady = true
	p.syncHerdr(v)
	if len(p.tabs) != 2 {
		t.Fatalf("tabs: %d, want the split one and herdr's", len(p.tabs))
	}
	first := p.tabs[0]
	if ps := first.panes(); !first.isSplit() || len(ps) != 2 || ps[0].id != "w1:p1/t1" || ps[1].id != "w1:p2/t2" || first.root.dir != splitDown {
		t.Errorf("the first tab, not split as herdr has it: %+v", ps)
	}
	if first.rexWindow != "w1:t1" || first.title() != "Agent" {
		t.Errorf("the first tab: herdr's %q, titled %q", first.rexWindow, first.title())
	}
	if s := first.panes()[0]; !s.done {
		t.Error("the preset's command ended in herdr, its pane not done")
	}
	if p.tabs[1].focus.id != "w1:p3/t3" || !p.isHerdrTab(p.tabs[1]) {
		t.Errorf("herdr's tab: %+v", p.tabs[1].focus)
	}
	// The user closes herdr's tab here; then herdr closes the split's
	// second pane.
	p.closeTab(p.tabs[1])
	v.Tabs[0].Panes, v.Tabs[0].Split = v.Tabs[0].Panes[:1], nil
	p.syncHerdr(v)
	if len(p.tabs) != 1 || p.tabs[0].isSplit() {
		t.Fatalf("after the closes: %d tabs, the first split %v", len(p.tabs), len(p.tabs) > 0 && p.tabs[0].isSplit())
	}
	if !p.g.herdrStore.isClosing("w1:p3/t3") {
		t.Error("the tab closed here: its pane not closing")
	}
	v.Tabs = append(v.Tabs, herdrTab{ID: "w1:t2", Panes: []string{"w1:p3/t3"}, Ended: map[string]bool{}})
	p.syncHerdr(v)
	if len(p.tabs) != 1 {
		t.Errorf("the pane closed here came back, from a view of before its close: %d tabs", len(p.tabs))
	}
}

// A tab of herdr's renamed in Gocast is renamed in herdr; its own label,
// given in herdr, names it in Gocast.
func TestHerdrRename(t *testing.T) {
	p, _, herdrH, _ := herdrPanel(t)
	p.herdrReady = true
	labeled := map[string]string{}
	herdrH.backend = func(string, bool) (termBackend, error) {
		return fakeLabeler{fakeBackend: fakeBackend{name: "herdr", sent: new([]string)}, labeled: labeled}, nil
	}
	v := herdrView{Workspace: "w1", Tabs: []herdrTab{{ID: "w1:t1", Panes: []string{"w1:p1/t1"}, Ended: map[string]bool{}}}}
	p.syncHerdr(v)
	tb := p.tabs[0]
	p.applyName(tb, "Build")
	if labeled["w1:t1"] != "Build" || tb.title() != "Build" {
		t.Errorf("renamed: herdr has %q, the tab %q", labeled["w1:t1"], tb.title())
	}
	v.Tabs[0].Label = "Theirs"
	p.syncHerdr(v)
	if tb.title() != "Theirs" {
		t.Errorf("renamed in herdr: %q", tb.title())
	}
}

// fakeLabeler is a fake backend that labels its tabs.
type fakeLabeler struct {
	fakeBackend
	labeled map[string]string
}

func (b fakeLabeler) labelWindow(win, label string) error  { b.labeled[win] = label; return nil }
func (b fakeLabeler) setWindowName(win, name string) error { b.labeled[win] = name; return nil }

// Settings › 悬浮终端 offers herdr where it is installed, even without
// Rex; chosen, the row says what herdr does, or why it can't be reached,
// and, under the row and across it, what it can't do yet (design.md 4.4,
// copy.md 23.1).
func TestHerdrInSettings(t *testing.T) {
	t.Setenv(herdr.EnvAvailable, "1")
	p, tt, _ := updatePrefs(t, "en", pagePresets)
	p.termBackend = backendLabel(settings.BackendGocast)
	p.checkHerdr()
	tt.Frame()
	sel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.GeneralTermBackend())
	if !ok || sel.Value != locales.GeneralTermBackendGocast() {
		t.Fatalf("the row, herdr installed: %+v, %v", sel, ok)
	}
	if _, ok := tt.Access(locales.GeneralTermBackendHerdrLimits()); ok {
		t.Error("the limits, Gocast chosen")
	}
	connect := sysHerdrTestConnect
	t.Cleanup(func() { sysHerdrTestConnect = connect })
	sysHerdrTestConnect = func(*gocast) error { return nil }
	p.g.settings.SetTermBackend(settings.BackendHerdr)
	p.termBackend = backendLabel(settings.BackendHerdr)
	p.checkHerdr()
	tt.Frame()
	hint, ok1 := tt.Access(locales.GeneralTermBackendHerdrHint())
	limits, ok2 := tt.Access(locales.GeneralTermBackendHerdrLimits())
	sel, _ = tt.AccessByRole(ui.RolePopUpButton, locales.GeneralTermBackend())
	if !ok1 || !ok2 || sel.Value != "herdr" {
		t.Fatalf("herdr chosen: hint %v, limits %v, chosen %q", ok1, ok2, sel.Value)
	}
	if limits.Bounds.Y < sel.Bounds.Y+sel.Bounds.H || limits.Bounds.Y < hint.Bounds.Y+hint.Bounds.H || limits.Bounds.X+limits.Bounds.W <= sel.Bounds.X {
		t.Errorf("the limits %+v, not under the row and across it (hint %+v, select %+v)", limits.Bounds, hint.Bounds, sel.Bounds)
	}
	sysHerdrTestConnect = func(*gocast) error { return &herdr.VersionError{Server: 23} }
	p.checkHerdr()
	tt.Frame()
	if _, ok := tt.Access(locales.GeneralTermBackendHerdrUnreachable(locales.TermHerdrReasonVersion())); !ok {
		t.Error("herdr out of reach: no warning")
	}
	t.Setenv(herdr.EnvAvailable, "0")
	p.checkHerdr()
	tt.Frame()
	if sel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.GeneralTermBackend()); !ok || sel.Value != "herdr" {
		t.Error("herdr chosen but uninstalled since: the row gone")
	}
}

// A tab of herdr's that can't reach it says so in place of its terminals,
// and why, with Try Again and Open Settings; ↵ tries again.
func TestHerdrEmpty(t *testing.T) {
	inLocale(t, "en")
	p, _, herdrH, _ := herdrPanel(t)
	p.shown = true
	p.keys++
	s := &session{key: p.keys, host: herdrH, id: "w1:p1/t1", herdrOff: true}
	p.tabs, p.active = []*tab{newTabOf(p.keys, s)}, 0
	p.herdrErr = herdr.ErrNotInstalled
	tt := ui.NewTester(p.view, 720, 400)
	tt.Frame()
	for _, name := range []string{locales.TermHerdrUnreachable(), locales.TermHerdrReasonNotFound()} {
		if _, ok := tt.Access(name); !ok {
			t.Errorf("%q not shown", name)
		}
	}
	for _, name := range []string{locales.TermRexRetry(), locales.TermRexOpenSettings()} {
		if _, ok := tt.AccessByRole(ui.RoleButton, name); !ok {
			t.Errorf("no button %q", name)
		}
	}
	if _, ok := tt.Access(herdrBadgeText); ok {
		t.Error("the badge over the empty state")
	}
	tries := 0
	herdrH.backend = func(string, bool) (termBackend, error) { tries++; return nil, herdr.ErrNotInstalled }
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if tries == 0 || !p.herdrCovers(p.tabs[0], time.Now()) {
		t.Errorf("↵: %d tries, still covered %v", tries, p.herdrCovers(p.tabs[0], time.Now()))
	}
}

// A connection to herdr is followed off the host's goroutine, herdr
// answering as slowly as it may; what a connection before the last one
// says, a view or its end, changes nothing.
func TestHerdrFollow(t *testing.T) {
	p, _, _, _ := herdrPanel(t)
	updates := make(chan func(), 16)
	update := func(fn func()) { updates <- fn }
	run := func() {
		for {
			select {
			case fn := <-updates:
				fn()
			default:
				return
			}
		}
	}
	type watcher struct {
		changed func(herdrView)
		lost    func(error)
		done    chan struct{}
	}
	answer := make(chan struct{}) // herdr answers the subscriptions
	watchOf := func(w *watcher) func(func(herdrView), func(error)) error {
		w.done = make(chan struct{})
		return func(changed func(herdrView), lost func(error)) error {
			<-answer
			w.changed, w.lost = changed, lost
			close(w.done)
			return nil
		}
	}
	var old, cur watcher
	followed := make(chan struct{})
	go func() {
		p.followHerdr(watchOf(&old), update)
		p.followHerdr(watchOf(&cur), update)
		close(followed)
	}()
	select {
	case <-followed:
	case <-time.After(5 * time.Second):
		t.Fatal("following waits for herdr to answer")
	}
	close(answer)
	<-old.done
	<-cur.done
	old.changed(herdrView{Workspace: "w1"})
	old.lost(errors.New("old"))
	run()
	if p.herdrView != nil || p.herdrErr != nil {
		t.Fatalf("the connection before: view %+v, error %v", p.herdrView, p.herdrErr)
	}
	cur.changed(herdrView{Workspace: "w2"})
	cur.lost(errors.New("cur"))
	run()
	if p.herdrView == nil || p.herdrView.Workspace != "w2" || p.herdrErr == nil || p.herdrErr.Error() != "cur" {
		t.Fatalf("the last connection: view %+v, error %v", p.herdrView, p.herdrErr)
	}
}

// herdr's events stopping, herdr gone, its tabs keep their terminals for
// the grace, then say so, and why, with Try Again: herdr goes unnoticed
// no more till a pane's stream ends.
func TestHerdrEventsLost(t *testing.T) {
	inLocale(t, "en")
	p, _, herdrH, _ := herdrPanel(t)
	p.shown = true
	p.keys++
	p.tabs, p.active = []*tab{newTabOf(p.keys, &session{key: p.keys, host: herdrH, id: "w1:p1/t1"})}, 0
	updates := make(chan func(), 16)
	var lost func(error)
	watched := make(chan struct{})
	p.followHerdr(func(_ func(herdrView), l func(error)) error {
		lost = l
		close(watched)
		return nil
	}, func(fn func()) { updates <- fn })
	<-watched
	lost(fmt.Errorf("%w: EOF", herdr.ErrLost))
	for len(updates) > 0 {
		(<-updates)()
	}
	now := time.Now()
	if !p.herdrDown || p.herdrCovers(p.tabs[0], now) || !p.herdrCovers(p.tabs[0], now.Add(rexGrace)) {
		t.Fatalf("down %v; covered at once %v, after the grace %v", p.herdrDown, p.herdrCovers(p.tabs[0], now), p.herdrCovers(p.tabs[0], now.Add(rexGrace)))
	}
	p.herdrDownAt = now.Add(-rexGrace) // the grace over
	tt := ui.NewTester(p.view, 720, 400)
	tt.Frame()
	for _, name := range []string{locales.TermHerdrUnreachable(), locales.TermHerdrReasonLost()} {
		if _, ok := tt.Access(name); !ok {
			t.Errorf("%q not shown", name)
		}
	}
	if _, ok := tt.AccessByRole(ui.RoleButton, locales.TermRexRetry()); !ok {
		t.Errorf("no %q", locales.TermRexRetry())
	}
}

// pasteStream is a pane's stream that keeps the text pasted into it.
type pasteStream struct {
	termStream
	pasted *[]string
}

func (st pasteStream) Paste(d transfer.Data) bool {
	b, err := d.Read(transfer.Text)
	*st.pasted = append(*st.pasted, string(b))
	return err == nil
}

// The clipboard history pastes into a pane of herdr's as the paste keys
// do, through its stream, which herdr pastes bracketed and clean, never
// as Gocast's terminal types it; a pane not attached yet takes nothing.
func TestHerdrHistoryPaste(t *testing.T) {
	p, _, herdrH, _ := herdrPanel(t)
	var pasted []string
	s := &session{host: herdrH, id: "w1:p1/t1", conn: &hostConn{st: pasteStream{pasted: &pasted}}}
	if !p.pasteInto(s, "echo a\necho b\n") || !slices.Equal(pasted, []string{"echo a\necho b\n"}) {
		t.Fatalf("pasted %q", pasted)
	}
	if p.pasteInto(&session{host: herdrH, id: "w1:p2/t2", conn: newHostConn()}, "x") {
		t.Error("pasted into a pane not attached")
	}
}

// takenStream is a pane's stream another client took over.
type takenStream struct{ termStream }

func (takenStream) takenOver() bool { return true }

// A pane whose terminal another client took over does not take it back by
// itself, which would take it from the other, back and forth: its tab
// says so (copy.md 23.2), herdr in reach still; Try Again takes it back.
func TestHerdrTakenOver(t *testing.T) {
	inLocale(t, "en")
	p, _, herdrH, _ := herdrPanel(t)
	p.shown = true
	p.keys++
	s := &session{key: p.keys, host: herdrH, id: "w1:p1/t1", conn: &hostConn{st: takenStream{}}}
	p.tabs, p.active = []*tab{newTabOf(p.keys, s)}, 0
	finds := 0
	herdrH.backend = func(string, bool) (termBackend, error) { finds++; return nil, errors.New("asked herdr") }
	p.herdrLost(s)
	if !s.herdrOff || !s.herdrTaken || p.herdrDown || finds != 0 {
		t.Fatalf("taken over: off %v, taken %v, herdr down %v, %d requests", s.herdrOff, s.herdrTaken, p.herdrDown, finds)
	}
	if !p.herdrCovers(p.tabs[0], time.Now()) {
		t.Error("the tab doesn't say so")
	}
	tt := ui.NewTester(p.view, 720, 400)
	tt.Frame()
	for _, name := range []string{locales.TermHerdrUnreachable(), locales.TermHerdrReasonTakenOver()} {
		if _, ok := tt.Access(name); !ok {
			t.Errorf("%q not shown", name)
		}
	}
	attached := &attachBackend{fakeBackend: fakeBackend{name: "herdr", sent: new([]string)}}
	herdrH.backend = func(string, bool) (termBackend, error) { return attached, nil }
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if s.herdrTaken || !slices.Equal(attached.ids, []string{"w1:p1/t1"}) {
		t.Errorf("Try Again: taken %v, attached %q", s.herdrTaken, attached.ids)
	}
}

// attachBackend is a backend that notes the terminals asked for, and
// can't attach.
type attachBackend struct {
	fakeBackend
	ids []string
}

func (b *attachBackend) Attach(id string) (termStream, error) {
	b.ids = append(b.ids, id)
	return nil, errors.New("not in tests")
}

// What says herdr can't be reached is centered under the tab bar, the
// plain terminal's tip, hidden under it, leaving it where it is
// (design.md 4.4).
func TestHerdrEmptyCentered(t *testing.T) {
	inLocale(t, "en")
	const w, h = 720, 400
	for _, dismissed := range []bool{false, true} {
		p, _, herdrH, _ := herdrPanel(t)
		p.g.settings.PlainTipDismissed = dismissed
		p.shown = true
		p.keys++
		s := &session{key: p.keys, host: herdrH, id: "w1:p1/t1", herdrOff: true}
		p.tabs, p.active = []*tab{newTabOf(p.keys, s)}, 0
		if p.hasCapsules(s) == dismissed {
			t.Fatalf("dismissed %v: the tip shows %v", dismissed, p.hasCapsules(s))
		}
		tt := ui.NewTester(p.view, w, h)
		tt.Frame()
		text, ok := tt.Access(locales.TermHerdrUnreachable())
		retry, ok2 := tt.AccessByRole(ui.RoleButton, locales.TermRexRetry())
		if !ok || !ok2 {
			t.Fatalf("dismissed %v: the block isn't shown", dismissed)
		}
		// The block runs from its 28 icon, 12 above the sentence, to the
		// bottom of its buttons.
		top := text.Bounds.Y - 12 - 28
		bottom := retry.Bounds.Y + retry.Bounds.H
		got := (top + bottom) / 2
		want := float32(panelBorderWidth+tabBarH+h-panelBorderWidth) / 2
		if d := got - want; d < -1 || d > 1 {
			t.Errorf("dismissed %v: the block's middle at %.1f, want %.1f", dismissed, got, float64(want))
		}
	}
}

// herdr's badge has its icon, which Gocast carries, before its text, as
// Rex's has its own while the system gives it: about 54 wide (design.md
// 4.4).
func TestHerdrBadgeIcon(t *testing.T) {
	p, _, _, _ := herdrPanel(t)
	var herdrW, plainW float32
	var herdrIcon, rexIcon bool
	tt := ui.NewTester(func() {
		herdrIcon = p.badgeIconOf(herdrBadgeText) != nil
		rexIcon = p.badgeIconOf(rexBadgeText) != nil
		herdrW = badgeWidth(herdrBadgeText, herdrIcon)
		plainW = badgeWidth(herdrBadgeText, false)
	}, 200, 100)
	tt.Frame()
	if !herdrIcon || rexIcon {
		t.Fatalf("icons: herdr %v, Rex (none in tests) %v", herdrIcon, rexIcon)
	}
	if herdrW < 50 || herdrW > 58 {
		t.Errorf("herdr's badge %.1f wide, want about 54", herdrW)
	}
	if d := herdrW - plainW; d != badgeIconPad+badgeIcon+badgeIconGap-badgePadX {
		t.Errorf("the icon takes %.1f, want its frame and gap less the padding", d)
	}
}

// Settings' drop-down 终端运行在 shows each option's icon, herdr's too,
// or none of them while Rex's, listed, can't be had (design.md 4.4).
func TestBackendIcons(t *testing.T) {
	p, tt, _ := updatePrefs(t, "en", pagePresets)
	// TODO(mygo 1.0): backendIcons reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if got := p.backendIcons([]string{settings.BackendGocast, settings.BackendHerdr}); len(got) != 2 {
		t.Errorf("Gocast and herdr: %d icons, want 2", len(got))
	}
	fakeAppPaths[strings.ToLower(rex.BundleID)] = "/Applications/Rex.app"
	t.Cleanup(func() { delete(fakeAppPaths, strings.ToLower(rex.BundleID)) })
	all := []string{settings.BackendGocast, settings.BackendRex, settings.BackendHerdr}
	// TODO(mygo 1.0): backendIcons reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if got := p.backendIcons(all); got != nil {
		t.Errorf("Rex's icon not had: %d icons, want none", len(got))
	}
	p.g.launcher.clip.icons.put(fileIconKey("/Applications/Rex.app", backendIcon), "/Applications/Rex.app", appIcon())
	// TODO(mygo 1.0): backendIcons reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
	if got := p.backendIcons(all); len(got) != 3 {
		t.Errorf("Rex's icon had: %d icons, want 3", len(got))
	}
	t.Setenv(herdr.EnvAvailable, "1")
	p.termBackend = backendLabel(settings.BackendGocast)
	p.checkHerdr()
	tt.Frame()
	sel, ok := tt.AccessByRole(ui.RolePopUpButton, locales.GeneralTermBackend())
	if !ok || sel.Value != locales.GeneralTermBackendGocast() || sel.Bounds.W != 160 {
		t.Errorf("the drop-down: %+v, %v", sel, ok)
	}
}
