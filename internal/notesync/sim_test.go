package notesync

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gocast/internal/notes"
)

// A simulated iCloud: a server, and on each Mac a copy of its files that is
// sent and fetched a file at a time, late, in any order, with conflicts.

type simVersion struct {
	data []byte
	mod  time.Time
	n    int // which write on the server
	gone bool
}

type simWorld struct {
	t      testing.TB
	rnd    *rand.Rand
	now    time.Time
	files  map[string]simVersion
	aside  map[string][]Version // of each file, unsettled
	n      int
	macs   []*simMac
	strays bool // two files made of one name become "a.md" and "a 2.md"
	// gonewins: a file deleted on one Mac and changed on another may go.
	gonewins bool
	logged   []string
	tokens   int
	turn     int
	deleted  map[string]bool    // tokens that need not be anywhere
	by       map[string]*simMac // the Mac each token was typed on
	lines    bool               // some of what is typed is on a line of its own
	found    tally
}

// simFile is a file of a Mac's copy.
type simFile struct {
	data  []byte
	mod   time.Time
	base  int  // the server's write it comes from
	here  bool // downloaded
	dirty bool // to be sent
	gone  bool // deleted here, to be sent
	fetch bool // asked for
	turn  int  // another at each change of the file
}

type simMac struct {
	w       *simWorld
	name    string
	dir     string // of the notes
	trash   map[string]bool
	thrown  []string // each time something went to it: the note and its text
	files   map[string]*simFile
	settled map[string]int // how many of the versions put aside are settled here
	online  bool
	drive   bool
	account string // the Apple Account, "" for the first
	folder  bool
	crashIn int // steps until it crashes, 0 for never
	s       *Sync
	pinned  []string
	typing  map[string]string // the note's text as the window has it, unsaved
	base    map[string]string // what each was typed on
	kept    []string
	late    int // kept texts that went to the Trash
	drift   time.Duration
}

type crash struct{}

// The disk is not waited for, thousands of times.
func init() {
	flush = func(*os.File) error { return nil }
	notes.Flush = flush
}

func newWorld(t testing.TB, seed int64, macs int) *simWorld {
	w := &simWorld{t: t, rnd: rand.New(rand.NewSource(seed)), now: time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC),
		files: map[string]simVersion{}, aside: map[string][]Version{}, deleted: map[string]bool{}, by: map[string]*simMac{}}
	for i := range macs {
		m := &simMac{w: w, name: string(rune('A' + i)), online: true, drive: true, dir: t.TempDir(),
			trash: map[string]bool{}, files: map[string]*simFile{}, settled: map[string]int{},
			typing: map[string]string{}, base: map[string]string{}}
		m.start()
		w.macs = append(w.macs, m)
	}
	return w
}

func (w *simWorld) log(format string, args ...any) {
	w.logged = append(w.logged, w.now.Format("15:04:05 ")+fmt.Sprintf(format, args...))
}

// start is Gocast started, again.
func (m *simMac) start() {
	m.s = New(Options{Replaced: replaced, Local: m, Cloud: m, File: filepath.Join(m.dir, ".state.json"), Now: func() time.Time { return m.w.now.Add(m.drift) }})
	m.s.load()
}

// step counts towards a crash.
func (m *simMac) step() {
	if m.crashIn > 0 {
		if m.crashIn--; m.crashIn == 0 {
			panic(crash{})
		}
	}
}

// sync makes a pass, and starts again after a crash in it.
func (m *simMac) sync() (st Status, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crash); !ok {
				panic(r)
			}
			m.w.log("%s crashed", m.name)
			m.start()
		}
	}()
	return m.s.run()
}

// --- Cloud ---

func (m *simMac) Open(create bool) error {
	if !m.drive {
		return ErrNoDrive
	}
	if !m.folder {
		for _, f := range m.files {
			if !f.gone {
				m.folder = true
			}
		}
	}
	if !m.folder {
		if !create {
			return ErrNoFolder
		}
		m.folder = true
	}
	return nil
}

func (m *simMac) List(sub string) (items []Item, err error) {
	m.step()
	for _, name := range slices.Sorted(maps.Keys(m.files)) {
		f := m.files[name]
		dir, base := filepath.Split(name)
		if f.gone || strings.TrimSuffix(dir, "/") != sub {
			continue
		}
		items = append(items, Item{Name: base, Size: int64(len(f.data)), Modified: f.mod, Changed: int64(f.turn), Here: f.here,
			Sent: !f.dirty, Conflicts: len(m.w.aside[name]) > m.settled[name] && !f.dirty && f.base == m.w.files[name].n})
	}
	return items, nil
}

func (m *simMac) Read(name string) ([]byte, time.Time, error) {
	f := m.files[name]
	switch {
	case f == nil || f.gone:
		return nil, time.Time{}, fs.ErrNotExist
	case !f.here:
		return nil, time.Time{}, ErrNotHere
	}
	return bytes.Clone(f.data), f.mod, nil
}

func (m *simMac) still(name string, was []byte) (*simFile, error) {
	f := m.files[name]
	there := f != nil && !f.gone
	if !there && was == nil {
		return f, nil
	}
	if there && !f.here || there != (was != nil) || !bytes.Equal(f.data, was) {
		return nil, ErrChanged
	}
	return f, nil
}

func (m *simMac) Write(name string, data []byte, mod time.Time, was []byte) error {
	m.step()
	f, err := m.still(name, was)
	if err != nil {
		return err
	}
	if f == nil {
		f = &simFile{}
		m.files[name] = f
	}
	f.data, f.mod, f.here, f.dirty, f.gone = bytes.Clone(data), mod, true, true, false
	m.w.turn++
	f.turn = m.w.turn
	m.w.log("%s cloud write %s %q over %q", m.name, name, short(data), short(was))
	m.step()
	return nil
}

func (m *simMac) Remove(name string, was []byte) error {
	m.step()
	f, err := m.still(name, was)
	if err != nil {
		return err
	}
	if f == nil {
		return fs.ErrNotExist
	}
	f.gone, f.dirty = true, true
	m.w.log("%s cloud remove %s", m.name, name)
	m.step()
	return nil
}

func (m *simMac) Fetch(name string) error {
	if f := m.files[name]; f != nil {
		f.fetch = true
	}
	return nil
}

func (m *simMac) Conflicts(name string) ([]Version, error) {
	return slices.Clone(m.w.aside[name][min(m.settled[name], len(m.w.aside[name])):]), nil
}

func (m *simMac) Settle(name string) error {
	m.step()
	m.settled[name] = len(m.w.aside[name])
	m.step()
	return nil
}

func (m *simMac) Account(was []byte) ([]byte, bool) {
	return []byte("account" + m.account), was == nil || string(was) == "account"+m.account
}

func (m *simMac) Online() bool { return m.online }

// --- Local ---

func (m *simMac) Dir() string { return m.dir }

func (m *simMac) path(id string) string { return filepath.Join(m.dir, id+notes.Ext) }

func (m *simMac) localStill(id string, was []byte) error {
	data, err := os.ReadFile(m.path(id))
	if err != nil && was == nil {
		return nil
	}
	if err != nil || was == nil || !bytes.Equal(data, was) {
		return ErrChanged
	}
	return nil
}

func (m *simMac) Put(id string, md []byte, mod time.Time, was []byte) error {
	m.step()
	if err := m.localStill(id, was); err != nil {
		return err
	}
	if _, err := notes.Write(m.dir, id, string(md), mod); err != nil {
		return err
	}
	m.w.log("%s put %s %q over %q", m.name, id, short(md), short(was))
	m.step()
	return nil
}

func (m *simMac) Trash(id string, was []byte) error {
	m.step()
	if _, ok := m.typing[id]; ok {
		return ErrChanged
	}
	if err := m.localStill(id, was); err != nil {
		return err
	}
	m.w.log("%s trash %s %q", m.name, id, short(was))
	if slices.ContainsFunc(m.s.st.Kept, func(k *keptText) bool { return k.As == id }) {
		m.late++
	}
	m.throw(id, string(was))
	m.remove(id)
	m.step()
	return nil
}

func (m *simMac) throw(id, text string) {
	m.trash[text] = true
	m.thrown = append(m.thrown, id+" "+text)
}

func (m *simMac) remove(id string) {
	if err := os.Remove(m.path(id)); err != nil {
		m.w.t.Fatal(err)
	}
	m.pinned = slices.DeleteFunc(m.pinned, func(v string) bool { return v == id })
}

func (m *simMac) Merge(id, to string, was []byte) error {
	m.step()
	if _, ok := m.typing[id]; ok {
		return ErrChanged
	}
	if err := m.localStill(id, was); err != nil {
		return err
	}
	m.w.log("%s merge %s into %s", m.name, id, to)
	m.remove(id)
	m.step()
	return nil
}

func (m *simMac) Writing(id string) bool { _, ok := m.typing[id]; return ok }

func (m *simMac) Kept(id, other string) {
	m.w.log("%s kept %s and %s", m.name, id, other)
	m.kept = append(m.kept, id+" "+other)
}

func (m *simMac) Pins() []string { return slices.Clone(m.pinned) }

func (m *simMac) SetPins(was, ids []string) bool {
	if !slices.Equal(was, m.pinned) {
		return false
	}
	m.pinned = slices.Clone(ids)
	return true
}

// --- iCloud at work ---

// carry has iCloud do one thing on the Mac: send a file or fetch one.
func (m *simMac) carry() bool {
	if !m.online || !m.drive {
		return false
	}
	w := m.w
	type job struct {
		name string
		do   func()
	}
	var jobs []job
	for _, name := range slices.Sorted(maps.Keys(m.files)) {
		if f := m.files[name]; f.dirty {
			jobs = append(jobs, job{name, func() { m.send(name, f) }})
		} else if f.fetch && !f.here {
			jobs = append(jobs, job{name, func() { f.here, f.fetch = true, false }})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(w.files)) {
		v, f := w.files[name], m.files[name]
		if f != nil && (f.dirty || f.base == v.n) || f == nil && v.gone {
			continue
		}
		jobs = append(jobs, job{name, func() {
			if v.gone {
				delete(m.files, name)
			} else {
				w.turn++
				m.files[name] = &simFile{data: v.data, mod: v.mod, base: v.n, here: f != nil && f.here && w.rnd.Intn(3) > 0, turn: w.turn}
				m.folder = true
			}
			w.log("%s fetched %s %q", m.name, name, short(v.data))
		}})
	}
	if len(jobs) == 0 {
		return false
	}
	jobs[w.rnd.Intn(len(jobs))].do()
	return true
}

func short(b []byte) string {
	if len(b) > 40 {
		return string(b[:20]) + "…" + string(b[len(b)-20:])
	}
	return string(b)
}

func strayOf(name string) string { return strings.TrimSuffix(name, notes.Ext) + " 2" + notes.Ext }

func (m *simMac) send(name string, f *simFile) {
	w := m.w
	v, there := w.files[name]
	put := func(data []byte, mod time.Time, gone bool) {
		w.n++
		w.files[name] = simVersion{data, mod, w.n, gone}
	}
	switch {
	case !there && f.gone:
		delete(m.files, name)
		return
	case v.gone && !f.gone && f.base != v.n && w.gonewins && w.rnd.Intn(2) == 0:
		w.log("%s: change of %s loses", m.name, name)
		delete(m.files, name)
		return
	case !there || f.base == v.n, v.gone && !f.gone:
		put(f.data, f.mod, f.gone)
	case v.gone && f.gone:
	case f.gone:
		// Deleted here, changed there: it stays.
		w.log("%s: delete of %s loses", m.name, name)
		m.files[name] = &simFile{data: v.data, mod: v.mod, base: v.n, here: false}
		return
	case bytes.Equal(v.data, f.data):
	case w.strays && f.base == 0 && !strings.HasPrefix(name, metaDir) && w.files[strayOf(name)].n == 0:
		stray := strayOf(name)
		w.log("%s: %s is %s", m.name, name, stray)
		w.n++
		w.files[stray] = simVersion{f.data, f.mod, w.n, false}
		m.files[stray] = &simFile{data: f.data, mod: f.mod, base: w.n, here: true}
		m.files[name] = &simFile{data: v.data, mod: v.mod, base: v.n, here: true}
		return
	case w.rnd.Intn(2) == 0:
		w.log("%s: conflict in %s, %q put aside", m.name, name, short(v.data))
		w.aside[name] = append(w.aside[name], Version{v.data, v.mod})
		put(f.data, f.mod, false)
	default:
		w.log("%s: conflict in %s, its %q put aside", m.name, name, short(f.data))
		w.aside[name] = append(w.aside[name], Version{f.data, f.mod})
		w.n++
		w.files[name] = simVersion{v.data, v.mod, w.n, false}
		m.files[name] = &simFile{data: v.data, mod: v.mod, base: w.n, here: true}
		return
	}
	w.log("%s sent %s %q", m.name, name, short(f.data))
	f.dirty, f.base = false, w.files[name].n
	if f.gone {
		delete(m.files, name)
	}
}

// --- The users ---

func (m *simMac) ids() []string {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		m.w.t.Fatal(err)
	}
	var ids []string
	for _, e := range entries {
		if id := noteID(e.Name()); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func (m *simMac) read(id string) string {
	data, err := os.ReadFile(m.path(id))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		m.w.t.Fatal(err)
	}
	return string(data)
}

func (m *simMac) write(id, text string) {
	m.w.now = m.w.now.Add(time.Microsecond) // no two texts of one time
	if _, err := notes.Write(m.dir, id, text, m.w.now.Add(m.drift)); err != nil {
		m.w.t.Fatal(err)
	}
	m.w.log("%s wrote %s %q", m.name, id, short([]byte(text)))
}

func (w *simWorld) token() string { w.tokens++; return fmt.Sprintf("<%d>", w.tokens) }

func (m *simMac) token() string {
	tok := m.w.token()
	m.w.by[tok] = m
	return tok
}

func tokensOf(text string) (out []string) {
	for text != "" {
		i, j := strings.Index(text, "<"), strings.Index(text, ">")
		if i < 0 || j < 0 {
			break
		}
		out = append(out, text[i:j+1])
		text = text[j+1:]
	}
	return out
}

// newNote makes a note; now and then two Macs make one of one name.
func (m *simMac) newNote() {
	id := m.w.now.Truncate(20 * time.Second).Format("2006-01-02-150405")
	if m.read(id) == "" {
		m.write(id, m.token())
	}
}

func (m *simMac) edit(id string) { m.write(id, m.read(id)+m.more()) }

// more is what is typed at the end of a note.
func (m *simMac) more() string {
	if tok := m.token(); !m.w.lines || m.w.tokens%2 == 0 {
		return tok
	} else {
		return "\n- [ ] " + tok
	}
}

// typeIn and save are an edit in the window, which takes a while.
func (m *simMac) typeIn(id string) {
	if _, ok := m.typing[id]; !ok {
		m.base[id] = m.read(id)
		m.typing[id] = m.base[id]
	}
	m.typing[id] += m.more()
}

func (m *simMac) saveTyped(id string) {
	text, there := m.typing[id], m.read(id)
	if there != m.base[id] && there != "" {
		if _, err := notes.WriteCopy(m.dir, id, []byte(there), m.w.now); err != nil {
			m.w.t.Fatal(err)
		}
		m.w.log("%s window kept both of %s", m.name, id)
	}
	delete(m.typing, id)
	m.write(id, text)
}

func (m *simMac) delete(id string) {
	if _, ok := m.typing[id]; ok {
		return
	}
	text := m.read(id)
	m.throw(id, text)
	m.w.log("%s deleted %s %q", m.name, id, short([]byte(text)))
	m.remove(id)
	if m.w.rnd.Intn(4) > 0 {
		m.s.Deleted(id)
	}
}

func (m *simMac) togglePin(id string) {
	if i := slices.Index(m.pinned, id); i >= 0 {
		m.pinned = slices.Delete(m.pinned, i, i+1)
	} else {
		m.pinned = append(m.pinned, id)
	}
	m.w.log("%s pins %v", m.name, m.pinned)
}

// act is something that happens.
func (w *simWorld) act() {
	m := w.macs[w.rnd.Intn(len(w.macs))]
	ids := m.ids()
	pick := func() string { return ids[w.rnd.Intn(len(ids))] }
	w.now = w.now.Add(time.Duration(w.rnd.Intn(4000)) * time.Millisecond)
	switch n := w.rnd.Intn(100); {
	case n < 5:
		m.newNote()
	case n < 13 && len(ids) > 0:
		m.edit(pick())
	case n < 18 && len(ids) > 0:
		m.typeIn(pick())
	case n < 23 && len(m.typing) > 0:
		m.saveTyped(slices.Sorted(maps.Keys(m.typing))[0])
	case n < 25 && len(ids) > 0:
		m.delete(pick())
	case n < 28 && len(ids) > 0:
		m.togglePin(pick())
	case n < 30:
		m.online = !m.online
		w.log("%s online %v", m.name, m.online)
	case n < 32: // Optimize Mac Storage
		for _, name := range slices.Sorted(maps.Keys(m.files)) {
			if f := m.files[name]; !f.dirty && w.rnd.Intn(2) == 0 {
				f.here = false
			}
		}
	case n < 34:
		m.crashIn = 1 + w.rnd.Intn(30)
	case n < 65:
		m.sync()
	default:
		m.carry()
	}
}

// rest has everything come to rest: all online, until nothing changes.
func (w *simWorld) rest() bool {
	for _, m := range w.macs {
		m.online, m.crashIn = true, 0
		for _, id := range slices.Sorted(maps.Keys(m.typing)) {
			m.saveTyped(id)
		}
	}
	quiet := 0
	for range 600 {
		w.now = w.now.Add(3 * time.Second)
		all := true
		for _, m := range w.macs {
			for m.carry() {
				all = false
			}
			if st, err := m.sync(); err != nil || st.State != Synced {
				all = false
			}
		}
		if quiet++; !all {
			quiet = 0
		}
		if quiet >= 3 {
			return true
		}
	}
	for _, m := range w.macs {
		st, err := m.sync()
		w.t.Logf("%s ends with %v, %v", m.name, st, err)
	}
	return false
}

func (m *simMac) all() map[string]string {
	all := map[string]string{}
	for _, id := range m.ids() {
		all[id] = m.read(id)
	}
	return all
}

func (w *simWorld) check() {
	t := w.t
	t.Helper()
	fail := func(format string, args ...any) {
		t.Helper()
		t.Errorf(format, args...)
	}
	a := w.macs[0]
	for _, m := range w.macs[1:] {
		if !maps.Equal(a.all(), m.all()) {
			fail("%s has\n%v\n%s has\n%v", a.name, a.all(), m.name, m.all())
		}
		if !slices.Equal(a.pinned, m.pinned) {
			fail("%s pinned %v, %s %v", a.name, a.pinned, m.name, m.pinned)
		}
	}
	cloud := map[string]string{}
	for name, v := range w.files {
		if !v.gone && !strings.HasPrefix(name, metaDir) {
			cloud[strings.TrimSuffix(name, notes.Ext)] = string(v.data)
		}
	}
	if !maps.Equal(a.all(), cloud) {
		fail("%s has\n%v\niCloud has\n%v", a.name, a.all(), cloud)
	}
	w.checkFound(nil)
}

// tally is how many of the texts were found where, or not.
type tally struct {
	notes, trash, kept int // in a note; in a Trash alone; kept alone
	phoneKept          int // of those kept alone, the ones from the iPhone
	letGo              int // from the iPhone, deleted before any Mac read them
	late               int // times a text kept went to the Trash
}

func (t *tally) add(o tally) {
	t.notes += o.notes
	t.trash += o.trash
	t.kept += o.kept
	t.phoneKept += o.phoneKept
	t.letGo += o.letGo
	t.late += o.late
}

func (t tally) String() string {
	return fmt.Sprintf("of the texts %d are in a note, %d in the Trash alone, %d only kept (%d of them from the iPhone); let go, from the iPhone and never read: %d; kept texts put in the Trash: %d",
		t.notes, t.trash, t.kept, t.phoneKept, t.letGo, t.late)
}

// checkFound checks that each text is in a note, in the Trash of a Mac, or
// kept on the Mac it was typed on, and then its note is still there. unread are those from the iPhone no Mac has read.
func (w *simWorld) checkFound(unread map[string]bool) {
	w.t.Helper()
	noted, trashed := map[string]bool{}, map[string]bool{}
	for _, m := range w.macs {
		for _, text := range m.all() {
			for _, tok := range tokensOf(text) {
				noted[tok] = true
			}
		}
		for text := range m.trash {
			for _, tok := range tokensOf(text) {
				trashed[tok] = true
			}
		}
		w.found.late += m.late
	}
	for i := range w.tokens {
		tok := fmt.Sprintf("<%d>", i+1)
		by := w.by[tok]
		switch {
		case w.deleted[tok]:
		case noted[tok]:
			w.found.notes++
		case trashed[tok]:
			w.found.trash++
		case by != nil && by.hasKept(tok, true),
			by == nil && slices.ContainsFunc(w.macs, func(m *simMac) bool { return m.hasKept(tok, false) }):
			w.found.kept++
			if by == nil {
				w.found.phoneKept++
			}
		case by != nil && by.hasKept(tok, false):
			w.t.Errorf("%s is only kept on %s, its note deleted", tok, by.name)
		case unread[tok]:
			w.found.letGo++
		default:
			w.t.Errorf("%s is lost", tok)
		}
	}
}

// hasKept reports whether the Mac keeps a text with tok; here, one of a note
// that is there.
func (m *simMac) hasKept(tok string, here bool) bool {
	return slices.ContainsFunc(m.s.st.Kept, func(k *keptText) bool {
		data, err := os.ReadFile(m.s.keptPath(k.Sum))
		if err != nil || !strings.Contains(string(data), tok) {
			return false
		}
		return !here || slices.ContainsFunc(m.ids(), func(id string) bool { return key(id) == k.Of })
	})
}

func (w *simWorld) dump() {
	w.t.Log(strings.Join(w.logged[max(0, len(w.logged)-400):], "\n"))
}

// tallies are those of many runs, each on a goroutine of its own.
type tallies struct {
	sync.Mutex
	tally
}

func (a *tallies) add(o tally) {
	a.Lock()
	defer a.Unlock()
	a.tally.add(o)
}

// print says the tally once the runs are over (go test -v).
func (a *tallies) print(t *testing.T) { t.Cleanup(func() { t.Log(a.tally) }) }

// everything is for a run of all there is; an everyday one does less of what
// is slow.
var everything = os.Getenv("GOCAST_SYNC_ALL") == "1"

// few is how many of something slow a run does: some of them, or all.
func few(all, some int) int {
	if everything {
		return all
	}
	return some
}

// someSeeds are the seeds of a random simulation, from first up to end: those
// the variable env names ("1000-5000"), or else the first tenth of all, the
// same each time (few). A seed that fails gets a test of its own.
func someSeeds(t *testing.T, env string, all int) (first, end int) {
	if v := os.Getenv(env); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &end); n != 2 {
			t.Fatalf("%s=%s", env, v)
		}
		return first, end
	}
	return 0, few(all, (all+9)/10)
}

// Whatever happens in whatever order, no text is lost, and all Macs end
// with the same notes.
func TestAnyOrder(t *testing.T) {
	t.Parallel()
	first, seeds := someSeeds(t, "GOCAST_SYNC_SEEDS", 40)
	var all tallies
	all.print(t)
	for seed := int64(first); seed < int64(seeds); seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, seed, 2+int(seed%2))
			w.lines = true
			w.strays = seed%3 == 0
			w.gonewins = seed%4 == 1
			if seed%5 == 0 {
				w.macs[1].drift = -3 * time.Minute
			}
			for range 400 {
				w.act()
			}
			if !w.rest() {
				t.Error("it never came to rest")
			}
			w.check()
			all.add(w.found)
			if t.Failed() {
				w.dump()
			}
		})
	}
}

// forgetState has the Mac lose what the sync knows.
func (m *simMac) forgetState() {
	if err := os.Remove(filepath.Join(m.dir, ".state.json")); err != nil {
		m.w.t.Fatal(err)
	}
	m.start()
}
