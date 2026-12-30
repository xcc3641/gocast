package app

// Notes made and added to from outside the window: the command line's
// (copy.md 26).

import (
	"errors"
	"io/fs"
	"log"
	"strings"
	"time"

	"gocast/internal/notes"
)

// appendRetry is how long until a line is offered again to a page that
// would not take it: an edit on its way, or an input method composing.
const appendRetry = 200 * time.Millisecond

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
}

// appendNote adds text to the end of the note id, on a line of its own,
// and calls done once written. Into a note opened in this run it goes by
// the page, nothing typed there lost, and shows at once.
func (n *notesWindow) appendNote(id, text string, done func(err error)) {
	if d := n.docs[id]; d != nil {
		n.appends = append(n.appends, &noteAppend{d, text, done})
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
	n.offerText(d, withLine(before, a.text), func(taken bool) {
		if len(n.appends) == 0 || n.appends[0] != a {
			return // written as Gocast quit
		}
		if !taken {
			again()
			return
		}
		if !n.flushOne(d) {
			// Whoever added it is told, and adds it again: it goes out of
			// the window, unless more was typed.
			n.offerText(d, before, func(bool) { next(errNotSaved) })
			return
		}
		next(nil)
	})
}

// errNotSaved is a note whose file could not be written.
var errNotSaved = errors.New("not saved")

// appendNow puts the lines waiting in their notes' texts, as Gocast quits:
// what the page had is known by now.
func (n *notesWindow) appendNow() {
	for _, a := range n.appends {
		a.d.text = withLine(a.d.text, a.text)
		a.d.ver++
	}
	waiting := n.appends
	n.appends = nil
	for _, a := range waiting {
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
