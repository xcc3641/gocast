package notes

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// Ext is the extension of a note's file.
const Ext = ".md"

// indexName is the folder's small index: the notes pinned, in the order
// they were pinned, and the note shown last. Hidden, for the folder to
// show the notes alone.
const indexName = ".gocast-notes.json"

// Note is a note as the list of notes knows it: its file's name without
// .md (its ID, from when it was made: the title may change, the name
// does not), when it last changed, and its text as plain lines, for the
// title and the search.
type Note struct {
	ID       string
	Modified time.Time
	// Lines are the note's lines as plain text, without the Markdown
	// around them (Plain); lower the same in lower case, for the search.
	Lines, lower []string
	// Sum tells its text from any other (Sum).
	Sum string
	// size, stamp and info are what the file was when read: read again
	// only when one changed, or another file is in its place.
	size  int64
	stamp time.Time
	info  fs.FileInfo
}

// Title is the note's first line, "" for none (Untitled).
func (n *Note) Title() string {
	if len(n.Lines) == 0 {
		return ""
	}
	return n.Lines[0]
}

// Store is the folder of the notes and its index. Its methods are
// called on one goroutine (the main thread); Write, which writes a
// note's file, on any.
type Store struct {
	dir    string
	notes  map[string]*Note
	pinned []string
	last   string
	// copies are the notes kept as the other copy of one edited in two
	// places (SetCopy), with what each is known by.
	copies map[string]otherCopy
	// Trash moves a file to the Trash (the system's, in Gocast), from
	// where Finder's Put Back brings it back.
	Trash func(path string) error
}

// Open is the store of the folder dir, which it does not create: the
// first note written does (design.md 11.1).
func Open(dir string) *Store {
	return &Store{dir: dir, notes: map[string]*Note{}, Trash: func(string) error { return errors.ErrUnsupported }}
}

// Dir is the folder of the notes.
func (s *Store) Dir() string { return s.dir }

// Path is the file of the note id.
func (s *Store) Path(id string) string { return filepath.Join(s.dir, id+Ext) }

type index struct {
	Pinned []string             `json:"pinned,omitempty"`
	Last   string               `json:"last,omitempty"`
	Copies map[string]otherCopy `json:"copies,omitempty"`
}

// otherCopy is what a note kept as the other copy of the note Of was, and
// what that one was, by their texts' sums.
type otherCopy struct {
	Of    string `json:"of"`
	Sum   string `json:"sum"`
	OfSum string `json:"ofSum"`
}

// Scan reads the folder again: the notes that came (as Put Back brings
// a note back from the Trash) and went, and those that changed, which
// it reads again; the others it keeps as they were. It reports whether
// the notes changed. A folder that is not there yet has no notes.
func (s *Store) Scan() (bool, error) {
	entries, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		changed := len(s.notes) > 0
		s.notes, s.pinned, s.last, s.copies = map[string]*Note{}, nil, "", nil
		return changed, nil
	}
	if err != nil {
		return false, err
	}
	changed := false
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, Ext) || strings.HasPrefix(name, ".") {
			continue
		}
		id := strings.TrimSuffix(name, Ext)
		info, err := e.Info()
		if err != nil {
			continue
		}
		seen[id] = true
		was := s.notes[id]
		same := was != nil && was.size == info.Size() && was.stamp.Equal(info.ModTime())
		if same && os.SameFile(was.info, info) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			continue
		}
		if same && was.Sum == Sum(data) {
			was.info = info
			continue
		}
		n := noteOf(id, string(data), info.ModTime(), info.Size())
		n.info = info
		s.notes[id] = n
		changed = true
	}
	for id := range s.notes {
		if !seen[id] {
			delete(s.notes, id)
			changed = true
		}
	}
	var ix index
	if data, err := os.ReadFile(filepath.Join(s.dir, indexName)); err == nil {
		_ = json.Unmarshal(data, &ix) // damaged: nothing pinned
	}
	// A note back from the Trash is no longer pinned: deleting it unpinned
	// it (copy.md 16.6).
	pinned := slices.DeleteFunc(ix.Pinned, func(id string) bool { return s.notes[id] == nil })
	pinned = slices.Compact(pinned)
	if !slices.Equal(pinned, s.pinned) {
		s.pinned, changed = pinned, true
	}
	s.last = ix.Last
	s.copies = ix.Copies
	return changed, nil
}

// noteOf is the note id of the Markdown md, its file modified at stamp.
func noteOf(id, md string, stamp time.Time, size int64) *Note {
	lines := Plain(md)
	lower := make([]string, len(lines))
	for i, l := range lines {
		lower[i] = strings.ToLower(l)
	}
	return &Note{ID: id, Modified: stamp, Lines: lines, lower: lower, Sum: Sum([]byte(md)), size: size, stamp: stamp}
}

// Sum tells a text from any other: the first half of its SHA-256.
func Sum(md []byte) string {
	sum := sha256.Sum256(md)
	return hex.EncodeToString(sum[:16])
}

// Note is the note id, nil if there is none.
func (s *Store) Note(id string) *Note { return s.notes[id] }

// Len is how many notes there are.
func (s *Store) Len() int { return len(s.notes) }

// List lists the notes: those pinned, in the order they were pinned,
// then the others, those changed last first (design.md 11.6).
func (s *Store) List() []*Note {
	out := make([]*Note, 0, len(s.notes))
	for _, id := range s.pinned {
		out = append(out, s.notes[id])
	}
	var rest []*Note
	for id, n := range s.notes {
		if !slices.Contains(s.pinned, id) {
			rest = append(rest, n)
		}
	}
	slices.SortFunc(rest, func(a, b *Note) int {
		if c := b.Modified.Compare(a.Modified); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	})
	return append(out, rest...)
}

// Pinned reports whether the note id is pinned.
func (s *Store) Pinned(id string) bool { return slices.Contains(s.pinned, id) }

// PinnedIDs are the notes pinned, in the order they were pinned: ⌘1 opens
// the first.
func (s *Store) PinnedIDs() []string { return slices.Clone(s.pinned) }

// SetPinned pins the note id, last, or unpins it, and saves the index.
func (s *Store) SetPinned(id string, on bool) error {
	if s.notes[id] == nil || s.Pinned(id) == on {
		return nil
	}
	if on {
		s.pinned = append(s.pinned, id)
	} else {
		s.pinned = slices.DeleteFunc(s.pinned, func(p string) bool { return p == id })
	}
	return s.saveIndex()
}

// SetPins has the notes ids pinned, in that order, and no other; those not
// here are left out. It reports whether that changed any.
func (s *Store) SetPins(ids []string) (bool, error) {
	pinned := slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return s.notes[id] == nil })
	if slices.Equal(pinned, s.pinned) {
		return false, nil
	}
	s.pinned = pinned
	return true, s.saveIndex()
}

// Last is the note shown last, "" for none or one gone.
func (s *Store) Last() string {
	if s.notes[s.last] == nil {
		return ""
	}
	return s.last
}

// SetLast notes that the note id shows, for the window to show it next
// time, Gocast quit meanwhile (design.md 11.1); kept for a note that is
// not written yet only once it is.
func (s *Store) SetLast(id string) error {
	if s.last == id || s.notes[id] == nil {
		return nil
	}
	s.last = id
	return s.saveIndex()
}

// SetCopy notes that the note id is the other copy of the note of, both
// in the list as they are now, until either changes (Copy).
func (s *Store) SetCopy(id, of string) error {
	a, b := s.notes[id], s.notes[of]
	if a == nil || b == nil {
		return nil
	}
	copies := map[string]otherCopy{id: {Of: of, Sum: a.Sum, OfSum: b.Sum}}
	for k := range s.copies {
		if k != id && s.Copy(k) {
			copies[k] = s.copies[k] // those said no more are forgotten
		}
	}
	s.copies = copies
	return s.saveIndex()
}

// Copy reports whether the note id is the other copy of another, neither
// changed nor gone since (copy.md 25.4).
func (s *Store) Copy(id string) bool {
	c, ok := s.copies[id]
	if !ok {
		return false
	}
	a, b := s.notes[id], s.notes[c.Of]
	return a != nil && b != nil && a.Sum == c.Sum && b.Sum == c.OfSum
}

func (s *Store) saveIndex() error {
	data, err := json.MarshalIndent(index{Pinned: s.pinned, Last: s.last, Copies: s.copies}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	return writeFile(filepath.Join(s.dir, indexName), append(data, '\n'))
}

// NewID is the ID of a note made at now: its date and time, with a
// number after it should another have them.
func (s *Store) NewID(now time.Time) string {
	base := now.Format("2006-01-02-150405")
	id := base
	for i := 2; s.notes[id] != nil || fileExists(s.Path(id)); i++ {
		id = base + "-" + strconv.Itoa(i)
	}
	return id
}

func fileExists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// Write writes md as the note id's file, in the folder dir, creating
// the folder (0700) and the file (0600) the first time, whole or not at
// all, modified at mod (zero for now), and returns the file's info, for
// Written. It is safe to call on any goroutine, for one note at a time.
func Write(dir, id, md string, mod time.Time) (fs.FileInfo, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	tmp, err := tempFile(dir, []byte(md), true)
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp) // after the rename, nothing
	if !mod.IsZero() {
		if err := os.Chtimes(tmp, mod, mod); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(tmp)
	if err != nil {
		return nil, err
	}
	return info, os.Rename(tmp, filepath.Join(dir, id+Ext))
}

// copyID matches the end CopyID gives an ID, a number after it if there
// were two.
var copyID = regexp.MustCompile(`(-[0-9a-f]{8}(-\d+)?)+$`)

// maxCopyOf is how much of a note's ID, in bytes, is in its copy's: a
// file's name has 255 at most, and the disk may spell letters with accents
// longer.
const maxCopyOf = 160

// CopyID is the ID of md kept as the other copy of the note id: the same
// on every Mac that keeps it, for them not to make one each. A copy's own
// copy is named after the first note, by its start if the name would be too
// long for a file.
func CopyID(id string, md []byte) string { return CopyOf(id) + "-" + Sum(md)[:8] }

// CopyOf is the note id as it begins the name of what is made of it: that of
// the first note for a copy, cut if the name would be too long for a file.
func CopyOf(id string) string {
	id = norm.NFC.String(copyID.ReplaceAllString(id, ""))
	if len(id) > maxCopyOf {
		id = strings.ToValidUTF8(id[:maxCopyOf], "")
	}
	return id
}

// WriteCopy keeps md, modified at mod, as the other copy of the note id in
// the folder dir, and returns its ID (CopyID); a copy there already stays,
// md then beside it if it is not its text. It is safe to call on any
// goroutine.
func WriteCopy(dir, id string, md []byte, mod time.Time) (string, error) {
	tmp, err := tempFile(dir, md, true)
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	if err := os.Chtimes(tmp, mod, mod); err != nil {
		return "", err
	}
	base := CopyID(id, md)
	for i, name := 2, base; ; i, name = i+1, base+"-"+strconv.Itoa(i) {
		path := filepath.Join(dir, name+Ext)
		// A link, which fails where there is a file already.
		if err := os.Link(tmp, path); err == nil {
			return name, nil
		} else if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		if there, err := os.ReadFile(path); err == nil && bytes.Equal(there, md) {
			return name, nil
		}
	}
}

// writeFile replaces path with data through a temporary file renamed
// over it.
func writeFile(path string, data []byte) error {
	name, err := tempFile(filepath.Dir(path), data, false)
	if err != nil {
		return err
	}
	defer os.Remove(name) // after the rename, nothing
	return os.Rename(name, path)
}

// Flush has the disk have what was written to a file: a variable for the
// tests that write thousands.
var Flush = (*os.File).Sync

// tempFile writes data to a hidden file of its own in dir (0600); sure, it
// is on the disk before it returns: a file renamed over another before that
// may be empty after a power cut, both texts gone.
func tempFile(dir string, data []byte, sure bool) (string, error) {
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return "", err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(0o600)
	}
	if err == nil && sure {
		err = Flush(tmp)
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return "", err
	}
	return tmp.Name(), nil
}

// Written notes that Write wrote md as the note id, the file info: the
// list knows it as it was then, and the next Scan reads it again if it
// changed since.
func (s *Store) Written(id, md string, info fs.FileInfo) {
	n := noteOf(id, md, info.ModTime(), info.Size())
	n.info = info
	s.notes[id] = n
}

// Remove removes the note id's file and forgets it, unpinned: a note
// emptied, which nothing is lost of.
func (s *Store) Remove(id string) error {
	if s.notes[id] == nil {
		return nil
	}
	if err := os.Remove(s.Path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.forget(id)
}

// Delete moves the note id to the Trash and forgets it, unpinned.
func (s *Store) Delete(id string) error {
	if s.notes[id] == nil {
		return nil
	}
	if err := s.Trash(s.Path(id)); err != nil {
		return err
	}
	return s.forget(id)
}

// forget forgets the note id, unpinned, no longer the one shown last.
func (s *Store) forget(id string) error {
	delete(s.notes, id)
	was := len(s.pinned)
	s.pinned = slices.DeleteFunc(s.pinned, func(p string) bool { return p == id })
	if len(s.pinned) != was || s.last == id {
		if s.last == id {
			s.last = ""
		}
		return s.saveIndex()
	}
	return nil
}
