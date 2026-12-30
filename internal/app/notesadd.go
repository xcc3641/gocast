package app

// Notes written from outside the notes window: by the gocast command
// (remote.go).

import (
	"strings"

	"gocast/internal/notes"
)

// addNote writes text as a new note, which the window doesn't show. On
// the main thread; done is called on it too, once the note is on the disk
// or could not be written.
func (n *notesWindow) addNote(text string, done func(id string, err error)) {
	id := n.store.NewID(n.now())
	if err := notes.Write(n.store.Dir(), id, text); err != nil {
		done("", err)
		return
	}
	n.store.Written(id, text)
	n.browse.refilter(n, false)
	n.redraw()
	done(id, nil)
}

// appendNote adds text to the end of the note id, on a line of its own.
// Open in the window, the note shows it at once, with what was typed and
// not written yet. On the main thread; done is called on it too, once the
// note is on the disk or could not be written, when nothing of it changed.
func (n *notesWindow) appendNote(id, text string, done func(err error)) {
	if n.shown && n.cur != nil && n.cur.id == id {
		// The page's text as it is: what was typed last may not have come
		// yet, nor what an input method composes.
		if p, ok := sysPageNow(n); ok {
			n.pageEdited(p.Key, p.Seq, p.Base, p.Text, false)
		}
	}
	d := n.docs[id]
	if d == nil {
		md, err := notesRead(n.store.Path(id))
		if err == nil {
			md = appended(md, text)
			err = notes.Write(n.store.Dir(), id, md)
		}
		if err == nil {
			n.store.Written(id, md)
			n.browse.refilter(n, false)
			n.redraw()
		}
		done(err)
		return
	}
	// Written before the window has it: a failure leaves the note as it
	// was. A save under way writes nothing over it, its version older.
	md := appended(d.text, text)
	if _, err := n.write(d, n.store.Dir(), id, d.ver+1, md); err != nil {
		done(err)
		return
	}
	d.text = md
	d.ver++
	d.saved = d.ver
	d.failed = false
	d.base++
	n.store.Written(id, md)
	if note := n.store.Note(id); note != nil {
		d.stamp = note.Modified
	}
	if d == n.cur {
		n.showOnPage()
	}
	n.browse.refilter(n, false)
	n.redraw()
	done(nil)
}

// appended is the note md with text after it, on a line of its own, in
// the line ends of md. A note that ended with a line end still does.
func appended(md, text string) string {
	end := "\n"
	if strings.Contains(md, "\r\n") {
		end = "\r\n"
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if end != "\n" {
		text = strings.ReplaceAll(text, "\n", end)
	}
	switch {
	case md == "":
		return text
	case strings.HasSuffix(md, "\n"):
		return md + text + end
	}
	return md + end + text
}
