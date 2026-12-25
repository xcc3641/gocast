package app

// termsplit.go is the floating terminal's split panes (design.md 3.5b):
// each tab holds a binary tree of panes, each split shared by a ratio the
// user drags its divider to (half and half as it splits), each leaf a
// session (a terminal of its own, in the host as a tab's was). The
// tree, with the host's terminal id of each leaf and the pane focused,
// goes in the meta of each of the tab's terminals (tabMeta.Split), which
// the host keeps as it is: a Gocast started again splits the tab as it
// was, with any host, one older than splits too.

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"

	"github.com/egoist/mygo/ui"
)

// splitDir is how a split lays its two panes out: side by side (a left
// of b), or one over the other (a over b).
type splitDir uint8

const (
	splitRight splitDir = iota
	splitDown
)

// The room around a split's divider (design.md 3.5b): splitGap at each
// side of the divider, splitLine wide; the pointer grabs it splitGrab from
// either side of its line, and drags it as far as leaves each pane
// paneMinW wide and paneMinH high.
const (
	splitGap, splitLine = 8, 1
	splitGrab           = 4
	paneMinW, paneMinH  = 80, 40
	// splitRoom is the room between a split's two halves.
	splitRoom = 2*splitGap + splitLine
)

// pane is a node of a tab's split tree: a leaf, showing s, or a split of
// a and b, a taking ratio of the room the divider leaves (0 for half).
type pane struct {
	s      *session
	dir    splitDir
	a, b   *pane
	parent *pane
	ratio  float32
	// The divider's drag in progress: where it started, as shown, and how
	// far the pointer went since.
	dragging         bool
	dragFrom, dragBy float32
	// The divider in the panel, and its split's length along its direction
	// as last laid out, which its drag moves along (termPanel.divider).
	el    ui.Element
	total float32
}

// share is the ratio of the split's room its first half takes.
func (n *pane) share() float32 {
	if n.ratio > 0 && n.ratio < 1 {
		return n.ratio
	}
	return 0.5
}

// minSize is the least room the tree n takes: paneMinW by paneMinH for
// each pane, and splitRoom between the halves of each split.
func (n *pane) minSize() (w, h float32) {
	switch {
	case n == nil:
		return 0, 0
	case n.s != nil:
		return paneMinW, paneMinH
	}
	aw, ah := n.a.minSize()
	bw, bh := n.b.minSize()
	if n.dir == splitRight {
		return aw + splitRoom + bw, max(ah, bh)
	}
	return max(aw, bw), ah + splitRoom + bh
}

// shown is the ratio the split shows its halves at in total, its length
// along its direction: share, as far as it leaves each half its least
// room (minSize); with too little room for both, in proportion to it.
func (n *pane) shown(total float32) float32 {
	return n.fit(n.share(), total)
}

// fit is r as far as it leaves each half of the split its least room in
// total (shown).
func (n *pane) fit(r, total float32) float32 {
	aw, ah := n.a.minSize()
	bw, bh := n.b.minSize()
	minA, minB := aw, bw
	if n.dir == splitDown {
		minA, minB = ah, bh
	}
	room := total - splitRoom
	switch {
	case room <= 0:
		return r
	case minA+minB >= room:
		return minA / (minA + minB)
	}
	return min(max(r, minA/room), 1-minB/room)
}

// tab is a tab of the floating terminal: its panes, the one focused,
// which the keyboard goes to and the tab bar names, and what the host
// keeps of it.
type tab struct {
	key   int // the tab's key, for its whole life
	root  *pane
	focus *session
	el    ui.Element // the tab in the tab bar (termPanel.tab)
	// group is the key its panes share in the host's meta (tabMeta.Tab),
	// made as it first splits; seq orders the tabs as they come back; rev
	// counts the changes of its tree, the latest of its panes' winning.
	group string
	seq   int
	rev   int
	// back: restored, from before Gocast started (addRestored).
	back bool
	// A tab of Rex's: its window, and the window's label in Rex, "" for
	// Rex's own; the label Gocast gave it (termrex.go). A tab of herdr's:
	// its tab there, and that tab's label, the same way
	// (termherdrpanel.go).
	rexWindow, rexLabel, rexLabelSet string
	// name is the name the user gave the tab, "" for none: the automatic
	// title (termrename.go). A tab of Rex's has its window's label
	// instead; of herdr's, its tab's there.
	name string
}

// newTabOf is a tab of the session s alone.
func newTabOf(key int, s *session) *tab {
	t := &tab{key: key, root: &pane{s: s}, focus: s}
	s.tab = t
	return t
}

// panes are the tab's sessions, left to right and top to bottom.
func (t *tab) panes() []*session {
	var out []*session
	var walk func(n *pane)
	walk = func(n *pane) {
		if n == nil {
			return
		}
		if n.s != nil {
			out = append(out, n.s)
			return
		}
		walk(n.a)
		walk(n.b)
	}
	walk(t.root)
	return out
}

// splits are the splits of the tab's tree.
func (t *tab) splits() []*pane {
	var out []*pane
	var walk func(n *pane)
	walk = func(n *pane) {
		if n == nil || n.s != nil {
			return
		}
		out = append(out, n)
		walk(n.a)
		walk(n.b)
	}
	walk(t.root)
	return out
}

// isSplit reports whether the tab has more than one pane.
func (t *tab) isSplit() bool { return t.root != nil && t.root.s == nil }

// leaf is the node showing s, nil for none.
func (t *tab) leaf(s *session) *pane {
	var find func(n *pane) *pane
	find = func(n *pane) *pane {
		switch {
		case n == nil:
			return nil
		case n.s != nil:
			if n.s == s {
				return n
			}
			return nil
		}
		if l := find(n.a); l != nil {
			return l
		}
		return find(n.b)
	}
	return find(t.root)
}

// title is what the tab bar calls the tab: the name the user gave it,
// else its pane focused's title.
func (t *tab) title() string {
	if t.name != "" {
		return t.name
	}
	if l := t.rexTitle(); l != "" {
		return l
	}
	return t.focus.title()
}

// splitAt splits the pane of cur in two along dir, cur in the first half
// (left, or top), s in the second; s is focused.
func (t *tab) splitAt(cur, s *session, dir splitDir) {
	n := t.leaf(cur)
	if n == nil {
		return
	}
	n.s, n.dir, n.ratio = nil, dir, 0.5
	n.a, n.b = &pane{s: cur, parent: n}, &pane{s: s, parent: n}
	s.tab = t
	t.focus = s
	t.rev++
	if t.group == "" {
		t.group = newGroupKey()
	}
}

// remove takes the pane of s out of the tree, its sibling taking its
// room, and focuses the pane that was next to it where s was focused.
// It reports whether panes are left.
func (t *tab) remove(s *session) bool {
	n := t.leaf(s)
	if n == nil {
		return t.root != nil
	}
	t.rev++
	parent := n.parent
	if parent == nil {
		t.root, t.focus = nil, nil
		return false
	}
	sib, wasA := parent.b, parent.a == n
	if !wasA {
		sib = parent.a
	}
	sib.parent = parent.parent
	switch gp := parent.parent; {
	case gp == nil:
		t.root = sib
	case gp.a == parent:
		gp.a = sib
	default:
		gp.b = sib
	}
	if t.focus == s {
		// The pane of the sibling's that touched s: its first where s was
		// before it, its last where s was after it.
		ps := (&tab{root: sib}).panes()
		t.focus = ps[len(ps)-1]
		if wasA {
			t.focus = ps[0]
		}
	}
	if !t.isSplit() {
		t.group = "" // one pane: a tab as before splits, in the meta too
	}
	return true
}

// paneRects are the rects of the panes of the tree n laid out in r: each
// split's halves by its ratio (shown), with splitGap, the divider and
// splitGap between them, as the view lays them out (paneRoom).
func paneRects(n *pane, r ui.Rect, into map[*session]ui.Rect) map[*session]ui.Rect {
	if into == nil {
		into = map[*session]ui.Rect{}
	}
	switch {
	case n == nil:
	case n.s != nil:
		into[n.s] = r
	case n.dir == splitRight:
		room := max(r.W-splitRoom, 0)
		w := room * n.shown(r.W)
		paneRects(n.a, ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, into)
		paneRects(n.b, ui.Rect{X: r.X + w + splitRoom, Y: r.Y, W: room - w, H: r.H}, into)
	default:
		room := max(r.H-splitRoom, 0)
		h := room * n.shown(r.H)
		paneRects(n.a, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: h}, into)
		paneRects(n.b, ui.Rect{X: r.X, Y: r.Y + h + splitRoom, W: r.W, H: room - h}, into)
	}
	return into
}

// paneDivider is where the divider of the split n takes the pointer: its
// line, and splitGrab each side of it; total, the split's length along its
// direction.
type paneDivider struct {
	n     *pane
	r     ui.Rect
	total float32
}

// paneDividers are the dividers of the tree n laid out in r (paneRects).
func paneDividers(n *pane, r ui.Rect, into []paneDivider) []paneDivider {
	if n == nil || n.s != nil {
		return into
	}
	const at, thick = splitGap - splitGrab, splitLine + 2*splitGrab
	if n.dir == splitRight {
		room := max(r.W-splitRoom, 0)
		w := room * n.shown(r.W)
		into = append(into, paneDivider{n, ui.Rect{X: r.X + w + at, Y: r.Y, W: thick, H: r.H}, r.W})
		into = paneDividers(n.a, ui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, into)
		return paneDividers(n.b, ui.Rect{X: r.X + w + splitRoom, Y: r.Y, W: room - w, H: r.H}, into)
	}
	room := max(r.H-splitRoom, 0)
	h := room * n.shown(r.H)
	into = append(into, paneDivider{n, ui.Rect{X: r.X, Y: r.Y + h + at, W: r.W, H: thick}, r.H})
	into = paneDividers(n.a, ui.Rect{X: r.X, Y: r.Y, W: r.W, H: h}, into)
	return paneDividers(n.b, ui.Rect{X: r.X, Y: r.Y + h + splitRoom, W: r.W, H: room - h}, into)
}

// paneCell is the room of a pane that the overlay of a pane not focused
// covers (design.md 3.5b), and which of its corners are the window's:
// round, clockwise from the top left.
type paneCell struct {
	r     ui.Rect
	round [4]bool
}

// radii are the cell's corner radii: radius at the window's corners,
// clockwise from the top left (Painter.FillRadii), none at the others.
func (c paneCell) radii(radius float32) [4]float32 {
	var out [4]float32
	for i, on := range c.round {
		if on {
			out[i] = radius
		}
	}
	return out
}

// paneCells are the cells of the panes of the tree n laid out in inner
// (paneRects), in outer, the terminal area with its padding (from the
// tab bar's bottom edge to the window's edges): each pane's rect stretched
// to outer's edges where it touches them, the padding taken in, and to the
// divider's line where it meets a divider, the line itself left out.
// round are outer's corners that are the window's, clockwise from the top
// left; a cell's corner is round where it is one of those.
func paneCells(n *pane, outer, inner ui.Rect, round [4]bool) map[*session]paneCell {
	into := map[*session]paneCell{}
	// Edges as left, top, right and bottom; touch, those that are
	// outer's.
	type edges struct{ l, t, r, b float32 }
	var walk func(n *pane, cell edges, touch [4]bool, lay ui.Rect)
	walk = func(n *pane, cell edges, touch [4]bool, lay ui.Rect) {
		switch {
		case n == nil:
		case n.s != nil:
			// Corners clockwise from the top left: each between two edges.
			at := [4]bool{touch[0] && touch[1], touch[1] && touch[2], touch[2] && touch[3], touch[3] && touch[0]}
			var pc paneCell
			pc.r = ui.Rect{X: cell.l, Y: cell.t, W: max(cell.r-cell.l, 0), H: max(cell.b-cell.t, 0)}
			for i := range at {
				pc.round[i] = at[i] && round[i]
			}
			into[n.s] = pc
		case n.dir == splitRight:
			room := max(lay.W-splitRoom, 0)
			w := room * n.shown(lay.W)
			line := lay.X + w + splitGap
			a, b := cell, cell
			a.r, b.l = line, line+splitLine
			ta, tb := touch, touch
			ta[2], tb[0] = false, false
			walk(n.a, a, ta, ui.Rect{X: lay.X, Y: lay.Y, W: w, H: lay.H})
			walk(n.b, b, tb, ui.Rect{X: lay.X + w + splitRoom, Y: lay.Y, W: room - w, H: lay.H})
		default:
			room := max(lay.H-splitRoom, 0)
			h := room * n.shown(lay.H)
			line := lay.Y + h + splitGap
			a, b := cell, cell
			a.b, b.t = line, line+splitLine
			ta, tb := touch, touch
			ta[3], tb[1] = false, false
			walk(n.a, a, ta, ui.Rect{X: lay.X, Y: lay.Y, W: lay.W, H: h})
			walk(n.b, b, tb, ui.Rect{X: lay.X, Y: lay.Y + h + splitRoom, W: lay.W, H: room - h})
		}
	}
	walk(n, edges{outer.X, outer.Y, outer.X + outer.W, outer.Y + outer.H}, [4]bool{true, true, true, true}, inner)
	return into
}

// A direction focus moves in, to the pane next to the focused one
// (⌘⌥ and the arrows).
type moveDir uint8

const (
	moveLeft moveDir = iota
	moveRight
	moveUp
	moveDown
)

// neighbor is the pane next to from in the direction d, nil for none:
// of the panes wholly that side of it and beside it along the other
// axis, the nearest, then the one beside it the most, then the first.
func (t *tab) neighbor(from *session, d moveDir) *session {
	rects := paneRects(t.root, ui.Rect{W: 1000, H: 1000}, nil)
	f, ok := rects[from]
	if !ok {
		return nil
	}
	var best *session
	var bestGap, bestOverlap float32
	for _, s := range t.panes() {
		r := rects[s]
		var gap, overlap float32
		switch d {
		case moveLeft:
			gap, overlap = f.X-(r.X+r.W), spanOverlap(f.Y, f.H, r.Y, r.H)
		case moveRight:
			gap, overlap = r.X-(f.X+f.W), spanOverlap(f.Y, f.H, r.Y, r.H)
		case moveUp:
			gap, overlap = f.Y-(r.Y+r.H), spanOverlap(f.X, f.W, r.X, r.W)
		default:
			gap, overlap = r.Y-(f.Y+f.H), spanOverlap(f.X, f.W, r.X, r.W)
		}
		if s == from || gap < 0 || overlap <= 0 {
			continue
		}
		if best == nil || gap < bestGap || gap == bestGap && overlap > bestOverlap {
			best, bestGap, bestOverlap = s, gap, overlap
		}
	}
	return best
}

// spanOverlap is how much the spans [a, a+aw) and [b, b+bw) overlap.
func spanOverlap(a, aw, b, bw float32) float32 {
	return min(a+aw, b+bw) - max(a, b)
}

// cycle is the pane after from (by panes' order), or before it with back,
// round from the last to the first.
func (t *tab) cycle(from *session, back bool) *session {
	ps := t.panes()
	i := slices.Index(ps, from)
	if i < 0 || len(ps) < 2 {
		return nil
	}
	if back {
		return ps[(i-1+len(ps))%len(ps)]
	}
	return ps[(i+1)%len(ps)]
}

// newGroupKey is a key no other tab's panes share.
func newGroupKey() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// --- In the host's meta ---

// splitMeta is a tab's split tree as each of its panes keeps it in the
// host (tabMeta.Split): its leaves by the host's terminal ids, the pane
// focused, and its revision, the latest of the panes' winning.
type splitMeta struct {
	Rev   int       `json:"rev,omitempty"`
	Root  *nodeMeta `json:"root"`
	Focus string    `json:"focus,omitempty"`
}

// nodeMeta is a node of a splitMeta: a leaf, with the id of its terminal
// ("" for one the host hadn't started yet), or a split, "right" or "down",
// A taking Ratio of its room (none for half).
type nodeMeta struct {
	ID    string    `json:"id,omitempty"`
	Dir   string    `json:"dir,omitempty"`
	Ratio float32   `json:"ratio,omitempty"`
	A     *nodeMeta `json:"a,omitempty"`
	B     *nodeMeta `json:"b,omitempty"`
}

// layout is the tab's tree as its panes keep it in the host's meta; nil
// for a tab of one pane.
func (t *tab) layout() *splitMeta {
	if !t.isSplit() {
		return nil
	}
	var enc func(n *pane) *nodeMeta
	enc = func(n *pane) *nodeMeta {
		if n.s != nil {
			return &nodeMeta{ID: n.s.id}
		}
		dir := "right"
		if n.dir == splitDown {
			dir = "down"
		}
		return &nodeMeta{Dir: dir, Ratio: n.share(), A: enc(n.a), B: enc(n.b)}
	}
	m := &splitMeta{Rev: t.rev, Root: enc(t.root)}
	if t.focus != nil {
		m.Focus = t.focus.id
	}
	return m
}

// restoredPane is a terminal of the host's as addRestored reads it.
type restoredPane struct {
	s *session
	m tabMeta
}

// restoredTabs groups the host's terminals into tabs, in the order of
// first listed: those sharing a group (tabMeta.Tab) into one, split as
// the latest of their trees has it, without the terminals the host no
// longer has; each other alone, as a tab of before splits. A terminal
// that no tree places (as one whose tree was not yet saved) splits the
// tab to the right. The pane focused is the host's active, where it is
// one of the tab's, else the tree's.
func restoredTabs(list []restoredPane, active string, key func() int) []*tab {
	type group struct {
		name    string
		members []restoredPane
	}
	var groups []*group
	byName := map[string]*group{}
	for _, rp := range list {
		name := rp.m.Tab
		if name == "" {
			groups = append(groups, &group{members: []restoredPane{rp}})
			continue
		}
		g := byName[name]
		if g == nil {
			g = &group{name: name}
			byName[name] = g
			groups = append(groups, g)
		}
		g.members = append(g.members, rp)
	}
	var tabs []*tab
	for _, g := range groups {
		byID := map[string]*session{}
		var best *splitMeta
		t := &tab{group: g.name, name: g.members[0].m.Name}
		for _, rp := range g.members {
			byID[rp.s.id] = rp.s
			if sm := rp.m.Split; sm != nil && sm.Root != nil && (best == nil || sm.Rev > best.Rev) {
				best = sm
				t.name = rp.m.Name // a pane's of before may have an old one
			}
			t.seq = max(t.seq, rp.m.Seq)
		}
		if best != nil {
			t.root = buildTree(best.Root, byID)
			t.rev = best.Rev
		}
		for _, rp := range g.members {
			if _, left := byID[rp.s.id]; !left {
				continue
			}
			delete(byID, rp.s.id)
			leaf := &pane{s: rp.s}
			if t.root == nil {
				t.root = leaf
				continue
			}
			t.root = &pane{dir: splitRight, a: t.root, b: leaf, ratio: 0.5}
			t.root.a.parent, leaf.parent = t.root, t.root
		}
		ps := t.panes()
		for _, s := range ps {
			s.tab = t
		}
		t.focus = ps[0]
		focus := ""
		if best != nil {
			focus = best.Focus
		}
		for _, s := range ps {
			if s.id == active {
				focus = active
			}
		}
		for _, s := range ps {
			if s.id == focus {
				t.focus = s
			}
		}
		if !t.isSplit() {
			t.group = ""
		}
		t.key = key()
		tabs = append(tabs, t)
	}
	slices.SortStableFunc(tabs, func(a, b *tab) int { return a.seq - b.seq })
	return tabs
}

// buildTree is the tree of m, of the sessions of byID, each taken from it
// as placed; the leaves of terminals the host no longer has (nor in
// byID) are left out, their siblings taking their room. nil where none is
// left.
func buildTree(m *nodeMeta, byID map[string]*session) *pane {
	if m == nil {
		return nil
	}
	if m.A == nil && m.B == nil {
		s, ok := byID[m.ID]
		if !ok || m.ID == "" {
			return nil
		}
		delete(byID, m.ID)
		return &pane{s: s}
	}
	a, b := buildTree(m.A, byID), buildTree(m.B, byID)
	switch {
	case a == nil:
		return b
	case b == nil:
		return a
	}
	n := &pane{dir: splitRight, a: a, b: b, ratio: 0.5}
	if m.Ratio > 0 && m.Ratio < 1 {
		n.ratio = m.Ratio
	}
	if m.Dir == "down" {
		n.dir = splitDown
	}
	a.parent, b.parent = n, n
	return n
}

// readMeta is a terminal's meta, as the host keeps it; zero for none or
// one that can't be read.
func readMeta(raw json.RawMessage) tabMeta {
	var m tabMeta
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &m)
	}
	return m
}
