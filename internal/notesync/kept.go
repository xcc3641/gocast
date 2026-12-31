package notesync

import (
	"bytes"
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
	// keptOfEach is how many of one note stay though the others kept of it
	// have all their lines: a note may be written elsewhere for hours,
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

func (s *Sync) isKept(id, sum string) bool {
	return slices.ContainsFunc(s.st.Kept, func(k keptText) bool { return k.Of == id && k.Sum == sum })
}

// thin forgets the oldest texts of the note id over keptOfEach whose every
// line, or more written on it, is in another kept, but those that may have to
// go to the Trash.
func (s *Sync) thin(id string) {
	var of []int
	for i, k := range s.st.Kept {
		if k.Of == id && k.Lost == nil && !k.InTrash {
			of = append(of, i)
		}
	}
	over := len(of) - keptOfEach
	if over <= 0 {
		return
	}
	lines := map[string]int{} // in how many texts each line is
	texts := make([]map[string]bool, len(of))
	for i, at := range of {
		if data, err := os.ReadFile(s.keptPath(s.st.Kept[at].Sum)); err == nil {
			texts[i] = linesOf(data, strings.TrimSpace)
		}
		for line := range texts[i] {
			lines[line]++
		}
	}
	all := slices.Sorted(maps.Keys(lines))
	gone := map[int]bool{}
	for i, at := range of {
		if len(gone) == over {
			break
		}
		had := true
		for line := range texts[i] {
			next, _ := slices.BinarySearch(all, line)
			had = had && (lines[line] > 1 || next+1 < len(all) && strings.HasPrefix(all[next+1], line))
		}
		if !had {
			continue
		}
		for line := range texts[i] {
			if lines[line]--; lines[line] == 0 {
				next, _ := slices.BinarySearch(all, line)
				all = slices.Delete(all, next, next+1)
			}
		}
		gone[at] = true
	}
	var sums []string
	at := -1
	s.st.Kept = slices.DeleteFunc(s.st.Kept, func(k keptText) bool {
		if at++; gone[at] {
			sums = append(sums, k.Sum)
		}
		return gone[at]
	})
	for _, sum := range sums {
		if !slices.ContainsFunc(s.st.Kept, func(k keptText) bool { return k.Sum == sum }) {
			_ = os.Remove(s.keptPath(sum))
		}
	}
}

// purge removes the texts kept for long enough, now and then; the sync may
// be off, and the state not read.
func (s *Sync) purge() {
	now := s.now()
	if d := now.Sub(s.purged); d >= 0 && d < purgeEvery {
		return
	}
	s.purged = now
	dir := filepath.Dir(s.keptPath(""))
	entries, err := os.ReadDir(dir)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("notes sync: %v", err)
		}
		return
	}
	if !s.clockGoes(filepath.Join(dir, lookedName), now) {
		return
	}
	if s.st != nil {
		s.st.Kept = slices.DeleteFunc(s.st.Kept, func(k keptText) bool { return now.Sub(k.At) >= keptFor })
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
		of[k.Of] = append(of[k.Of], k)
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
		have := maps.Clone(here)
		for _, k := range st.Kept {
			if k.Of == id && k.InTrash {
				if data, err := os.ReadFile(p.s.keptPath(k.Sum)); err == nil {
					add(have, data)
				}
			}
		}
		// The one with most of what is missing first: of many texts of one
		// note, few have it all. Those that have some go as one.
		var some []*keptText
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
				p.typedHere(k.Lost)
				k.found()
				continue
			}
			var text []byte
			var err error
			if k.As != "" {
				text, err = p.trashKept(k)
			} else if text, err = os.ReadFile(p.s.keptPath(k.Sum)); err == nil {
				some = append(some, k)
			} else if errors.Is(err, fs.ErrNotExist) {
				k.found() // someone removed it
				err = nil
			}
			if err != nil {
				p.fail(err)
				break
			}
			add(have, text)
		}
		switch len(some) {
		case 0:
		case 1:
			_, err := p.trashKept(some[0])
			p.fail(err)
		default:
			if err := p.gather(id, some); err != nil {
				p.fail(err)
				continue
			}
			p.trashLost() // the one, and those of the other notes
			return
		}
	}
}

// gather makes one of the texts some of the note id, for the Trash: the
// first, and below it the lines lost with each of the others.
func (p *pass) gather(id string, some []*keptText) error {
	text, err := os.ReadFile(p.s.keptPath(some[0].Sum))
	if err != nil {
		return err
	}
	one := keptText{Of: id, Name: some[0].Name, Lost: slices.Clone(some[0].Lost)}
	have := map[uint64]bool{}
	for line := range linesOf(text, bare) {
		have[lineSum(line)] = true
	}
	text = append(bytes.TrimRight(text, "\r\n"), '\n')
	sums := map[string]bool{}
	for _, k := range some {
		one.Mod = max(one.Mod, k.Mod)
		sums[k.Sum] = true
	}
	for _, k := range slices.SortedFunc(slices.Values(some[1:]), func(a, b *keptText) int { return a.At.Compare(b.At) }) {
		data, err := os.ReadFile(p.s.keptPath(k.Sum))
		if err != nil {
			return err
		}
		for line := range strings.Lines(string(data)) {
			if sum := lineSum(bare(line)); !have[sum] && slices.Contains(k.Lost, sum) {
				have[sum] = true
				one.Lost = append(one.Lost, sum)
				text = append(text, "\n"+strings.TrimRight(line, "\r\n")...)
			}
		}
	}
	if err := p.s.hold(one, text); err != nil {
		return err
	}
	for i := range p.s.st.Kept {
		if k := &p.s.st.Kept[i]; k.Of == id && sums[k.Sum] {
			k.found()
		}
	}
	return p.s.held()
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

// trashDeleted does trashLost where no pass gets that far, the sync being
// off, say: the note may be deleted all the same.
func (s *Sync) trashDeleted() {
	if s.st == nil {
		if _, err := os.Stat(s.o.File); err != nil {
			return // it never synced
		}
		s.load()
	}
	if s.fresh || !slices.ContainsFunc(s.st.Kept, func(k keptText) bool { return k.Lost != nil }) {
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
			if k.Placed = false; is(k.As) && p.s.save() && is(k.As) { // else written on: a note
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
