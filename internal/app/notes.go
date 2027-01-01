package app

// The notes window (design.md 11): a floating window, one note at a time,
// styled as it is written, saved as it pauses. notes.go is its state: the
// notes, which shows, saving them, showing and hiding the window; the
// view is in noteview.go, the editing area (a web page) in notepage.go,
// find in notefind.go, the contents in notetoc.go, the cards (Browse
// Notes, Cmd-K) in notecards.go.

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
	"gocast/internal/settings"
	"gocast/locales"
)

// The window's measures (design.md 11.2), in DIPs.
const (
	notesWidth, notesHeight       = 560, 440
	notesMinWidth, notesMinHeight = 360, 240
	notesTopShare                 = 0.20 // the top's place down the work area, as the search panel's
	// notesSaveDelay is how long after the last edit a note is written
	// (notes brief: about 300 ms).
	notesSaveDelay = 300 * time.Millisecond
	// pageWait is how long the window waits for its page before it shows
	// without: what is typed into a window with no page goes nowhere. Long,
	// for a page that never comes: a slow Mac takes over 3 s as Gocast opens.
	pageWait = 10 * time.Second
	// notesAgainDelay is how long after the page kept its own text the
	// folder is read again.
	notesAgainDelay = time.Second
	// offerWait is how long the page has to answer a text offered
	// (offerText): an error in it, or a message lost, holds up nothing for
	// good.
	offerWait = 5 * time.Second
	// unansweredMost is how many offers in a row the page may leave
	// unanswered before it is asked no more.
	unansweredMost = 20
	// putDelay is how long the notes the sync writes gather before the list
	// is read again: the first time they may be thousands.
	putDelay = 200 * time.Millisecond
	// defaultDoubleClick is a double click's time where the system does
	// not say (tests): the Mac's default.
	defaultDoubleClick = 500 * time.Millisecond
)

// What the window opens to (design.md 11.1): the note shown last, a new
// note, or Browse Notes over the note shown last.
type notesOpen int

const (
	notesShow notesOpen = iota
	notesNew
	notesBrowse
)

var (
	// sysTrash moves a note to the system's Trash, whence Finder's Put
	// Back brings it back (copy.md 16.6). Tests move it to a folder of
	// theirs.
	sysTrash = func(path string) error { return mygo.Shell.TrashItem(path) }
	// sysConfirmQuitUnsaved asks before Gocast quits with a note not
	// saved (copy.md 16.7): the system's alert, Cancel the default; true
	// quits.
	sysConfirmQuitUnsaved = func() bool {
		mygo.App.Focus()
		r, err := mygo.Dialog.Message(mygo.MessageOptions{
			Message:            locales.NotesQuitTitle(),
			Detail:             locales.NotesQuitDetail(),
			Buttons:            []string{locales.NotesQuitAnyway(), locales.Cancel()},
			DefaultButton:      1,
			CancelButton:       1,
			DestructiveButtons: []int{0},
		})
		return err == nil && r.Button == 0
	}
	// notesRead reads a note's file.
	notesRead = func(path string) (string, error) {
		data, err := os.ReadFile(path)
		return string(data), err
	}
	// sysNotesKey reports whether the notes window has the keyboard.
	sysNotesKey = func(n *notesWindow) bool { return n.win != nil && n.win.IsFocused() }
	// sysNotesBackground runs work off the main thread, then what it
	// returns on it, in the notes window's frame: the writing of a note.
	// Tests run both at once.
	sysNotesBackground = func(n *notesWindow, work func() func()) {
		go func() {
			done := work()
			n.post(done)
		}()
	}
)

// noteDoc is a note as the window edits it: its Markdown, as its file has
// it, byte for byte (design.md 11.13). The page edits it, and keeps its
// undo, selection and scroll while another shows, by its key.
type noteDoc struct {
	// id is its file's name, "" for a new note not written yet: one with
	// no text is never written (design.md 11.1).
	id string
	// key is the note's on the page, for this run.
	key  int
	text string
	// ver counts the changes of text, from 1 as read; seq is the last
	// the page sent of it (NotesPage.Edited).
	ver uint64
	seq int
	// base counts the texts Gocast gave the page, from 1 as read: one
	// more as the file is read again. The page's edits are of one; those
	// of another, made before it was shown the new text, are dropped.
	base uint64
	// saved is the version written last (or read); writing the version
	// being written, failed the write that failed.
	saved, writing uint64
	failed         bool
	// edited is when the page last changed it.
	edited time.Time
	// again: edited while being written, to write again once written.
	again bool
	// stamp is when its file changed as last read or written: another
	// time, it changed outside this window, and is read again.
	stamp time.Time
	// offer is a text the page was offered in place of this one, nil for
	// none: it takes it if it has nothing of its own (offerText).
	offer *textOffer
	// unanswered are the offers given up (offerWait): the page may have
	// taken one all the same, and says so late. offered is the last one's
	// base.
	unanswered []*textOffer
	offered    uint64
	// gone: deleted on another device and off the window, but kept until
	// the window hides: an edit on its way brings it back (pageEdited).
	gone bool
	// file is the text its file had as last read or written, if onDisk: a
	// file with another was changed elsewhere, and is not written over
	// (write). Guarded by writeMu.
	file   string
	onDisk bool
	// disk is the version written last, or removed (its file gone): an
	// older one is not written after it. Guarded by writeMu.
	disk uint64
}

// dirty reports whether the note has text not written.
func (d *noteDoc) dirty() bool {
	return d.ver != d.saved && !(d.id == "" && d.text == "")
}

// notesWindow is the notes window.
type notesWindow struct {
	model // the view follows the fields by it (redraw)
	g     *gocast
	win   *mygo.Window // nil in tests
	store *notes.Store
	docs  map[string]*noteDoc // the notes opened in this run, by ID
	// byKey are those and the new notes, by their key on the page; keys
	// the last key given.
	byKey map[int]*noteDoc
	keys  int
	// cur is the note showing, nil for the empty state (no notes, the
	// last deleted: design.md 11.8).
	cur *noteDoc

	shown bool
	// ctx is the view's (the clipboard, links), nil until it is made.
	ctx *ui.Context
	now func() time.Time
	// after runs fn after d on the main thread, unless stopped: the
	// timers of the save and the notice. Tests hold them.
	after func(d time.Duration, fn func()) (stop func())
	// saveStop stops the save waiting.
	saveStop func()

	// web is the editing area's web view (notepage.go), nil in tests;
	// pageLoaded once its page said it is ready. styled is the look it
	// was told last; sent, set by tests, sees every event it is sent.
	web        *mygo.WebView
	testPage   ui.NativeWebView // stands for web in tests, which have none
	pageLoaded bool
	styled     pageStyle
	sent       func(name string, payload any)
	// showSoon, not nil, stops the wait of the window, to show once its page
	// is there; waited: that took too long, and it shows without.
	showSoon  func()
	waited    bool
	focusText bool // focus the editor once the state is shown (settle)
	// held keeps the cards' backdrop a double click's time after a click
	// opened a note from Browse Notes, unheld stopping it: the click after
	// it, the second of a double click, is not the page's (design.md
	// 11.6). doubleClick is the system's time for one.
	held        bool
	unhold      func()
	doubleClick time.Duration
	design      noteLook
	scrolled    bool    // the text is scrolled: the top bar's hairline shows
	selected    string  // the text selected, on one line, as the page said
	toc         noteToc // the contents at the top right
	// pointerX and pointerY are where the pointer moved last in the
	// window.
	pointerX, pointerY float32
	// within counts the changes under way that redraw together (together).
	within int
	// The note and its version the view saw last: a change is an edit.
	seenDoc *noteDoc
	seenVer uint64

	// writeMu orders the writes of the notes' files, on the main thread
	// and off it, and their removals (notesWindow.write).
	writeMu sync.Mutex
	// deleted, if set, is told of a note deleted here (the sync).
	deleted func(id string)
	// appends are the lines waiting to go into notes the page has
	// (appendNote).
	appends []*noteAppend
	// rescanStop stops the scan waiting (rescanSoon).
	rescanStop func()
	putWaits   bool // a scan waits for what the sync writes (putSoon)

	find    noteFind
	browse  noteBrowse
	menu    noteMenu
	notice  *notice // at the bottom left, nil for none
	noticeN int
	stopN   func()
	say     string // read out once the state is shown (settle)

	stop noteStop   // the sync stopped (notestop.go)
	kept noteCopies // notes edited on two devices (notecopies.go)

	// hasKeys is whether the keyboard goes to the window. MyGo tells a view
	// that a panel is active (ui.Context.WindowActive) always.
	hasKeys *ui.Signal[bool]
}

func newNotesWindow(g *gocast) *notesWindow {
	n := newNotesState(g, filepath.Join(g.dir, "Notes"))
	n.after = func(d time.Duration, fn func()) func() {
		t := time.AfterFunc(d, func() { n.post(fn) })
		return func() { t.Stop() }
	}
	n.win = mygo.NewWindow(mygo.WindowOptions{
		Title:        locales.NotesItem(),
		Panel:        true, // over every app, on every Space, as the floating terminal
		Hidden:       true,
		Frameless:    true,
		Transparent:  true,
		Vibrancy:     mygo.VibrancyGlass,
		CornerRadius: panelRadius,
		Width:        notesWidth,
		Height:       notesHeight,
		MinWidth:     notesMinWidth,
		MinHeight:    notesMinHeight,
		Content:      ui.View(n.view),
	})
	// The page loads now, to be painted as the window first shows.
	n.newNotesPage()
	n.redraw()
	// Closing hides it, as Esc and Cmd-W do; it stays as Gocast goes
	// elsewhere (design.md 11.2).
	n.win.OnClose(func(e *mygo.CloseEvent) {
		if !g.quitting {
			e.PreventDefault()
			n.hide()
		}
	})
	n.doubleClick = doubleClickInterval()
	n.win.OnFocus(func() { n.post(func() { n.hasKeys.Set(n.win.IsFocused()) }) })
	n.win.OnBlur(func() {
		n.post(func() { n.blurred(n.win.IsFocused()) })
	})
	mygo.App.OnBeforeQuit(n.quitting)
	return n
}

// newNotesState is the notes window's state over the notes in dir,
// without its window: newNotesWindow's, and the tests'.
func newNotesState(g *gocast, dir string) *notesWindow {
	n := &notesWindow{g: g, docs: map[string]*noteDoc{}, byKey: map[int]*noteDoc{}, now: time.Now, doubleClick: defaultDoubleClick,
		hasKeys: ui.NewSignal(true), find: newNoteFind(), browse: newNoteBrowse(), menu: newNoteMenu()}
	n.store = notes.Open(dir)
	n.store.Trash = func(path string) error { return sysTrash(path) }
	n.after = func(time.Duration, func()) func() { return func() {} }
	return n
}

// post runs fn on the main thread, the view following what it changed.
func (n *notesWindow) post(fn func()) {
	if n.win != nil {
		n.win.Update(func() { n.together(fn) })
		return
	}
	n.together(fn)
}

// blurred closes the cards and the contents as the window loses the
// focus to another app or window, as a menu closes (design.md 11.6,
// 11.7), the caret back in the text for the window's return; focused
// says the window has the focus again already.
func (n *notesWindow) blurred(focused bool) {
	n.hasKeys.Set(focused)
	if focused || !n.browse.open && !n.menu.open && !n.toc.open {
		return
	}
	n.closeToc()
	n.closeCardsBack()
}

// hold keeps the cards' backdrop for a double click's time (held).
func (n *notesWindow) hold() {
	if n.unhold != nil {
		n.unhold()
	}
	n.held = true
	n.unhold = n.after(n.doubleClick, func() {
		n.held, n.unhold = false, nil
		n.redraw()
	})
}

// redraw has the view follow the state changed, on the main thread.
func (n *notesWindow) redraw() {
	if n.within == 0 {
		n.changed()
	}
}

// together runs fn, whose changes the view follows once, all of them made:
// what fn does on the way (a note shown, then Browse Notes opened over it)
// neither shows nor takes the focus.
func (n *notesWindow) together(fn func()) {
	n.within++
	fn()
	n.within--
	n.redraw()
}

// --- Showing ---

// open shows the window as the search panel's rows and the hotkeys do
// (design.md 11.1): the note shown last, a new note, or Browse Notes.
func (n *notesWindow) open(how notesOpen) {
	if n == nil {
		return
	}
	n.together(func() { n.openTo(how) })
}

func (n *notesWindow) openTo(how notesOpen) {
	n.scan()
	switch how {
	case notesNew:
		n.newNote()
	case notesBrowse:
		if n.cur == nil {
			n.showLast()
		}
	default:
		if n.cur == nil || !n.shown {
			n.showLast()
		}
	}
	n.show()
	if how == notesBrowse {
		n.openBrowse()
	} else {
		n.closeCards()
	}
}

// hotkey is what a notes' hotkey does: Notes shows the window, or hides
// it in front; Search Notes too, Browse Notes open (design.md 11.1).
func (n *notesWindow) hotkey(item string) {
	if n == nil {
		return
	}
	front := n.shown && (n.win == nil || n.win.IsFocused())
	switch item {
	case settings.NoteOpen:
		if front {
			n.hide()
			return
		}
		n.open(notesShow)
	case settings.NoteNew:
		n.open(notesNew)
	case settings.NoteSearch:
		if front && n.browse.open {
			n.hide()
			return
		}
		n.open(notesBrowse)
	}
}

// show orders the window in at once (no animation, design.md 11.2), Gocast
// in front, the focus in the text; as Gocast opens, once its page is there.
func (n *notesWindow) show() {
	n.focusText = true
	if n.shown {
		if n.win != nil {
			n.win.Focus()
		}
		n.redraw()
		return
	}
	if n.loading() && !n.waited {
		if n.showSoon == nil {
			n.showSoon = n.after(pageWait, func() { n.waited = true; n.showWaiting() })
		}
		return
	}
	n.shown = true
	if n.win == nil {
		return
	}
	n.win.SetBounds(n.frame())
	n.hasKeys.Set(true) // it takes them, and is drawn before it says so
	n.win.Show()
	n.win.Focus()
	n.redraw()
	drawNow(n.win)
}

// loading reports whether the editing area's page is not there yet, as in
// the first moments after Gocast opened.
func (n *notesWindow) loading() bool {
	return (n.web != nil || n.testPage != nil) && !n.pageLoaded
}

// showWaiting shows the window if it was to show and waited for its page.
func (n *notesWindow) showWaiting() {
	if n.showSoon != nil {
		n.showSoon()
		n.showSoon = nil
		n.show()
	}
}

// hide hides the window, the note written first, the cards closed: the
// keyboard goes back to the app before (design.md 11.2).
func (n *notesWindow) hide() {
	if n.showSoon != nil {
		n.showSoon()
		n.showSoon = nil
	}
	if !n.shown {
		return
	}
	n.together(func() {
		n.leave()
		n.closeCards()
		n.clearFind()
		n.shown = false
		for _, d := range n.byKey {
			if d.gone {
				n.drop(d)
			}
		}
		n.dropKept()
	})
	if n.win == nil {
		return
	}
	n.keepFrame()
	n.win.Hide()
}

// keepFrame keeps where the window is and its size, for it to show
// there again, also after Gocast quits (design.md 11.2).
func (n *notesWindow) keepFrame() {
	b := n.win.Bounds()
	n.g.settings.NotesFrame = &settings.Frame{X: b.X, Y: b.Y, Width: b.Width, Height: b.Height}
	n.g.saveSettings()
}

// frame is where the window shows: where the user left it, else on the
// display with the pointer, centered, its top a fifth down the work area
// (design.md 11.2); back there, at its size, when what it was left on is
// gone, and no larger than the work area.
func (n *notesWindow) frame() mygo.Rectangle {
	wa := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).WorkArea
	var areas []mygo.Rectangle
	for _, d := range mygo.Screen.Displays() {
		areas = append(areas, d.WorkArea)
	}
	return notesFrame(n.g.settings.NotesFrame, wa, areas)
}

// notesFrame is frame's: saved is where the window was left, nil for
// never; wa the work area of the display with the pointer, areas those
// of all.
func notesFrame(saved *settings.Frame, wa mygo.Rectangle, areas []mygo.Rectangle) mygo.Rectangle {
	w, h := notesWidth, notesHeight
	if saved != nil && saved.Width > 0 && saved.Height > 0 {
		w, h = max(saved.Width, notesMinWidth), max(saved.Height, notesMinHeight)
		r := mygo.Rectangle{X: saved.X, Y: saved.Y, Width: w, Height: h}
		for _, a := range areas {
			if overlaps(r, a) {
				return fitIn(r, a)
			}
		}
	}
	r := fitIn(mygo.Rectangle{X: wa.X, Y: wa.Y, Width: min(w, wa.Width), Height: min(h, wa.Height)}, wa)
	r.X = wa.X + (wa.Width-r.Width)/2
	r.Y = wa.Y + int(float64(wa.Height)*notesTopShare)
	if r.Y+r.Height > wa.Y+wa.Height {
		r.Y = wa.Y + wa.Height - r.Height
	}
	return r
}

// overlaps reports whether a and b share any of their area.
func overlaps(a, b mygo.Rectangle) bool {
	return a.X < b.X+b.Width && b.X < a.X+a.Width && a.Y < b.Y+b.Height && b.Y < a.Y+a.Height
}

// fitIn shrinks r to the area a, and moves it into it.
func fitIn(r, a mygo.Rectangle) mygo.Rectangle {
	r.Width, r.Height = min(r.Width, a.Width), min(r.Height, a.Height)
	r.X = min(max(r.X, a.X), a.X+a.Width-r.Width)
	r.Y = min(max(r.Y, a.Y), a.Y+a.Height-r.Height)
	return r
}

// --- The notes ---

// scan reads the folder again, as the window opens and as the folder
// changes: notes put back from the Trash, changed or removed outside
// this window. It reports whether the list changed.
func (n *notesWindow) scan() bool {
	changed, err := n.store.Scan()
	if err != nil {
		log.Printf("notes: %v", err)
	}
	for id, d := range n.docs {
		note := n.store.Note(id)
		switch {
		case d.dirty() || d.writing != 0:
			// Its text here is the newer: the write looks at the file.
		case note == nil && d != n.cur:
			n.drop(d) // gone: opened again from its file, if it comes back
		case note != nil && (!note.Modified.Equal(d.stamp) || note.Sum != notes.Sum([]byte(d.file))):
			n.reload(d, note)
		}
	}
	return changed
}

// rescan follows the folder changed while the window may show: the note
// showing and Browse Notes too.
func (n *notesWindow) rescan() {
	if n.scan() {
		n.browse.refilter(n, false)
	}
	n.redraw()
}

// rescanSoon scans again in a while: the page would not take a text, an
// input method composing.
func (n *notesWindow) rescanSoon() {
	if n.rescanStop != nil {
		n.rescanStop()
	}
	n.rescanStop = n.after(notesAgainDelay, func() {
		n.rescanStop = nil
		n.rescan()
	})
}

// putSoon scans again once for all the sync writes in a moment.
func (n *notesWindow) putSoon() {
	if n.putWaits {
		return
	}
	n.putWaits = true
	n.after(putDelay, func() {
		n.putWaits = false
		n.rescan()
	})
}

// reload reads the file of the note d again, changed outside this window,
// and shows its text in place of the old, which has nothing unsaved here;
// if the page has (typed just now, or being composed), it stays, and the
// next save keeps both.
func (n *notesWindow) reload(d *noteDoc, note *notes.Note) {
	if d.offer != nil {
		return
	}
	md, err := notesRead(n.store.Path(d.id))
	if err != nil {
		return // gone meanwhile: the next scan sees
	}
	adopt := func() {
		n.writeMu.Lock()
		d.file, d.onDisk = md, true
		n.writeMu.Unlock()
		d.saved, d.stamp = d.ver, note.Modified
	}
	if md == d.text {
		adopt()
		return
	}
	n.offerText(d, md, func(taken bool) {
		if taken {
			adopt()
		} else {
			n.rescanSoon()
		}
	})
}

// textOffer is a text offered to the page for a note, which would be of
// base; answered says whether it took it.
type textOffer struct {
	base     uint64
	text     string
	answered func(taken bool)
	stop     func() // the timer of offerWait
}

// offerText puts text in place of the note d's, unless the page has more
// of the old one than Gocast knows: an edit on its way, or what an input
// method composes. The page says (pageTook), and answered is told, on the
// main thread, d.text the text by then if it took it. Without a page to
// ask, it is taken at once. One it doesn't answer in offerWait it has not
// taken; should it say later that it did, d.text is the text from then on,
// and answered is told again.
func (n *notesWindow) offerText(d *noteDoc, text string, answered func(taken bool)) {
	// A base of its own for each: which one the page speaks of is known.
	d.offered = max(d.offered, d.base) + 1
	o := &textOffer{base: d.offered, text: text, answered: answered, stop: func() {}}
	if n.pageLoaded && len(d.unanswered) >= unansweredMost {
		answered(false)
		return
	}
	if d.offer != nil {
		d.unanswered = append(d.unanswered, d.offer)
		n.refused(d)
	}
	d.offer = o
	if !n.pageLoaded {
		n.took(d, o)
		if d == n.cur {
			n.showOnPage()
		}
		return
	}
	o.stop = n.after(offerWait, func() {
		if d.offer == o {
			log.Printf("notes: the page does not answer")
			d.unanswered = append(d.unanswered, o)
			n.refused(d)
			n.redraw()
		}
	})
	toPage(n, notesOfferEvent, pageOffer{Key: d.key, Seq: d.seq, Base: o.base, Text: text})
}

// offerOf is the text offered of base that the page may have taken, nil for
// none.
func (d *noteDoc) offerOf(base uint64) *textOffer {
	if d.offer != nil && d.offer.base == base {
		return d.offer
	}
	for _, o := range d.unanswered {
		if o.base == base {
			return o
		}
	}
	return nil
}

// took follows the page taking the text o offered for the note d.
func (n *notesWindow) took(d *noteDoc, o *textOffer) {
	if o.stop(); d.offer == o {
		d.offer = nil
	}
	// Those before it are answered as well, or were.
	d.unanswered = slices.DeleteFunc(d.unanswered, func(u *textOffer) bool { return u.base <= o.base })
	d.base = o.base
	if d.text != o.text {
		d.text = o.text
		d.ver++
	}
	o.answered(true)
}

// refused follows the page keeping its own text of the note d.
func (n *notesWindow) refused(d *noteDoc) {
	o := d.offer
	d.offer = nil
	o.stop()
	o.answered(false)
}

// newDoc is a note to edit, of the file id ("" for a new note) with
// text.
func (n *notesWindow) newDoc(id, text string) *noteDoc {
	n.keys++
	d := &noteDoc{id: id, key: n.keys, text: text, ver: 1, saved: 1, base: 1, file: text, onDisk: id != ""}
	n.byKey[d.key] = d
	return d
}

// drop forgets a note opened, its file gone: the page too.
func (n *notesWindow) drop(d *noteDoc) {
	if n.docs[d.id] == d {
		delete(n.docs, d.id)
	}
	delete(n.byKey, d.key)
	if d.offer != nil {
		n.refused(d)
	}
	toPage(n, notesForgetEvent, pageKey{Key: d.key})
}

// showLast shows the note shown last, else the first of the list; with
// no notes, a new one (design.md 11.1: not the empty state).
func (n *notesWindow) showLast() {
	id := n.store.Last()
	if id == "" {
		if list := n.store.List(); len(list) > 0 {
			id = list[0].ID
		}
	}
	if id == "" {
		n.newNote()
		return
	}
	n.showNote(id)
}

// newNote shows a new note, the caret on its first line; the note
// showing, if it has no text, is it (design.md 11.1).
func (n *notesWindow) newNote() {
	if d := n.cur; d != nil && d.text == "" {
		if d.id != "" {
			n.forget(d) // emptied: new again, its file gone
		}
		n.focusText = true
		toPage(n, notesFocusEvent, pageKey{Key: d.key})
		n.redraw()
		return
	}
	n.leave()
	n.cur = n.newDoc("", "")
	n.afterSwitch()
}

// showNote shows the note id, where it was left in this run, else the
// caret at its end (design.md 11.4): the page keeps where.
func (n *notesWindow) showNote(id string) {
	if n.cur != nil && n.cur.id == id {
		return
	}
	d := n.docs[id]
	if d == nil {
		md, err := notesRead(n.store.Path(id))
		if err != nil {
			log.Printf("notes: %v", err)
			return
		}
		d = n.newDoc(id, md)
		if note := n.store.Note(id); note != nil {
			d.stamp = note.Modified
		}
		n.docs[id] = d
	}
	n.leave()
	n.cur = d
	if err := n.store.SetLast(id); err != nil {
		log.Printf("notes: %v", err)
	}
	n.afterSwitch()
}

// afterSwitch follows another note shown: the page shows it, the find
// bar finds in it, the editor takes the focus.
func (n *notesWindow) afterSwitch() {
	n.find.match, n.find.count, n.find.counted, n.find.sent = 0, 0, false, nil
	n.toc.heads, n.toc.cur, n.toc.typed = nil, -1, false
	n.closeToc()
	n.scrolled, n.selected = false, ""
	n.focusText = true
	n.keptLeft()
	n.showOnPage()
	n.redraw()
}

// leave leaves the note showing, written now (the page keeps where it
// was left); a note with no text forgotten, its file gone (design.md
// 11.1).
func (n *notesWindow) leave() {
	d := n.cur
	if d == nil {
		return
	}
	if d.text == "" {
		// One that was empty as it was read may have lost its text, which the
		// sync is to bring back: only one emptied here goes.
		if d.id != "" && !(d.edited.IsZero() && n.g.settings.SyncNotes) {
			n.forget(d)
		}
		return
	}
	n.save(d)
}

// forget drops a note emptied: its file and its place in the list.
func (n *notesWindow) forget(d *noteDoc) {
	n.writeMu.Lock()
	d.disk = max(d.disk, d.ver) // a write of its text before is not to come after
	var err error
	if cur, rerr := os.ReadFile(n.store.Path(d.id)); rerr != nil || string(cur) == d.file {
		err = n.store.Remove(d.id)
		if err == nil && rerr == nil && n.deleted != nil {
			n.deleted(d.id)
		}
	} // else changed elsewhere: a note of its own from now on
	d.file, d.onDisk = "", false
	n.writeMu.Unlock()
	if err != nil {
		log.Printf("notes: %v", err)
	}
	delete(n.docs, d.id)
	d.id = ""
	d.saved = d.ver
}

// --- Saving ---

// edited follows an edit of the note showing: it is written once the
// typing pauses (notesSaveDelay).
func (n *notesWindow) edited() {
	if n.saveStop != nil {
		n.saveStop()
	}
	d := n.cur
	n.saveStop = n.after(notesSaveDelay, func() {
		n.saveStop = nil
		n.save(d)
	})
}

// save writes the note as it is now, off the main thread, unless
// written already or being written, when it is written again after.
func (n *notesWindow) save(d *noteDoc) {
	if d == nil || !d.dirty() {
		return
	}
	if d.writing != 0 {
		d.again = true
		return
	}
	if d.id == "" {
		d.id = n.newID()
		n.docs[d.id] = d
	}
	md, ver, id, dir := d.text, d.ver, d.id, n.store.Dir()
	d.writing = ver
	sysNotesBackground(n, func() func() {
		w, err := n.write(d, dir, id, ver, md)
		return func() { n.written(d, ver, md, w, err) }
	})
}

// newID is the ID of a note made now, no other's, written yet or not.
func (n *notesWindow) newID() string {
	at := n.now()
	id := n.store.NewID(at)
	for n.docs[id] != nil {
		at = at.Add(time.Second)
		id = n.store.NewID(at)
	}
	return id
}

// noteWrite is what a write did: the file written, nil if none was, and
// the ID of the other copy kept, "" for none.
type noteWrite struct {
	info  fs.FileInfo
	other string
}

// write writes version ver of the note d to the file id, as md, unless a
// newer one was written since, or the note removed: a save off the main
// thread that ends after the main thread wrote the note (flush, flushOne)
// does not write an older text over it. A file changed elsewhere since it
// was read keeps its text too, as a note of its own (copy.md 25.4): what
// is typed here stays in the note.
func (n *notesWindow) write(d *noteDoc, dir, id string, ver uint64, md string) (noteWrite, error) {
	n.writeMu.Lock()
	defer n.writeMu.Unlock()
	if ver <= d.disk {
		return noteWrite{}, nil
	}
	var w noteWrite
	path := filepath.Join(dir, id+notes.Ext)
	there, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return w, err
	case string(there) != md && !(d.onDisk && string(there) == d.file) && len(there) > 0:
		mod := n.now()
		if info, err := os.Stat(path); err == nil {
			mod = info.ModTime()
		}
		if w.other, err = notes.WriteCopy(dir, id, there, mod); err != nil {
			return w, err
		}
	}
	if w.info, err = notes.Write(dir, id, md, time.Time{}); err != nil {
		return noteWrite{}, err
	}
	d.disk, d.file, d.onDisk = ver, md, true
	return w, nil
}

// written follows the write of version ver of the note, as md: the list
// knows it; a write that failed shows the banner (design.md 11.5), the
// first that succeeds after one says Saved. Nothing written, a newer
// version was written meanwhile on the main thread (flush, flushOne),
// which the list knows, or the note removed.
func (n *notesWindow) written(d *noteDoc, ver uint64, md string, w noteWrite, err error) {
	d.writing = 0
	if err != nil {
		log.Printf("notes: writing %s: %v", d.id, err)
		if !d.failed && d == n.cur {
			n.say = locales.NotesSaveFailed()
		}
		d.failed, d.again = true, false
		n.redraw()
		return
	}
	if w.info != nil {
		n.wrote(d, ver, md, w)
		if d == n.cur {
			if err := n.store.SetLast(d.id); err != nil {
				log.Printf("notes: %v", err)
			}
		}
	}
	if d.failed {
		d.failed = false
		if d == n.cur {
			n.tell(notice{icon: "checkmark.circle", text: locales.NotesSaved()})
		}
	}
	if d.again {
		d.again = false
		n.save(d)
	}
	n.redraw()
}

// wrote has the list know version ver of the note d written, as md, and
// the other copy kept of it.
func (n *notesWindow) wrote(d *noteDoc, ver uint64, md string, w noteWrite) {
	d.saved = max(d.saved, ver)
	d.stamp = w.info.ModTime()
	n.store.Written(d.id, md, w.info)
	if w.other == "" {
		return
	}
	n.scan() // the copy
	if err := n.store.SetCopy(w.other, d.id); err != nil {
		log.Printf("notes: %v", err)
	}
	n.browse.refilter(n, false)
	n.keptBoth(d.id, w.other)
}

// retry writes the note showing again, as the banner's button asks.
func (n *notesWindow) retry() {
	if d := n.cur; d != nil {
		d.saved = 0 // whatever was written, write it
		n.save(d)
	}
}

// unsaved reports whether a note has text not written.
func (n *notesWindow) unsaved() bool {
	for _, d := range n.all() {
		if d.dirty() {
			return true
		}
	}
	return false
}

// all are the notes opened in this run, and the new one showing.
func (n *notesWindow) all() []*noteDoc {
	var out []*noteDoc
	for _, d := range n.docs {
		out = append(out, d)
	}
	if n.cur != nil && n.cur.id == "" {
		out = append(out, n.cur)
	}
	return out
}

// flush writes every note not written, on the main thread, as Gocast
// quits; it reports whether all are.
func (n *notesWindow) flush() bool {
	ok := true
	for _, d := range n.all() {
		if !d.dirty() {
			continue
		}
		ok = n.flushOne(d) && ok
	}
	return ok
}

// quitting writes the notes not written as Gocast quits, and asks before
// it quits when one could not be (copy.md 16.7).
func (n *notesWindow) quitting(e *mygo.QuitEvent) {
	if n.shown && n.win != nil {
		n.keepFrame()
	}
	// The page's text as it is: what it sent last may not have come yet,
	// nor what an input method composes.
	if p, ok := sysPageNow(n); ok {
		n.pageEdited(p.Key, p.Seq, p.Base, p.Text, false)
	}
	n.appendNow()
	if n.flush() || e.SessionEnding {
		return
	}
	if !sysConfirmQuitUnsaved() {
		e.PreventDefault()
		n.show()
	}
}

// --- Acting on notes ---

// togglePin pins or unpins the note id, saying so (design.md 11.8).
func (n *notesWindow) togglePin(id string) {
	if id == "" || n.store.Note(id) == nil {
		return
	}
	on := !n.store.Pinned(id)
	if err := n.store.SetPinned(id, on); err != nil {
		log.Printf("notes: %v", err)
		return
	}
	if on {
		n.tell(notice{icon: "pin", text: locales.NotesPinned()})
	} else {
		n.tell(notice{icon: "pin.slash", text: locales.NotesUnpinned()})
	}
	n.browse.regroup(n)
}

// pinCurrent pins or unpins the note showing, written first if new.
func (n *notesWindow) pinCurrent() {
	d := n.cur
	if d == nil || d.text == "" {
		return
	}
	if d.id == "" || n.store.Note(d.id) == nil {
		n.flushOne(d)
	}
	n.togglePin(d.id)
}

// flushOne writes the note now, on the main thread: before it is
// pinned or deleted, for the list to have it. It reports whether it is
// written.
func (n *notesWindow) flushOne(d *noteDoc) bool {
	if d.id == "" {
		d.id = n.newID()
		n.docs[d.id] = d
	}
	ver, md := d.ver, d.text
	w, err := n.write(d, n.store.Dir(), d.id, ver, md)
	if err != nil {
		log.Printf("notes: writing %s: %v", d.id, err)
		d.failed = true
		return false
	}
	if w.info != nil {
		n.wrote(d, ver, md, w)
	}
	d.saved = max(d.saved, ver)
	return true
}

// remove moves the note id to the Trash (copy.md 16.5, no confirmation),
// another shown if it was showing (showAfter). What the Trash keeps is all
// of its text: one that can't be written stays, showing, the banner saying
// so.
func (n *notesWindow) remove(id string) {
	if d := n.docs[id]; d != nil && d.dirty() && !n.flushOne(d) {
		n.showNote(id)
		n.closeCards()
		n.say = locales.NotesSaveFailed()
		return
	}
	showing := n.cur != nil && n.cur.id == id
	list := n.store.List()
	at := slices.IndexFunc(list, func(note *notes.Note) bool { return note.ID == id })
	n.writeMu.Lock()
	if d := n.docs[id]; d != nil {
		d.disk = max(d.disk, d.ver) // a save under way does not bring it back
	}
	err := n.store.Delete(id)
	n.writeMu.Unlock()
	if err != nil {
		log.Printf("notes: trashing %s: %v", id, err)
		return
	}
	if d := n.docs[id]; d != nil {
		n.drop(d)
	}
	n.keptGone(id)
	n.tell(notice{icon: "trash", text: locales.NotesTrashed()})
	n.browse.removed(n, id)
	if n.deleted != nil {
		n.deleted(id)
	}
	if showing {
		n.showAfter(at)
	}
}

// showAfter shows the note after the one showing, which is gone from
// place at of the list, or before it when it was the last, or the empty
// state (design.md 11.6, 11.7); in Browse Notes, the one chosen next.
func (n *notesWindow) showAfter(at int) {
	n.cur = nil
	next := ""
	if n.browse.open {
		next = n.browse.chosenID()
	}
	if list := n.store.List(); next == "" && len(list) > 0 {
		next = list[min(max(at, 0), len(list)-1)].ID
	}
	if next == "" {
		n.afterSwitch() // the empty state
		return
	}
	n.showNote(next)
}

// removeCurrent deletes the note showing, unless it has no text.
func (n *notesWindow) removeCurrent() {
	d := n.cur
	if d == nil || d.text == "" {
		return
	}
	if d.id == "" || n.store.Note(d.id) == nil {
		n.flushOne(d)
	}
	n.remove(d.id)
}

// copyMarkdown copies the note showing as Markdown, as its file has it;
// the window stays (design.md 11.8).
func (n *notesWindow) copyMarkdown() {
	d := n.cur
	if d == nil || d.text == "" {
		return
	}
	n.writeClipboard(d.text)
	n.tell(notice{icon: "checkmark.circle", text: locales.NotesCopied()})
}

// writeClipboard puts text on the clipboard.
func (n *notesWindow) writeClipboard(text string) {
	if n.ctx != nil {
		n.ctx.WriteClipboard(text)
	}
}

// copyNote copies the note id as Markdown, as Browse Notes' context menu
// does (copy.md 16.4a): its text here if it was opened, else its file's.
func (n *notesWindow) copyNote(id string) {
	if id == "" {
		return
	}
	text := ""
	if d := n.docs[id]; d != nil {
		text = d.text
	} else if md, err := notesRead(n.store.Path(id)); err == nil {
		text = md
	} else {
		log.Printf("notes: %v", err)
	}
	if text == "" {
		return
	}
	n.writeClipboard(text)
	n.tell(notice{icon: "checkmark.circle", text: locales.NotesCopied()})
}

// openPinned opens the nth pinned note (1 to 9), or says there is none
// (copy.md 16.6).
func (n *notesWindow) openPinned(nth int) {
	pinned := n.store.PinnedIDs()
	if nth > len(pinned) {
		n.tell(notice{icon: "info.circle", text: locales.NotesNoPinned(strconv.Itoa(nth))})
		return
	}
	n.closeCards()
	n.showNote(pinned[nth-1])
}

// zoom steps the text's size by step (0 back to 100%), saying the size,
// also at either end (design.md 11.4).
func (n *notesWindow) zoom(step int) {
	pct := n.g.settings.Zoom()
	if step == 0 {
		pct = 100
	} else if i := slices.Index(settings.NotesZooms, pct) + step; i >= 0 && i < len(settings.NotesZooms) {
		pct = settings.NotesZooms[i]
	}
	if pct != n.g.settings.Zoom() {
		n.g.settings.SetZoom(pct)
		n.g.saveSettings()
		n.redraw() // the page follows (restyle)
	}
	n.tell(notice{icon: "textformat.size", text: locales.NotesZoom(strconv.Itoa(pct))})
}

// tell shows a notice at the bottom left for a while, and reads it out
// (design.md 11.8).
func (n *notesWindow) tell(nt notice) {
	n.notice = &nt
	n.say = nt.text
	n.noticeN++
	if n.stopN != nil {
		n.stopN()
	}
	gen := n.noticeN
	n.stopN = n.after(noticeFor, func() {
		if n.noticeN == gen {
			n.notice = nil
			n.redraw()
		}
	})
	n.redraw()
}
