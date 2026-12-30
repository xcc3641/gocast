package notesync

import (
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
)

// may is what a random run has besides what sim_test.go does.
type may struct {
	iPhone    bool // files edited, deleted and added on the server
	vanish    bool // the whole folder goes, and may come back
	signOut   bool // and in again, the files listed one by one
	buttons   bool // Put Back and Trash Too, at any time
	off       bool // the sync off for a while, changes going on
	late      bool // conflicts that show late, and not on every Mac
	whole     bool // times by the second on the other Macs
	lag       bool // iCloud says it sent a file, meaning the text before
	errs      bool // reading and writing fail now and then
	deleteWin bool // a deletion may win over a newer text
}

type more struct {
	*simWorld
	may
	odds []*moreMac
	// away is what the folder had when it went.
	away map[string]simVersion
	gone bool                 // it went, once
	late map[string]time.Time // until when no Mac sees a file's conflicts
	seer map[string]int       // the one Mac that sees them
	// unread are the texts from the iPhone that no Mac's Gocast has read.
	unread map[string]bool
}

type moreMac struct {
	*odd
	w     *more
	i     int
	off   bool
	wrote map[string]time.Time
}

func newMore(t testing.TB, seed int64, macs int, y may) *more {
	w := &more{simWorld: newWorld(t, seed, macs), may: y, late: map[string]time.Time{}, seer: map[string]int{}, unread: map[string]bool{}}
	w.rnd = rand.New(rand.NewSource(seed ^ 0x5eed))
	for i, m := range w.macs {
		o := &moreMac{odd: &odd{simMac: m, state: filepath.Join(t.TempDir(), "state.json")}, w: w, i: i, wrote: map[string]time.Time{}}
		o.begin()
		w.odds = append(w.odds, o)
	}
	return w
}

func (o *moreMac) begin() {
	o.s = New(Options{Local: o, Cloud: o, File: o.state, Now: func() time.Time { return o.w.now.Add(o.drift) }})
	o.s.load()
	if len(o.s.st.Notes) == 0 {
		o.s.st.Device = "mac-" + o.name // a seed is the same each time
	}
}

func (o *moreMac) List(sub string) ([]Item, error) {
	items, err := o.simMac.List(sub)
	for i := range items {
		it := &items[i]
		name := it.Name
		if sub != "" {
			name = sub + "/" + name
		}
		if o.w.may.late && it.Conflicts {
			if _, ok := o.w.late[name]; !ok {
				o.w.late[name] = o.w.now.Add(time.Duration(o.w.rnd.Intn(90)) * time.Second)
				o.w.seer[name] = o.w.rnd.Intn(len(o.w.odds) + 1) // the last, all
			}
			it.Conflicts = !o.w.now.Before(o.w.late[name]) && (o.w.seer[name] == o.i || o.w.seer[name] == len(o.w.odds))
		}
		if o.w.lag && !it.Sent && o.files[name].base != 0 && o.w.now.Sub(o.wrote[name]) < 8*time.Second {
			it.Sent = true
		}
	}
	return items, err
}

func (o *moreMac) fails() error {
	if o.w.errs && o.w.rnd.Intn(25) == 0 {
		return errors.New("fails now and then")
	}
	return nil
}

// spelled is the file's name as the Mac has it: composed or not is one.
func (o *moreMac) spelled(name string) string {
	if o.files[name] == nil {
		for other := range o.files {
			if norm.NFC.String(other) == norm.NFC.String(name) {
				return other
			}
		}
		for other := range o.w.files {
			if norm.NFC.String(other) == norm.NFC.String(name) {
				return other
			}
		}
	}
	return name
}

func (o *moreMac) Read(name string) ([]byte, time.Time, error) {
	if err := o.fails(); err != nil {
		return nil, time.Time{}, err
	}
	data, mod, err := o.simMac.Read(o.spelled(name))
	for _, tok := range tokensOf(string(data)) {
		delete(o.w.unread, tok)
	}
	return data, mod, err
}

func (o *moreMac) Conflicts(name string) ([]Version, error) {
	all, err := o.simMac.Conflicts(name)
	for _, v := range all {
		for _, tok := range tokensOf(string(v.Data)) {
			delete(o.w.unread, tok)
		}
	}
	return all, err
}

func (o *moreMac) Write(name string, data []byte, mod time.Time, was []byte) error {
	if err := o.fails(); err != nil {
		return err
	}
	name = o.spelled(name)
	o.wrote[name] = o.w.now
	return o.simMac.Write(name, data, mod, was)
}

func (o *moreMac) Remove(name string, was []byte) error {
	return o.simMac.Remove(o.spelled(name), was)
}

// pass is a pass, looked at: a pause changes nothing.
func (o *moreMac) pass() (st Status, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crash); !ok {
				panic(r)
			}
			o.w.log("%s crashed", o.name)
			o.begin()
		}
	}()
	before := o.all()
	st, err = o.s.run()
	if st.State == Missing {
		if !maps.Equal(before, o.all()) {
			o.w.t.Errorf("%s changed notes, paused", o.name)
		}
		if st.Notes == 0 {
			o.w.t.Errorf("%s paused for no note", o.name)
		}
	}
	return st, err
}

func (o *moreMac) carry1() bool {
	w := o.w
	if w.deleteWin && o.online && o.drive {
		for _, name := range slices.Sorted(maps.Keys(o.files)) {
			f, v := o.files[name], w.files[name]
			if f.dirty && f.gone && f.base != 0 && f.base != v.n && !v.gone && w.rnd.Intn(2) == 0 {
				w.log("%s: delete of %s wins over %q", o.name, name, short(v.data))
				w.phoneDeletes(name)
				delete(o.files, name)
				return true
			}
		}
	}
	n := w.n
	did := o.carry()
	if w.whole && w.n != n {
		for name, v := range w.files {
			v.mod = v.mod.Truncate(time.Second)
			w.files[name] = v
		}
	}
	return did
}

var oddNames = []string{"Groceries.md", "Cafe\u0301.md", "Ünï 🎉.md", "a b  c.md", "-.md", "50% off & more.md",
	"2026-12-30-090000 2.md", "2026-12-30-090020 3.md", ".hidden.md", "loud.MD", "plain.txt", "$(x).md", "dots...md", "empty.md"}

// onPhone does something in the Files app.
func (w *more) onPhone() {
	var there []string
	for _, name := range slices.Sorted(maps.Keys(w.files)) {
		if v := w.files[name]; !v.gone && !strings.HasPrefix(name, metaDir) {
			there = append(there, name)
		}
	}
	w.now = w.now.Add(time.Microsecond)
	switch n := w.rnd.Intn(10); {
	case n < 5 && len(there) > 0:
		name := there[w.rnd.Intn(len(there))]
		if noteID(name) == "" || len(w.files[name].data) == 0 {
			return
		}
		tok := w.token()
		w.unread[tok] = true
		w.phone(name, string(w.files[name].data)+tok)
		w.log("iPhone wrote %s %q", name, short(w.files[name].data))
	case n < 7 && len(there) > 0:
		name := there[w.rnd.Intn(len(there))]
		for _, tok := range tokensOf(string(w.files[name].data)) {
			w.deleted[tok] = true
		}
		for _, v := range w.aside[name] { // its versions go with it
			for _, tok := range tokensOf(string(v.Data)) {
				w.deleted[tok] = true
			}
		}
		w.phoneDeletes(name)
		w.log("iPhone deleted %s", name)
	case n >= 7:
		name := oddNames[w.rnd.Intn(len(oddNames))]
		for other, v := range w.files {
			if norm.NFC.String(other) == norm.NFC.String(name) && !v.gone {
				return
			}
		}
		text := ""
		if name != "empty.md" {
			text = w.token()
			w.unread[text] = true
			if noteID(name) == "" {
				w.deleted[text] = true // no note
			}
		}
		w.phone(name, text)
		w.log("iPhone added %s %q", name, text)
	}
}

// goes has the whole folder go, on all Macs at once.
func (w *more) goes() {
	w.away = map[string]simVersion{}
	for name, v := range w.files {
		if !v.gone {
			w.away[name] = v
		}
	}
	for _, o := range w.odds {
		n := 0
		for id, r := range o.s.st.Notes {
			if r.Base != "" && o.read(id) != "" && w.away[id+".md"].n != 0 {
				n++
			}
		}
		if n < 8 { // so few may be taken for deleted
			w.away = nil
			return
		}
	}
	w.gone = true
	w.log("the folder goes")
	for _, name := range slices.Sorted(maps.Keys(w.away)) {
		w.phoneDeletes(name)
		for _, o := range w.odds {
			if f := o.files[name]; f != nil && !f.dirty {
				delete(o.files, name)
			}
		}
	}
	for _, o := range w.odds {
		o.folder = len(o.files) > 0
	}
}

func (w *more) comesBack() {
	w.log("the folder is back")
	for _, name := range slices.Sorted(maps.Keys(w.away)) {
		if w.files[name].gone {
			w.n++
			w.files[name] = simVersion{data: w.away[name].data, mod: w.away[name].mod, n: w.n}
		}
	}
	w.away = nil
}

func (o *moreMac) click() {
	if len(o.s.missing) == 0 {
		return
	}
	if o.w.rnd.Intn(3) > 0 {
		o.w.log("%s: Put Back, %d", o.name, len(o.s.missing))
		o.do(putBack)
		return
	}
	o.w.log("%s: Trash Too, %d", o.name, len(o.s.missing))
	for _, id := range o.s.missing {
		for _, tok := range tokensOf(o.read(id)) {
			o.w.deleted[tok] = true
		}
	}
	o.do(trashToo)
}

func (o *moreMac) do(t todo) {
	crashIn := o.crashIn
	o.crashIn = 0
	o.s.do(t)
	o.crashIn = crashIn
}

func (w *more) act() {
	o := w.odds[w.rnd.Intn(len(w.odds))]
	m := o.simMac
	ids := m.ids()
	pick := func() string { return ids[w.rnd.Intn(len(ids))] }
	w.now = w.now.Add(time.Duration(w.rnd.Intn(4000)) * time.Millisecond)
	switch n := w.rnd.Intn(1000); {
	case n < 50:
		m.newNote()
	case n < 130 && len(ids) > 0:
		m.edit(pick())
	case n < 170 && len(ids) > 0:
		m.typeIn(pick())
	case n < 220 && len(m.typing) > 0:
		m.saveTyped(slices.Sorted(maps.Keys(m.typing))[0])
	case n < 235 && len(ids) > 0:
		m.delete(pick())
	case n < 255 && len(ids) > 0:
		m.togglePin(pick())
	case n < 275:
		m.online = !m.online
		w.log("%s online %v", m.name, m.online)
	case n < 290:
		for _, name := range slices.Sorted(maps.Keys(m.files)) {
			if f := m.files[name]; !f.dirty && w.rnd.Intn(2) == 0 {
				f.here = false
			}
		}
	case n < 305:
		m.crashIn = 1 + w.rnd.Intn(30)
	case n < 345 && w.iPhone:
		w.onPhone()
	case n < 353 && w.vanish && !w.gone:
		w.goes()
	case n < 375 && w.away != nil:
		w.comesBack()
	case n < 385 && w.signOut:
		if m.drive = !m.drive; !m.drive {
			// The Mac's copy goes, with what it had not sent.
			m.files, m.settled = map[string]*simFile{}, map[string]int{}
		} else {
			m.folder = true
		}
		w.log("%s signed in %v", m.name, m.drive)
	case n < 400 && w.buttons:
		o.click()
	case n < 415 && w.may.off:
		o.off = !o.off
		w.log("%s off %v", m.name, o.off)
	case n < 680:
		if !o.off {
			o.pass()
		}
	default:
		o.carry1()
	}
}

func (w *more) rest() bool {
	if w.away != nil && w.rnd.Intn(2) == 0 {
		w.comesBack()
	}
	w.errs = false
	for _, o := range w.odds {
		o.online, o.drive, o.folder, o.crashIn, o.off = true, true, true, 0, false
		for _, id := range slices.Sorted(maps.Keys(o.typing)) {
			o.saveTyped(id)
		}
	}
	for quiet, n := 0, 0; n < 600; n++ {
		w.now = w.now.Add(3 * time.Second)
		all := true
		for _, o := range w.odds {
			for o.carry1() {
				all = false
			}
			st, err := o.pass()
			if err != nil || st.State != Synced {
				all = false
			}
			if st.State == Missing && n%10 == 9 {
				o.w.log("%s: Put Back, at last", o.name)
				o.do(putBack)
			}
		}
		for _, at := range w.late {
			all = all && w.now.After(at)
		}
		if quiet++; !all {
			quiet = 0
		}
		if quiet >= 3 {
			return true
		}
	}
	for _, o := range w.odds {
		st, err := o.pass()
		w.t.Logf("%s ends with %v, %v", o.name, st, err)
	}
	return false
}

func composed(all map[string]string) map[string]string {
	out := map[string]string{}
	for id, text := range all {
		if text != "" {
			out[norm.NFC.String(id)] = text
		}
	}
	return out
}

func (w *more) check() {
	t := w.t
	t.Helper()
	cloud := map[string]string{}
	for name, v := range w.files {
		if id := noteID(name); !v.gone && id != "" && !strings.HasPrefix(name, metaDir) {
			cloud[id] = string(v.data)
		}
	}
	there := map[string]bool{}
	for _, o := range w.odds {
		if all := composed(o.all()); !maps.Equal(all, composed(cloud)) {
			t.Errorf("%s has\n%v\niCloud has\n%v", o.name, all, cloud)
		}
		if !slices.Equal(o.pinned, w.odds[0].pinned) {
			t.Errorf("%s pinned %v, A %v", o.name, o.pinned, w.odds[0].pinned)
		}
		for _, text := range o.all() {
			for _, tok := range tokensOf(text) {
				there[tok] = true
			}
		}
	}
	// A version put aside goes with a file deleted before any Mac saw it.
	unseen := map[string]bool{}
	for name, all := range w.aside {
		for _, v := range all {
			for _, tok := range tokensOf(string(v.Data)) {
				unseen[tok] = unseen[tok] || w.files[name].gone
			}
		}
	}
	for i := range w.tokens {
		tok := fmt.Sprintf("<%d>", i+1)
		if there[tok] || w.deleted[tok] {
			continue
		}
		if w.unread[tok] && w.deleteWin || unseen[tok] && w.may.late {
			t.Logf("%s went with a file deleted", tok)
			continue
		}
		where := "nowhere"
		for _, o := range w.odds {
			for text := range o.trash {
				if strings.Contains(text, tok) {
					where = "in the Trash of " + o.name
				}
			}
		}
		t.Errorf("%s is lost: %s", tok, where)
	}
}

// Whatever else happens, no text is lost, all Macs end with the same notes,
// and a pause changes nothing.
// GOCAST_SYNC_MORE is the seeds ("1000-5000"), GOCAST_SYNC_MAY what may
// happen ("iPhone,late"; else each seed has its own).
func TestAnyOrderAndMore(t *testing.T) {
	first, seeds := 0, 40
	if v := os.Getenv("GOCAST_SYNC_MORE"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := int64(first); seed < int64(seeds); seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(seed))
			has := func(name string) bool {
				if v := os.Getenv("GOCAST_SYNC_MAY"); v != "" {
					return slices.Contains(strings.Split(v, ","), name)
				}
				return r.Intn(3) == 0
			}
			y := may{has("iPhone"), has("vanish"), has("signOut"), has("buttons"), has("off"), has("late"),
				has("whole"), has("lag"), has("errs"), has("deleteWin")}
			w := newMore(t, seed, 2+int(seed%2), y)
			w.strays = seed%3 == 0
			for range 500 {
				w.act()
			}
			if !w.rest() {
				t.Error("it never came to rest")
			}
			w.check()
			if t.Failed() {
				t.Logf("%+v", y)
				w.dump()
			}
		})
	}
}
