package app

import (
	"testing"

	"gocast/internal/notesync"
)

// The page may not answer a text offered (an error in it, a message lost):
// what waits for it is told so in the end, for the sync, which has one
// goroutine, to go on with the other notes.
func TestNotesPageDoesNotAnswer(t *testing.T) {
	useFakeTrash(t)
	nt := notesTester(t, "one", "two")
	nt.pageLoaded = true // and nt.sent answers nothing
	var said []error
	nt.trashFor(noteID(0), []byte("one"), func(err error) { said = append(said, err) })
	if len(said) != 0 {
		t.Fatalf("not waited for: %v", said)
	}
	nt.fire() // offerWait
	if len(said) != 1 || said[0] != notesync.ErrChanged {
		t.Errorf("without an answer: %v", said)
	}
}
