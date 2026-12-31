package notesync

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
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

	"golang.org/x/text/unicode/norm"

	"gocast/internal/notes"
)

const (
	// metaDir is the hidden folder in iCloud Drive's Gocast where each Mac
	// keeps a file of its own (device).
	metaDir = ".gocast"
	// settleFor is how long after a write iCloud may still say it sent the
	// file, meaning the text before; once it said it had not, what it says
	// next is of the new one.
	settleFor = 10 * time.Second
	// absentFor is how long a file must be gone from iCloud Drive, no Mac
	// saying it deleted it, before the note is taken for deleted, or many
	// for something gone wrong: iCloud may be putting another in its
	// place, and which Mac deleted it may come after the deletion.
	absentFor = 20 * time.Second
	// sendEvery is how often a note is sent while it is being written.
	sendEvery = 5 * time.Second
	// recordFor is how long what another Mac says is waited for, its file
	// changed and not downloaded, before notes are taken for deleted or
	// missing without it.
	recordFor = 2 * time.Minute
	// lately is how long notes gone one after the other count together.
	lately = 10 * time.Minute
	// firstFor is how long a Mac has just begun to sync: another one may
	// have as well, and its notes are still to come.
	firstFor = 2 * time.Minute
	// writtenFor is how long after a note changed in two places was last
	// written in the window both texts are kept: one copy, not one for each
	// text that comes meanwhile.
	writtenFor = 30 * time.Second
	// refusedFor is how long iCloud must not take a file before it is said.
	refusedFor = time.Minute
	// doubtFor is how long a note moved to the Trash may be put back.
	doubtFor = 30 * 24 * time.Hour
	// fetchAgain is how long until a download is asked for again.
	fetchAgain = 30 * time.Second
	// keepRecords is how long a deletion is remembered.
	keepRecords = 366 * 24 * time.Hour
	// past is how many of the texts a note had here are remembered.
	past = 16
	// seen is how many of them are, to know one that comes again.
	seen = 200
)

// errNotFile is a folder, or a link to one, with the name of a note.
var errNotFile = errors.New("not a file")

// many reports whether so many notes gone, of those synced, with no record
// of who deleted them, is something gone wrong rather than someone tidying.
func many(gone, synced int) bool {
	return gone > 10 || gone >= 3 && gone*5 >= synced
}

// side is a note's file on one side as a pass found it.
type side struct {
	name string // its file's, as the folder has it
	stamp
	there bool
	sum   string // "" when its text is not known: not downloaded, or err
	err   error  // why it can't be read, here
	item  Item   // in iCloud
	// unsettled: iCloud put other texts of it aside that can't be read yet.
	unsettled bool
}

// id is what the notes window calls the note: its file as the disk spells
// it.
func (v *side) id() string { return strings.TrimSuffix(v.name, notes.Ext) }

// newer reports which of two texts of a note stays in it, the same on every
// Mac: some know a file's time by the second alone.
func (v *side) newer(than *side) bool {
	return cmp.Or(cmp.Compare(v.second(), than.second()), strings.Compare(v.sum, than.sum)) > 0
}

func (v *side) second() int64 { return v.time().Unix() }

type readText struct {
	*side
	data []byte
}

// pass is one reconcile: it looks at both sides once, and does what each
// note needs. Anything that changes meanwhile is left for the next.
type pass struct {
	s     *Sync
	now   time.Time
	local map[string]*side
	cloud map[string]*side
	// busy: something is under way, or changed as it was looked at: the
	// next pass comes soon. full: iCloud has no room. err is the first
	// thing that went wrong.
	busy, full bool
	err        error
	others     []device // the other Macs' files
	// away: this Mac's own file is not downloaded.
	away bool
	// unmerged: a note here may be one in iCloud not downloaded.
	unmerged bool
	// unheard: what another Mac says now is not downloaded yet.
	unheard bool
	// other: iCloud Drive is another account's than the one the notes were
	// last the same with.
	other bool
	// noFolder: the notes' folder here is not there.
	noFolder bool
	// read are the texts read in iCloud Drive, by their notes.
	read map[string]readText
	// taken are the names in iCloud Drive of what is no file.
	taken map[string]bool
}

// run does a pass, and says how the sync stands after it.
func (s *Sync) run() (Status, error) {
	if s.fresh {
		if err := s.backUp(); err != nil {
			return Status{}, err
		}
	}
	p := &pass{s: s, now: s.now()}
	online := s.cloud.Online()
	if p.now.Before(s.last) { // the clock was set back: nothing waits for it
		for _, m := range []map[string]time.Time{s.absent, s.goneHere, s.fetched, s.sentAt, s.written, s.refused} {
			clear(m)
		}
		for id, at := range s.wrote {
			if at.After(p.now) {
				s.wrote[id] = p.now
			}
		}
		if s.st.Since.After(p.now) {
			s.st.Since = p.now
		}
		s.noFolder, s.unheard = time.Time{}, time.Time{}
	}
	if !online || p.now.Sub(s.last) >= recordFor {
		// What is waited for can't have come: no network, or the Mac slept.
		clear(s.absent)
		s.unheard = time.Time{}
	}
	s.last = p.now
	fail := func(err error) (Status, error) {
		clear(s.absent) // not looked at for a while
		return Status{}, err
	}
	begins := len(s.st.Notes) == 0 && !s.create
	err := s.cloud.Open(s.create)
	if errors.Is(err, ErrNoFolder) && begins {
		// Another Mac's may be there and not listed yet, on a Mac that just
		// signed in: not made at once, for there not to be two.
		if s.noFolder.IsZero() || !online {
			s.noFolder = p.now
		}
		if !online {
			return Status{State: Offline}, nil
		}
		if p.now.Sub(s.noFolder) < settleFor {
			return Status{State: Syncing}, nil
		}
		err = s.cloud.Open(true)
	}
	if errors.Is(err, ErrNoFolder) {
		// The folder, there once, is gone.
		if err := p.readLocal(); err != nil {
			return fail(err)
		}
		s.missing = nil
		for id, r := range s.st.Notes {
			r.Gone = true
			if l := p.local[id]; l != nil {
				s.missing = append(s.missing, l.id())
			}
		}
		if n := len(s.missing); n > 0 {
			s.st.Paused = true
			s.save()
			return Status{State: Missing, Notes: n}, nil
		}
		err = s.cloud.Open(true)
	}
	if err != nil {
		return fail(err)
	}
	s.create, s.noFolder = false, time.Time{}
	if err := p.readLocal(); err != nil {
		return fail(err)
	}
	p.lookKept()
	p.takeDeleted()
	defer p.keepRead()
	if err := p.readCloud(); err != nil {
		return fail(err)
	}
	if s.st.Since.IsZero() {
		s.st.Since = p.now
	}
	account, same := s.cloud.Account(s.st.Account)
	p.other = !same
	switch n, wait := p.checkMissing(); {
	case n > 0 && wait:
		s.save()
		if !online {
			return Status{State: Offline}, nil
		}
		return Status{State: Syncing}, nil
	case n > 0:
		s.save()
		return Status{State: Missing, Notes: n}, nil
	}
	if account != nil { // no note is missing from it, whosever it was
		s.st.Account = account
	}
	p.checkLocal()
	p.doubts()
	p.settleConflicts()
	p.mergeFirst()
	ids := map[string]bool{}
	for _, m := range []map[string]*side{p.local, p.cloud} {
		for id := range m {
			ids[id] = true
		}
	}
	for id := range s.st.Notes {
		ids[id] = true
	}
	cut := false // turned off meanwhile: not all was looked at
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		if cut = s.stopped(); cut {
			break
		}
		p.fail(p.note(id))
	}
	p.trashLost()
	if !cut && !p.unmerged && p.now.Sub(s.st.Since) >= firstFor {
		s.st.Merged = true
	}
	p.tellCopies()
	p.pins()
	p.fail(p.publish())
	s.save()
	switch {
	case p.err != nil && p.busy: // the other notes go on
		return Status{State: Syncing}, p.err
	case p.err != nil:
		return Status{}, p.err
	case p.full:
		return Status{State: Full}, nil
	case !online:
		return Status{State: Offline}, nil
	case p.busy:
		return Status{State: Syncing}, nil
	}
	if !cut && s.st.Merged && s.st.Whole.IsZero() {
		s.st.Whole = p.now
		s.save()
	}
	return Status{State: Synced}, nil
}

// fail takes what a step ended with: a file changed meanwhile, or not
// downloaded, is for the next pass, not an error.
func (p *pass) fail(err error) {
	switch {
	case err == nil:
	case errors.Is(err, ErrChanged), errors.Is(err, ErrNotHere), errors.Is(err, fs.ErrNotExist):
		p.busy = true
	case errors.Is(err, ErrFull):
		p.full = true
	case p.err == nil:
		p.err = err
	}
}

// --- Looking ---

// noteID is the ID of the note of the file name, "" for a file that is no
// note, composed: iCloud and the disk may spell one name in two ways.
func noteID(name string) string {
	id, ok := strings.CutSuffix(name, notes.Ext)
	if !ok || id == "" || strings.HasPrefix(id, ".") {
		return ""
	}
	return norm.NFC.String(id)
}

// key is what the sync calls the note id: the same for all names that the
// disk takes for one, in capitals or not.
func key(id string) string {
	return norm.NFC.String(strings.Map(func(r rune) rune {
		first := r
		for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
			first = min(first, o)
		}
		if first == r && unicode.SimpleFold(r) == r {
			return r
		}
		return unicode.ToLower(first)
	}, norm.NFD.String(id)))
}

// place puts the file v in m, by its name; a disk that tells capitals apart
// may have two of one.
func place(m map[string]*side, v *side) string {
	id := key(noteID(v.name))
	if m[id] != nil {
		id += "/" + v.name
	}
	m[id] = v
	return id
}

// name is the ID of the note id as its file spells it, here or in iCloud.
func (p *pass) name(id string) string {
	for _, m := range []map[string]*side{p.local, p.cloud} {
		if v := m[id]; v != nil {
			return norm.NFC.String(v.id())
		}
	}
	return id
}

func (p *pass) readLocal() error {
	p.local = map[string]*side{}
	dir := p.s.local.Dir()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		p.noFolder = true
		return nil
	}
	if err != nil {
		return err
	}
	seen := map[string]known{}
	for _, e := range entries {
		if noteID(e.Name()) == "" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if err != nil {
			continue // gone meanwhile
		}
		if to, err := os.Stat(path); err == nil {
			info = to // of a link, what it leads to
		}
		v := &side{name: e.Name(), stamp: stampOf(info.Size(), info.ModTime()), there: true}
		// One that can't be read is there all the same: never taken for gone,
		// and left as it is.
		if !info.Mode().IsRegular() {
			v.err = fmt.Errorf("%s: %w", path, errNotFile)
			place(p.local, v)
			continue
		}
		if k, ok := p.s.seen[e.Name()]; ok && k.stamp == v.stamp && os.SameFile(k.info, info) {
			v.sum = k.sum
		} else {
			data, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if v.err = err; err == nil {
				v.sum = notes.Sum(data)
			}
			p.fail(err)
		}
		if v.sum != "" {
			seen[e.Name()] = known{v.stamp, info, v.sum}
		}
		place(p.local, v)
	}
	p.s.seen = seen
	return nil
}

// ofAll reports whether err is about iCloud Drive or the whole folder, not
// about one file.
func ofAll(err error) bool {
	return errors.Is(err, ErrNoPermission) || errors.Is(err, ErrNoDrive) || errors.Is(err, ErrNoFolder)
}

func (p *pass) readCloud() error {
	p.cloud, p.read, p.taken = map[string]*side{}, map[string]readText{}, map[string]bool{}
	items, err := p.s.cloud.List("")
	if err != nil {
		return err
	}
	refused := map[string]time.Time{}
	for _, it := range items {
		if noteID(it.Name) == "" {
			continue
		}
		if it.Folder {
			p.taken[key(noteID(it.Name))] = true
			continue
		}
		v := &side{name: it.Name, stamp: stampOf(it.Size, it.Modified), there: true, item: it}
		v.Changed = it.Changed
		id := place(p.cloud, v)
		if r := p.s.st.Notes[id]; r != nil && r.knows(v, p.now) {
			v.sum, r.Stamp = r.Sum, v.stamp
		} else if it.Here {
			data, _, err := p.s.cloud.Read(it.Name)
			switch {
			case errors.Is(err, fs.ErrNotExist), errors.Is(err, ErrNotHere):
				p.busy = true // changing: the next pass sees it
			case ofAll(err):
				return err
			case err != nil:
				p.fail(err)
			default:
				v.sum = notes.Sum(data)
				p.read[id] = readText{v, data}
			}
		}
		switch {
		case errors.Is(it.Err, ErrFull):
			p.full = true
		case it.Err != nil:
			at, ok := p.s.refused[it.Name]
			if !ok {
				at = p.now
			}
			refused[it.Name] = at
			if p.now.Sub(at) >= refusedFor {
				p.fail(fmt.Errorf("iCloud does not take %s: %v", it.Name, it.Err))
			}
		}
	}
	p.s.refused = refused
	return p.readOthers()
}

// fetch asks for the file v, not downloaded, now and then.
func (p *pass) fetch(v *side) {
	p.busy = true
	if at, ok := p.s.fetched[v.name]; ok && p.now.Sub(at) < fetchAgain {
		return
	}
	p.s.fetched[v.name] = p.now
	if err := p.s.cloud.Fetch(v.name); err != nil {
		log.Printf("notes sync: download %s: %v", v.name, err)
	}
}

// sent reports whether iCloud has the file v as it is here.
func (p *pass) sent(id string, v *side) bool {
	at, wrote := p.s.wrote[id]
	if !v.item.Sent {
		if wrote {
			p.s.wrote[id] = time.Time{} // it knows of the new text
		}
		return false
	}
	if wrote && p.now.Sub(at) < settleFor {
		return false
	}
	delete(p.s.wrote, id)
	return true
}

// --- Things gone wrong ---

// takeDeleted takes what was deleted in Gocast since: a deletion the other
// Macs are to follow, however many.
func (p *pass) takeDeleted() {
	me := &p.s.st.Mine
	ids := p.s.takeDeleted()
	var left []string // deleted since the pass looked: for the next
	for _, name := range ids {
		id := key(name)
		if l := p.local[id]; l != nil {
			if _, err := os.Lstat(filepath.Join(p.s.local.Dir(), l.name)); errors.Is(err, fs.ErrNotExist) {
				left = append(left, name)
				p.busy = true
			}
		}
		if r := p.s.st.Notes[id]; r != nil && p.local[id] == nil {
			me.Deleted[id] = r.deletion(p.now, cmp.Or(r.Sent, r.Base))
		}
	}
	for id, l := range p.local {
		me.back(id, l.sum) // from the Trash, or from another Mac
	}
	if len(ids) > 0 && p.s.save() {
		p.s.tookDeleted(len(ids), left)
	}
}

// checkMissing looks for notes gone from iCloud Drive that no Mac says it
// deleted. Many at once, or all, is not taken for deleting: it returns how
// many, and nothing is done; wait, it may still turn out otherwise. Paused
// for that, it stays so until all are back, or the user says what to do.
func (p *pass) checkMissing() (n int, wait bool) {
	st := p.s.st
	var gone []string
	texts := map[string]bool{} // in iCloud: a note given another name is not missing
	for _, c := range p.cloud {
		texts[c.sum] = c.sum != ""
	}
	synced := 0
	for id, r := range st.Notes {
		there := p.cloud[id] != nil || p.taken[id]
		if there {
			delete(p.s.absent, id)
		}
		if r.Base == "" {
			continue
		}
		synced++
		if there {
			continue
		}
		r.Gone = true
		at, ok := p.s.absent[id]
		if !ok {
			at = p.now
			p.s.absent[id] = at
		}
		if l := p.local[id]; l != nil && !p.recorded(id, r, r.Base) && !p.overruled(id, r) && !texts[r.Base] {
			gone = append(gone, l.id())
			wait = wait || p.unheard || p.now.Sub(at) < absentFor
		}
	}
	p.s.missing = nil
	before := 0 // gone one by one, and in the Trash
	for _, d := range st.Doubts {
		if d.At.After(st.Asked) && p.now.Sub(d.At) < lately && !texts[notes.Sum(d.Text)] {
			before++
		}
	}
	if len(gone) == 0 || !st.Paused && !p.other && !many(len(gone)+before, synced+before) && (len(p.cloud) > 0 || len(gone) < 2) {
		st.Paused = false
		return 0, false
	}
	if wait && !st.Paused {
		return len(gone), true
	}
	st.Paused = true
	slices.Sort(gone)
	p.s.missing = gone
	return len(gone), false
}

// checkLocal does the same for the notes' folder here: many notes gone
// from it that were not deleted in Gocast come back from iCloud.
func (p *pass) checkLocal() {
	var gone []string
	synced := 0
	for id, r := range p.s.st.Notes {
		if r.Base == "" && r.Sent == "" {
			continue
		}
		synced++
		if _, ok := p.s.st.Mine.deleted(id); !ok && p.local[id] == nil && p.cloud[id] != nil {
			gone = append(gone, id)
		}
	}
	if len(gone) > 0 && (many(len(gone), synced) || p.noFolder || len(p.local) == 0 && len(gone) > 1) {
		log.Printf("notes sync: %d notes gone from the folder: back from iCloud", len(gone))
		for _, id := range gone {
			p.s.st.Notes[id] = p.s.st.Notes[id].unsure()
		}
	}
}

// says reports whether another Mac says it deleted the note id, in a way
// that is asks, but for the deletions answered.
func (p *pass) says(id string, answered []time.Time, is func(deletion) bool) bool {
	return slices.ContainsFunc(p.others, func(d device) bool {
		v, ok := d.Deleted[id]
		return ok && is(v) && !slices.ContainsFunc(answered, v.At.Equal)
	})
}

// recorded reports whether another Mac says it deleted the note id, with
// the text sum or one made from it.
func (p *pass) recorded(id string, r *record, sum string) bool {
	return sum != "" && p.says(id, r.Met, func(d deletion) bool { return d.Back == "" && d.of(sum) })
}

// overruled reports whether another Mac deleted the note id without having
// seen its text here, which then stays.
func (p *pass) overruled(id string, r *record) bool {
	return !p.recorded(id, r, r.Base) &&
		p.says(id, r.Answered, func(d deletion) bool { return d.Back == "" && !d.of(r.Base) })
}

// apart reports whether the note id in iCloud Drive may be no change of the
// one here: it was deleted elsewhere, whoever had not seen the text here,
// and came back with one not known here.
func (p *pass) apart(id string, r *record) bool {
	return p.says(id, r.Met, func(d deletion) bool { return !d.of(r.Base) && d.Back != r.Base && !r.knew(d.Back) })
}

// met notes that the note id is there, whoever deleted it.
func (p *pass) met(id string, r *record) {
	var all []time.Time
	for _, d := range p.others {
		if v, ok := d.Deleted[id]; ok {
			all = append(all, v.At)
		}
	}
	if all != nil {
		r.Met = all
	}
}

// doubts puts back the notes moved to the Trash here with no Mac saying it
// deleted them, once one says that it deleted another text.
func (p *pass) doubts() {
	st := p.s.st
	for _, id := range slices.Sorted(maps.Keys(st.Doubts)) {
		d, c := st.Doubts[id], p.cloud[id]
		sum := notes.Sum(d.Text)
		deleted := func(back, this bool) bool {
			return p.says(id, d.Answered, func(v deletion) bool { return (back || v.Back == "") && v.of(sum) == this })
		}
		switch {
		case p.local[id] != nil || p.taken[id] || p.now.Sub(d.At) >= doubtFor:
		case deleted(true, true):
		case c != nil && c.sum == "":
			if !c.item.Here {
				p.fetch(c)
			}
			continue
		case c != nil && c.sum != sum:
			if !deleted(true, false) && p.now.Sub(d.At) >= lately {
				continue // a new note of that name, for all that is known
			}
			if err := p.keep(id, d.Text, time.Unix(0, d.Mod)); err != nil {
				p.fail(err)
				continue
			}
		case c != nil:
		case deleted(false, false):
			mod := time.Unix(0, d.Mod)
			st.Notes[id] = &record{Theirs: sum} // whose it is is not known any more
			p.s.save()
			if err := p.put(d.ID, d.Text, mod, nil); err != nil {
				p.fail(err)
				continue
			}
			p.local[id] = &side{name: d.ID + notes.Ext, stamp: stampOf(int64(len(d.Text)), mod), there: true, sum: sum}
		default:
			continue
		}
		delete(st.Doubts, id)
	}
}

// over writes data, from elsewhere, as the note id here, over l, which has
// the text was: that is kept first. l is nil for not there.
func (p *pass) over(id string, r *record, l *side, was, data []byte, mod time.Time) error {
	name := p.name(id)
	lost, came := p.s.follow(r, was, data)
	if len(was) == 0 && (len(r.Seen) > 0 || r.Sent != "" || r.Base != "") {
		// Back, the file gone or empty: which lines are new is not known, nor
		// whose the others are. One it has no more is typed here, should it come
		// again.
		came = still(r.Came, data)
	}
	if l != nil {
		name = l.id()
		if err := p.s.guard(keptText{Of: id, Name: name, Mod: l.Mod, Lost: lost}, was); err != nil {
			return err
		}
	}
	if err := p.put(name, data, mod, was); err != nil {
		return err
	}
	r.Came = came
	return nil
}

// put writes the note id here, over was.
func (p *pass) put(id string, data []byte, mod time.Time, was []byte) error {
	delete(p.s.seen, id+notes.Ext) // to be read again
	return p.s.local.Put(id, data, mod, was)
}

// --- A note ---

// note does what the note id needs.
func (p *pass) note(id string) error {
	l, c := p.local[id], p.cloud[id]
	r := p.s.st.Notes[id]
	if l == nil && c == nil {
		delete(p.s.st.Notes, id)
		return nil
	}
	if r == nil {
		r = &record{}
	}
	if l != nil {
		delete(p.s.goneHere, id)
	}
	if l != nil && l.sum == "" { // it can't be read
		if c != nil || r.Base != "" || r.Sent != "" {
			p.fail(l.err)
		}
		return nil
	}
	if p.taken[id] {
		if l == nil {
			return nil
		}
		return p.rename(id, l)
	}
	if c != nil && c.sum == "" { // not downloaded, and not what it was
		if !c.item.Here {
			p.fetch(c)
		}
		return nil
	}
	mine := l != nil && l.sum != r.Base // changed here
	if mine && len(r.Came) > 0 {
		// A line taken out here is typed here, should it come again.
		if data, err := p.s.readLocal(l); err == nil && len(data) > 0 {
			r.Came = still(r.Came, data)
		}
	}
	switch {
	case l != nil && c != nil && l.sum == c.sum:
		p.same(id, r, c)
		return nil
	case c == nil && (r.Base == "" || mine || r.Sent != ""):
		if l.sum == r.Sent && p.recorded(id, r, l.sum) {
			return p.trash(id, r, l, true) // it had come there, and was deleted
		}
		if r.Base == "" && r.Sent == "" && p.maybeThere(l) {
			p.busy = true
			return nil
		}
		// New here, changed here since it went, or being sent back: it stays.
		return p.send(id, r, l, nil)
	case c == nil && p.overruled(id, r):
		return p.send(id, r, l, nil)
	case c == nil:
		sure := p.recorded(id, r, r.Base)
		if at, ok := p.s.absent[id]; !sure && (!ok || p.unheard || p.now.Sub(at) < absentFor) {
			p.busy = true
			return nil
		}
		return p.trash(id, r, l, sure)
	case l == nil:
		return p.gone(id, r, c)
	}
	theirs := c.sum != r.Base && c.sum != r.Sent
	switch {
	case l.Size == 0 && c.item.Size > 0:
		// The power went as it was written; or it was emptied in the window,
		// where it is let go of, or written again.
		if p.s.local.Writing(l.id()) {
			return nil
		}
		return p.take(id, r, l, c)
	case c.item.Size == 0:
		// Gocast never leaves a note empty: something else did.
		return p.send(id, r, l, c)
	case theirs && older(c, l) && r.knew(c.sum):
		// What the note was once, come again: no one wrote it since.
		was, err := p.s.readCloud(c)
		if err == nil {
			err = p.keepSeen(id, c.id(), was, c.time())
		}
		if err != nil {
			return err
		}
		return p.send(id, r, l, c)
	case r.Base == "" && r.Sent == "", mine && theirs, theirs && (r.Gone || older(c, l) || p.apart(id, r)):
		return p.both(id, r, l, c)
	case theirs && p.unheard:
		// A note of its own, if the one here was deleted elsewhere.
		p.busy = true
		return nil
	case theirs:
		return p.take(id, r, l, c)
	case r.knew(l.sum) && older(l, c):
		// The note's file here is an older one, brought back: the newer text
		// is a note of its own.
		was, err := p.s.readCloud(c)
		if err == nil {
			err = p.keepSeen(id, c.id(), was, c.time()) // as in both
		}
		if err == nil {
			err = p.keep(id, was, c.time())
		}
		if err != nil {
			return err
		}
	}
	return p.send(id, r, l, c)
}

func older(a, b *side) bool { return a.second() < b.second() }

// same notes that both sides have one text: the last both had, once
// iCloud has it.
func (p *pass) same(id string, r *record, c *side) {
	p.s.st.Notes[id] = r
	r.Sum, r.Stamp = c.sum, c.stamp
	if c.sum != r.Base && c.sum != r.Sent {
		r.Theirs = c.sum // here before this was noted, or before the sync: whose it is is not known
	}
	if r.Base == c.sum && r.Sent == "" && !r.Gone {
		return
	}
	if p.sent(id, c) {
		r.took(c)
		return
	}
	r.sending(c.sum)
	p.busy = true
}

// send writes the note's text here to iCloud Drive, over c, nil for not
// there.
func (p *pass) send(id string, r *record, l, c *side) error {
	data, err := p.s.readLocal(l)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil // about to go, or be written
	}
	if p.now.Sub(p.s.sentAt[id]) < sendEvery && p.s.local.Writing(l.id()) {
		p.busy = true
		return nil
	}
	return p.write(id, r, data, l.time(), c)
}

// write writes data as the note id in iCloud Drive, over c.
func (p *pass) write(id string, r *record, data []byte, mod time.Time, c *side) error {
	name := p.name(id) + notes.Ext
	var was []byte
	if c != nil {
		name = c.name
		var err error
		if was, err = p.s.readCloud(c); err != nil {
			return err
		}
		back := mod.Unix() < c.second()
		if at, ok := p.s.sentAt[id]; ok {
			back = mod.Before(at)
		}
		if c.sum != r.Base && c.sum != r.Sent || c.sum == r.Theirs || back || r.knew(notes.Sum(data)) {
			// Not what this text was made from, whichever step led here; or it
			// came from elsewhere, and this may be of someone who never saw it,
			// an editor with an old text or a file copied here; or this may be an
			// older file, brought back, known here or not.
			if err := p.keepSeen(id, c.id(), was, c.time()); err != nil {
				return err
			}
		}
		if c.Mod != 0 && c.second() >= mod.Unix() {
			// Written on a Mac whose clock is ahead: this one is the newer all
			// the same, on every Mac.
			mod = c.time().Add(time.Second)
		}
	}
	p.busy = true
	// Noted before it is done: Gocast quitting in between, the text there
	// is known for its own.
	fresh := r.Base == "" && r.Sent == "" && len(r.Seen) == 0
	before := *r.clone()
	if c == nil {
		p.met(id, r)
		r.Answered = r.Met
	}
	p.s.st.Notes[id] = r
	r.sending(notes.Sum(data))
	if p.s.unsaved++; !fresh || p.s.unsaved >= 50 { // a new one is no other text's
		p.s.save()
	}
	if err := p.s.cloud.Write(name, data, mod, was); err != nil {
		*r = before // not written: what is there is no text of ours
		return err
	}
	p.s.wrote[id], p.s.sentAt[id] = p.now, p.now
	delete(p.s.absent, id)
	p.s.st.Mine.back(id, r.Sent)
	return nil
}

// take writes the note's text in iCloud here, over l, nil for not there.
func (p *pass) take(id string, r *record, l, c *side) error {
	data, err := p.s.readCloud(c)
	if err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	var was []byte
	if l != nil {
		if was, err = p.s.readLocal(l); err != nil {
			return err
		}
	}
	if err := p.over(id, r, l, was, data, c.time()); err != nil {
		return err
	}
	// It came from iCloud, which has it: what comes next is newer.
	p.met(id, r)
	p.s.st.Mine.back(id, c.sum)
	p.s.st.Notes[id] = r
	r.took(c)
	r.Theirs = c.sum
	// Its time is what an older file brought back is known by now (write), not
	// when the text before it was sent from here.
	delete(p.s.sentAt, id)
	return nil
}

// trash moves the note, deleted elsewhere, to the Trash here; unless sure
// that this text was, it may be put back (doubts).
func (p *pass) trash(id string, r *record, l *side, sure bool) error {
	was, err := p.s.readLocal(l)
	if err != nil {
		return err
	}
	if _, _, err := p.s.cloud.Read(l.name); !errors.Is(err, fs.ErrNotExist) {
		p.busy = true // there after all, or no one can tell
		return nil
	}
	if err := p.s.guard(keptText{Of: id, Name: l.id(), Mod: l.Mod, InTrash: true}, was); err != nil {
		return err
	}
	if !sure {
		p.s.st.Doubts[id] = doubt{ID: l.id(), Text: was, Mod: l.Mod, At: p.now, Answered: r.Answered}
		p.s.save()
	}
	if err := p.s.local.Trash(l.id(), was); err != nil {
		delete(p.s.st.Doubts, id)
		return err
	}
	p.forget(id)
	return nil
}

func (p *pass) forget(id string) {
	delete(p.s.st.Notes, id)
	delete(p.s.absent, id)
	delete(p.s.goneHere, id)
	delete(p.s.wrote, id)
	delete(p.s.sentAt, id)
	delete(p.local, id)
}

// gone follows a note in iCloud that is not here: new there, or deleted
// here, which goes on there unless it changed meanwhile.
func (p *pass) gone(id string, r *record, c *side) error {
	if r.Base == "" && r.Sent == "" || c.sum != r.Base && c.sum != r.Sent {
		return p.take(id, r, nil, c)
	}
	if c.unsettled {
		if !c.item.Here {
			p.fetch(c)
		}
		p.busy = true // iCloud has another text of it, to be read first
		return nil
	}
	_, ours := p.s.st.Mine.deleted(id)
	if !ours {
		// Not deleted in Gocast: in Finder, or the notes' folder is an older
		// one, brought back.
		at, ok := p.s.goneHere[id]
		if !ok {
			at = p.now
			p.s.goneHere[id] = at
		}
		if p.now.Sub(at) < absentFor {
			p.busy = true
			return nil
		}
	}
	was, err := p.s.readCloud(c)
	if err != nil {
		return err
	}
	if ours && c.sum == r.Theirs {
		// What went to the Trash here need not be this text: a file from
		// outside may have been in its place.
		if err := p.keepSeen(id, noteID(c.name), was, c.time()); err != nil {
			return err
		}
	}
	if !ours {
		// It may be the last there is of the text: into the Trash (trashLost).
		k := keptText{Of: id, Name: noteID(c.name), Mod: c.Mod}
		for line := range linesOf(was, bare) {
			k.Lost = append(k.Lost, lineSum(line))
		}
		if err := p.s.guard(k, was); err != nil {
			return err
		}
	}
	if err := p.remove(id, c, r, was); err != nil {
		return err
	}
	p.forget(id)
	return nil
}

// remove removes the note id, not here, from iCloud Drive.
func (p *pass) remove(id string, c *side, r *record, was []byte) error {
	if p.away {
		return ErrNotHere // nothing can be said to the other Macs yet
	}
	// The record goes first: the other Macs are to know why.
	at := p.now
	if v, ok := p.s.st.Mine.deleted(id); ok {
		at = v.At
	}
	p.s.st.Mine.Deleted[id] = r.deletion(at, c.sum)
	if err := p.publish(); err != nil {
		return err
	}
	p.busy = true
	if _, err := os.Lstat(filepath.Join(p.s.local.Dir(), c.name)); !errors.Is(err, fs.ErrNotExist) {
		return ErrChanged // back meanwhile
	}
	if err := p.s.cloud.Remove(c.name, was); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// both keeps both texts of a note changed on both sides: the newer in the
// note, unless it is being written here, the other as a note of its own
// (copy.md 25.4).
func (p *pass) both(id string, r *record, l, c *side) error {
	if p.writing(id, l) {
		return nil
	}
	mine, err := p.s.readLocal(l)
	if err != nil {
		return err
	}
	theirs, err := p.s.readCloud(c)
	if err != nil {
		return err
	}
	if len(mine) == 0 {
		return p.take(id, r, l, c)
	}
	if _, wrote := p.s.written[id]; wrote || l.newer(c) {
		// Kept besides: a copy's first text is taken for the copy itself.
		if err := p.keepSeen(id, c.id(), theirs, c.time()); err != nil {
			return err
		}
		if err := p.keep(id, theirs, c.time()); err != nil {
			return err
		}
		err = p.write(id, r, mine, l.time(), c)
	} else {
		if err := p.keep(id, mine, l.time()); err != nil {
			return err
		}
		err = p.take(id, r, l, c)
	}
	if err == nil {
		p.met(id, r)
		delete(p.s.written, id)
	}
	return err
}

// writing reports whether the note l, changed in two places, is being
// written in the window, or was just now: both texts wait until it is not.
func (p *pass) writing(id string, l *side) bool {
	if p.s.local.Writing(l.id()) {
		p.s.written[id] = p.now
	}
	at, ok := p.s.written[id]
	if !ok || p.now.Sub(at) >= writtenFor {
		return false
	}
	p.busy = true
	return true
}

// keep keeps data as the other copy of the note id, here; the next pass
// sends it. A copy that has the text already does.
func (p *pass) keep(id string, data []byte, mod time.Time) error {
	if len(data) == 0 {
		return nil
	}
	sum := notes.Sum(data)
	other, err := p.free(id, data, sum)
	if err != nil || p.local[key(other)] != nil {
		return err
	}
	if c := p.cloud[key(other)]; c != nil && c.sum != sum {
		return nil // another Mac kept it, and it was changed since
	}
	// Noted before it is done: it is said even if Gocast quits in between.
	copies := p.s.st.Mine.Copies
	copies[key(other)] = copyOf{Of: id, At: p.now, Sum: sum}
	p.theirs(key(other), sum)
	p.s.save()
	if err := p.put(other, data, mod, nil); err != nil {
		delete(copies, key(other))
		return err
	}
	log.Printf("notes sync: %s was changed in two places: both kept", id)
	p.local[key(other)] = &side{name: other + notes.Ext, stamp: stampOf(int64(len(data)), mod), there: true, sum: sum}
	p.busy = true
	return nil
}

// theirs notes that the text sum of the note id, put here, may be from
// elsewhere.
func (p *pass) theirs(id, sum string) {
	r := p.s.st.Notes[id]
	if r == nil {
		r = &record{}
		p.s.st.Notes[id] = r
	}
	r.Theirs = sum
}

// free is the name for the text sum of the note id as another note: one
// not taken, or of the note that has it, or had it when another Mac kept it.
func (p *pass) free(id string, data []byte, sum string) (string, error) {
	base := notes.CopyID(p.name(id), data)
	for other, i := base, 2; ; i++ {
		k := key(other)
		l, c := p.local[k], p.cloud[k]
		switch {
		case l != nil && l.sum == sum:
			return other, nil
		case c != nil && c.sum == "":
			if !c.item.Here {
				p.fetch(c)
			}
			return "", ErrNotHere
		case p.taken[k]:
		case c != nil && p.copied(k, sum), l == nil && (c == nil || c.sum == sum):
			return other, nil
		}
		other = base + "-" + itoa(i)
	}
}

// rename gives the note another name: in iCloud Drive something that is no
// file has its own.
func (p *pass) rename(id string, l *side) error {
	data, err := p.s.readLocal(l)
	if err != nil {
		return err
	}
	other, err := p.free(id, data, l.sum)
	if err != nil {
		return err
	}
	p.busy = true
	k := key(other)
	if p.local[k] == nil {
		if err := p.put(other, data, l.time(), nil); err != nil {
			return err
		}
		p.local[k] = &side{name: other + notes.Ext, stamp: l.stamp, there: true, sum: l.sum}
	}
	if r := p.s.st.Notes[id]; r != nil && r.Theirs == l.sum {
		p.theirs(k, l.sum)
	}
	if err := p.merge(id, l, other, data); err != nil {
		return err
	}
	p.forget(id)
	return nil
}

// copied reports whether another Mac says it kept the text sum as other.
func (p *pass) copied(other, sum string) bool {
	return slices.ContainsFunc(p.others, func(d device) bool {
		v, ok := d.Copies[other]
		return ok && v.Sum == sum
	})
}

// --- Conflicts iCloud kept ---

// strayCopy is a file iCloud named after a note's, two Macs having made
// one of that name: "2026-01-02-030405 2.md".
var strayCopy = regexp.MustCompile(`^(\d{4}-\d\d-\d\d-\d{6}\S*) \d+$`)

// settleConflicts keeps the texts iCloud put aside, as it does with a file
// changed on two devices, and tells it they are dealt with; and does the
// same with the files it named after a note of this Mac. Others of such a
// name are the user's, who duplicated a note, or put an older text beside it.
func (p *pass) settleConflicts() {
	for _, id := range slices.Sorted(maps.Keys(p.cloud)) {
		c := p.cloud[id]
		if c.item.Conflicts && c.sum != "" {
			if err := p.settle(id, c); err != nil {
				p.fail(err)
				p.busy = true
				c.unsettled = true
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.cloud)) {
		c := p.cloud[id]
		m := strayCopy.FindStringSubmatch(noteID(c.name))
		if m == nil || p.local[id] != nil || p.s.st.Notes[id] != nil {
			continue
		}
		note := key(m[1])
		of, r := p.cloud[note], p.s.st.Notes[note]
		ours := r != nil && r.Base == "" && r.Sent != "" && r.Sent == c.sum
		begins := !p.s.st.Merged && p.now.Sub(p.s.st.Since) < firstFor && p.local[note] != nil
		if of == nil || !ours && !begins {
			continue
		}
		delete(p.cloud, id) // no note of its own
		p.busy = true
		if c.unsettled {
			if !c.item.Here {
				p.fetch(c)
			}
			continue // iCloud has another text of it, to be read first
		}
		if of.sum == "" || c.sum == "" {
			for _, v := range []*side{of, c} {
				if v.sum == "" && !v.item.Here {
					p.fetch(v)
				}
			}
			continue // looked at once both are here
		}
		data, err := p.s.readCloud(c)
		if err == nil {
			err = p.keepSeen(id, noteID(c.name), data, c.time())
		}
		if err == nil && r != nil && slices.Contains(r.Past, c.sum) {
			err = p.keep(note, data, c.time()) // someone put it there
		}
		if err == nil {
			err = p.versions(note, of, []Version{{Data: data, Modified: c.time()}})
		}
		if err == nil {
			err = p.remove(id, c, &record{}, data)
		}
		p.fail(err)
	}
}

// settle keeps the texts iCloud put aside for the note id.
func (p *pass) settle(id string, c *side) error {
	versions, err := p.s.cloud.Conflicts(c.name)
	if err != nil {
		return err
	}
	for _, v := range versions { // they may be gone by the next pass
		if err := p.keepSeen(id, noteID(c.name), v.Data, v.Modified); err != nil {
			return err
		}
	}
	if err := p.versions(id, c, versions); err != nil {
		return err
	}
	return p.s.cloud.Settle(c.name)
}

// versions keeps other texts of the note id, c in iCloud: the newest of all
// in the note, on every Mac alike, the others as copies.
func (p *pass) versions(id string, c *side, versions []Version) error {
	if l := p.local[id]; l != nil && (l.sum == "" || p.writing(id, l)) {
		return ErrNotHere // it can't be told yet
	}
	slices.SortStableFunc(versions, func(a, b Version) int { return b.Modified.Compare(a.Modified) })
	for _, v := range versions {
		sum := notes.Sum(v.Data)
		r, l := p.s.st.Notes[id], p.local[id]
		if len(v.Data) == 0 || sum == c.sum {
			continue
		}
		if l != nil && sum == l.sum {
			// The text here lost: the two are compared as changed on both
			// sides, whatever was sent.
			if r != nil {
				p.s.st.Notes[id] = r.unsure()
			}
			continue
		}
		if r != nil && slices.Contains(r.Past, sum) {
			continue // the text here was made from it
		}
		new := &side{name: c.name, stamp: stampOf(int64(len(v.Data)), v.Modified), there: true, sum: sum}
		if _, wrote := p.s.written[id]; !wrote && l != nil && l.sum == c.sum && new.newer(c) {
			// The newer goes into the note, which the next step sends.
			data, err := p.s.readLocal(l)
			if err != nil {
				return err
			}
			if err := p.keep(id, data, l.time()); err != nil {
				return err
			}
			if r == nil {
				r = &record{}
			}
			p.s.st.Notes[id] = r
			r.took(c)
			r.Theirs = sum
			if err := p.over(id, r, l, data, v.Data, v.Modified); err != nil {
				return err
			}
			new.name = l.name
			p.local[id] = new
			continue
		}
		if err := p.keep(id, v.Data, v.Modified); err != nil {
			return err
		}
	}
	p.s.save()
	return nil
}

// --- The first time ---

// maybeThere reports whether the note l, new here, may be one in iCloud
// under another name, not downloaded yet: the first time only.
func (p *pass) maybeThere(l *side) bool {
	if p.s.st.Merged {
		return false
	}
	maybe := false
	for id, c := range p.cloud {
		if c.sum == "" && !c.item.Here && c.Size == l.Size && p.local[id] == nil && p.s.st.Notes[id] == nil {
			p.fetch(c)
			maybe = true
		}
	}
	p.unmerged = p.unmerged || maybe
	return maybe
}

// mergeFirst does, the first time only, for the notes both sides have
// under two names with one text: the one in iCloud stays, and of two Macs
// that begin together, the one whose name comes first.
func (p *pass) mergeFirst() {
	st := p.s.st
	for id, to := range st.Merging { // Gocast quit in between
		if l, t := p.local[id], p.local[to]; l != nil && t != nil && l.sum != "" && l.sum == t.sum {
			p.fail(p.mergeInto(id, to))
		}
		delete(st.Merging, id)
	}
	if st.Merged {
		return
	}
	bySum := map[string]string{}
	for id, c := range p.cloud {
		if c.sum != "" && c.item.Size > 0 && p.local[id] == nil && st.Notes[id] == nil {
			bySum[c.sum] = id
		}
	}
	for _, id := range slices.Sorted(maps.Keys(p.local)) {
		l, r, own := p.local[id], st.Notes[id], p.cloud[id]
		to := bySum[l.sum]
		if to == "" || (own == nil) != (r == nil) || own != nil && own.sum != l.sum {
			continue
		}
		delete(bySum, l.sum)
		if own != nil && id < to {
			// The Mac it is from does away with it, or it is a note after all.
			delete(p.cloud, to)
			p.busy = true
			continue
		}
		st.Merging[id] = to
		p.s.save()
		c := p.cloud[to]
		err := p.take(to, &record{}, nil, c)
		if err == nil {
			p.local[to] = &side{name: c.name, stamp: c.stamp, there: true, sum: l.sum}
			err = p.mergeInto(id, to)
		}
		p.fail(err) // changed meanwhile: a note of its own
		delete(st.Merging, id)
	}
}

// mergeInto does away with the note id for the note to, both here with one
// text.
func (p *pass) mergeInto(id, to string) error {
	l := p.local[id]
	data, err := p.s.readLocal(l)
	if err != nil {
		return err
	}
	if err := p.merge(id, l, noteID(p.local[to].name), data); err != nil {
		return err
	}
	if r := p.s.st.Notes[id]; r != nil && p.cloud[id] != nil {
		p.s.st.Mine.Deleted[id] = r.deletion(p.now, l.sum) // there too, next
		delete(p.local, id)
		return nil
	}
	p.forget(id)
	return nil
}

// merge has the note to, here with the same text, in the place of l, the
// note id, among those pinned as well.
func (p *pass) merge(id string, l *side, to string, data []byte) error {
	if err := p.s.guard(keptText{Of: id, Name: l.id(), Mod: l.Mod}, data); err != nil {
		return err
	}
	pins := p.s.local.Pins()
	if err := p.s.local.Merge(l.id(), to, data); err != nil {
		return err
	}
	st := p.s.st
	for _, k := range st.Kept { // what is said of the one is of the other now
		if k.Of == id {
			k.Of = key(to)
		}
	}
	if r, t := st.Notes[id], st.Notes[key(to)]; t != nil {
		if t.Came = nil; r != nil {
			t.Came = r.Came
		}
	}
	if i := slices.Index(pins, l.id()); i >= 0 {
		was := slices.Delete(slices.Clone(pins), i, i+1)
		pins[i] = to
		if !slices.Contains(was, to) {
			p.s.local.SetPins(was, pins)
		}
	}
	return nil
}

// --- What a Mac says of its notes ---

// tellCopies says once, on each Mac, that a note was kept twice, whichever
// Mac did it.
func (p *pass) tellCopies() {
	all := maps.Clone(p.s.st.Mine.Copies)
	for _, d := range p.others {
		maps.Copy(all, d.Copies)
	}
	for _, other := range slices.Sorted(maps.Keys(all)) {
		v := all[other]
		l, of := p.local[other], p.local[v.Of]
		if _, ok := p.s.st.Told[other]; ok || l == nil || of == nil || l.sum == "" {
			continue
		}
		p.s.st.Told[other] = p.now
		if l.sum == v.Sum && v.At.After(p.s.st.Since.Add(-time.Hour)) {
			p.s.local.Kept(of.id(), l.id())
		}
	}
	for other := range p.s.st.Told {
		if _, ok := all[other]; !ok {
			delete(p.s.st.Told, other)
		}
	}
}

// pins has the same notes pinned everywhere: of each note, what was done
// last counts, and those pinned stand in the order they were pinned.
func (p *pass) pins() {
	names := p.s.local.Pins()
	now := make([]string, len(names))
	for i, id := range names {
		now[i] = key(id)
	}
	me := &p.s.st.Mine
	last := maps.Clone(me.Pins)
	for _, d := range p.others {
		for id, v := range d.Pins {
			if was, ok := last[id]; !ok || v.At.After(was.At) || v.At.Equal(was.At) && v.On && !was.On {
				last[id] = v
			}
		}
	}
	at := p.now
	set := func(id string, on bool) {
		// After what is known, whatever the clocks of the Macs say.
		if was := last[id].At; !at.After(was) {
			at = was.Add(time.Millisecond)
		}
		me.Pins[id] = pin{On: on, At: at}
		last[id] = me.Pins[id]
		at = at.Add(time.Millisecond)
	}
	// What was done here since: in the order of the list, where those
	// pinned anew are last.
	kept := slices.DeleteFunc(slices.Clone(p.s.st.Pinned), func(id string) bool { return !slices.Contains(now, id) })
	for i, id := range now {
		if i < len(kept) && kept[i] == id {
			continue
		}
		kept = kept[:min(i, len(kept))]
		if last[id].On && !slices.Contains(p.s.st.Pinned, id) {
			continue // elsewhere too, before
		}
		set(id, true)
	}
	for _, id := range p.s.st.Pinned {
		// Not a note that is only not here: deleted elsewhere, or not come.
		_, deleted := me.deleted(id)
		if !slices.Contains(now, id) && (p.local[id] != nil || deleted) {
			set(id, false)
		}
	}
	var want []string
	for id, v := range last {
		if v.On && p.local[id] != nil {
			want = append(want, id)
		}
	}
	slices.SortFunc(want, func(a, b string) int {
		return cmp.Or(last[a].At.Compare(last[b].At), strings.Compare(a, b))
	})
	p.s.st.Pinned = want
	if !slices.Equal(want, now) {
		ids := make([]string, len(want))
		for i, id := range want {
			ids[i] = p.local[id].id()
		}
		if !p.s.local.SetPins(names, ids) {
			// Pinned here meanwhile: the next pass takes that first.
			p.s.st.Pinned = now
			p.busy = true
		}
	}
}

// readOthers reads what the other Macs say.
func (p *pass) readOthers() error {
	items, err := p.s.cloud.List(metaDir)
	if ofAll(err) || errors.Is(err, ErrNotHere) {
		return err
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		p.fail(err)
		p.away, p.unheard = true, true
		p.others = slices.Collect(maps.Values(p.s.meta))
		return nil
	}
	p.others = nil
	own := false
	for _, it := range items {
		if it.Folder || !strings.HasSuffix(it.Name, ".json") {
			continue
		}
		name := metaDir + "/" + it.Name
		data, _, err := p.s.cloud.Read(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case ofAll(err):
			return err
		case err != nil:
			if errors.Is(err, ErrNotHere) {
				p.fetch(&side{name: name})
			} else {
				p.fail(err)
			}
			if it.Name == p.s.st.Device+".json" {
				own, p.away = true, true
				continue
			}
			p.unheard = true
			if old, ok := p.s.meta[it.Name]; ok {
				p.others = append(p.others, old)
			}
			continue
		}
		if it.Name == p.s.st.Device+".json" {
			if s := notes.Sum(data); s == p.s.st.Said || s == p.s.st.Saying {
				own = true
				p.s.said = data
				if !it.Sent {
					p.busy = true
				}
				continue
			}
			// Another Mac writes this file too, made from a copy of this
			// one: from now on it is that Mac's.
			p.s.st.Device = newDevice()
		}
		d, err := parseDevice(data)
		if err != nil {
			log.Printf("notes sync: %s: %v", name, err)
			continue
		}
		p.s.meta[it.Name] = d
		p.others = append(p.others, d)
	}
	if !own {
		p.s.said, p.s.st.Said, p.s.st.Saying = nil, "", ""
	}
	if !p.unheard {
		p.s.unheard = time.Time{}
	} else if p.s.unheard.IsZero() {
		p.s.unheard = p.now
	} else if p.now.Sub(p.s.unheard) >= recordFor {
		p.unheard = false // it may never come
	}
	return nil
}

// publish writes what this Mac says, when it says something else.
func (p *pass) publish() error {
	me := &p.s.st.Mine
	for id, v := range me.Deleted {
		if long := p.now.Sub(v.At); long > keepRecords || v.Back != "" && long > doubtFor {
			delete(me.Deleted, id)
		}
	}
	for id, v := range me.Pins {
		if !v.On && p.now.Sub(v.At) > keepRecords {
			delete(me.Pins, id)
		}
	}
	for id, v := range me.Copies {
		if p.now.Sub(v.At) > keepRecords {
			delete(me.Copies, id)
		}
	}
	if p.away {
		return nil
	}
	data, err := me.encode()
	if err != nil {
		return err
	}
	if bytes.Equal(data, p.s.said) || p.s.said == nil && me.empty() {
		return nil
	}
	p.busy = true
	p.s.st.Saying = notes.Sum(data)
	p.s.save()
	name := metaDir + "/" + p.s.st.Device + ".json"
	if err := p.s.cloud.Write(name, data, p.now, p.s.said); err != nil {
		return err
	}
	p.s.said, p.s.st.Said, p.s.st.Saying = data, p.s.st.Saying, ""
	return nil
}
