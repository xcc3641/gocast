package app

// Notes made and added to from outside the window: the command line's
// (copy.md 26).

import (
	"errors"
	"io/fs"
	"log"
	"slices"
	"strings"
	"time"

	"gocast/internal/notes"
)

// appendRetry is how long until a line is offered again to a page that
// would not take it: an edit on its way, or an input method composing.
const appendRetry = 200 * time.Millisecond

// appendWait is how long a line is offered before it is given up and said
// not to be saved: under remoteWait, after which the command says it may
// have been.
const appendWait = 6 * time.Second

// errNoNote is a note that is not there, or no longer.
var errNoNote = errors.New("no such note")

// addNote makes a note of text, and says its ID once written. The window
// stays as it is, Browse Notes listing it.
func (n *notesWindow) addNote(text string, done func(id string, err error)) {
	id := n.newID()
	n.writeMu.Lock()
	info, err := notes.Write(n.store.Dir(), id, text, time.Time{})
	n.writeMu.Unlock()
	if err != nil {
		done("", err)
		return
	}
	n.store.Written(id, text, info)
	n.browse.refilter(n, false)
	n.redraw()
	done(id, nil)
}

// noteAppend is a line waiting to go to the end of the note d.
type noteAppend struct {
	d    *noteDoc
	text string
	done func(error)
	// offered: the page has it to answer; late: past appendWait.
	offered, late bool
	added         bool   // it is in the note
	stop          func() // the timer of appendWait
}

// appendNote adds text to the end of the note id, on a line of its own,
// and calls done once written. Into a note opened in this run it goes by
// the page, nothing typed there lost, and shows at once.
func (n *notesWindow) appendNote(id, text string, done func(err error)) {
	if d := n.docs[id]; d != nil {
		a := &noteAppend{d: d, text: text, done: done}
		a.stop = n.after(appendWait, func() {
			i := slices.Index(n.appends, a)
			if a.late = true; i < 0 || a.offered {
				return
			}
			n.appends = slices.Delete(n.appends, i, i+1)
			done(errNotSaved)
			if i == 0 {
				n.appendNext()
			}
		})
		n.appends = append(n.appends, a)
		if len(n.appends) == 1 {
			n.appendNext()
		}
		return
	}
	done(n.appendFile(id, text))
}

// appendFile adds text to the file of the note id.
func (n *notesWindow) appendFile(id, text string) error {
	n.writeMu.Lock()
	defer n.writeMu.Unlock()
	md, err := notesRead(n.store.Path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return errNoNote
	}
	if err != nil {
		return err
	}
	md = withLine(md, text)
	info, err := notes.Write(n.store.Dir(), id, md, time.Time{})
	if err != nil {
		return err
	}
	n.store.Written(id, md, info)
	n.browse.refilter(n, false)
	n.redraw()
	return nil
}

// appendNext offers the page the first line waiting, until it takes it,
// then the next: they go in in the order they came.
func (n *notesWindow) appendNext() {
	if len(n.appends) == 0 {
		return
	}
	a := n.appends[0]
	next := func(err error) {
		n.appends = n.appends[1:]
		a.stop()
		a.done(err)
		n.appendNext()
	}
	d := a.d
	if n.docs[d.id] != d {
		// Closed meanwhile: its file has it all.
		next(n.appendFile(d.id, a.text))
		return
	}
	again := func() {
		if a.late {
			next(errNotSaved)
			return
		}
		n.after(appendRetry, func() {
			if len(n.appends) > 0 && n.appends[0] == a {
				n.appendNext()
			}
		})
	}
	if d.offer != nil {
		again()
		return
	}
	before := d.text
	a.offered = true
	n.offerText(d, withLine(before, a.text), func(taken bool) {
		if len(n.appends) == 0 || n.appends[0] != a {
			if taken && !a.added {
				// Given up, and taken all the same: whoever added it was told
				// that it is not there.
				n.offerText(d, before, func(taken bool) {
					if taken {
						n.save(d)
					}
				})
			}
			return
		}
		if !taken {
			a.offered = false
			again()
			return
		}
		if !n.flushOne(d) {
			// Whoever added it is told, and adds it again: it goes out of
			// the window, unless more was typed.
			n.offerText(d, before, func(taken bool) {
				if len(n.appends) == 0 || n.appends[0] != a {
					return // said already
				}
				if taken {
					next(errNotSaved)
				} else {
					next(errStays)
				}
			})
			return
		}
		a.added = true
		next(nil)
	})
}

// errNotSaved is a note whose file could not be written.
var errNotSaved = errors.New("not saved")

// errStays is a line whose note could not be written, but which stays in
// the window, to be written once it can.
var errStays = errors.New("not saved yet")

// appendNow puts the lines waiting in their notes' texts, as Gocast quits:
// what the page had is known by now.
func (n *notesWindow) appendNow() {
	waiting := n.appends
	n.appends = nil
	for _, a := range waiting {
		a.stop()
		a.added = true
		if n.docs[a.d.id] == a.d { // not deleted or closed meanwhile
			a.d.text = withLine(a.d.text, a.text)
			a.d.ver++
		}
	}
	for _, a := range waiting {
		if n.docs[a.d.id] != a.d {
			a.done(n.appendFile(a.d.id, a.text))
			continue
		}
		var err error
		if !n.flushOne(a.d) {
			err = errNotSaved
			log.Printf("notes: a line for %s: %v", a.d.id, err)
		}
		a.done(err)
	}
}

// withLine is the note md with text on a line of its own at its end, in
// the note's line breaks.
func withLine(md, text string) string {
	nl := "\n"
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if c := strings.Count(md, "\r\n"); c > 0 && c == strings.Count(md, "\n") {
		nl = "\r\n"
		text = strings.ReplaceAll(text, "\n", nl)
	}
	if md == "" {
		return text
	}
	if !strings.HasSuffix(md, "\n") {
		return md + nl + text
	}
	return md + text + nl
}
