package app

// The sync of the notes with iCloud Drive, as the app shows and steers it
// (design.md 4.4, 11.14): Settings › Notes and the notes window ask here
// how it stands. The work is in internal/notesync.

import "gocast/internal/notesync"

// syncShips has the sync in this build: Settings › Notes, and what runs
// behind it. False, Gocast can be released before it is ready.
const syncShips = false

// noteSync runs the sync of the notes; nil in the tests that don't set
// one up, where it is off.
type noteSync interface {
	// Status is how the sync stands now; the app is told of a change by
	// syncChanged, on the main thread.
	Status() notesync.Status
	// SetOn turns the sync on or off, at once.
	SetOn(on bool)
	// Check looks again now: Gocast or Settings came to the front, or Try
	// Again was clicked.
	Check()
	// PutBack writes the notes missing from iCloud back there; TrashToo
	// moves them to the Trash here too. Either ends the pause.
	PutBack()
	TrashToo()
}

// syncStatus is how the sync of the notes stands.
func (g *gocast) syncStatus() notesync.Status {
	if g.noteSync == nil {
		return notesync.Status{}
	}
	return g.noteSync.Status()
}
