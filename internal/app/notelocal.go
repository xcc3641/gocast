package app

// The notes' folder as the sync with iCloud Drive changes it
// (notesync.Local): through the notes window, for a note open in it to
// show what came, and never to lose what is typed.

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"os"
	"slices"
	"time"

	"gocast/internal/notes"
	"gocast/internal/notesync"
)

// notesLocal is the notes window's folder, for the sync's goroutine.
type notesLocal struct{ n *notesWindow }

func (l notesLocal) Dir() string { return l.n.store.Dir() }

// onMain runs fn on the main thread, and waits until it says it is done.
func (l notesLocal) onMain(fn func(done func())) {
	c := make(chan struct{})
	l.n.post(func() { fn(func() { close(c) }) })
	<-c
}

func (l notesLocal) Put(id string, md []byte, mod time.Time, was []byte) error {
	n := l.n
	n.writeMu.Lock()
	err := isStill(n.store.Path(id), was)
	if err == nil {
		_, err = notes.Write(n.store.Dir(), id, string(md), mod)
	}
	n.writeMu.Unlock()
	if err == nil {
		n.post(n.putSoon)
	}
	return err
}

func (l notesLocal) Trash(id string, was []byte) (err error) {
	l.onMain(func(done func()) {
		l.n.trashFor(id, was, func(e error) { err = e; done() })
	})
	return err
}

func (l notesLocal) Merge(id, to string, was []byte) (err error) {
	l.onMain(func(done func()) {
		l.n.mergeInto(id, to, was, func(e error) { err = e; done() })
	})
	return err
}

// writingFor is how long after a key the note counts as being written.
const writingFor = 3 * time.Second

func (l notesLocal) Writing(id string) (is bool) {
	l.onMain(func(done func()) {
		d := l.n.docs[id]
		is = d != nil && (d.dirty() || d.writing != 0 || l.n.now().Sub(d.edited) < writingFor ||
			d.text == "" && !d.edited.IsZero()) // emptied here: it goes as it is left
		done()
	})
	return is
}

func (l notesLocal) Kept(id, other string) {
	l.n.post(func() {
		n := l.n
		n.scan()
		if err := n.store.SetCopy(other, id); err != nil {
			log.Printf("notes: %v", err)
		}
		n.browse.refilter(n, false)
		n.keptBoth(id, other)
	})
}

func (l notesLocal) Pins() (ids []string) {
	l.onMain(func(done func()) { ids = l.n.store.PinnedIDs(); done() })
	return ids
}

func (l notesLocal) SetPins(was, ids []string) (did bool) {
	l.onMain(func(done func()) {
		defer done()
		n := l.n
		if !slices.Equal(n.store.PinnedIDs(), was) {
			return
		}
		n.scan() // those that came just now can be pinned
		changed, err := n.store.SetPins(ids)
		if err != nil {
			log.Printf("notes: %v", err)
		}
		if changed {
			n.browse.regroup(n)
			n.redraw()
		}
		did = err == nil && slices.Equal(n.store.PinnedIDs(), ids)
	})
	return did
}

// isStill is nil if the file path is still was, nil for not there, else
// notesync.ErrChanged.
func isStill(path string, was []byte) error {
	there, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && was == nil:
		return nil
	case errors.Is(err, fs.ErrNotExist), err == nil && (was == nil || !bytes.Equal(there, was)):
		return notesync.ErrChanged
	}
	return err
}

// trashFor moves the note id, deleted on another device, to the Trash,
// unless its file is no longer was or the window has something of it
// unsaved: then it stays, and done is told notesync.ErrChanged. Showing,
// another takes its place, and the window says why (design.md 11.14).
func (n *notesWindow) trashFor(id string, was []byte, done func(error)) {
	n.takeAway(id, was, n.store.Delete, func(d *noteDoc, at int) {
		title := noteTitle(d.text)
		n.showAfter(at)
		n.deletedElsewhere(title)
	}, done)
}

// mergeInto removes the note id, whose text the note to has, as trashFor
// does; showing, to takes its place, and nothing is said.
func (n *notesWindow) mergeInto(id, to string, was []byte, done func(error)) {
	n.takeAway(id, was, n.store.Remove, func(*noteDoc, int) {
		n.cur = nil
		n.showNote(to)
	}, done)
}

// takeAway takes the note id away with remove, unless its file is no longer
// was or the window has something of it unsaved: then done is told
// notesync.ErrChanged. instead shows another in the place of the note d,
// which showed and was at place at of the list.
func (n *notesWindow) takeAway(id string, was []byte, remove func(id string) error, instead func(d *noteDoc, at int), done func(error)) {
	trash := func() error {
		n.writeMu.Lock()
		defer n.writeMu.Unlock()
		if err := isStill(n.store.Path(id), was); err != nil {
			return err
		}
		return remove(id)
	}
	n.scan()
	d := n.docs[id]
	if d == nil {
		err := trash()
		if err == nil {
			n.keptGone(id)
			n.browse.removed(n, id)
		}
		done(err)
		return
	}
	if d.dirty() || d.writing != 0 || d.offer != nil {
		done(notesync.ErrChanged)
		return
	}
	// The page's own text, offered again: it takes it when it has no more.
	answered := false
	n.offerText(d, d.text, func(taken bool) {
		if answered {
			return // late: the sync has gone on, and asks again
		}
		answered = true
		if !taken {
			done(notesync.ErrChanged)
			return
		}
		at := slices.IndexFunc(n.store.List(), func(note *notes.Note) bool { return note.ID == id })
		if err := trash(); err != nil {
			done(err)
			return
		}
		n.writeMu.Lock()
		d.disk, d.file, d.onDisk = max(d.disk, d.ver), "", false
		n.writeMu.Unlock()
		delete(n.docs, id)
		d.gone = true // until the window hides: a key may be on its way
		n.keptGone(id)
		if !n.shown {
			n.drop(d)
		}
		n.browse.removed(n, id)
		if n.cur == d {
			if n.shown {
				instead(d, at)
			} else {
				n.cur = nil // the note shown last, as it opens next
			}
		}
		n.redraw()
		done(nil)
	})
}
