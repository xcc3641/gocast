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
	// group is the key its panes share in the host's meta (tabMeta.Tab),
	// made as it first splits; seq orders the tabs as they come back; rev
	// counts the changes of its tree, the latest of its panes' winning.
	group string
	seq   int
	rev   int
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

// title is what the tab bar calls the tab: its pane focused's title.
func (t *tab) title() string { return t.focus.title() }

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
// splitGap between them, as the view lays them out (termPanel.paneTree).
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
		t := &tab{group: g.name}
		for _, rp := range g.members {
			byID[rp.s.id] = rp.s
			if sm := rp.m.Split; sm != nil && sm.Root != nil && (best == nil || sm.Rev > best.Rev) {
				best = sm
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
