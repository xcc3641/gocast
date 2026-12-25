package app

// Find (design.md 11.4): the find bar is Gocast's; the page finds what it
// looks for in the note, shows the matches and scrolls to the one shown
// (notesweb/src/find.ts), and says how many it found.

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// noteFind is the find bar's state.
type noteFind struct {
	open  bool
	query *ui.Signal[string]
	match int // the match shown
	// count is how often the page found query, once it said (counted).
	count   int
	counted bool
	input   ui.Element
	field   *ui.TextInputElement // input's, nil until the bar shows
	focus   bool                 // focus the field once the bar shows (settle)
	// sent is what the page was told last, nil for nothing since the bar
	// opened or another note showed.
	sent *pageFind
}

func newNoteFind() noteFind { return noteFind{query: ui.NewSignal("")} }

// typedFind follows the user changing the query.
func (n *notesWindow) typedFind() {
	n.find.match = 0
	n.findAll()
	n.redraw()
}

// openFind shows the find bar, its field focused, the selection to find
// when there is one on a line.
func (n *notesWindow) openFind() {
	if n.cur == nil {
		return
	}
	f := &n.find
	if s := n.selected; s != "" && !strings.ContainsAny(s, "\r\n") {
		f.query.Set(s)
		f.match = 0
	}
	f.open, f.focus = true, true
	f.sent = nil // find again
	n.redraw()
}

// closeFind closes the find bar, the match shown selected, the caret in
// the text (design.md 11.4).
func (n *notesWindow) closeFind() {
	f := &n.find
	if !f.open {
		return
	}
	if d := n.cur; d != nil {
		if f.counted && f.count > 0 {
			n.tellFind(pageFind{Key: d.key, Query: f.query.Peek(), Current: f.match, Select: true})
		} else {
			n.tellFind(pageFind{Key: d.key}) // the marks go
		}
	}
	f.open, f.count, f.counted = false, 0, false
	n.focusText = true
	n.redraw()
}

// clearFind closes the find bar as the window hides: the highlights go,
// the selection stays.
func (n *notesWindow) clearFind() {
	f := &n.find
	if f.open && n.cur != nil {
		n.tellFind(pageFind{Key: n.cur.key})
	}
	f.open, f.count, f.counted = false, 0, false
}

// findAll tells the page what to find as the query or the note change.
func (n *notesWindow) findAll() {
	f := &n.find
	if !f.open || n.cur == nil {
		return
	}
	if s := f.sent; s != nil && s.Key == n.cur.key && s.Query == f.query.Peek() {
		return
	}
	f.counted = false
	n.tellFind(pageFind{Key: n.cur.key, Query: f.query.Peek(), Current: f.match, Scroll: true})
}

func (n *notesWindow) tellFind(p pageFind) {
	n.find.sent = &p
	toPage(n, notesFindEvent, p)
}

// stepFind shows the next match (step 1) or the one before (-1),
// wrapping, scrolled to.
func (n *notesWindow) stepFind(step int) {
	f := &n.find
	n.findAll()
	if n.cur == nil || !f.counted || f.count == 0 {
		return
	}
	f.match = (f.match + step + f.count) % f.count
	n.tellFind(pageFind{Key: n.cur.key, Query: f.query.Peek(), Current: f.match, Scroll: true})
	n.redraw()
}
