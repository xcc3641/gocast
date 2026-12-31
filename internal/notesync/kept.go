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
	"unicode"
	"unicode/utf8"

	"gocast/internal/notes"
)

const (
	// keptDir is the folder, beside the state's file, of the texts that gave
	// way to something from elsewhere: a file each, named by its sum. iCloud
	// may have had such a text put aside, and lose it before it says so.
	keptDir = "notes-kept"
	// keptFor is how long each stays there.
	keptFor = 30 * 24 * time.Hour
	// keptOfEach is how many of one note stay though the next one kept has
	// all that is in them: a note may be written elsewhere for hours,
	// another text every few seconds.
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
	Lost []uint64 `json:"lost,omitempty"`
	// InTrash: it was the note's last text, which is in the Trash.
	InTrash bool `json:"inTrash,omitempty"`
	// Next: the next text kept of the note has all that is in it (within).
	Next bool `json:"next,omitempty"`
	// Made are the texts, by their sums, it was put together from for the
	// Trash (gather). As is the note it is made on its way there, and Placed
	// that its file was there: Gocast may quit at each step.
	Made   []string `json:"made,omitempty"`
	As     string   `json:"as,omitempty"`
	Placed bool     `json:"placed,omitempty"`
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
var marks = regexp.MustCompile(`^[\s>#]*(?:[-*+]\s+(?:\[[ xX]\]\s+)?)?`)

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

func lineSum(line string) uint64 {
	h := fnv.New64a()
	h.Write([]byte(line))
	return h.Sum64() >> 11
}

// longer reports whether l is line, or line with more written on it: a longer
// number or word is another one.
func longer(l, line string) bool {
	rest, ok := strings.CutPrefix(l, line)
	if !ok || rest == "" || line == "" {
		return ok
	}
	a, _ := utf8.DecodeLastRuneInString(line)
	b, _ := utf8.DecodeRuneInString(rest)
	if unicode.IsDigit(a) {
		return b == ' '
	}
	return !inWord(a) || !inWord(b)
}

// inWord reports whether r is a letter of a script that has spaces between
// its words.
func inWord(r rune) bool {
	return unicode.IsLetter(r) && !unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar)
}

// goesOn reports whether a line of now, sorted, that is not in was is line
// written on.
func goesOn(line string, was map[string]bool, now []string) bool {
	i, _ := slices.BinarySearch(now, line)
	for _, l := range now[i:] {
		if !strings.HasPrefix(l, line) {
			break
		}
		if longer(l, line) && !was[l] {
			return true
		}
	}
	return false
}

// madeFrom reports whether line is one of those of from, sorted, written on.
func madeFrom(line string, from []string) bool {
	for s := line; s != ""; {
		i, ok := slices.BinarySearch(from, s)
		if ok {
			i++
		}
		if i == 0 {
			return false
		}
		switch t := from[i-1]; {
		case !strings.HasPrefix(line, t):
			// A shorter start of line, if there is one, is one of t too.
			n := 0
			for n < len(t) && n < len(s) && t[n] == s[n] {
				n++
			}
			s = s[:n]
		case longer(line, t):
			return true
		default:
			s = t[:len(t)-1]
		}
	}
	return false
}

// within reports whether all the text was says is in now, line by line, in
// its order and with what its lines begin with.
func within(was, now []byte) bool {
	there := strings.Split(string(now), "\n")
	for line := range strings.Lines(string(was)) {
		if line = strings.TrimRight(line, " \t\r\n"); line == "" {
			continue
		}
		i := slices.IndexFunc(there, func(l string) bool { return longer(strings.TrimRight(l, " \t\r"), line) })
		if i < 0 {
			return false
		}
		there = there[i+1:]
	}
	return true
}

// follow says what it is for the text now, from elsewhere, to take the place
// of was in the note of r: which lines typed here are lost, and which of
// now's came from elsewhere (record.Came).
func (s *Sync) follow(r *record, was, now []byte) (lost, came []uint64) {
	a, b := linesOf(was, bare), linesOf(now, bare)
	from := map[uint64]bool{}
	for _, sum := range r.Came {
		from[sum] = true
	}
	here := map[uint64]bool{} // typed here, as far as is known
	for _, k := range s.st.Kept {
		for _, sum := range k.Lost {
			here[sum] = true
		}
	}
	sorted := slices.Sorted(maps.Keys(b))
	var typed []string
	for _, line := range slices.Sorted(maps.Keys(a)) {
		sum := lineSum(line)
		if from[sum] {
			continue
		}
		typed = append(typed, line)
		here[sum] = true
		if !b[line] && !goesOn(line, a, sorted) {
			lost = append(lost, sum)
		}
	}
	for _, line := range sorted {
		if sum := lineSum(line); !here[sum] && (a[line] || !madeFrom(line, typed)) {
			came = append(came, sum)
		}
	}
	slices.Sort(lost)
	slices.Sort(came)
	return lost, came
}

// still are those of the lines came that text has.
func still(came []uint64, text []byte) []uint64 {
	has := map[uint64]bool{}
	for line := range linesOf(text, bare) {
		has[lineSum(line)] = true
	}
	return slices.DeleteFunc(slices.Clone(came), func(sum uint64) bool { return !has[sum] })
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
	if err := s.hold(k, text); err != nil {
		return err
	}
	return s.held()
}

// hold is guard for one of several texts; held has the disk know of them.
func (s *Sync) hold(k keptText, text []byte) error {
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
	if err := flushPath(path); err != nil {
		return err
	}
	i := slices.IndexFunc(s.st.Kept, func(o *keptText) bool {
		return o.Of == k.Of && o.Sum == k.Sum && (o.Made == nil) == (k.Made == nil)
	})
	if k.Lost != nil {
		// What is on its way to the Trash has only what was lost before.
		for _, o := range s.st.Kept {
			if o.Of == k.Of && o.Made != nil {
				o.Made = slices.DeleteFunc(o.Made, func(sum string) bool { return sum == k.Sum })
			}
		}
	}
	if i >= 0 {
		if k.Lost == nil {
			k.Lost = s.st.Kept[i].Lost
		}
		k.InTrash = k.InTrash || s.st.Kept[i].InTrash
		s.st.Kept = slices.Delete(s.st.Kept, i, i+1)
	}
	for _, o := range slices.Backward(s.st.Kept) {
		if o.Of == k.Of && o.Made == nil && k.Made == nil {
			was, err := os.ReadFile(s.keptPath(o.Sum))
			o.Next = err == nil && within(was, text)
			break
		}
	}
	s.st.Kept = append(s.st.Kept, &k)
	s.thin(k.Of)
	return nil
}

func (s *Sync) held() error {
	if err := flushPath(filepath.Dir(s.keptPath(""))); err != nil {
		return err
	}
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
	held := false
	for id, c := range p.read {
		if r := p.s.st.Notes[id]; here[c.sum] || r != nil && r.Base == c.sum || p.s.isKept(id, c.sum) {
			continue
		}
		if len(c.data) == 0 {
			continue
		}
		if err := p.s.hold(keptText{Of: id, Name: noteID(c.name), Mod: c.Mod}, c.data); err != nil {
			log.Printf("notes sync: %v", err)
			continue
		}
		held = true
	}
	if held {
		if err := p.s.held(); err != nil {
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

// isKept reports whether the text was kept lately, and still is, whoever may
// have emptied keptDir: else it is kept anew, for as long again.
func (s *Sync) isKept(id, sum string) bool {
	if _, err := os.Stat(s.keptPath(sum)); err != nil {
		return false
	}
	return slices.ContainsFunc(s.st.Kept, func(k *keptText) bool {
		return k.Of == id && k.Sum == sum && s.now().Sub(k.At) < 24*time.Hour
	})
}

// thin forgets the oldest texts of the note id over keptOfEach that the next
// one has all of, but those that may have to go to the Trash.
func (s *Sync) thin(id string) {
	over := -keptOfEach
	for _, k := range s.st.Kept {
		if k.Of == id {
			over++
		}
	}
	for _, k := range slices.Clone(s.st.Kept) {
		if over <= 0 {
			return
		}
		if k.Of == id && k.Next && k.Lost == nil && !k.InTrash {
			s.unkeep(k)
			over--
		}
	}
}

// unkeep forgets the text k, and removes its file.
func (s *Sync) unkeep(k *keptText) {
	s.st.Kept = slices.DeleteFunc(s.st.Kept, func(o *keptText) bool { return o == k })
	if !slices.ContainsFunc(s.st.Kept, func(o *keptText) bool { return o.Sum == k.Sum }) {
		_ = os.Remove(s.keptPath(k.Sum))
	}
}

// purge removes what was kept for long enough, now and then: texts, and the
// notes' copies from before the sync began (backUp), once all the notes have
// been in iCloud as long. The sync may be off.
func (s *Sync) purge() {
	now := s.now()
	if d := now.Sub(s.purged); d >= 0 && d < purgeEvery {
		return
	}
	s.purged = now
	dir := filepath.Dir(s.keptPath(""))
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("notes sync: %v", err)
		return
	}
	backups := s.backups()
	if len(entries) == 0 && len(backups) == 0 {
		return
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("notes sync: %v", err)
		return
	}
	if !s.clockGoes(filepath.Join(dir, lookedName), now) {
		return
	}
	if s.known(); s.st != nil {
		if whole := s.st.Whole; !whole.IsZero() && now.Sub(whole) >= keptFor {
			for _, path := range backups {
				if !slices.Contains(s.st.Backups, filepath.Base(path)) {
					continue // of another build, whose sync may not be done
				}
				if err := os.RemoveAll(path); err != nil {
					log.Printf("notes sync: %v", err)
				}
			}
		}
		s.st.Kept = slices.DeleteFunc(s.st.Kept, func(k *keptText) bool { return now.Sub(k.At) >= keptFor })
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && e.Name() != lookedName && now.Sub(info.ModTime()) >= keptFor {
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				log.Printf("notes sync: %v", err)
			}
		}
	}
}

const (
	// lookedName is the file in keptDir that says since when the clock went
	// on as it should, its own time being that of the last look.
	lookedName = ".looked"
	// clockJump is how long after the last look the clock may have been set.
	clockJump = 3 * 24 * time.Hour
)

// clockGoes reports whether the clock went on for a day as it should: one set
// wrong for a moment does not end the time a text is kept.
func (s *Sync) clockGoes(path string, now time.Time) bool {
	since := now
	if info, err := os.Stat(path); err == nil {
		if d := now.Sub(info.ModTime()); d >= 0 && d < clockJump {
			if data, err := os.ReadFile(path); err == nil {
				_ = since.UnmarshalText(data)
			}
		}
	}
	data, err := since.MarshalText()
	if err == nil {
		err = os.WriteFile(path, data, 0o600)
	}
	if err == nil {
		err = os.Chtimes(path, now, now)
	}
	if err != nil {
		log.Printf("notes sync: %v", err)
	}
	return now.Sub(since) >= 24*time.Hour
}

// --- To the Trash ---

// lookKept looks at the texts kept as a pass begins: one that a note here has
// is found, and one half way to the Trash is no note.
func (p *pass) lookKept() {
	by := map[string]string{}
	for id, l := range p.local {
		by[l.sum] = id
	}
	for _, k := range slices.Clone(p.s.st.Kept) {
		if p.local[k.Of] != nil {
			k.InTrash = false // the note is back, or its text never went
		}
		if l := p.local[key(k.As)]; k.As != "" && l != nil {
			switch {
			case l.sum == k.Sum:
				delete(p.local, key(k.As))
			case k.Placed:
				p.s.gathered(k) // changed meanwhile: a note, which has it
			default:
				p.s.unkeep(k) // another's: made again, under another name
			}
			continue
		}
		if k.Lost == nil {
			continue
		}
		if id, ok := by[k.Sum]; ok {
			k.found()
			if r := p.s.st.Notes[id]; r != nil {
				r.Came = nil // it was typed here, wherever the note came from
			}
		}
	}
}

// found notes that nothing more is to be done about the text.
func (k *keptText) found() { k.Lost = nil }

// gathered notes that the text k, made of others, is where the user finds it.
func (s *Sync) gathered(k *keptText) {
	for _, o := range s.st.Kept {
		if o.Of == k.Of && slices.Contains(k.Made, o.Sum) {
			o.found()
		}
	}
	s.unkeep(k)
}

// trashLost puts into the Trash the texts typed here that gave way to
// another in a note deleted since, and are in no note: the user looks there
// for what was in it. Those of one note go as one (gather).
func (p *pass) trashLost() {
	st := p.s.st
	if p.noFolder {
		return
	}
	of := map[string][]*keptText{} // by the notes that are gone
	for _, k := range slices.Clone(st.Kept) {
		switch {
		case k.As != "": // under way: its file is no note, though the other is back
			p.fail(p.trashKept(k))
		case k.Lost == nil, p.local[k.Of] != nil, p.cloud[k.Of] != nil, p.taken[k.Of]:
		default:
			of[k.Of] = append(of[k.Of], k)
		}
	}
	if len(of) == 0 {
		return
	}
	here := map[uint64]bool{} // the lines the notes have
	add := func(to map[uint64]bool, text []byte) {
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
		left := of[id]
		if slices.ContainsFunc(st.Kept, func(k *keptText) bool { return k.Of == id && k.As != "" }) {
			continue // the one of it before has not gone yet
		}
		last := map[uint64]bool{} // the lines of the note as it went to the Trash
		for _, k := range st.Kept {
			if k.Of == id && k.InTrash {
				if data, err := os.ReadFile(p.s.keptPath(k.Sum)); err == nil {
					add(last, data)
				}
			}
		}
		// The one with most of what is missing first: of many texts of one
		// note, few have it all.
		have := maps.Clone(here)
		maps.Copy(have, last)
		var some []gathering
		var covered []string // the others, all of whose lines are in those
		for len(left) > 0 {
			most, at := -1, 0
			for i, k := range left {
				n := 0
				for _, sum := range k.Lost {
					if !have[sum] {
						n++
					}
				}
				if n > most {
					most, at = n, i
				}
			}
			k := left[at]
			left = slices.Delete(left, at, at+1)
			if most == 0 {
				p.typedHere(k.Lost)
				covered = append(covered, k.Sum)
				continue
			}
			text, err := os.ReadFile(p.s.keptPath(k.Sum))
			if errors.Is(err, fs.ErrNotExist) {
				k.found() // someone removed it
				continue
			}
			if err != nil {
				p.fail(err)
				continue // the others are not to wait for it
			}
			// The first goes there whole, of the others only what was lost.
			if some = append(some, gathering{k, text}); len(some) == 1 {
				add(have, text)
			}
			for _, sum := range k.Lost {
				have[sum] = true
			}
		}
		if len(some) > 0 {
			p.fail(p.gather(id, some, covered, last))
			continue
		}
		for _, k := range st.Kept {
			if k.Of == id && slices.Contains(covered, k.Sum) {
				k.found()
			}
		}
	}
}

// gathering is a text kept, about to go to the Trash with others of its note.
type gathering struct {
	k    *keptText
	text []byte
}

// Replaced is a text of a note that gave way to one from elsewhere, or some
// lines of it.
type Replaced struct {
	At   time.Time // when it was written
	Text string
}

// gather puts the texts some of the note id into the Trash, as one: the first
// as it is, and of the others the lines lost with them that are not above,
// nor in the note as it went to the Trash itself. covered are the texts that
// have nothing more.
func (p *pass) gather(id string, some []gathering, covered []string, last map[uint64]bool) error {
	first := some[0]
	parts := []Replaced{{first.k.written(), string(first.text)}}
	one := keptText{Of: id, Name: first.k.Name, Mod: p.now.UnixNano(), Made: covered}
	above := maps.Clone(last)
	for line := range linesOf(first.text, bare) {
		above[lineSum(line)] = true
	}
	for _, g := range some {
		one.Made = append(one.Made, g.k.Sum)
	}
	slices.SortStableFunc(some[1:], func(a, b gathering) int { return b.k.written().Compare(a.k.written()) })
	for _, g := range some[1:] {
		var lines []string
		for line := range strings.Lines(string(g.text)) {
			if sum := lineSum(bare(line)); !above[sum] && slices.Contains(g.k.Lost, sum) {
				above[sum] = true
				lines = append(lines, strings.TrimRight(line, "\r\n"))
			}
		}
		if len(lines) > 0 {
			parts = append(parts, Replaced{g.k.written(), strings.Join(lines, "\n")})
		}
	}
	base, text := p.s.o.Replaced(notes.CopyOf(first.k.Name), notes.Of("", string(first.text), time.Time{}).Title(), parts)
	one.As = base
	for i := 2; ; i++ {
		_, err := os.Lstat(filepath.Join(p.s.local.Dir(), one.As+notes.Ext))
		if errors.Is(err, fs.ErrNotExist) && p.cloud[key(one.As)] == nil && !p.taken[key(one.As)] {
			break
		}
		one.As = base + "-" + itoa(i)
	}
	if err := p.s.guard(one, []byte(text)); err != nil {
		return err
	}
	return p.trashKept(p.s.st.Kept[len(p.s.st.Kept)-1])
}

// written is when the text was written, as far as is known.
func (k *keptText) written() time.Time {
	if k.Mod == 0 {
		return k.At
	}
	return time.Unix(0, k.Mod)
}

// typedHere notes that the lines, which notes have, were typed here, wherever
// those notes came from.
func (p *pass) typedHere(lines []uint64) {
	for _, r := range p.s.st.Notes {
		if len(r.Came) > 0 {
			r.Came = slices.DeleteFunc(slices.Clone(r.Came), func(sum uint64) bool { return slices.Contains(lines, sum) })
		}
	}
}

// known reads the state, if it is not read yet and the sync was ever on.
func (s *Sync) known() {
	if s.st != nil {
		return
	}
	if _, err := os.Stat(s.o.File); err == nil {
		s.load()
	}
}

// trashDeleted does trashLost where no pass gets that far, the sync being
// off, say: the note may be deleted all the same.
func (s *Sync) trashDeleted() {
	if s.known(); s.st == nil || s.fresh || !slices.ContainsFunc(s.st.Kept, func(k *keptText) bool { return k.Lost != nil }) {
		return
	}
	p := &pass{s: s, now: s.now()}
	if err := p.readLocal(); err != nil {
		log.Printf("notes sync: %v", err)
		return
	}
	p.lookKept()
	p.trashLost()
	if s.save(); p.err != nil {
		log.Printf("notes sync: %v", p.err)
	}
}

// trashKept puts the text k, made of others, into the Trash as the note k.As:
// it goes there from the notes' folder, for Put Back to bring it back to it.
func (p *pass) trashKept(k *keptText) error {
	text, err := os.ReadFile(p.s.keptPath(k.Sum))
	if errors.Is(err, fs.ErrNotExist) {
		p.s.unkeep(k) // someone removed it: made again
		p.busy = true
		return nil
	}
	if err != nil {
		return err
	}
	is := func(id string) bool {
		there, err := os.ReadFile(filepath.Join(p.s.local.Dir(), id+notes.Ext))
		return err == nil && string(there) == string(text)
	}
	if !k.Placed {
		if !is(k.As) {
			if err := p.put(k.As, text, k.written(), nil); err != nil {
				return err
			}
		}
		if k.Placed = true; !p.s.save() {
			return errors.New("what the sync knows can't be written")
		}
	}
	if is(k.As) { // else it went as Gocast quit
		if err := p.s.local.Trash(k.As, text); err != nil {
			// No note in the meantime: put there again the next time.
			if k.Placed = false; is(k.As) && p.s.save() && is(k.As) { // else written on: a note
				_ = os.Remove(filepath.Join(p.s.local.Dir(), k.As+notes.Ext))
			}
			return err
		}
	}
	log.Printf("notes sync: texts of %s that were in no note are in the Trash", k.Of)
	p.s.gathered(k)
	p.s.save()
	return nil
}
