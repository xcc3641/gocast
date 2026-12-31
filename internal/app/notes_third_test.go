package app

import (
	"testing"
	"time"

	"gocast/internal/notes"
)

// Findings of the third review; each test fails until its finding is fixed.

// The page takes a line added from the command line only after it was given
// up, as the sync asks for the same note to go to the Trash: the sync is told
// something in the end. Its one goroutine waits for it (notesLocal.onMain).
func TestThirdSyncIsAlwaysAnswered(t *testing.T) {
	useFakeTrash(t)
	nt := notesTester(t, "one", "two")
	nt.pageLoaded = true
	nt.appendNote(noteID(0), "x", func(error) {})
	late := nt.last("notes.offer").(pageOffer)
	nt.fire()   // offerWait
	nt.giveUp() // appendWait
	said := 0
	nt.trashFor(noteID(0), []byte("one"), func(error) { said++ })
	asked := nt.last("notes.offer").(pageOffer)
	if asked.Base == late.Base || said != 0 {
		t.Fatal("the page is not asked")
	}
	// The page answers all, in the order it was asked.
	seen := map[uint64]bool{}
	for range 5 {
		for _, e := range nt.events {
			if o, ok := e.payload.(pageOffer); ok && o.Base >= late.Base && !seen[o.Base] {
				seen[o.Base] = true
				nt.pageTook(o.Key, o.Base, true)
			}
		}
	}
	for range 10 {
		nt.fire()
	}
	if said != 1 {
		t.Errorf("the sync was told %d times: it waits for ever", said)
	}
}

// Two texts of one second come one after the other: the window shows the last.
func TestThirdTwoTextsOfOneSecond(t *testing.T) {
	nt := notesTester(t, "one", "two")
	nt.answerOffers(take)
	at := notesNow.Add(time.Hour)
	was := "one"
	for _, text := range []string{"theirs", "theirs, and more"} {
		if err := (notesLocal{nt.notesWindow}).Put(noteID(0), []byte(text), at, []byte(was)); err != nil {
			t.Fatal(err)
		}
		was = text
		nt.fire()
		nt.rescan()
	}
	if n := nt.store.Note(noteID(0)); n.Sum != notes.Sum([]byte("theirs, and more")) {
		t.Fatal("not in the list")
	}
	if nt.text() != "theirs, and more" {
		t.Errorf("the file has %q, the window shows %q", was, nt.text())
	}
}
