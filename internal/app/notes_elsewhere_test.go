package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"gocast/internal/notes"
	"gocast/internal/notesync"
)

// answerOffers makes the tester's page answer the texts it is offered, as
// takes says, at once.
func (nt *notesTest) answerOffers(takes func(pageOffer) bool) {
	nt.pageLoaded = true
	keep := nt.sent
	nt.sent = func(name string, payload any) {
		keep(name, payload)
		if o, ok := payload.(pageOffer); ok {
			nt.pageTook(o.Key, o.Base, takes(o))
		}
	}
}

func take(pageOffer) bool { return true }

// others are the notes in the folder but those given, by text.
func (nt *notesTest) others(t *testing.T, but ...string) []string {
	t.Helper()
	var out []string
	for id, text := range nt.files(t) {
		if !slices.Contains(but, id) {
			out = append(out, text)
		}
	}
	slices.Sort(out)
	return out
}

func TestNotesChangedElsewhereShows(t *testing.T) {
	// The folder changed while the window shows: the note showing has its
	// new text, what is typed next going on from it, and Browse Notes
	// lists what came. Nothing is written for it.
	nt := notesTester(t, "one", "two")
	nt.answerOffers(take)
	at := notesNow.Add(time.Hour)
	writeNote(t, nt.store.Dir(), noteID(0), "one, changed", at)
	writeNote(t, nt.store.Dir(), noteID(4), "new", at)
	nt.openBrowse()
	nt.rescan()
	nt.fire()
	if nt.text() != "one, changed" || nt.cur.dirty() {
		t.Fatalf("showing %q, dirty %v", nt.text(), nt.cur.dirty())
	}
	if len(nt.browse.rows) != 3 {
		t.Errorf("%d rows", len(nt.browse.rows))
	}
	if info, _ := os.Stat(nt.store.Path(noteID(0))); !info.ModTime().Equal(at) {
		t.Error("written again")
	}
	nt.edit("one, changed!", true)
	nt.fire()
	if got := nt.files(t); got[noteID(0)] != "one, changed!" || len(got) != 3 {
		t.Errorf("files %q", got)
	}
}

func TestNotesTypedAsItChanged(t *testing.T) {
	// Text typed here as the note changed elsewhere: the page keeps its
	// own, which the note has, and the other text is a note of its own,
	// however the two cross; saved once, once kept.
	for _, how := range []string{"unsaved", "on its way", "composed", "after taking"} {
		t.Run(how, func(t *testing.T) {
			nt := notesTester(t, "one")
			id := noteID(0)
			change := func() { writeNote(t, nt.store.Dir(), id, "theirs", notesNow.Add(time.Hour)) }
			want, others := "one!", []string{"theirs"}
			switch how {
			case "unsaved":
				nt.answerOffers(take)
				nt.typ("!")
				change()
				nt.rescan()
			case "on its way":
				key, base := nt.cur.key, nt.cur.base
				nt.answerOffers(func(pageOffer) bool { return false })
				change()
				nt.rescan()
				nt.pageEdited(key, 1, base, "one!", true)
			case "composed":
				composing := true
				nt.answerOffers(func(pageOffer) bool { return !composing })
				change()
				nt.rescan()
				nt.fire() // tried again
				if nt.text() != "one" {
					t.Fatalf("showing %q as it composes", nt.text())
				}
				composing = false
				nt.edit("one!", true)
			case "after taking":
				// An edit of the new text comes before the page's answer.
				nt.pageLoaded = true
				change()
				nt.rescan()
				o := nt.last("notes.offer").(pageOffer)
				nt.pageEdited(o.Key, 1, o.Base, "theirs!", true)
				nt.pageTook(o.Key, o.Base, true)
				want, others = "theirs!", nil
			}
			nt.fire()
			nt.fire()
			if got := nt.files(t)[id]; got != want || nt.text() != want {
				t.Errorf("the note has %q, showing %q, want %q", got, nt.text(), want)
			}
			if got := nt.others(t, id); !slices.Equal(got, others) {
				t.Errorf("kept %q, want %q", got, others)
			}
			nt.typ("?")
			nt.fire()
			if got := nt.others(t, id); !slices.Equal(got, others) {
				t.Errorf("kept %q after more typing", got)
			}
		})
	}
}

func TestNotesPageAnswersLate(t *testing.T) {
	// The page takes a text and says so only after Gocast gave it up: both go
	// on from that text, and nothing typed after is lost, whatever comes
	// first, the answer or an edit.
	for _, how := range []string{"read again", "deleted elsewhere", "asked twice"} {
		for _, editFirst := range []bool{false, true} {
			nt := notesTester(t, "one", "two")
			nt.pageLoaded = true
			id, want := noteID(0), "theirs"
			var said []error
			switch how {
			case "deleted elsewhere":
				want = "one"
				nt.trashFor(id, []byte("one"), func(err error) { said = append(said, err) })
			default:
				writeNote(t, nt.store.Dir(), id, "theirs", notesNow.Add(time.Hour))
				nt.rescan()
			}
			o := nt.last("notes.offer").(pageOffer)
			nt.fire() // offerWait
			if nt.cur.offer != nil || nt.text() != "one" {
				t.Fatalf("%s: still waiting, showing %q", how, nt.text())
			}
			if how == "asked twice" {
				nt.fire() // read again
				again := nt.last("notes.offer").(pageOffer)
				if again.Base == o.Base {
					t.Fatal("two offers of one base")
				}
				nt.pageTook(again.Key, again.Base, true)
				nt.pageTook(o.Key, o.Base, true) // sent before, come after
				o = again
			}
			if !editFirst {
				nt.pageTook(o.Key, o.Base, true)
				if nt.text() != want {
					t.Errorf("%s: showing %q", how, nt.text())
				}
			}
			nt.pageEdited(o.Key, 1, o.Base, want+"!", true)
			nt.pageTook(o.Key, o.Base, true)
			nt.pageEdited(o.Key, 2, o.Base, want+"!?", true)
			nt.fire()
			nt.fire()
			if got := nt.files(t)[id]; got != want+"!?" || nt.text() != got {
				t.Errorf("%s, edit first %v: the note has %q, showing %q", how, editFirst, got, nt.text())
			}
			if got := nt.others(t, id); !slices.Equal(got, []string{"two"}) {
				t.Errorf("%s, edit first %v: kept %q", how, editFirst, got)
			}
			if how == "deleted elsewhere" && (len(said) != 1 || !errors.Is(said[0], notesync.ErrChanged)) {
				t.Errorf("the sync was told %v", said)
			}
		}
	}
}

func TestNotesAppendAnsweredLate(t *testing.T) {
	// A line the page takes after Gocast gave it up is there once; one that
	// was said not to be saved goes again.
	for _, given := range []bool{false, true} {
		nt := notesTester(t, "one")
		nt.pageLoaded = true
		var said []error
		nt.appendNote(noteID(0), "x", func(err error) { said = append(said, err) })
		o := nt.last("notes.offer").(pageOffer)
		if given {
			nt.giveUp()
		}
		nt.run(&nt.timers) // offerWait
		if given {
			nt.giveUp()
		}
		nt.fire()
		if given != (len(said) == 1 && said[0] != nil) {
			t.Fatalf("given up %v: said %v", given, said)
		}
		nt.pageTook(o.Key, o.Base, true)
		if last := nt.last("notes.offer").(pageOffer); last.Base != o.Base {
			nt.pageTook(last.Key, last.Base, true)
		}
		nt.fire()
		want := "one\nx"
		if given {
			want = "one"
		}
		if got := nt.files(t)[noteID(0)]; got != want || nt.text() != want || len(said) != 1 {
			t.Errorf("given up %v: the note has %q, showing %q; said %v", given, got, nt.text(), said)
		}
	}
}

func TestNotesFoundEmpty(t *testing.T) {
	// A note whose file lost its text is not deleted for having been looked
	// at: the sync brings its text back.
	nt := notesTester(t, "", "two")
	nt.g.settings.SyncNotes = true
	var deleted []string
	nt.deleted = func(id string) { deleted = append(deleted, id) }
	l := notesLocal{nt.notesWindow}
	if nt.cur.id != noteID(0) || l.Writing(noteID(0)) {
		t.Fatalf("showing %q", nt.cur.id)
	}
	nt.showNote(noteID(1))
	if _, ok := nt.files(t)[noteID(0)]; !ok || len(deleted) > 0 {
		t.Errorf("deleted: %q", deleted)
	}
	// One emptied here is let be while it shows, and goes as it is left.
	nt.edit("", true)
	nt.fire()
	nt.now = func() time.Time { return notesNow.Add(time.Hour) }
	if !l.Writing(noteID(1)) {
		t.Error("the sync may fill a note just emptied")
	}
	nt.newNote()
	if _, ok := nt.files(t)[noteID(1)]; ok || !slices.Equal(deleted, []string{noteID(1)}) {
		t.Errorf("not deleted: %q", deleted)
	}
}

func TestNotesQuitKeepsBoth(t *testing.T) {
	// Quitting with text unsaved, the file changed elsewhere, keeps both.
	nt := notesTester(t, "one")
	nt.typ("!")
	writeNote(t, nt.store.Dir(), noteID(0), "theirs", notesNow.Add(time.Hour))
	nt.quitting(&mygo.QuitEvent{})
	if got := nt.others(t); !slices.Equal(got, []string{"one!", "theirs"}) {
		t.Errorf("files %q", got)
	}
}

func TestNotesEmptiedAsItChanged(t *testing.T) {
	// A note emptied here and left goes, but not a text it got elsewhere.
	nt := notesTester(t, "one", "two")
	nt.edit("", true)
	writeNote(t, nt.store.Dir(), noteID(0), "theirs", notesNow.Add(time.Hour))
	nt.newNote()
	if got := nt.others(t); !slices.Contains(got, "theirs") {
		t.Errorf("files %q", got)
	}
}

func TestNotesAppend(t *testing.T) {
	// Lines added from outside go in in order, each on its own line, into
	// a note closed or showing, one never opened here again; what is typed
	// meanwhile stays, and so does a text composed: the lines wait.
	nt := notesTester(t, "one", "two\r\nmore\r\n")
	composing := true
	nt.answerOffers(func(pageOffer) bool { return !composing })
	done := 0
	add := func(id, text string) {
		nt.appendNote(id, text, func(err error) {
			if err != nil {
				t.Errorf("%s: %v", text, err)
			}
			done++
		})
	}
	add(noteID(1), "a\nb")
	if got := nt.files(t)[noteID(1)]; got != "two\r\nmore\r\na\r\nb\r\n" || done != 1 {
		t.Errorf("a note closed: %q", got)
	}
	add(noteID(0), "x")
	add(noteID(0), "y")
	nt.fire()
	if done != 1 {
		t.Fatal("added as it composes")
	}
	nt.edit("one!", true)
	composing = false
	nt.fire()
	nt.fire()
	if got := nt.files(t)[noteID(0)]; got != "one!\nx\ny" || nt.text() != got || done != 3 {
		t.Errorf("the note showing: %q, showing %q, %d done", got, nt.text(), done)
	}
	nt.appendNote("none", "x", func(err error) {
		if !errors.Is(err, errNoNote) {
			t.Errorf("no such note: %v", err)
		}
	})

	// Quitting with a line waiting writes it, once.
	composing = true
	add(noteID(0), "z")
	nt.quitting(&mygo.QuitEvent{})
	nt.fire()
	if got := nt.files(t)[noteID(0)]; got != "one!\nx\ny\nz" || done != 4 {
		t.Errorf("as Gocast quit: %q", got)
	}
}

func TestNotesAddedInOneSecond(t *testing.T) {
	// Notes made in the same second, in the window and from outside, are
	// each their own.
	nt := notesTester(t)
	var works []func() func()
	old := sysNotesBackground
	sysNotesBackground = func(_ *notesWindow, work func() func()) { works = append(works, work) }
	t.Cleanup(func() { sysNotesBackground = old })
	nt.typ("typed")
	nt.fire() // its save under way
	for _, s := range []string{"a", "b"} {
		nt.addNote(s, func(id string, err error) {
			if err != nil {
				t.Error(err)
			}
		})
	}
	for _, w := range works {
		w()()
	}
	if got := nt.others(t); !slices.Equal(got, []string{"a", "b", "typed"}) {
		t.Errorf("files %q", got)
	}
}

func TestNotesDeletedElsewhere(t *testing.T) {
	// A note deleted on another device goes to the Trash and the next one
	// shows; unsaved, it stays; changed, it stays; a key typed as it went
	// brings it back.
	trash := useFakeTrash(t)
	nt := notesTester(t, "one", "two")
	nt.answerOffers(take)
	l := notesLocal{nt.notesWindow}
	id := noteID(0)
	if err := l.Trash(id, []byte("other")); !errors.Is(err, notesync.ErrChanged) {
		t.Errorf("another text: %v", err)
	}
	nt.typ("!")
	if err := l.Trash(id, []byte("one")); !errors.Is(err, notesync.ErrChanged) {
		t.Errorf("unsaved: %v", err)
	}
	nt.fire()
	d := nt.cur
	if err := l.Trash(id, []byte("one!")); err != nil {
		t.Fatal(err)
	}
	if nt.cur == nil || nt.cur.id != noteID(1) || nt.store.Note(id) != nil {
		t.Errorf("showing %+v", nt.cur)
	}
	if got, _ := os.ReadFile(filepath.Join(trash, id+notes.Ext)); string(got) != "one!" {
		t.Errorf("in the Trash: %q", got)
	}
	nt.pageEdited(d.key, d.seq+1, d.base, "one!?", true)
	nt.fire()
	if got := nt.files(t)[id]; got != "one!?" {
		t.Errorf("a key on its way: %q", got)
	}
}

func TestNotesPutFromElsewhere(t *testing.T) {
	// The sync writes a note only over the text it knows, with the time it
	// was changed at, and the window shows it.
	nt := notesTester(t, "one")
	nt.answerOffers(take)
	l := notesLocal{nt.notesWindow}
	mod := notesNow.Add(-time.Hour)
	if err := l.Put(noteID(0), []byte("theirs"), mod, []byte("else")); !errors.Is(err, notesync.ErrChanged) {
		t.Errorf("over an unknown text: %v", err)
	}
	if err := l.Put(noteID(0), []byte("theirs"), mod, nil); !errors.Is(err, notesync.ErrChanged) {
		t.Errorf("over a note, none expected: %v", err)
	}
	if err := l.Put(noteID(0), []byte("theirs"), mod, []byte("one")); err != nil {
		t.Fatal(err)
	}
	nt.fire()
	if n := nt.store.Note(noteID(0)); nt.text() != "theirs" || n == nil || !n.Modified.Equal(mod) {
		t.Errorf("showing %q, listed %+v", nt.text(), n)
	}
	if strings.Contains(strings.Join(nt.others(t), ""), "one") {
		t.Error("the old text kept")
	}
}

func TestNotesMergedAndPinnedFromElsewhere(t *testing.T) {
	trash := useFakeTrash(t)
	nt := notesTester(t, "one", "two", "three")
	nt.answerOffers(take)
	l := notesLocal{nt.notesWindow}

	// The note another Mac has under another name takes the place of this
	// one, its text the same: nothing is said, nor in the Trash.
	to := noteID(7)
	if err := l.Put(to, []byte("one"), notesNow, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Merge(noteID(0), to, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if nt.cur == nil || nt.cur.id != to || nt.store.Note(noteID(0)) != nil || nt.notice != nil {
		t.Errorf("showing %+v, said %+v", nt.cur, nt.notice)
	}
	if left, _ := os.ReadDir(trash); len(left) != 0 {
		t.Error("in the Trash")
	}

	// Pins, only over those it knows.
	if err := nt.store.SetPinned(noteID(1), true); err != nil {
		t.Fatal(err)
	}
	if l.SetPins(nil, []string{noteID(2)}) {
		t.Error("pinned over another pin")
	}
	want := []string{noteID(2), noteID(1)}
	if !l.SetPins(l.Pins(), want) || !slices.Equal(l.Pins(), want) {
		t.Errorf("pinned %v", l.Pins())
	}
	if l.SetPins(want, []string{"none"}) {
		t.Error("a note not here pinned")
	}

	// A note counts as being written till a while after the last key.
	if l.Writing(to) {
		t.Error("written, nobody typing")
	}
	now := notesNow
	nt.now = func() time.Time { return now }
	nt.typ("!")
	if !l.Writing(to) {
		t.Error("typed in, not written")
	}
	nt.fire()
	if !l.Writing(to) {
		t.Error("just saved, not written")
	}
	now = now.Add(time.Minute)
	if l.Writing(to) || l.Writing(noteID(1)) {
		t.Error("written, long after")
	}
}

func TestFolderSumSeesAnotherFile(t *testing.T) {
	// A file put in another's place, of its size and time, is a change.
	dir := t.TempDir()
	at := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	put := func(name, text string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(dir, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	put("a.md", "- [ ] milk")
	f := newFolderSum(dir)
	if f.changed() {
		t.Error("nothing changed")
	}
	put(".tmp", "- [x] milk")
	if err := os.Rename(filepath.Join(dir, ".tmp"), filepath.Join(dir, "a.md")); err != nil {
		t.Fatal(err)
	}
	if !f.changed() {
		t.Error("the other file is not seen")
	}
}
