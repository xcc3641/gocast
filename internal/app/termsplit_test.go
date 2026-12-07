package app

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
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

// ⌘D splits the pane focused to the right, ⌘⇧D down, half and half, the
// new pane focused, 8 either side of a 1 DIP divider; the rects the view
// lays the panes out at are paneRects'.
func TestSplitRightAndDown(t *testing.T) {
	p, tt := splitPanel(t, 1)
	tb := p.tabs[0]
	whole := tb.root.s.rect
	tt.Key(ui.Cmd, ui.KeyD)
	settle(tt)
	if got := shape(tb.root); got != "(1|2)" || tb.focus.key != 2 || len(p.tabs) != 1 {
		t.Fatalf("⌘D: %s, focus %d, %d tabs", got, tb.focus.key, len(p.tabs))
	}
	a, b := tb.root.a.s.rect, tb.root.b.s.rect
	if !near(a.X, whole.X) || !near(a.W, b.W) || !near(b.X-(a.X+a.W), 17) || !near(b.X+b.W, whole.X+whole.W) || a.H != whole.H || b.Y != whole.Y {
		t.Fatalf("⌘D: panes at %v and %v in %v", a, b, whole)
	}
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	settle(tt)
	if got := shape(tb.root); got != "(1|(2/3))" || tb.focus.key != 3 {
		t.Fatalf("⌘⇧D: %s, focus %d", got, tb.focus.key)
	}
	checkParents(t, tb.root)
	top, bottom := tb.root.b.a.s.rect, tb.root.b.b.s.rect
	if top.X != b.X || top.W != b.W || !near(top.H, bottom.H) || !near(bottom.Y-(top.Y+top.H), 17) || !near(bottom.Y+bottom.H, whole.Y+whole.H) {
		t.Fatalf("⌘⇧D: panes at %v and %v, the right half at %v", top, bottom, b)
	}
	want := paneRects(tb.root, whole, nil)
	for _, s := range tb.panes() {
		w := want[s]
		if !near(s.rect.X, w.X) || !near(s.rect.Y, w.Y) || !near(s.rect.W, w.W) || !near(s.rect.H, w.H) {
			t.Errorf("pane %d at %v, paneRects %v", s.key, s.rect, w)
		}
	}
	if !tb.isSplit() || tb.group == "" || tb.title() != tb.focus.title() {
		t.Fatalf("split %v, group %q", tb.isSplit(), tb.group)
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

// ⌘⌥ and the arrows focus the pane next to the focused one that way,
// ⌘] and ⌘[ the next and the one before, round; a click a pane.
func TestSplitFocusMoves(t *testing.T) {
	p, tt := splitPanel(t, 1)
	tb := p.tabs[0]
	tt.Key(ui.Cmd, ui.KeyD)          // (1|2)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD) // (1|(2/3))
	settle(tt)
	steps := []struct {
		mods ui.Modifiers
		key  ui.Key
		want int
	}{
		{ui.Cmd | ui.Alt, ui.KeyUp, 2},
		{ui.Cmd | ui.Alt, ui.KeyUp, 2}, // nothing above
		{ui.Cmd | ui.Alt, ui.KeyLeft, 1},
		{ui.Cmd | ui.Alt, ui.KeyLeft, 1},  // nothing to the left
		{ui.Cmd | ui.Alt, ui.KeyRight, 2}, // the one beside it the most, then the first
		{ui.Cmd | ui.Alt, ui.KeyDown, 3},
		{ui.Cmd | ui.Alt, ui.KeyDown, 3},
		{ui.Cmd, ui.KeyBracketRight, 1},
		{ui.Cmd, ui.KeyBracketRight, 2},
		{ui.Cmd, ui.KeyBracketLeft, 1},
		{ui.Cmd, ui.KeyBracketLeft, 3},
	}
	for i, st := range steps {
		tt.Key(st.mods, st.key)
		if tb.focus.key != st.want {
			t.Fatalf("step %d: focus %d, want %d", i, tb.focus.key, st.want)
		}
	}
	// Taller than its half, 1 has 3 on its right too, below.
	p.focusPane(tb.root.a.s)
	tb.root.ratio = 0.5
	tb.root.b.ratio = 0.2
	if got := tb.neighbor(tb.root.a.s, moveRight); got.key != 3 {
		t.Fatalf("right of 1: %d, want the one beside it the most", got.key)
	}
	settle(tt)
	for _, key := range []int{2, 1, 3} {
		var s *session
		for _, x := range tb.panes() {
			if x.key == key {
				s = x
			}
		}
		tt.ClickAt(s.rect.X+s.rect.W/2, s.rect.Y+s.rect.H/2)
		if tb.focus != s {
			t.Fatalf("clicked %d, focus %d", key, tb.focus.key)
		}
	}
	// Not split, the keys do nothing.
	p.closePane(tb.panes()[1])
	p.closePane(tb.panes()[1])
	tt.Key(ui.Cmd|ui.Alt, ui.KeyRight)
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	if tb.isSplit() || tb.focus.key != 1 {
		t.Fatalf("one pane: %s, focus %d", shape(tb.root), tb.focus.key)
	}
}

// divider is where the line of the split n shows: x (or y, split down)
// of its 1 DIP.
func dividerAt(n *pane) float32 {
	a := (&tab{root: n.a}).panes()
	last := a[len(a)-1].rect
	if n.dir == splitDown {
		return last.Y + last.H + splitGap
	}
	return last.X + last.W + splitGap
}

// The pointer grabs the divider 4 either side of its 1 DIP line, the
// resize arrows showing, and nowhere else.
func TestSplitDividerGrab(t *testing.T) {
	p, tt := splitPanel(t, 1)
	tb := p.tabs[0]
	tt.Key(ui.Cmd, ui.KeyD)
	settle(tt)
	x := dividerAt(tb.root)
	y := tb.root.a.s.rect.Y + 100
	for _, c := range []struct {
		dx   float32
		grab bool
	}{{-5.1, false}, {-4.1, false}, {-3.9, true}, {0, true}, {0.5, true}, {4.9, true}, {5.1, false}, {6, false}} {
		tt.Move(x+c.dx, y)
		if got := tt.Cursor() == style.CursorResizeEW; got != c.grab {
			t.Errorf("at line %+v: resize arrows %v, want %v", c.dx, got, c.grab)
		}
	}
	// Split down, the arrows go up and down.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	settle(tt)
	n := tb.root.b
	y = dividerAt(n)
	x = n.a.s.rect.X + 50
	for _, c := range []struct {
		dy   float32
		grab bool
	}{{-4.1, false}, {-3.9, true}, {4.9, true}, {5.1, false}} {
		tt.Move(x, y+c.dy)
		if got := tt.Cursor() == style.CursorResizeNS; got != c.grab {
			t.Errorf("at line %+v: resize arrows %v, want %v", c.dy, got, c.grab)
		}
	}
	// A press beside it, in the gap, moves nothing.
	before := tb.root.share()
	tt.Press(dividerAt(tb.root)-6, 300)
	tt.Move(dividerAt(tb.root)+60, 300)
	tt.Release(dividerAt(tb.root)+60, 300)
	if tb.root.share() != before {
		t.Fatalf("a drag in the gap moved the divider: %v", tb.root.share())
	}
}

// Dragging the divider shares the room by where it let go, as far as
// leaves each pane 80 wide and 40 high, where it stops; a double click
// shares it half and half again. The ratio goes in the tree the host
// keeps, and comes back with it.
func TestSplitDividerDrag(t *testing.T) {
	p, tt := splitPanel(t, 1)
	tb := p.tabs[0]
	tt.Key(ui.Cmd, ui.KeyD)
	settle(tt)
	whole := tb.root.a.s.rect.W + splitRoom + tb.root.b.s.rect.W
	room := whole - splitRoom
	x, y := dividerAt(tb.root), float32(300)
	rev := tb.rev
	tt.Press(x, y)
	tt.Move(x-100, y)
	tt.Move(x-200, y)
	settle(tt)
	if a := tb.root.a.s.rect.W; !near(a, room/2-200) || !tb.root.dragging {
		t.Fatalf("dragging: the left pane %v wide, want %v", a, room/2-200)
	}
	tt.Release(x-200, y)
	settle(tt)
	if tb.root.dragging || tb.rev == rev || !near(tb.root.ratio, (room/2-200)/room) {
		t.Fatalf("let go: ratio %v, want %v, rev %d", tb.root.ratio, (room/2-200)/room, tb.rev)
	}
	if !near(dividerAt(tb.root), x-200) {
		t.Fatalf("divider at %v, want %v", dividerAt(tb.root), x-200)
	}

	// The ratio persists: the meta the host keeps has it, and a Gocast
	// started again shows the panes so.
	tb.root.a.s.id, tb.root.b.s.id = "t1", "t2"
	ratio := tb.root.ratio
	list := []termhost.Session{{ID: "t1", Meta: tb.root.a.s.meta()}, {ID: "t2", Meta: tb.root.b.s.meta()}}
	var m tabMeta
	if err := json.Unmarshal(list[0].Meta, &m); err != nil || m.Split == nil || m.Split.Root.Ratio != ratio {
		t.Fatalf("meta %s", list[0].Meta)
	}
	q := &termPanel{g: p.g, active: -1}
	q.addRestored(nil, list, "t2")
	if len(q.tabs) != 1 || shape(q.tabs[0].root) == "" || q.tabs[0].root.ratio != ratio {
		t.Fatalf("restored %d tabs, ratio %v, want %v", len(q.tabs), q.tabs[0].root.ratio, ratio)
	}
	q.shown = true
	tq := ui.NewTester(q.view, 1000, 600)
	settle(tq)
	if r := q.tabs[0].root.a.s.rect; !near(r.W, tb.root.a.s.rect.W) {
		t.Fatalf("restored, the left pane %v wide, want %v", r.W, tb.root.a.s.rect.W)
	}

	// The divider stops 80 from either side, the pointer going on; coming
	// back, it moves once the pointer is over it again.
	x = dividerAt(tb.root)
	left := tb.root.a.s.rect.X
	tt.Press(x, y)
	tt.Move(left+10, y)
	settle(tt)
	if a := tb.root.a.s.rect.W; !near(a, paneMinW) {
		t.Fatalf("dragged far left: the left pane %v wide, want %v", a, paneMinW)
	}
	tt.Move(left+30, y) // still past the limit
	settle(tt)
	if a := tb.root.a.s.rect.W; !near(a, paneMinW) {
		t.Fatalf("back a little: the left pane %v wide, want %v", a, paneMinW)
	}
	tt.Move(left+paneMinW+splitGap+50, y)
	settle(tt)
	if a := tb.root.a.s.rect.W; !near(a, paneMinW+50) {
		t.Fatalf("back over: the left pane %v wide, want %v", a, paneMinW+50)
	}
	tt.Move(left+whole+100, y)
	tt.Release(left+whole+100, y)
	settle(tt)
	if b := tb.root.b.s.rect.W; !near(b, paneMinW) {
		t.Fatalf("dragged far right: the right pane %v wide, want %v", b, paneMinW)
	}

	// Split down, 40 high.
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	settle(tt)
	n := tb.root.b
	yd, xd := dividerAt(n), n.a.s.rect.X+40
	tt.Press(xd, yd)
	tt.Move(xd, 0)
	tt.Release(xd, 0)
	settle(tt)
	if h := n.a.s.rect.H; !near(h, paneMinH) {
		t.Fatalf("dragged up: the top pane %v high, want %v", h, paneMinH)
	}

	// A double click shares the room half and half again.
	rev = tb.rev
	x = dividerAt(tb.root)
	tt.ClickAt(x, y)
	tt.ClickAt(x, y)
	settle(tt)
	if tb.root.ratio != 0.5 || tb.rev == rev || !near(tb.root.a.s.rect.W, tb.root.b.a.s.rect.W) {
		t.Fatalf("double click: ratio %v, panes %v and %v wide", tb.root.ratio, tb.root.a.s.rect.W, tb.root.b.a.s.rect.W)
	}
}

// pane.fit keeps the least room of a nested half, and shares too little
// room in proportion to it.
func TestSplitFit(t *testing.T) {
	leaf := func() *pane { return &pane{s: &session{}} }
	n := &pane{dir: splitRight, a: leaf(), b: &pane{dir: splitRight, a: leaf(), b: leaf()}}
	// 1000 wide: 983 of room; b takes at least 80+17+80.
	if r := n.fit(0.95, 1000); !near(r*983, 983-177) {
		t.Fatalf("fit 0.95: %v of 983, want b 177", r*983)
	}
	if r := n.fit(0.01, 1000); !near(r*983, 80) {
		t.Fatalf("fit 0.01: %v of 983, want 80", r*983)
	}
	if r := n.fit(0.9, 200); !near(r, 80.0/257) {
		t.Fatalf("too small: %v, want %v", r, 80.0/257)
	}
	d := &pane{dir: splitDown, a: leaf(), b: leaf()}
	if w, h := (&pane{dir: splitRight, a: d, b: leaf()}).minSize(); w != 177 || h != 97 {
		t.Fatalf("minSize %v×%v", w, h)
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

// Each pane's terminal takes the columns and rows of its own rect, and a
// divider's drag holds them from the host until it lets go, then tells
// it the last.
func TestSplitPaneSizes(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skip(err)
	}
	p, tt := splitPanel(t, 1)
	tt.Key(ui.Cmd, ui.KeyD)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
	tb := p.tabs[0]
	conns := map[*session]*hostConn{}
	for _, s := range tb.panes() {
		conn := newHostConn()
		term, err := terminal.New(terminal.Options{Conn: conn, ResizeByConn: true, Font: p.look.font(s.fontSize), Transparent: true, NoExitMessage: true})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { term.Close() })
		s.term, s.conn, conns[s] = term, conn, conn
	}
	settle(tt)
	settle(tt)
	size := func(s *session) [4]int {
		c := conns[s]
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.size
	}
	left, top, bottom := tb.root.a.s, tb.root.b.a.s, tb.root.b.b.s
	sl, st, sb := size(left), size(top), size(bottom)
	if sl[0] == 0 || sl[1] <= st[1] || st[0] != sb[0] || sl[2] == 0 {
		t.Fatalf("sizes: left %v, top %v, bottom %v", sl, st, sb)
	}
	if want := int(left.rect.H) / sl[3]; sl[1] > want || sl[1] < want-2 {
		t.Fatalf("left: %d rows in %v, cells %d high", sl[1], left.rect, sl[3])
	}
	x, y := dividerAt(tb.root), float32(300)
	tt.Press(x, y)
	tt.Move(x+200, y)
	settle(tt)
	for s, c := range conns {
		c.mu.Lock()
		held := c.held
		c.mu.Unlock()
		if !held {
			t.Fatalf("pane %d not held while dragging", s.key)
		}
	}
	tt.Release(x+200, y)
	settle(tt)
	settle(tt)
	if got := size(left); got[0] <= sl[0] {
		t.Fatalf("left after the drag: %v, before %v", got, sl)
	}
	if got := size(top); got[0] >= st[0] {
		t.Fatalf("top after the drag: %v, before %v", got, st)
	}
	for s, c := range conns {
		c.mu.Lock()
		held := c.held
		c.mu.Unlock()
		if held {
			t.Fatalf("pane %d held after the drag", s.key)
		}
	}
}

// A conn held keeps the sizes the view asks for from the host, which
// hears the last as it lets go, once.
func TestHostConnHold(t *testing.T) {
	_, dial := hostForTest(t)
	c, err := termhost.NewClient(dial)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	id, err := c.Create(termhost.CreateRequest{Argv: []string{"/bin/cat"}})
	if err != nil {
		t.Fatal(err)
	}
	conn := newHostConn()
	defer conn.Close()
	conn.ResizePixels(50, 10, 8, 16)
	st, err := c.Attach(id)
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var sizes [][2]int
	conn.bind(st, func(cols, rows int) {
		mu.Lock()
		sizes = append(sizes, [2]int{cols, rows})
		mu.Unlock()
	})
	// echo types word and waits for cat's echo of it, and the terminal's:
	// the frames that bring them say the host's size.
	var out []byte
	buf := make([]byte, 4096)
	echo := func(word string) [2]int {
		t.Helper()
		conn.Write([]byte(word + "\r"))
		for strings.Count(string(out), word) < 2 {
			n, err := conn.Read(buf)
			out = append(out, buf[:n]...)
			if err != nil {
				t.Fatalf("read %q: %v", out, err)
			}
		}
		mu.Lock()
		defer mu.Unlock()
		return sizes[len(sizes)-1]
	}
	if got := echo("one"); got != [2]int{50, 10} {
		t.Fatalf("at first: %v", got)
	}
	conn.hold(true)
	conn.ResizePixels(60, 11, 8, 16)
	conn.ResizePixels(70, 12, 8, 16)
	if got := echo("two"); got != [2]int{50, 10} {
		t.Fatalf("held: %v, want 50×10", got)
	}
	conn.hold(false)
	if got := echo("three"); got != [2]int{70, 12} {
		t.Fatalf("let go: %v, want the last, 70×12", got)
	}
	if conn.sent != [4]int{70, 12, 8, 16} {
		t.Fatalf("sent %v", conn.sent)
	}
}

// What split panes look like (design.md 3.5b): a tab split right, its
// right pane focused, in the Ghostty look dark and light and Gocast's
// light; and split again down, dragged off half and half.
func TestScreensSplit(t *testing.T) {
	dir := screensDir(t)
	left := "~/Work/gocast % git status\r\nOn branch split\r\nnothing to commit, working tree clean\r\n~/Work/gocast % "
	right := "~/Work/gocast % go test ./internal/app\r\nok  \tgocast/internal/app\t5.762s\r\n~/Work/gocast % "
	below := "~/Work/gocast % tail -f gocast.log\r\nterminal host: started\r\n"
	shot := func(name string, look string, dark, three, glass bool) {
		p, tt := hintsPanel(t, "zh-Hans", 1000, 600, left, "pi", "服务器")
		old := startPane
		startPane = func(_ *termPanel, s *session) {
			out := right
			if len(s.tab.panes()) > 2 {
				out = below
			}
			if terminal.Load() != nil {
				return
			}
			term, err := terminal.New(terminal.Options{
				Conn: newIdleConn(), Font: p.look.font(s.fontSize), Transparent: true, Theme: p.look.theme, DarkTheme: p.look.darkTheme,
				MinimumContrast: p.look.contrast, Padding: terminal.Padding{X: -1, Y: -1}, NoExitMessage: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { term.Close() })
			term.Feed([]byte(out))
			s.term = term
		}
		t.Cleanup(func() { startPane = old })
		if look == settings.LookGocast {
			p.g.settings.SetTermLook(settings.LookGocast)
			p.lookChanged()
		}
		tt.SetScale(2)
		tt.SetDark(dark)
		tt.SetVibrancy(glass)
		tt.Key(ui.Cmd, ui.KeyD)
		settle(tt)
		if three {
			tt.Key(ui.Cmd|ui.Shift, ui.KeyD)
			settle(tt)
			tb := p.tabs[0]
			x, y := dividerAt(tb.root), float32(300)
			tt.Press(x, y)
			tt.Move(x+120, y)
			tt.Release(x+120, y)
			settle(tt)
		}
		saveScreen(t, tt, dir, name, image.Rect(0, 0, 1000, 600))
	}
	shot("split-ghostty-dark", settings.LookGhostty, true, false, false)
	shot("split-ghostty-light", settings.LookGhostty, false, false, false)
	shot("split-gocast-light", settings.LookGocast, false, false, false)
	shot("split-ghostty-dark-three", settings.LookGhostty, true, true, false)
	// On the glass (transparent where the window shows what is under it),
	// where the overlay shows against the panel's tint: over the whole
	// cell, round at the window's corners.
	shot("split-gocast-light-glass", settings.LookGocast, false, false, true)
	shot("split-gocast-light-three-glass", settings.LookGocast, false, true, true)
}

// The cells the overlay of a pane not focused covers (paneCells): each
// pane's rect stretched to the terminal area's outer edges where it
// touches them (the tab bar's bottom edge on top, the window's edges
// elsewhere), and up to the divider's line, not over it, on the inner
// sides; round only at the window's bottom corners.
func TestPaneCells(t *testing.T) {
	// The terminal area under a 52 high tab bar in a 1000×600 window, its
	// padding 20 left and right, 0 on top and 12 under.
	outer := ui.Rect{X: 0, Y: 52, W: 1000, H: 548}
	inner := ui.Rect{X: 20, Y: 52, W: 960, H: 536}
	windowCorners := [4]bool{false, false, true, true}
	ss := []*session{{key: 1}, {key: 2}, {key: 3}}
	leaf := func(i int) *pane { return &pane{s: ss[i]} }
	split := func(dir splitDir, a, b *pane) *pane {
		n := &pane{dir: dir, a: a, b: b, ratio: 0.5}
		a.parent, b.parent = n, n
		return n
	}
	type want struct {
		r     ui.Rect
		round [4]bool
	}
	check := func(name string, root *pane, wants map[int]want) {
		t.Helper()
		cells := paneCells(root, outer, inner, windowCorners)
		if len(cells) != len(wants) {
			t.Fatalf("%s: %d cells, want %d", name, len(cells), len(wants))
		}
		for s, c := range cells {
			w := wants[s.key]
			if !near(c.r.X, w.r.X) || !near(c.r.Y, w.r.Y) || !near(c.r.W, w.r.W) || !near(c.r.H, w.r.H) || c.round != w.round {
				t.Errorf("%s: pane %d's cell %v round %v, want %v round %v", name, s.key, c.r, c.round, w.r, w.round)
			}
		}
	}

	// Right: the panes 471.5 wide each, 20 in; the divider's line at x
	// 20+471.5+8 = 499.5. Left cell 0 to the line, right from past it to
	// 1000, both from the tab bar's bottom (52) to the window's (600).
	check("right", split(splitRight, leaf(0), leaf(1)), map[int]want{
		1: {ui.Rect{X: 0, Y: 52, W: 499.5, H: 548}, [4]bool{false, false, false, true}},
		2: {ui.Rect{X: 500.5, Y: 52, W: 499.5, H: 548}, [4]bool{false, false, true, false}},
	})
	// Down: the panes (536-17)/2 = 259.5 high; the line at y
	// 52+259.5+8 = 319.5. The top cell from the tab bar's bottom to the
	// line, no corner round; the bottom one from past the line to the
	// window's bottom, both its corners round.
	check("down", split(splitDown, leaf(0), leaf(1)), map[int]want{
		1: {ui.Rect{X: 0, Y: 52, W: 1000, H: 267.5}, [4]bool{}},
		2: {ui.Rect{X: 0, Y: 320.5, W: 1000, H: 279.5}, [4]bool{false, false, true, true}},
	})
	// Three: (1|(2/3)). 1 as on the right split's left; 2 and 3 from past
	// the vertical line to the window's right edge, split at the line of
	// the right half's down split, at y 319.5.
	check("three", split(splitRight, leaf(0), split(splitDown, leaf(1), leaf(2))), map[int]want{
		1: {ui.Rect{X: 0, Y: 52, W: 499.5, H: 548}, [4]bool{false, false, false, true}},
		2: {ui.Rect{X: 500.5, Y: 52, W: 499.5, H: 267.5}, [4]bool{}},
		3: {ui.Rect{X: 500.5, Y: 320.5, W: 499.5, H: 279.5}, [4]bool{false, false, true, false}},
	})
	// One pane: its cell the whole area, both bottom corners round.
	check("one", leaf(0), map[int]want{
		1: {outer, [4]bool{false, false, true, true}},
	})

	c := paneCell{round: [4]bool{false, false, true, false}}
	if got := c.radii(panelRadius); got != [4]float32{0, 0, panelRadius, 0} {
		t.Fatalf("radii %v", got)
	}
}

// The overlay over the pane not focused reaches the window's edges and
// the divider's line, not drawn past the window's round corners
// (design.md 3.5b): the left pane's bottom padding and its half of the
// gap are dimmed as the right pane's are not, and the corner outside the
// window's rounding is left clear. In Gocast's look, its terminals'
// background made red to see the overlay by (in the tester, without the
// glass, it is the panel's).
func TestSplitOverlayFullBleed(t *testing.T) {
	p, tt := splitPanel(t, 1)
	p.g.settings.SetTermLook(settings.LookGocast)
	p.lookChanged()
	tt.Frame()
	th := *p.look.theme
	th.Background = style.RGB(255, 0, 0)
	p.look.theme = &th
	tt.Key(ui.Cmd, ui.KeyD)
	settle(tt)
	tb := p.tabs[0]
	if tb.focus != tb.root.b.s {
		t.Fatal("the right pane not focused")
	}
	img := tt.Image()
	at := func(x, y int) [4]uint8 {
		c := img.RGBAAt(x, y)
		return [4]uint8{c.R, c.G, c.B, c.A}
	}
	line := int(tb.root.a.s.rect.X + tb.root.a.s.rect.W + splitGap)
	// The window's bottom corners, outside the rounding: clear, as the
	// focused pane's.
	if l, r := at(1, 598), at(998, 598); l[3] != 0 || l != r {
		t.Fatalf("the bottom corners %v and %v, want both clear", l, r)
	}
	// In the bottom padding (y 594), the edge padding (x 5) and the gap
	// beside the line, the left pane's cell differs from the right's.
	for _, pt := range [][2][2]int{
		{{200, 594}, {800, 594}},
		{{5, 300}, {994, 300}},
		{{line - 2, 300}, {line + 3, 300}},
		{{200, 53}, {800, 53}},
	} {
		if a, b := at(pt[0][0], pt[0][1]), at(pt[1][0], pt[1][1]); a == b {
			t.Errorf("at %v %v and at %v %v: the left cell not dimmed", pt[0], a, pt[1], b)
		}
	}
}
