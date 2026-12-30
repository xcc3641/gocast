package app

import (
	"os"
	"path/filepath"
	"testing"
)

// A note that can't be written (the disk is full, the folder may not be
// written to) and is deleted: its text is in the Trash, or the note stays.
func TestNotesDeletedUnsaved(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(nt *notesTest) (text string)
	}{
		{"new", func(nt *notesTest) string {
			nt.newNote()
			nt.typ("typed here")
			nt.removeCurrent()
			return "typed here"
		}},
		{"changed", func(nt *notesTest) string {
			nt.typ(", and more")
			nt.removeCurrent()
			return "one, and more"
		}},
		{"changed, another showing", func(nt *notesTest) string {
			nt.typ(", and more")
			nt.showNote(noteID(1))
			nt.fire()
			nt.remove(noteID(0))
			return "one, and more"
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			trash := useFakeTrash(t)
			nt := notesTester(t, "one", "two")
			// The folder is another's: a file in it can't be made.
			dir := nt.store.Dir()
			if err := os.Chmod(dir, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(dir, 0o700) })
			nt.store.Trash = func(path string) error { // the system's can
				data, err := os.ReadFile(path)
				if err == nil {
					err = os.WriteFile(filepath.Join(trash, filepath.Base(path)), data, 0o600)
				}
				return err
			}
			text := c.do(nt)
			for _, d := range nt.byKey {
				if d.text == text { // it stays, and the window says why
					if nt.cur != d || !d.failed || nt.notice != nil {
						t.Errorf("showing %v, failed %v, says %+v", nt.cur == d, d.failed, nt.notice)
					}
					return
				}
			}
			entries, _ := os.ReadDir(trash)
			for _, e := range entries {
				if data, _ := os.ReadFile(filepath.Join(trash, e.Name())); string(data) == text {
					return
				}
			}
			t.Errorf("%q is nowhere: in the Trash %v, the window says %+v", text, entries, nt.notice)
		})
	}
}
