package app

// keptBoth says that the note id was changed in two places, both kept, the
// other as the note other (copy.md 25.4).
func (n *notesWindow) keptBoth(id, other string) {}

// deletedElsewhere says that the note showing was deleted on another
// device.
func (n *notesWindow) deletedElsewhere(title string) {}
