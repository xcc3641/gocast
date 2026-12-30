package notesync

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"howett.net/plist"
)

// A file macOS 13 has in iCloud alone, changed elsewhere to a text of the
// same size (a task ticked) between two looks at it, is downloaded: the sync
// does not say Synced with the old text here. Once it is, it is known.
func TestStubOfSameSize(t *testing.T) {
	m, c, s := onDisk(t)
	c.pretend = true
	m.write("a", "- [ ] milk")
	for range 5 {
		m.w.now = m.w.now.Add(20 * time.Second)
		s.run()
	}
	do(t, os.Remove(filepath.Join(c.root, "a.md")))
	stub, err := plist.Marshal(map[string]any{"NSURLFileSizeKey": len("- [x] milk")}, plist.BinaryFormat)
	do(t, err)
	put(t, c, ".a.md.icloud", string(stub))
	var st Status
	for range 5 {
		m.w.now = m.w.now.Add(20 * time.Minute)
		st, err = s.run()
	}
	if _, asked := s.fetched["a.md"]; !asked && st.State == Synced {
		t.Errorf("%v, %v, and what may be another text was never asked for", st, err)
	}
	do(t, os.Remove(filepath.Join(c.root, ".a.md.icloud")))
	put(t, c, "a.md", "- [x] milk")
	clear(s.fetched)
	for range 5 {
		m.w.now = m.w.now.Add(20 * time.Second)
		st, err = s.run()
	}
	if m.read("a") != "- [x] milk" || st.State != Synced || len(s.fetched) > 0 {
		t.Errorf("downloaded, %v, %v: %q, asked for %v", st, err, m.read("a"), s.fetched)
	}
}
