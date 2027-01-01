// Package notesync keeps the notes' folder the same as the folder Gocast
// in iCloud Drive, for the user's other Macs to have the notes too. The
// notes stay in Gocast's own folder, which the notes window reads and
// writes; a reconcile in the background compares each note here and in
// iCloud with what they were when last the same, and never loses a text:
// changed on both sides, both are kept.
package notesync

import (
	"errors"
	"time"
)

// FolderName is the folder's name in iCloud Drive.
const FolderName = "Gocast"

// State is how syncing stands (copy.md 25.2, design.md 4.4).
type State int

const (
	Off          State = iota
	Asking             // the system asks whether Gocast may read iCloud Drive
	Syncing            // reading, writing, or waiting for iCloud to send or fetch
	Synced             // the same on both sides, and sent
	Offline            // no network: goes on by itself
	NoPermission       // the system doesn't let Gocast read iCloud Drive
	NoDrive            // not signed in, or iCloud Drive off
	Full               // no room left in iCloud
	Missing            // many notes gone from iCloud, or the folder: paused
	Failed             // anything else, several times over: tried again later
	Lost               // iCloud Drive was read since Gocast opened, and can't be now
)

// NeedsUser reports whether only the user can make syncing go on: the
// notes window says so (copy.md 25.3).
func (s State) NeedsUser() bool {
	return s == NoPermission || s == Lost || s == NoDrive || s == Full || s == Missing
}

// Status is the state, and how many notes are Missing.
type Status struct {
	State State
	Notes int
}

// Errors a Cloud gives, for the state to say them.
var (
	ErrNoDrive      = errors.New("iCloud Drive is off")
	ErrNoPermission = errors.New("no permission to read iCloud Drive")
	ErrFull         = errors.New("iCloud storage is full")
	ErrNoFolder     = errors.New("the folder is not in iCloud Drive")
	// ErrNotHere is a file not downloaded: its text is only in iCloud.
	ErrNotHere = errors.New("not downloaded")
	// ErrChanged is a file that is no longer what the caller knows: left
	// as it is.
	ErrChanged = errors.New("changed meanwhile")
)

// Item is a file of the folder in iCloud Drive.
type Item struct {
	Name     string // as it is once downloaded: "a.md", also for ".a.md.icloud"
	Size     int64
	Modified time.Time // zero where that is not known
	// Changed is another each time the file is, whatever its size and its
	// time are: what stands in for one not downloaded has one of its own.
	Changed int64
	// Folder is what has the name but is no file: a folder, or a link.
	Folder bool
	// Here reports whether its text is on this Mac: false, it is in
	// iCloud alone, and reading it would wait for the network.
	Here bool
	// Stale: iCloud has another text of it, not on this Mac yet, which
	// Fetch asks for. It is not Here then.
	Stale bool
	// Sent reports whether iCloud has it as it is here. Right after a
	// write it may still say so of the text before.
	Sent bool
	// Err is why it could not be sent, nil for none: ErrFull or another.
	Err error
	// Conflicts reports whether iCloud keeps other versions of it, made on
	// other devices, that no one has settled.
	Conflicts bool
}

// Version is another version of a file, which iCloud put aside.
type Version struct {
	Data     []byte
	Modified time.Time
}

// Cloud is the folder Gocast in iCloud Drive. Its methods are called on
// one goroutine, never the main thread's: each may block, the first for as
// long as the system asks the user for permission. They never wait for a
// download.
type Cloud interface {
	// ErrNotHere from any of them but Read is the folder itself, not
	// downloaded; ErrNoFolder the whole folder gone.
	//
	// Open checks that iCloud Drive is on (ErrNoDrive), that Gocast may
	// read it (ErrNoPermission) and that the folder is there
	// (ErrNoFolder); create makes the folder when it is not.
	Open(create bool) error
	// List lists what is in the folder, or in its folder sub ("" for the
	// folder itself).
	List(sub string) ([]Item, error)
	// Read reads the file name ("a.md", "sub/b.json"): ErrNotHere, not
	// downloaded; fs.ErrNotExist, not there.
	Read(name string) ([]byte, time.Time, error)
	// Write writes the file name whole, modified at mod, if it is still
	// was (nil for not there), else ErrChanged; iCloud does not change it
	// in between.
	Write(name string, data []byte, mod time.Time, was []byte) error
	// Remove removes the file name, if it is still was, likewise.
	Remove(name string, was []byte) error
	// Fetch asks iCloud to download the file name, and returns at once.
	Fetch(name string) error
	// Conflicts are the other versions of the file name; Settle tells
	// iCloud that they are dealt with, and may be forgotten.
	Conflicts(name string) ([]Version, error)
	Settle(name string) error
	// Account is whose iCloud Drive it is, nil for not known, and whether
	// that is who it was, nil for not known either.
	Account(was []byte) (now []byte, same bool)
	// Online reports whether the Mac has a network.
	Online() bool
}

// Local is the notes' folder here, as the notes window has it. Its methods
// are called on the sync's goroutine.
type Local interface {
	// Dir is the folder, which the sync reads itself.
	Dir() string
	// Put writes the note id, modified at mod, if its file is still was
	// (nil for none), else ErrChanged. What is typed in the window and not
	// saved yet stays there: its save keeps both.
	Put(id string, md []byte, mod time.Time, was []byte) error
	// Trash moves the note id to the Trash, if its file is still was and
	// the window has nothing of it unsaved, else ErrChanged.
	Trash(id string, was []byte) error
	// Merge does away with the note id, if its file is still was: the note
	// to, just put here, has the same text, and shows in its place.
	Merge(id, to string, was []byte) error
	// Writing reports whether the note id is being written in the window
	// just now: its text stays in the note, whichever is the newer.
	Writing(id string) bool
	// Kept says that other is the other copy of the note id, both here:
	// changed in two places.
	Kept(id, other string)
	// Pins are the notes pinned, in order; SetPins pins these, and those
	// alone, if they are still was, and reports whether it did.
	Pins() []string
	SetPins(was, ids []string) bool
}
