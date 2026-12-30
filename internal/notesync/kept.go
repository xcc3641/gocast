package notesync

import (
	"errors"
	"hash/fnv"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"gocast/internal/notes"
)

const (
	// keptDir is the folder, beside the state's file, of the texts that gave
	// way to something from elsewhere: a file each, named by its sum. iCloud
	// may have had such a text put aside, and lose it before it says so.
	keptDir = "notes-kept"
	// keptFor is how long each stays there.
	keptFor = 30 * 24 * time.Hour
	// keptOfEach is how many of one note stay, besides those with something
	// typed here that is nowhere else: a note may be written elsewhere for
	// hours, another text every few seconds.
	keptOfEach = 50
	// purgeEvery is how often those too old are looked for.
	purgeEvery = time.Hour
)

// keptText is a text in keptDir, and what is still to be done about it.
type keptText struct {
	Of   string    `json:"of"`   // the note that had it
	Name string    `json:"name"` // as its file spelled that
	Sum  string    `json:"sum"`
	Mod  int64     `json:"mod,omitempty"`
	At   time.Time `json:"at"` // when it gave way
	// Lost are the lines typed here that what took its place did not have:
	// should the note be deleted, the text goes to the Trash too (trashLost).
	// None any more once it did, or a note has it.
	Lost []uint32 `json:"lost,omitempty"`
	// InTrash: it was the note's last text, which is in the Trash.
	InTrash bool `json:"inTrash,omitempty"`
	// As is the note it is made for the Trash, and Placed that its file was
	// there: Gocast may quit at each step.
	As     string `json:"as,omitempty"`
	Placed bool   `json:"placed,omitempty"`
}

// flush has the disk have what was written to f, or done in the folder f.
var flush = (*os.File).Sync

func flushPath(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return flush(f)
}

// --- Lines ---

// marks are what may stand before what a line says: a task ticked elsewhere
// is no text lost.
var marks = regexp.MustCompile(`^[\s>#]*(?:(?:[-*+]|\d+[.)])\s+(?:\[[ xX]\]\s+)?)?`)

func bare(line string) string { return strings.TrimSpace(marks.ReplaceAllString(line, "")) }

// linesOf are the lines of text that are not blank, each as one has it.
func linesOf(text []byte, as func(string) string) map[string]bool {
	all := map[string]bool{}
	for line := range strings.Lines(string(text)) {
		if line = as(line); line != "" {
			all[line] = true
		}
	}
	return all
}

func lineSum(line string) uint32 {
	h := fnv.New32a()
	h.Write([]byte(line))
	return h.Sum32()
}

// goesOn reports whether a line new in now begins with line: more was
// written on it.
func goesOn(line string, was, now map[string]bool) bool {
	for l := range now {
		if strings.HasPrefix(l, line) && !was[l] {
			return true
		}
	}
	return false
}

// within reports whether all the text was says is in now, line by line.
func within(was, now []byte) bool {
	a, b := linesOf(was, strings.TrimSpace), linesOf(now, strings.TrimSpace)
	for line := range a {
		if !b[line] && !goesOn(line, a, b) {
			return false
		}
	}
	return true
}

// follow says what it is for the text now, from elsewhere, to take the place
// of was in the note of r: which lines typed here are lost, and which of
// now's came from elsewhere (record.Came).
func (s *Sync) follow(r *record, was, now []byte) (lost, came []uint32) {
	a, b := linesOf(was, bare), linesOf(now, bare)
	var typed []string
	for line := range a {
		if !slices.Contains(r.Came, lineSum(line)) {
			typed = append(typed, line)
		}
	}
	here := map[uint32]bool{} // typed here, as far as is known
	for _, k := range s.st.Kept {
		for _, sum := range k.Lost {
			here[sum] = true
		}
	}
	for _, line := range typed {
		here[lineSum(line)] = true
		if !b[line] && !goesOn(line, a, b) {
			lost = append(lost, lineSum(line))
		}
	}
	for line := range b {
		more := !a[line] && slices.ContainsFunc(typed, func(t string) bool { return strings.HasPrefix(line, t) })
		if sum := lineSum(line); !more && !here[sum] {
			came = append(came, sum)
		}
	}
	slices.Sort(lost)
	slices.Sort(came)
	return lost, came
}

// --- Keeping ---

func (s *Sync) keptPath(sum string) string {
	return filepath.Join(filepath.Dir(s.o.File), keptDir, sum+notes.Ext)
}

// guard keeps text, about to give way to something from elsewhere or to go,
// as k says of it. It is on the disk once there is no error; with one, the
// text is to stay where it is.
func (s *Sync) guard(k keptText, text []byte) error {
	if len(text) == 0 {
		return nil
	}
	k.Sum, k.At = notes.Sum(text), s.now()
	path := s.keptPath(k.Sum)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := writeFile(path, text); err != nil {
		return err
	}
	if err := os.Chtimes(path, k.At, k.At); err != nil {
		return err
	}
	if err := errors.Join(flushPath(path), flushPath(dir)); err != nil {
		return err
	}
	i := slices.IndexFunc(s.st.Kept, func(o keptText) bool { return o.Of == k.Of && o.Sum == k.Sum })
	if i >= 0 {
		was := s.st.Kept[i]
		if k.As, k.Placed = was.As, was.Placed; k.Lost == nil {
			k.Lost = was.Lost
		}
		s.st.Kept = slices.Delete(s.st.Kept, i, i+1)
	}
	s.st.Kept = append(s.st.Kept, k)
	s.thin(k.Of)
	if !s.save() {
		return errors.New("what the sync knows can't be written")
	}
	return flushPath(s.o.File)
}

// keepRead keeps what was read in iCloud Drive and is in no note as the pass
// ends, having to wait: it may be gone from there by the next.
func (p *pass) keepRead() {
	if len(p.read) == 0 {
		return
	}
	here := map[string]bool{}
	for _, l := range p.local {
		here[l.sum] = true
	}
	for id, c := range p.read {
		if r := p.s.st.Notes[id]; here[c.sum] || r != nil && r.Base == c.sum || p.s.isKept(id, c.sum) {
			continue
		}
		if err := p.keepSeen(id, noteID(c.name), c.data, c.time()); err != nil {
			log.Printf("notes sync: %v", err)
		}
	}
}

// keepSeen keeps a text of the note id that is not here.
func (p *pass) keepSeen(id, name string, text []byte, mod time.Time) error {
	if p.s.isKept(id, notes.Sum(text)) {
		return nil
	}
	return p.s.guard(keptText{Of: id, Name: name, Mod: mod.UnixNano()}, text)
}

func (s *Sync) isKept(id, sum string) bool {
	return slices.ContainsFunc(s.st.Kept, func(k keptText) bool { return k.Of == id && k.Sum == sum })
}

// thin forgets the oldest texts of the note id over keptOfEach, but those
// that may have to go to the Trash.
func (s *Sync) thin(id string) {
	n := 0
	for _, k := range slices.Backward(s.st.Kept) {
		if k.Of == id && k.Lost == nil && !k.InTrash {
			n++
		}
	}
	s.st.Kept = slices.DeleteFunc(s.st.Kept, func(k keptText) bool {
		if k.Of != id || k.Lost != nil || k.InTrash || n <= keptOfEach {
			return false
		}
		n--
		if !slices.ContainsFunc(s.st.Kept, func(o keptText) bool { return o.Sum == k.Sum && o.Of != k.Of }) {
			_ = os.Remove(s.keptPath(k.Sum))
		}
		return true
	})
}

// purge removes the texts kept for long enough, now and then; the sync may
// be off, and the state not read.
func (s *Sync) purge() {
	now := s.now()
	if d := now.Sub(s.purged); d >= 0 && d < purgeEvery {
		return
	}
	s.purged = now
	if s.st != nil {
		s.st.Kept = slices.DeleteFunc(s.st.Kept, func(k keptText) bool { return now.Sub(k.At) >= keptFor })
	}
	dir := filepath.Dir(s.keptPath(""))
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("notes sync: %v", err)
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) >= keptFor {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				log.Printf("notes sync: %v", err)
			}
		}
	}
}

// --- To the Trash ---

// lookKept looks at the texts kept as a pass begins: one that a note here has
// is found, and one half way to the Trash is no note.
func (p *pass) lookKept() {
	by := map[string]string{}
	for id, l := range p.local {
		by[l.sum] = id
	}
	for i := range p.s.st.Kept {
		k := &p.s.st.Kept[i]
		if p.local[k.Of] != nil {
			k.InTrash = false // the note is back, or its text never went
		}
		if k.Lost == nil {
			continue
		}
		if as := key(k.As); k.As != "" && p.local[as] != nil {
			if p.local[as].sum == k.Sum {
				delete(p.local, as)
				continue
			}
			k.found() // changed meanwhile: a note, which has it
		} else if id, ok := by[k.Sum]; ok {
			k.found()
			if r := p.s.st.Notes[id]; r != nil {
				r.Came = nil // it was typed here, wherever the note came from
			}
		}
	}
}

// found notes that nothing more is to be done about the text.
func (k *keptText) found() { k.Lost, k.As, k.Placed = nil, "", false }

// trashLost puts into the Trash the texts typed here that gave way to
// another in a note deleted since, and are in no note: the user looks there
// for what was in it.
func (p *pass) trashLost() {
	st := p.s.st
	of := map[string][]*keptText{} // by the notes that are gone
	for i := range st.Kept {
		k := &st.Kept[i]
		if k.Lost == nil || p.noFolder {
			continue
		}
		if k.As != "" { // under way: its file is no note, though the other is back
			of[k.Of] = append(of[k.Of], k)
			continue
		}
		if p.local[k.Of] != nil || p.cloud[k.Of] != nil || p.taken[k.Of] {
			continue
		}
		if d, ok := st.Mine.deleted(k.Of); ok && d.At.Sub(k.At) >= lately {
			k.found() // deleted here, by someone who had seen it without
			continue
		}
		of[k.Of] = append(of[k.Of], k)
	}
	if len(of) == 0 {
		return
	}
	here := map[uint32]bool{} // the lines the notes have
	add := func(to map[uint32]bool, text []byte) {
		for line := range linesOf(text, bare) {
			to[lineSum(line)] = true
		}
	}
	for _, l := range p.local {
		if l.sum == "" {
			continue
		}
		if data, err := p.s.readLocal(l); err == nil {
			add(here, data)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(of)) {
		have := maps.Clone(here)
		for _, k := range st.Kept {
			if k.Of == id && k.InTrash {
				if data, err := os.ReadFile(p.s.keptPath(k.Sum)); err == nil {
					add(have, data)
				}
			}
		}
		// The one with most of what is missing first: of many texts of one
		// note, few have it all.
		for left := of[id]; len(left) > 0; {
			most, at := -1, 0
			for i, k := range left {
				n := 0
				for _, sum := range k.Lost {
					if !have[sum] {
						n++
					}
				}
				if k.As != "" {
					n = len(k.Lost) + 1<<30 // under way
				}
				if n > most {
					most, at = n, i
				}
			}
			k := left[at]
			left = slices.Delete(left, at, at+1)
			if most == 0 {
				k.found()
				continue
			}
			text, err := p.trashKept(k)
			if err != nil {
				p.fail(err)
				break
			}
			add(have, text)
		}
	}
}

// trashKept puts the text k into the Trash, as a note of its own: it goes
// there from the notes' folder, for Put Back to bring it back to it.
func (p *pass) trashKept(k *keptText) ([]byte, error) {
	text, err := os.ReadFile(p.s.keptPath(k.Sum))
	if errors.Is(err, fs.ErrNotExist) {
		k.found() // someone removed it
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	is := func(id string) bool {
		there, err := os.ReadFile(filepath.Join(p.s.local.Dir(), id+notes.Ext))
		return err == nil && string(there) == string(text)
	}
	errSave := errors.New("what the sync knows can't be written")
	if k.As == "" {
		base := notes.CopyID(k.Name, text)
		as := base
		for i := 2; ; i++ {
			_, err := os.Lstat(filepath.Join(p.s.local.Dir(), as+notes.Ext))
			if errors.Is(err, fs.ErrNotExist) && p.cloud[key(as)] == nil && !p.taken[key(as)] {
				break
			}
			as = base + "-" + itoa(i)
		}
		if k.As = as; !p.s.save() {
			k.As = ""
			return nil, errSave
		}
	}
	if !k.Placed {
		if !is(k.As) {
			if err := p.put(k.As, text, time.Unix(0, k.Mod), nil); err != nil {
				return nil, err
			}
		}
		if k.Placed = true; !p.s.save() {
			return nil, errSave
		}
	}
	if is(k.As) { // else it went as Gocast quit
		if err := p.s.local.Trash(k.As, text); err != nil {
			// No note in the meantime: put there again the next time.
			if k.Placed = false; p.s.save() {
				_ = os.Remove(filepath.Join(p.s.local.Dir(), k.As+notes.Ext))
			}
			return nil, err
		}
	}
	log.Printf("notes sync: a text of %s that was in no note is in the Trash", k.Of)
	k.found()
	p.s.save()
	return text, nil
}
