package notesync

import (
	"bytes"
	"cmp"
	"errors"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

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
	// absentFor is how long a file must be gone from iCloud Drive before
	// the note is taken for deleted: iCloud may be putting another in its
	// place.
	absentFor = 4 * time.Second
	// fetchAgain is how long until a download is asked for again.
	fetchAgain = 30 * time.Second
	// keepRecords is how long a deletion is remembered.
	keepRecords = 366 * 24 * time.Hour
)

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
	sum   string // "" when its text is not known: not downloaded
	item  Item   // in iCloud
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
}

// run does a pass, and says how the sync stands after it.
func (s *Sync) run() (Status, error) {
	p := &pass{s: s, now: s.now()}
	s.takeDeleted()
	create := len(s.st.Notes) == 0 || s.create
	err := s.cloud.Open(create)
	if errors.Is(err, ErrNoFolder) {
		// The folder, there once, is gone.
		n := 0
		if err := p.readLocal(); err != nil {
			return Status{}, err
		}
		s.missing = nil
		for id := range s.st.Notes {
			if p.local[id] != nil {
				s.missing = append(s.missing, id)
				n++
			}
		}
		if n > 0 {
			return Status{State: Missing, Notes: n}, nil
		}
		err = s.cloud.Open(true)
	}
	if err != nil {
		return Status{}, err
	}
	s.create = false
	if err := p.readLocal(); err != nil {
		return Status{}, err
	}
	if err := p.readCloud(); err != nil {
		return Status{}, err
	}
	if n := p.checkMissing(); n > 0 {
		return Status{State: Missing, Notes: n}, nil
	}
	p.checkLocal()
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
	for _, id := range slices.Sorted(maps.Keys(ids)) {
		p.fail(p.note(id))
	}
	p.tellCopies()
	p.pins()
	p.fail(p.publish())
	s.save()
	switch {
	case p.err != nil:
		return Status{}, p.err
	case p.full:
		return Status{State: Full}, nil
	case !s.cloud.Online():
		return Status{State: Offline}, nil
	case p.busy:
		return Status{State: Syncing}, nil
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
// note. Names are compared composed: iCloud and the disk may spell one
// name in two ways.
func noteID(name string) string {
	id, ok := strings.CutSuffix(name, notes.Ext)
	if !ok || id == "" || strings.HasPrefix(id, ".") {
		return ""
	}
	return norm.NFC.String(id)
}

func (p *pass) readLocal() error {
	p.local = map[string]*side{}
	dir := p.s.local.Dir()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	seen := map[string]known{}
	for _, e := range entries {
		id := noteID(e.Name())
		if id == "" || e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue // gone meanwhile
		}
		v := &side{name: e.Name(), stamp: stampOf(info.Size(), info.ModTime()), there: true}
		if k, ok := p.s.seen[id]; ok && k.stamp == v.stamp {
			v.sum = k.sum
		} else {
			data, err := os.ReadFile(filepath.Join(dir, e.Name()))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err // never taken for gone
			}
			v.sum = notes.Sum(data)
		}
		seen[id] = known{v.stamp, v.sum}
		p.local[id] = v
	}
	p.s.seen = seen
	return nil
}

func (p *pass) readCloud() error {
	p.cloud = map[string]*side{}
	items, err := p.s.cloud.List("")
	if err != nil {
		return err
	}
	for _, it := range items {
		id := noteID(it.Name)
		if id == "" {
			continue
		}
		v := &side{name: it.Name, stamp: stampOf(it.Size, it.Modified), there: true, item: it}
		p.cloud[id] = v
		if r := p.s.st.Notes[id]; r != nil && r.Stamp == v.stamp {
			v.sum = r.Sum
		} else if it.Here {
			data, _, err := p.s.cloud.Read(it.Name)
			switch {
			case errors.Is(err, fs.ErrNotExist), errors.Is(err, ErrNotHere):
				p.busy = true // changing: the next pass sees it
			case err != nil:
				return err
			default:
				v.sum = notes.Sum(data)
			}
		}
		if errors.Is(it.Err, ErrFull) {
			p.full = true
		}
	}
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

// checkMissing looks for notes gone from iCloud Drive that no Mac says it
// deleted. Many at once, or all, is not taken for deleting: it returns how
// many, and nothing is done. A few are, once gone for a while.
func (p *pass) checkMissing() int {
	var gone []string
	synced := 0
	for id, r := range p.s.st.Notes {
		if r.Base == "" {
			continue
		}
		synced++
		if p.cloud[id] != nil {
			delete(p.s.absent, id)
			continue
		}
		if l := p.local[id]; l != nil && !p.recorded(id) {
			gone = append(gone, id)
		}
		if _, ok := p.s.absent[id]; !ok {
			p.s.absent[id] = p.now
		}
	}
	p.s.missing = nil
	if !many(len(gone), synced) {
		return 0
	}
	slices.Sort(gone)
	p.s.missing = gone
	return len(gone)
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
		if _, ok := p.s.st.Mine.Deleted[id]; !ok && p.local[id] == nil && p.cloud[id] != nil {
			gone = append(gone, id)
		}
	}
	if len(gone) > 0 && (many(len(gone), synced) || len(p.local) == 0 && len(gone) > 1) {
		log.Printf("notes sync: %d notes gone from the folder: back from iCloud", len(gone))
		for _, id := range gone {
			delete(p.s.st.Notes, id)
		}
	}
}

// recorded reports whether a Mac says it deleted the note id.
func (p *pass) recorded(id string) bool {
	for _, d := range p.others {
		if _, ok := d.Deleted[id]; ok {
			return true
		}
	}
	return false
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
	if c != nil && c.sum == "" { // not downloaded, and not what it was
		if !c.item.Here {
			p.fetch(c)
		}
		return nil
	}
	mine := l != nil && l.sum != r.Base // changed here
	switch {
	case l != nil && c != nil && l.sum == c.sum:
		p.same(id, r, c)
		return nil
	case c == nil && (r.Base == "" || mine):
		// New here, or gone there and changed here since: it stays.
		return p.send(id, r, l, nil)
	case c == nil:
		if at, ok := p.s.absent[id]; !p.recorded(id) && ok && p.now.Sub(at) < absentFor {
			p.busy = true
			return nil
		}
		return p.trash(id, l)
	case l == nil:
		return p.gone(id, r, c)
	}
	theirs := c.sum != r.Base && c.sum != r.Sent
	switch {
	case c.item.Size == 0:
		// Gocast never leaves a note empty: something else did.
		return p.send(id, r, l, c)
	case r.Base == "" && r.Sent == "", mine && theirs:
		return p.both(id, r, l, c)
	case theirs:
		return p.take(id, r, l, c)
	}
	return p.send(id, r, l, c)
}

// same notes that both sides have one text: the last both had, once
// iCloud has it.
func (p *pass) same(id string, r *record, c *side) {
	p.s.st.Notes[id] = r
	r.Sum, r.Stamp = c.sum, c.stamp
	if p.sent(id, c) {
		r.Base, r.Sent = c.sum, ""
		return
	}
	r.Sent = c.sum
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
	return p.write(id, r, data, l.time(), c)
}

// write writes data as the note id in iCloud Drive, over c.
func (p *pass) write(id string, r *record, data []byte, mod time.Time, c *side) error {
	name := id + notes.Ext
	var was []byte
	if c != nil {
		name = c.name
		var err error
		if was, err = p.s.readCloud(c); err != nil {
			return err
		}
	}
	p.busy = true
	// Noted before it is done: Gocast quitting in between, the text there
	// is known for its own.
	sum := notes.Sum(data)
	p.s.st.Notes[id] = r
	r.Sent = sum
	p.s.save()
	if err := p.s.cloud.Write(name, data, mod, was); err != nil {
		return err
	}
	p.s.wrote[id] = p.now
	delete(p.s.absent, id)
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
	name := id
	if l != nil {
		name = strings.TrimSuffix(l.name, notes.Ext)
		if was, err = p.s.readLocal(l); err != nil {
			return err
		}
	}
	if err := p.s.local.Put(name, data, c.time(), was); err != nil {
		return err
	}
	delete(p.s.st.Mine.Deleted, id)
	p.same(id, r, c)
	return nil
}

// trash moves the note, deleted elsewhere, to the Trash here.
func (p *pass) trash(id string, l *side) error {
	was, err := p.s.readLocal(l)
	if err != nil {
		return err
	}
	if err := p.s.local.Trash(strings.TrimSuffix(l.name, notes.Ext), was); err != nil {
		return err
	}
	p.forget(id)
	return nil
}

func (p *pass) forget(id string) {
	delete(p.s.st.Notes, id)
	delete(p.s.absent, id)
	delete(p.s.wrote, id)
	delete(p.local, id)
}

// gone follows a note in iCloud that is not here: new there, or deleted
// here, which goes on there unless it changed meanwhile.
func (p *pass) gone(id string, r *record, c *side) error {
	if r.Base == "" && r.Sent == "" || c.sum != r.Base && c.sum != r.Sent {
		return p.take(id, r, nil, c)
	}
	was, err := p.s.readCloud(c)
	if err != nil {
		return err
	}
	// The record goes first: the other Macs are to know why.
	if _, ok := p.s.st.Mine.Deleted[id]; !ok {
		p.s.st.Mine.Deleted[id] = p.now
	}
	if err := p.publish(); err != nil {
		return err
	}
	p.busy = true
	if err := p.s.cloud.Remove(c.name, was); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	p.forget(id)
	return nil
}

// both keeps both texts of a note changed on both sides: the newer in the
// note, unless it is being written here, the other as a note of its own
// (copy.md 25.4).
func (p *pass) both(id string, r *record, l, c *side) error {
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
	name := strings.TrimSuffix(l.name, notes.Ext)
	if p.s.local.Writing(name) || !c.time().After(l.time()) {
		if err := p.keep(id, theirs, c.time()); err != nil {
			return err
		}
		return p.write(id, r, mine, l.time(), c)
	}
	if err := p.keep(id, mine, l.time()); err != nil {
		return err
	}
	return p.take(id, r, l, c)
}

// keep keeps data as the other copy of the note id, here; the next pass
// sends it. A note that has the text already does.
func (p *pass) keep(id string, data []byte, mod time.Time) error {
	if len(data) == 0 {
		return nil
	}
	sum := notes.Sum(data)
	for other, v := range p.local {
		if other != id && v.sum == sum {
			return nil
		}
	}
	other := notes.CopyID(id, data)
	for base, i := other, 2; p.local[other] != nil || p.cloud[other] != nil && p.cloud[other].sum != sum; i++ {
		other = base + "-" + itoa(i)
	}
	if err := p.s.local.Put(other, data, mod, nil); err != nil {
		return err
	}
	log.Printf("notes sync: %s was changed in two places: both kept", id)
	p.local[other] = &side{name: other + notes.Ext, stamp: stampOf(int64(len(data)), mod), there: true, sum: sum}
	p.busy = true
	p.s.st.Mine.Copies[other] = copyOf{Of: id, At: p.now}
	return nil
}

// --- Conflicts iCloud kept ---

// strayCopy is a file iCloud or the Finder named after another: "a 2.md".
var strayCopy = regexp.MustCompile(`^(.+) \d+$`)

// settleConflicts keeps the texts iCloud put aside, as it does with a file
// changed on two devices, and tells it they are dealt with; and turns the
// files it named after a note into the note's other copy.
func (p *pass) settleConflicts() {
	for id, c := range p.cloud {
		if c.item.Conflicts && c.sum != "" {
			p.fail(p.settle(id, c))
		}
	}
	for id, c := range p.cloud {
		m := strayCopy.FindStringSubmatch(id)
		if m == nil || c.sum == "" || p.local[id] != nil || p.s.st.Notes[id] != nil {
			continue
		}
		of := p.cloud[m[1]]
		if of == nil || p.s.st.Notes[m[1]] == nil && p.local[m[1]] == nil {
			continue
		}
		data, err := p.s.readCloud(c)
		if err == nil && c.sum != of.sum {
			err = p.keep(m[1], data, c.time())
		}
		if err == nil {
			err = p.s.cloud.Remove(c.name, data)
		}
		if err != nil {
			p.fail(err)
			continue
		}
		p.busy = true
		delete(p.cloud, id)
	}
}

func (p *pass) settle(id string, c *side) error {
	versions, err := p.s.cloud.Conflicts(c.name)
	if err != nil {
		return err
	}
	l := p.local[id]
	for _, v := range versions {
		sum := notes.Sum(v.Data)
		switch {
		case sum == c.sum || len(v.Data) == 0:
		case l != nil && sum == l.sum:
			// The text here lost: the two are compared as changed on both
			// sides, whatever was sent.
			p.s.st.Notes[id] = &record{}
		default:
			if r := p.s.st.Notes[id]; r != nil && sum == r.Base {
				continue // the text both changed
			}
			if err := p.keep(id, v.Data, v.Modified); err != nil {
				return err
			}
		}
	}
	p.s.save()
	return p.s.cloud.Settle(c.name)
}

// mergeFirst does, the first time only, for the notes both sides have
// under two names with one text: the one in iCloud stays.
func (p *pass) mergeFirst() {
	if len(p.s.st.Notes) > 0 {
		return
	}
	bySum := map[string]string{}
	for id, c := range p.cloud {
		if c.sum != "" && c.item.Size > 0 && p.local[id] == nil {
			bySum[c.sum] = id
		}
	}
	pins := p.s.local.Pins()
	repin := false
	for _, id := range slices.Sorted(maps.Keys(p.local)) {
		l := p.local[id]
		to := bySum[l.sum]
		if to == "" || p.cloud[id] != nil {
			continue
		}
		if err := p.take(to, &record{}, nil, p.cloud[to]); err != nil {
			p.fail(err)
			continue
		}
		p.local[to] = &side{name: to + notes.Ext, stamp: p.cloud[to].stamp, there: true, sum: l.sum}
		if err := p.trash(id, l); err != nil {
			p.fail(err)
			continue
		}
		delete(bySum, l.sum)
		if i := slices.Index(pins, id); i >= 0 {
			pins[i], repin = to, true
		}
	}
	if repin {
		p.s.local.SetPins(pins)
	}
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
		of := all[other].Of
		if _, ok := p.s.st.Told[other]; ok || p.local[other] == nil || p.local[of] == nil {
			continue
		}
		p.s.st.Told[other] = p.now
		p.s.local.Kept(of, other)
	}
}

// pins has the same notes pinned everywhere: of each note, what was done
// last counts, and those pinned stand in the order they were pinned.
func (p *pass) pins() {
	now := p.s.local.Pins()
	me := &p.s.st.Mine
	// What was done here since: in the order of the list.
	at := p.now
	for _, id := range now {
		if !slices.Contains(p.s.st.Pinned, id) {
			me.Pins[id] = pin{On: true, At: at}
			at = at.Add(time.Millisecond)
		}
	}
	for _, id := range p.s.st.Pinned {
		// Not a note that is only not here: deleted elsewhere, or not come.
		if !slices.Contains(now, id) && (p.local[id] != nil || p.s.st.Mine.Deleted[id] != (time.Time{})) {
			me.Pins[id] = pin{On: false, At: at}
		}
	}
	last := maps.Clone(me.Pins)
	for _, d := range p.others {
		for id, v := range d.Pins {
			if was, ok := last[id]; !ok || v.At.After(was.At) || v.At.Equal(was.At) && v.On && !was.On {
				last[id] = v
			}
		}
	}
	var want []string
	for id, v := range last {
		if v.On {
			want = append(want, id)
		}
	}
	slices.SortFunc(want, func(a, b string) int {
		return cmp.Or(last[a].At.Compare(last[b].At), strings.Compare(a, b))
	})
	here := slices.DeleteFunc(slices.Clone(want), func(id string) bool { return p.local[id] == nil })
	if !slices.Equal(here, now) {
		p.s.local.SetPins(here)
	}
	p.s.st.Pinned = here
}

// readOthers reads what the other Macs say.
func (p *pass) readOthers() error {
	items, err := p.s.cloud.List(metaDir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	p.others = nil
	own := false
	for _, it := range items {
		if !strings.HasSuffix(it.Name, ".json") {
			continue
		}
		name := metaDir + "/" + it.Name
		data, _, err := p.s.cloud.Read(name)
		switch {
		case errors.Is(err, ErrNotHere):
			p.fetch(&side{name: name})
			if old, ok := p.s.meta[it.Name]; ok {
				p.others = append(p.others, old)
			}
			continue
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return err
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
	return nil
}

// publish writes what this Mac says, when it says something else.
func (p *pass) publish() error {
	me := &p.s.st.Mine
	for id, at := range me.Deleted {
		if p.now.Sub(at) > keepRecords {
			delete(me.Deleted, id)
		}
	}
	for id, v := range me.Pins {
		if !v.On && p.now.Sub(v.At) > keepRecords {
			delete(me.Pins, id)
		}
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
