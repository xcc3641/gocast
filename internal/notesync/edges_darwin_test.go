package notesync

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"howett.net/plist"
)

// onDisk is a Mac whose iCloud Drive is a folder on the disk.
func onDisk(t *testing.T) (*simMac, *icloud, *Sync) {
	m := newWorld(t, 1, 1).macs[0]
	c, _ := testCloud(t)
	s := New(Options{Local: m, Cloud: c, File: filepath.Join(t.TempDir(), "state.json"), Now: func() time.Time { return m.w.now }})
	s.load()
	return m, c, s
}

// A note with the name of a folder in iCloud Drive gets another name.
func TestFolderNamedAsNote(t *testing.T) {
	m, c, s := onDisk(t)
	m.write("a", "a note")
	do(t, os.Mkdir(filepath.Join(c.root, "a.md"), 0o755))
	for range 5 {
		m.w.now = m.w.now.Add(time.Minute)
		if _, err := s.run(); err == nil {
			return
		}
	}
	_, err := s.run()
	t.Errorf("Failed for good: %v", err)
}

// A file in iCloud Drive that may not be read stops no other note.
func TestUnreadableOnDisk(t *testing.T) {
	m, c, s := onDisk(t)
	put(t, c, "locked.md", "x")
	do(t, os.Chmod(filepath.Join(c.root, "locked.md"), 0))
	if _, err := os.ReadFile(filepath.Join(c.root, "locked.md")); err == nil {
		t.Skip("root reads everything")
	}
	m.write("a", "a note")
	for range 5 {
		m.w.now = m.w.now.Add(time.Minute)
		s.run()
	}
	is(t, c, "a.md", "a note")
}

// A note whose file in iCloud Drive changes its name in capitals alone is
// still sent.
func TestNameInOtherCaseOnDisk(t *testing.T) {
	m, c, s := onDisk(t)
	m.write("note", "one")
	run := func() {
		for range 10 {
			m.w.now = m.w.now.Add(20 * time.Second)
			s.run()
		}
	}
	run()
	do(t, os.Rename(filepath.Join(c.root, "note.md"), filepath.Join(c.root, "Note.md")))
	run()
	m.write("note", "one, two")
	run()
	is(t, c, "note.md", "one, two")
}

// A file macOS 13 took off the Mac to save room, which nobody changed, is
// not downloaded again.
func TestStubNotDownloaded(t *testing.T) {
	m, c, s := onDisk(t)
	m.write("a", "a note")
	for range 5 {
		m.w.now = m.w.now.Add(20 * time.Second)
		s.run()
	}
	do(t, os.Remove(filepath.Join(c.root, "a.md")))
	stub, err := plist.Marshal(map[string]any{"NSURLFileSizeKey": len("a note")}, plist.BinaryFormat)
	do(t, err)
	put(t, c, ".a.md.icloud", string(stub))
	s.run()
	if _, ok := s.fetched["a.md"]; ok {
		t.Error("a file nobody changed is downloaded again")
	}
}
