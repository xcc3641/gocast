package app

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/internal/termhost"
)

// tabsOf is a tab of each session, alone in it, keyed by its key.
func tabsOf(ss ...*session) []*tab {
	var tabs []*tab
	for _, s := range ss {
		tabs = append(tabs, newTabOf(s.key, s))
	}
	return tabs
}

// splitPanel is closePanel, 1000×600 with n tabs, whose new panes start
// no program: they show nothing, as a pane that could not start.
func splitPanel(t *testing.T, n int) (*termPanel, *ui.Tester) {
	t.Helper()
	old := startPane
	startPane = func(*termPanel, *session) {}
	t.Cleanup(func() { startPane = old })
	return closePanel(t, n)
}

// shape is the tree n written out: a pane by its key, a split as
// (a|b) side by side or (a/b) one over the other.
func shape(n *pane) string {
	switch {
	case n == nil:
		return "-"
	case n.s != nil:
		return fmt.Sprint(n.s.key)
	case n.dir == splitRight:
		return "(" + shape(n.a) + "|" + shape(n.b) + ")"
	}
	return "(" + shape(n.a) + "/" + shape(n.b) + ")"
}

// settle draws two frames: the panes' rects (session.rect) are the frame
// before's.
func settle(tt *ui.Tester) {
	tt.Frame()
	tt.Frame()
}

// near reports whether a and b are within half a DIP.
func near(a, b float32) bool { return math.Abs(float64(a-b)) <= 0.5 }

// checkParents fails where a node's parent is not the node it is in.
func checkParents(t *testing.T, n *pane) {
	t.Helper()
	if n == nil || n.s != nil {
		return
	}
	for _, c := range []*pane{n.a, n.b} {
		if c.parent != n {
			t.Fatalf("a child of %s has the wrong parent", shape(n))
		}
		checkParents(t, c)
	}
}

// Closing panes, the sibling of each takes its room, the pane next to it
// focused, down to a tab of one pane, which the meta keeps as before
// splits.
func TestSplitCloseCollapses(t *testing.T) {
	p, tt := splitPanel(t, 1)
	tb := p.tabs[0]
	tt.Key(ui.Cmd, ui.KeyD)          // (1|2)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD) // (1|(2/3))
	p.focusPane(tb.root.a.s)         // 1
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD) // ((1/4)|(2/3))
	if got := shape(tb.root); got != "((1/4)|(2/3))" {
		t.Fatalf("tree %s", got)
	}
	steps := []struct {
		close int
		tree  string
		focus int
	}{
		{4, "(1|(2/3))", 1},
		{2, "(1|3)", 3},
		{1, "3", 3},
	}
	byKey := map[int]*session{}
	for _, s := range tb.panes() {
		byKey[s.key] = s
	}
	for _, st := range steps {
		p.focusPane(byKey[st.close])
		p.closePane(byKey[st.close])
		settle(tt)
		checkParents(t, tb.root)
		if got := shape(tb.root); got != st.tree || tb.focus.key != st.focus {
			t.Fatalf("closing %d: %s, focus %d; want %s, focus %d", st.close, got, tb.focus.key, st.tree, st.focus)
		}
	}
	if tb.isSplit() || tb.group != "" || tb.root.parent != nil {
		t.Fatalf("one pane left: split %v, group %q", tb.isSplit(), tb.group)
	}
	var m tabMeta
	if err := json.Unmarshal(byKey[3].meta(), &m); err != nil || m.Tab != "" || m.Split != nil {
		t.Fatalf("the meta of a tab of one pane: %+v %v", m, err)
	}
	if r := byKey[3].rect; !near(r.W, p.tabs[0].root.s.rect.W) || r.W < 900 {
		t.Fatalf("the last pane at %v", r)
	}
}

// ⌘W closes the focused pane of a tab split, then the tab once it has
// one; twice quickly it still hides the panel, the panes left open.
func TestSplitCmdW(t *testing.T) {
	p, tt := splitPanel(t, 2)
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Key(ui.Cmd, ui.KeyD)
	if got := shape(p.tabs[0].root); got != "(1|(3|4))" {
		t.Fatalf("tree %s", got)
	}
	tt.Key(ui.Cmd, ui.KeyW)
	if got := shape(p.tabs[0].root); got != "(1|3)" || len(p.tabs) != 2 || !p.shown || p.tabs[0].focus.key != 3 {
		t.Fatalf("⌘W: %s, %d tabs, shown %v", got, len(p.tabs), p.shown)
	}
	tt.Advance(cmdWTwice)
	tt.Key(ui.Cmd, ui.KeyW)
	if got := shape(p.tabs[0].root); got != "1" || len(p.tabs) != 2 {
		t.Fatalf("⌘W again: %s, %d tabs", got, len(p.tabs))
	}
	tt.Advance(cmdWTwice)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 1 || p.tabs[0].root.s.key != 2 || !p.shown {
		t.Fatalf("⌘W on a tab of one pane: %d tabs, shown %v", len(p.tabs), p.shown)
	}

	// Twice quickly: the first closes a pane, the second hides.
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Advance(cmdWTwice)
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 1 || p.tabs[0].isSplit() || p.shown {
		t.Fatalf("⌘W twice: %d tabs, split %v, shown %v", len(p.tabs), p.tabs[0].isSplit(), p.shown)
	}
}

// A pane whose shell exits closes, its sibling taking its room; the last
// pane's closes the tab, as a tab's did.
func TestSplitPaneExits(t *testing.T) {
	p, tt := splitPanel(t, 2)
	tt.Key(ui.Cmd, ui.KeyD)
	tb := p.tabs[0]
	first, second := tb.root.a.s, tb.root.b.s
	p.exited(second, second.term, nil)
	settle(tt)
	if tb.isSplit() || tb.root.s != first || tb.focus != first || len(p.tabs) != 2 {
		t.Fatalf("after the pane's exit: %s, %d tabs", shape(tb.root), len(p.tabs))
	}
	if first.rect.W < 900 {
		t.Fatalf("the sibling at %v, not taking the room", first.rect)
	}
	// Not the focused one's: the focus stays.
	tt.Key(ui.Cmd, ui.KeyD)
	focused := tb.focus
	p.exited(first, first.term, nil)
	if tb.isSplit() || tb.focus != focused {
		t.Fatalf("after the other's exit: %s, focus %d", shape(tb.root), tb.focus.key)
	}
	p.exited(focused, focused.term, nil)
	if len(p.tabs) != 1 || p.tabs[0].root.s.key != 2 || !p.shown {
		t.Fatalf("after the last pane's exit: %d tabs, shown %v", len(p.tabs), p.shown)
	}
	p.exited(p.tabs[0].focus, nil, nil)
	if len(p.tabs) != 0 || p.shown {
		t.Fatalf("after the last tab's exit: %d tabs, shown %v", len(p.tabs), p.shown)
	}
}

// The tabs come back split as their panes' meta has them: the latest
// tree of their group, without the terminals the host no longer has, the
// pane focused the host's active or the tree's; meta from before splits,
// or none, a tab of one pane.
func TestSplitRestore(t *testing.T) {
	inLocale(t, "en")
	g := &gocast{}
	src := &termPanel{g: g}
	g.term = src
	mk := func(id string) *session { src.keys++; return &session{id: id, key: src.keys, fontSize: 13} }
	a, b, c := mk("a"), mk("b"), mk("c")
	tb := newTabOf(1, a)
	tb.seq = 2
	tb.splitAt(a, b, splitRight)
	tb.splitAt(b, c, splitDown)
	tb.root.ratio, tb.root.b.ratio = 0.3, 0.7
	tb.focus = b
	old := tb.layout()
	tb.rev++ // a later tree, which c's meta has
	metaA, metaB := a.meta(), b.meta()
	tb.focus = c
	tb.rev++
	metaC := c.meta()
	var mc tabMeta
	_ = json.Unmarshal(metaC, &mc)
	if mc.Split.Rev <= old.Rev || mc.Seq != 2 || mc.Tab == "" {
		t.Fatalf("meta %s", metaC)
	}
	plain, _ := json.Marshal(tabMeta{FontSize: 15, Dir: "/tmp", Seq: 1}) // before splits
	list := []termhost.Session{
		{ID: "a", Meta: metaA},
		{ID: "x", Meta: plain},
		{ID: "c", Meta: metaC},
		{ID: "b", Meta: metaB},
		{ID: "y"}, // no meta
	}
	p := &termPanel{g: g, active: -1}
	g.term = p
	p.addRestored(nil, list, "y")
	if len(p.tabs) != 3 {
		t.Fatalf("%d tabs", len(p.tabs))
	}
	// Seq 1, 2; none (0) first.
	got := ""
	for _, t := range p.tabs {
		ids := ""
		for _, s := range t.panes() {
			ids += s.id
		}
		got += ids + " "
	}
	if got != "y x abc " {
		t.Fatalf("tabs %q", got)
	}
	r := p.tabs[2]
	if r.root.dir != splitRight || r.root.ratio != 0.3 || r.root.b.dir != splitDown || r.root.b.ratio != 0.7 || r.focus.id != "c" {
		t.Fatalf("tree %s, ratios %v %v, focus %s", shape(r.root), r.root.ratio, r.root.b.ratio, r.focus.id)
	}
	checkParents(t, r.root)
	if p.tabs[1].isSplit() || p.tabs[1].focus.dir != "/tmp" || p.tabs[1].focus.fontSize != 15 {
		t.Fatalf("the tab from before splits: %s", shape(p.tabs[1].root))
	}
	if p.active != 0 {
		t.Fatalf("active %d, want y's", p.active)
	}

	// A terminal gone from the host: its sibling takes its room; the
	// host's active, a pane of the tab, focused.
	p = &termPanel{g: g, active: -1}
	g.term = p
	p.addRestored(nil, []termhost.Session{list[0], list[2]}, "a")
	if len(p.tabs) != 1 || shape(p.tabs[0].root) == "" || p.tabs[0].root.dir != splitRight || p.tabs[0].focus.id != "a" {
		t.Fatalf("without b: %d tabs", len(p.tabs))
	}
	if ps := p.tabs[0].panes(); len(ps) != 2 || ps[0].id != "a" || ps[1].id != "c" || p.tabs[0].root.ratio != 0.3 {
		t.Fatalf("without b: %v, ratio %v", ps, p.tabs[0].root.ratio)
	}
	// Alone, a tab of one pane, its group gone.
	p = &termPanel{g: g, active: -1}
	g.term = p
	p.addRestored(nil, []termhost.Session{list[2]}, "")
	if len(p.tabs) != 1 || p.tabs[0].isSplit() || p.tabs[0].group != "" {
		t.Fatalf("c alone: %s", shape(p.tabs[0].root))
	}
	// A pane no tree places yet (its tree not saved before Gocast quit)
	// splits the tab to the right.
	d := mk("d")
	d.tab = tb
	md := d.meta()
	p = &termPanel{g: g, active: -1}
	g.term = p
	p.addRestored(nil, []termhost.Session{list[0], list[2], list[3], {ID: "d", Meta: md}}, "")
	if len(p.tabs) != 1 || len(p.tabs[0].panes()) != 4 || p.tabs[0].root.dir != splitRight || p.tabs[0].root.b.s.id != "d" {
		t.Fatalf("with d: %d tabs, %d panes", len(p.tabs), len(p.tabs[0].panes()))
	}
}
