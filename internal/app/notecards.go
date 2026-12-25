package app

// The notes window's cards (design.md 11.6, 11.7): Browse Notes (⌘P) and
// the actions menu (⌘K), drawn in the window over the note, which a
// press anywhere else closes; and the keys of the window, which act on
// them while they show.

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
	"gocast/internal/search"
	"gocast/internal/sysfmt"
	"gocast/locales"
)

// Browse Notes' measures (design.md 11.6), in DIPs.
const (
	browseWidth    = 440
	browseRowH     = 44
	browseNoneH    = 64
	browsePad      = 6
	notesBarHeight = 44
	notesMenuWidth = 280
)

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// TODO(mygo 1.0): ui.ListState is gone: List takes items, a key and a row function; selection is a *ui.Signal[K] or a *ui.Set[K]
// noteBrowse is Browse Notes' state.
type noteBrowse struct {
	open      bool
	query     string
	input     ui.Handle
	composing bool
	focus     bool // focus the field in the next frame
	rows      []browseRow
	found     []notes.Match // what the query found, rows laid out from it
	// searches counts the searches started: a search's results are shown
	// only while it is the last one started (design.md 11.6).
	searches uint64
	list     ui.ListState
	chosen   int
	scroll   bool // show the choice in the next frame
	// menuAt is the row a right-click opened the context menu of in this
	// frame, -1 for none: chosen once the list is built. act is what its
	// menu chose, run then too: deleting a note while the rows are built
	// would change them under the list.
	menuAt int
	act    func()
	// whens says when the notes listed changed, by note (a note changed
	// is another), as of whensDay: the system's formatter is slow for
	// rows built many times a frame.
	whens    map[*notes.Note]string
	whensDay string
}

// browseRow is a row of Browse Notes: a note found.
type browseRow struct {
	m      notes.Match
	pinned bool
	nth    int // its place among the notes pinned, 1 to 9, for its keys; else 0
}

// openBrowse opens Browse Notes, the note showing chosen (design.md
// 11.6); not in the empty state.
func (n *notesWindow) openBrowse() {
	if n.cur == nil {
		return // the empty state: ⌘P does nothing (design.md 11.8)
	}
	n.scan()
	b := &n.browse
	n.menu.open = false
	b.open, b.query, b.focus = true, "", true
	b.whens = nil // the system's language or clock may have changed
	b.refilter(n, false)
	b.chooseNote(n.curID())
	n.redraw()
}

// curID is the ID of the note showing, "" for a new one or none.
func (n *notesWindow) curID() string {
	if n.cur == nil {
		return ""
	}
	return n.cur.id
}

// closeBrowse closes Browse Notes, back to the note, the caret where it
// was.
func (n *notesWindow) closeBrowse() {
	if !n.browse.open {
		return
	}
	n.browse.open = false
	n.focusText = true
	n.redraw()
}

// closeCards closes both cards.
func (n *notesWindow) closeCards() {
	n.closeBrowse()
	n.menu.open = false
}

// refilter finds the notes again for the query, the choice then on the
// first if first, else on the note it was on (design.md 11.6). The query
// empty lists them all at once; else the search runs off the main
// thread, for typing never to wait for it, the rows as they were until
// it is done, and of the searches typing starts, only the last is shown.
func (b *noteBrowse) refilter(n *notesWindow, first bool) {
	if !b.open {
		return
	}
	b.searches++
	query, list := b.query, n.store.List()
	if strings.TrimSpace(query) == "" {
		b.show(n, notes.Search(list, query), first)
		return
	}
	at := b.searches
	sysNotesBackground(n, func() func() {
		found := notes.Search(list, query)
		return func() {
			if b.open && b.searches == at {
				b.show(n, found, first)
				n.redraw()
			}
		}
	})
}

// show shows the notes found, the choice on the first if first, else on
// the note it was on.
func (b *noteBrowse) show(n *notesWindow, found []notes.Match, first bool) {
	was := ""
	if !first {
		was = b.chosenID()
	}
	b.found = found
	b.rows = browseRows(n.store, found)
	b.chooseNote(was)
}

// regroup lays the notes found out again, as pinning moves them, without
// searching again: pinning changes no note's text.
func (b *noteBrowse) regroup(n *notesWindow) {
	if b.open {
		was := b.chosenID()
		b.rows = browseRows(n.store, b.found)
		b.chooseNote(was)
	}
}

// browseRows lays out the notes found in the order the store lists them,
// the pinned first, with no titles (design.md 11.6). Notes no longer there
// are left out.
func browseRows(s *notes.Store, matches []notes.Match) []browseRow {
	order := map[string]int{}
	for i, note := range s.List() {
		order[note.ID] = i
	}
	found := make([]notes.Match, 0, len(matches))
	for _, m := range matches {
		if _, ok := order[m.Note.ID]; ok {
			found = append(found, m)
		}
	}
	slices.SortStableFunc(found, func(a, b notes.Match) int { return order[a.Note.ID] - order[b.Note.ID] })
	pinned := s.PinnedIDs()
	rows := make([]browseRow, 0, len(found))
	for _, m := range found {
		r := browseRow{m: m}
		if k := slices.Index(pinned, m.Note.ID); k >= 0 {
			r.pinned = true
			if k < 9 {
				r.nth = k + 1
			}
		}
		rows = append(rows, r)
	}
	return rows
}

// chosenID is the note of the row chosen, "" for none.
func (b *noteBrowse) chosenID() string {
	if b.chosen >= 0 && b.chosen < len(b.rows) {
		return b.rows[b.chosen].m.Note.ID
	}
	return ""
}

// chooseNote chooses the row of the note id, else the first.
func (b *noteBrowse) chooseNote(id string) {
	at := min(0, len(b.rows)-1)
	for i, r := range b.rows {
		if id != "" && r.m.Note.ID == id {
			at = i
			break
		}
	}
	b.choose(at)
}

// choose chooses row i, and tells the list the app chose it: else, the
// rows changed under the choice's index, the list would keep the choice
// on the item it had, or on none, that note no longer found.
func (b *noteBrowse) choose(i int) {
	b.list.Selected = &b.chosen
	b.list.Choose(i)
	b.scroll = true
}

// move moves the choice by step rows, not wrapping.
func (b *noteBrowse) move(step int) {
	if len(b.rows) > 0 {
		b.choose(min(max(b.chosen+step, 0), len(b.rows)-1))
	}
}

// removed follows a note deleted, from the card or not: the choice on the
// row after it, or before it when it was the last (design.md 11.6).
func (b *noteBrowse) removed(n *notesWindow, id string) {
	if !b.open {
		return
	}
	was := b.chosenID()
	at := slices.IndexFunc(b.rows, func(r browseRow) bool { return r.m.Note.ID == id })
	b.found = slices.DeleteFunc(b.found, func(m notes.Match) bool { return m.Note.ID == id })
	b.rows = browseRows(n.store, b.found)
	if was == id && at >= 0 {
		b.choose(min(at, len(b.rows)-1))
	} else {
		b.chooseNote(was)
	}
	if len(b.rows) == 0 && b.query == "" {
		n.closeBrowse() // none left: the empty state
	}
}

// openChosen opens the note chosen, the card closed: Return, or a click
// on its row (design.md 11.6).
func (n *notesWindow) openChosen() {
	id := n.browse.chosenID()
	if id == "" {
		return
	}
	n.browse.open = false
	n.showNote(id)
	n.focusText = true
	n.redraw()
}

// browseKey takes the keys of Browse Notes' field before it: none while
// the input method composes (design.md 11.9).
func (n *notesWindow) browseKey(key ui.TextKey) bool {
	b := &n.browse
	if b.composing {
		return false
	}
	if q := key.Text(); q != b.query {
		bound := b.query
		b.query = q
		b.refilter(n, true)
		defer func() { b.query = bound }()
	}
	mods := key.Mods
	switch {
	case key.Key == ui.KeyEscape && mods == 0:
		n.closeBrowse()
	case key.Key == ui.KeyEnter && mods == 0:
		n.openChosen()
	case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl, key.Key == ui.KeyJ && mods == ui.Ctrl:
		b.move(1)
	case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl, key.Key == ui.KeyK && mods == ui.Ctrl:
		b.move(-1)
	case key.Key == ui.KeyC && mods == ui.Cmd|ui.Shift:
		n.command(key.Key, mods) // the field would take it for its ⌘C, copying nothing
	default:
		return false
	}
	return true
}

// removeChosen deletes the note chosen in Browse Notes.
func (n *notesWindow) removeChosen() {
	if id := n.browse.chosenID(); id != "" {
		n.remove(id)
	}
}

// --- The actions menu ---

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// noteMenu is the actions menu's state.
type noteMenu struct {
	open      bool
	query     string
	input     ui.Handle
	composing bool
	chosen    int
	shown     []int // the actions the query leaves, by index
}

// noteAction is a row of the actions menu.
type noteAction struct {
	icon, label string
	caps        []string
	danger, dim bool
	run         func()
}

// menuActions are the menu's rows (copy.md 16.5): in the empty state,
// New Note alone can be taken; a note with no text can't be pinned,
// copied or deleted.
func (n *notesWindow) menuActions() []noteAction {
	none := n.cur == nil
	empty := none || n.cur.text == ""
	pin, pinIcon := locales.NotesPin(), "pin"
	if !none && n.store.Pinned(n.cur.id) {
		pin, pinIcon = locales.NotesUnpin(), "pin.slash"
	}
	return []noteAction{
		{icon: "plus", label: locales.NotesNewItem(), caps: []string{"⌘", "N"}, run: n.newNote},
		{icon: "list.bullet.rectangle", label: locales.NotesBrowse(), caps: []string{"⌘", "P"}, dim: none, run: n.openBrowse},
		{icon: pinIcon, label: pin, caps: []string{"⇧", "⌘", "P"}, dim: empty, run: n.pinCurrent},
		{icon: "doc.on.doc", label: locales.NotesCopyMarkdown(), caps: []string{"⇧", "⌘", "C"}, dim: empty, run: n.copyMarkdown},
		{icon: "trash", label: locales.NotesDelete(), caps: []string{"⌃", "X"}, danger: true, dim: empty, run: n.removeCurrent},
	}
}

// toggleMenu opens the actions menu, or closes it.
func (n *notesWindow) toggleMenu() {
	m := &n.menu
	if m.open {
		n.closeMenu()
		return
	}
	n.browse.open = false
	m.open, m.query, m.chosen = true, "", 0
	n.filterMenu()
	m.input.Focus()
	n.redraw()
}

func (n *notesWindow) closeMenu() {
	n.menu.open = false
	n.focusText = true
	n.redraw()
}

// filterMenu leaves the actions the query finds; the first that can be
// taken is chosen.
func (n *notesWindow) filterMenu() {
	m := &n.menu
	as := n.menuActions()
	m.shown = m.shown[:0]
	for i, a := range as {
		if search.NewKey(a.label).Rank(m.query) >= 0 {
			m.shown = append(m.shown, i)
		}
	}
	m.chosen = max(0, min(m.chosen, len(m.shown)-1))
}

// runMenu takes the action of the row i, unless it can't be taken.
func (n *notesWindow) runMenu(i int) {
	m := &n.menu
	if i < 0 || i >= len(m.shown) {
		return
	}
	a := n.menuActions()[m.shown[i]]
	if a.dim {
		return
	}
	m.open = false
	n.focusText = true
	a.run()
	n.redraw()
}

// menuKey takes the keys of the menu's field before it.
func (n *notesWindow) menuKey(key ui.TextKey) bool {
	m := &n.menu
	if m.composing {
		return false
	}
	if q := key.Text(); q != m.query {
		bound := m.query
		m.query = q
		n.filterMenu()
		defer func() { m.query = bound }()
	}
	mods := key.Mods
	switch {
	case key.Key == ui.KeyEscape && mods == 0:
		n.closeMenu()
	case key.Key == ui.KeyEnter && mods == 0:
		n.runMenu(m.chosen)
	case key.Key == ui.KeyDown && mods == 0, key.Key == ui.KeyN && mods == ui.Ctrl:
		m.chosen = min(m.chosen+1, len(m.shown)-1)
	case key.Key == ui.KeyUp && mods == 0, key.Key == ui.KeyP && mods == ui.Ctrl:
		m.chosen = max(m.chosen-1, 0)
	case key.Key == ui.KeyC && mods == ui.Cmd|ui.Shift:
		n.command(key.Key, mods) // the field would take it for its ⌘C, copying nothing
	default:
		return false
	}
	return true
}

// --- The window's keys ---

// digitKeys are ⌘1 to ⌘9's keys.
var digitKeys = []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}

// windowKeys are the window's keys (design.md 11.9), whatever has the
// focus: the editor's onKey takes them first where it has it.
var windowKeys = []struct {
	mods ui.Modifiers
	key  ui.Key
}{
	{ui.Cmd, ui.KeyN}, {ui.Cmd, ui.KeyP}, {ui.Cmd, ui.KeyK}, {ui.Cmd | ui.Shift, ui.KeyP},
	{ui.Cmd | ui.Shift, ui.KeyC}, {ui.Ctrl, ui.KeyX}, {ui.Cmd, ui.KeyF}, {ui.Cmd, ui.KeyG},
	{ui.Cmd | ui.Shift, ui.KeyG}, {ui.Cmd, ui.KeyEqual}, {ui.Cmd | ui.Shift, ui.KeyEqual},
	{ui.Cmd, ui.KeyMinus}, {ui.Cmd, ui.Key0}, {ui.Cmd, ui.KeyW}, {ui.Cmd, ui.KeyQ},
	{ui.Cmd, ui.Key1}, {ui.Cmd, ui.Key2}, {ui.Cmd, ui.Key3}, {ui.Cmd, ui.Key4}, {ui.Cmd, ui.Key5},
	{ui.Cmd, ui.Key6}, {ui.Cmd, ui.Key7}, {ui.Cmd, ui.Key8}, {ui.Cmd, ui.Key9},
}

// command runs the window's key, on the card showing where it has one
// (design.md 11.6, 11.8, 11.9), and reports whether it took it.
func (n *notesWindow) command(key ui.Key, mods ui.Modifiers) bool {
	b := &n.browse
	empty := n.cur == nil // the empty state
	switch {
	case mods == ui.Cmd && key == ui.KeyN:
		n.closeCards()
		n.newNote()
	case mods == ui.Cmd && key == ui.KeyP:
		switch {
		case b.open:
			n.closeBrowse()
		case !empty:
			n.openBrowse()
		}
	case mods == ui.Cmd && key == ui.KeyK:
		n.toggleMenu()
	case mods == ui.Cmd|ui.Shift && key == ui.KeyP:
		if b.open {
			n.togglePin(b.chosenID())
		} else {
			n.pinCurrent()
		}
	case mods == ui.Cmd|ui.Shift && key == ui.KeyC:
		if b.open {
			n.copyNote(b.chosenID()) // the row chosen, as its menu (copy.md 16.4a)
		} else {
			n.copyMarkdown()
		}
	case mods == ui.Ctrl && key == ui.KeyX:
		if b.open {
			n.removeChosen()
		} else {
			n.removeCurrent()
		}
	case mods == ui.Cmd && key == ui.KeyF:
		if !b.open && !n.menu.open {
			n.openFind()
		}
	case mods == ui.Cmd && key == ui.KeyG, mods == ui.Cmd|ui.Shift && key == ui.KeyG:
		if !n.find.open {
			return false
		}
		n.stepFind(map[bool]int{true: -1, false: 1}[mods&ui.Shift != 0])
	case mods == ui.Cmd && key == ui.KeyEqual, mods == ui.Cmd|ui.Shift && key == ui.KeyEqual:
		n.zoom(1)
	case mods == ui.Cmd && key == ui.KeyMinus:
		n.zoom(-1)
	case mods == ui.Cmd && key == ui.Key0:
		n.zoom(0)
	case mods == ui.Cmd && (key == ui.KeyW || key == ui.KeyQ):
		n.hide() // ⌘Q too: Gocast stays (design.md 11.2)
	case mods == ui.Cmd && slices.Contains(digitKeys, key):
		n.openPinned(slices.Index(digitKeys, key) + 1)
	default:
		return false
	}
	n.redraw()
	return true
}

// escape is Esc's (design.md 11.2): it closes the card (the contents' too,
// 11.4a), else the find bar, else the window. While an input method
// composes in the page, the page keeps Esc: it never comes here.
func (n *notesWindow) escape() {
	switch {
	case n.toc.open:
		n.closeToc()
		n.redraw()
	case n.browse.open:
		n.closeBrowse()
	case n.menu.open:
		n.closeMenu()
	case n.find.open:
		n.closeFind()
	default:
		n.hide()
	}
}

// --- Drawing the cards ---

// browseCard draws Browse Notes (design.md 11.6) in a window w by h.
func (n *notesWindow) browseCard(k tokens, w, h float32) {
	c := ui.Current()
	b := &n.browse
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("browse")
	width := min(w-16, browseWidth)
	maxH := h - 56
	// TODO(mygo 1.0): .Left((w - width) / 2) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	card := popupMenu(k, 0.5, 0).Style(style.Top(notesBarHeight+4), style.Left((w-width)/2), style.Width(width), style.MaxHeight(maxH))
	card.Children(func() {
		menuField(k, func() {
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep b.query in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			f := ui.TextInputBase(&b.query).
				Placeholder(locales.NotesSearchPlaceholder()).
				OnTextKey(n.browseKey).Bind(&b.input).Style(style.Grow(1), style.FontSize(13)).
				Label(locales.NotesSearchPlaceholder())

			b.composing = f.Composing()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if f.Changed() {
				b.refilter(n, true)
			}
			if b.focus {
				b.focus = false
				b.input.Focus()
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(b.rows) == 0 {
			ui.Box().Style(style.Height(browseNoneH), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.NotesNoMatch()).Style(style.FontSize(13), style.TextColor(k.textOnGlass))
			})
			return
		}
		b.list.Selected = &b.chosen
		// The keys move it from the field, which keeps the focus: the
		// chosen row stays in Gocast's selection, never MyGo's gray.
		b.list.KeepAccent = true
		b.list.Key = func(i int) any { return b.rows[i].m.Note.ID }
		b.list.Label = func(i int) string { return n.browseLabel(b.rows[i]) }
		b.menuAt = -1
		// The rows' fills, once the list is built and the choice known: a
		// right-click may move it to a row after the one chosen before,
		// built already.
		var fills []func(chosen int)
		var list ui.Element
		ui.Themed(searchListTheme(k)).Style(style.Background(style.Transparent), style.Shrink(1)).Children(func() {
			// As high as its rows, up to the card's height less the field's
			// and the borders': a list sized by its content would build
			// every row, a thousand notes' each frame.
			listH := min(browseRowsHeight(len(b.rows)), maxH-menuFieldH-2)
			// The list never takes the focus from the field, pressed
			// on a row or between them.
			// TODO(mygo 1.0): ui.List takes the items and a key in 1.0, not a *ListState: ui.List(items, func(it T) K { … }, func(it T, r ui.ListRow) { … }); what ListState held are the list's methods (.Select, .SelectMany, .FollowEnd, .RowHeight…)
			// TODO(mygo 1.0): .Height(listH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Rows is not in 1.0: see docs/ui/migration.md
			list = ui.List(&b.list, len(b.rows)).Style(style.Padding(browsePad), style.Height(listH)).KeepFocus().
				Rows(func(r ui.ListRow) { fills = append(fills, n.browseRow(k, r)) })
		})
		if b.menuAt >= 0 {
			b.choose(b.menuAt) // right-clicked: chosen, not opened
			b.scroll = false
		}
		for _, fill := range fills {
			fill(b.chosen)
		}
		if b.scroll && b.chosen >= 0 {
			b.scroll = false
			b.list.ScrollIntoView(b.chosen)
		}
		// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
		if list.Changed() { // a click chose a row: the keys stay in the field
			b.input.Focus()
		}
		list.OnSubmit(func() {
			n.openChosen()
		})
		if act := b.act; act != nil {
			b.act = nil
			act()
			if b.open {
				b.input.Focus() // the menu closed: back to the field
			}
			n.redraw()
		}
	})
}

// browseRowsHeight is the height of n rows, padded as the list pads them.
func browseRowsHeight(n int) float32 {
	return float32(2*browsePad + n*browseRowH)
}

// browseRow draws a row of Browse Notes: a note's title, its pin before
// it when pinned, over when it changed (or the line found), its keys at
// the right (design.md 11.6). A click opens it; a right-click chooses it
// and opens its menu (11.6, copy.md 16.4a). fill gives it its fill, once
// the choice is known.
func (n *notesWindow) browseRow(k tokens, lr ui.ListRow) (fill func(chosen int)) {
	b := &n.browse
	i := lr.Index
	r := b.rows[i]
	note := r.m.Note
	title, titleColor := note.Title(), k.text
	if title == "" {
		title, titleColor = locales.NotesUntitled(), k.textOnGlass
	}
	when := n.noteWhen(note)
	sub := when
	if r.m.Snippet != "" {
		sub = r.m.Snippet
	}
	row := ui.Row().Style(style.Height(browseRowH), style.NoShrink(true), style.Padding(0, 6, 0, 8), style.Gap(8), style.Align(style.Center), style.Radius(8)).Label(n.browseLabel(r))
	hovered, pressed := lr.Hovered(), lr.Pressed()
	fill = func(chosen int) { // chosen or pressed, else hovered (design.md 11.6)
		switch {
		case i == chosen || pressed:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(k.selection)
		case hovered:
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			row.Background(k.hover)
		}
	}
	// TODO(mygo 1.0): RowClicked() is gone: use the collection's OnActivate or a row's OnClick
	if row.RowClicked() {
		b.act = func() {
			b.choose(i)
			n.openChosen()
			n.hold() // a double click's second click, not the page's
		}
	}
	row.ContextMenu(n.rowMenu(i, note.ID))
	row.Children(func() {
		ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
			ui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
				if r.pinned { // its label says Pinned already (copy.md 16.4b)
					pinGlyph(k.textOnGlass).AccessHidden(true)
				}
				// TODO(mygo 1.0): .TextColor(titleColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(title).Style(style.FontSize(13), style.TextColor(titleColor), style.SingleLine(true), style.Shrink(1))
			})
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(sub).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.SingleLine(true))
		})
		// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		switch {
		case r.m.Snippet != "":
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(when).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.SingleLine(true), style.NoShrink(true))
		case r.nth > 0 && b.query == "":
			ui.Row().Style(style.NoShrink(true)).AccessHidden(true).Children(func() { // design.md 11.10
				keycaps(k, []string{"⌘", strconv.Itoa(r.nth)}, 12)
			})
		}
	})
	return fill
}

// rowMenu is the context menu of row i, the note id's (copy.md 16.4a):
// Pin or Unpin, Copy as Markdown, then Delete Note, the keys the same as
// the actions menu's. Opening it chooses the row; what it chose runs once
// the list is built, the card staying.
func (n *notesWindow) rowMenu(i int, id string) func(m *ui.Menu) {
	b := &n.browse
	return func(m *ui.Menu) {
		b.menuAt = i
		pin := locales.NotesPin()
		if n.store.Pinned(id) {
			pin = locales.NotesUnpin()
		}
		// TODO(mygo 1.0): this handler changes b.act, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(pin).ID("pin").Shortcut(ui.Cmd|ui.Shift, ui.KeyP).OnClick(func() {
			b.act = func() { n.togglePin(id) }
		})
		m.Item(locales.NotesCopyMarkdown()).ID("copy").Shortcut(ui.Cmd|ui.Shift, ui.KeyC).OnClick(func() {
			b.act = func() { n.copyNote(id) }
		})
		m.Separator()
		m.Item(locales.NotesDelete()).ID("delete").Shortcut(ui.Ctrl, ui.KeyX).OnClick(func() {
			b.act = func() { n.remove(id) }
		})
	}
}

// noteWhen says when note changed, as Browse Notes lists it: "Today
// at 14:05".
func (n *notesWindow) noteWhen(note *notes.Note) string {
	b := &n.browse
	now := n.now()
	if day := now.Format(time.DateOnly); b.whens == nil || day != b.whensDay {
		b.whens, b.whensDay = map[*notes.Note]string{}, day
	}
	when, ok := b.whens[note]
	if !ok {
		when = sysfmt.Date(note.Modified, now, sysLocale())
		b.whens[note] = when
	}
	return when
}

// browseLabel is what assistive technology reads of a row (copy.md 16.9):
// "Groceries, Pinned, Today 14:05".
func (n *notesWindow) browseLabel(r browseRow) string {
	title := r.m.Note.Title()
	if title == "" {
		title = locales.NotesUntitled()
	}
	when := n.noteWhen(r.m.Note)
	if r.pinned {
		return locales.NotesRowLabelPinned(title, when)
	}
	return locales.NotesRowLabel(title, when)
}

// menuCard draws the actions menu (design.md 11.7): 280 wide, at the top
// right, under the top bar.
func (n *notesWindow) menuCard(k tokens) {
	c := ui.Current()
	m := &n.menu
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("notesMenu")
	as := n.menuActions()
	popupMenu(k, 1, 0).Style(style.Top(notesBarHeight+4), style.Right(8), style.Width(notesMenuWidth)).Children(func() {
		menuField(k, func() {
			// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep m.query in a *ui.Signal and pass it
			// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
			f := ui.TextInputBase(&m.query).
				Placeholder(locales.ActionsPlaceholder()).
				OnTextKey(n.menuKey).Bind(&m.input).Style(style.Grow(1), style.FontSize(13)).
				Label(locales.ActionsPlaceholder())

			m.composing = f.Composing()
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			if f.Changed() {
				n.filterMenu()
			}
		})
		menuItems(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if len(m.shown) == 0 {
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(locales.ActionsNoMatch()).Style(style.FontSize(13), style.TextColor(k.textOnGlass), style.Padding(8))
			}
			for i, ai := range m.shown {
				a := as[ai]
				if a.danger && i > 0 {
					menuSeparator(k) // the one row that takes the note away, apart
				}
				idx := i
				noteMenuRow(k, a, i == m.chosen, func() { n.runMenu(idx) })
			}
		})
	})
}

// noteMenuRow is menuRowDim, its icon and name in danger for Delete
// Note (design.md 11.7).
func noteMenuRow(k tokens, a noteAction, chosen bool, act func()) {
	c := ui.Current()
	if !a.danger {
		menuRowDim(k, a.icon, a.label, "", a.caps, chosen, a.dim, act)
		return
	}
	bg := style.Transparent
	if chosen {
		bg = k.selection
	}
	text, secondary := k.danger, k.textOnGlass
	if a.dim {
		text, secondary = text.Alpha(0.4), secondary.Alpha(0.4)
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(a.label)
	r := ui.Row().Style(style.Height(menuRowHeight), style.Padding(0, menuRowPadR, 0, menuRowPad), style.Radius(8), style.Gap(8), style.Align(style.Center), style.Background(bg)).
		Role(ui.RoleMenuItem).Label(a.label)
	if a.dim {
		r.AccessDisabled(true)
	} else {
		r.OnClick(act)
	}
	r.Children(func() {
		sfsymbols.Symbol(a.icon).Size(16).Color(text)
		// TODO(mygo 1.0): .TextColor(text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(a.label).Style(style.FontSize(13), style.TextColor(text), style.SingleLine(true), style.Shrink(1), style.Grow(1), style.Margin(0, menuNameGap-8, 0, 0))
		keycapsColored(k, a.caps, 12, secondary)
	})
}
