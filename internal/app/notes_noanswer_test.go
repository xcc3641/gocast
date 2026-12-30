package app

import (
	"testing"
	"time"

	"gocast/internal/notesync"
)

// The page may not answer a text offered (an error in it, a message lost):
// what waits for it is told so in the end, for the sync, which has one
// goroutine, to go on with the other notes.
func TestNotesPageDoesNotAnswer(t *testing.T) {
	useFakeTrash(t)
	nt := notesTester(t, "one", "two")
	nt.pageLoaded = true // and nt.sent answers nothing
	done := make(chan error, 1)
	go func() { done <- notesLocal{nt.notesWindow}.Trash(noteID(0), []byte("one")) }()
	// The timers of the window, which the tests hold, run all the while.
	for range 40 {
		select {
		case err := <-done:
			if err != notesync.ErrChanged {
				t.Errorf("without an answer: %v", err)
			}
			return
		case <-time.After(50 * time.Millisecond):
			nt.post(nt.fire)
		}
	}
	t.Error("the sync waits for the page for good: no note is synced until Gocast is opened again")
}
