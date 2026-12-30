package notes

import "time"

// Of is the note id with the text md, changed at modified: one with text
// the store doesn't have yet.
func Of(id, md string, modified time.Time) *Note {
	return noteOf(id, md, modified, int64(len(md)))
}
