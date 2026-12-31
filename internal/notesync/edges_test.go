package notesync

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// odd is a Mac whose iCloud does what simMac's never does.
type odd struct {
	*simMac
	state    string // the state's file, not in the notes' folder: as in Gocast
	readErr  func(name string) error
	writeErr func(name string) error
	itemErr  func(name string) error
	trashErr error
	hide     func(name string) bool // listed no more, or not yet
	fold     bool                   // the disk takes "A.md" and "a.md" for one
}

// oddly has the sync of m work through an odd.
func oddly(m *simMac) *odd {
	o := &odd{simMac: m, state: filepath.Join(m.w.t.TempDir(), "state.json")}
	o.begin()
	return o
}

// begin is Gocast started, again.
func (o *odd) begin() {
	o.s = New(Options{Replaced: replaced, Local: o, Cloud: o, File: o.state, Now: func() time.Time { return o.w.now.Add(o.drift) }})
	o.s.load()
}

// crash is a pass that ends at its step n.
func (o *odd) crash(n int) (crashed bool) {
	defer func() {
		o.crashIn = 0
		if r := recover(); r != nil {
			if _, ok := r.(crash); !ok {
				panic(r)
			}
			crashed = true
			o.begin()
		}
	}()
	o.crashIn = n
	o.s.run()
	return false
}

// real is the file's name as it is on the server.
func (o *odd) real(name string) string {
	if o.fold && o.files[name] == nil {
		for other := range o.files {
			if strings.EqualFold(other, name) {
				return other
			}
		}
	}
	return name
}

func (o *odd) List(sub string) ([]Item, error) {
	items, err := o.simMac.List(sub)
	prefix := ""
	if sub != "" {
		prefix = sub + "/"
	}
	items = slices.DeleteFunc(items, func(it Item) bool { return o.hide != nil && o.hide(prefix+it.Name) })
	for i := range items {
		if o.itemErr != nil {
			if items[i].Err = o.itemErr(prefix + items[i].Name); items[i].Err != nil {
				items[i].Sent = false
			}
		}
	}
	return items, err
}

func (o *odd) Read(name string) ([]byte, time.Time, error) {
	if o.hide != nil && o.hide(name) {
		return nil, time.Time{}, fs.ErrNotExist
	}
	if o.readErr != nil {
		if err := o.readErr(name); err != nil {
			return nil, time.Time{}, err
		}
	}
	return o.simMac.Read(o.real(name))
}

func (o *odd) Write(name string, data []byte, mod time.Time, was []byte) error {
	if o.writeErr != nil {
		if err := o.writeErr(name); err != nil {
			return err
		}
	}
	return o.simMac.Write(o.real(name), data, mod, was)
}

func (o *odd) Trash(id string, was []byte) error {
	if o.trashErr != nil {
		return o.trashErr
	}
	return o.simMac.Trash(id, was)
}

func (o *odd) Remove(name string, was []byte) error { return o.simMac.Remove(o.real(name), was) }

// phone is a file changed on the server, by a device without Gocast.
func (w *simWorld) phone(name, text string) {
	w.n++
	w.files[name] = simVersion{data: []byte(text), mod: w.now, n: w.n}
}

func (w *simWorld) phoneDeletes(name string) {
	w.n++
	w.files[name] = simVersion{gone: true, n: w.n}
}

func (m *simMac) carryAll() {
	for m.carry() {
	}
}

// download has all files of iCloud on the Mac.
func (m *simMac) download() {
	for _, f := range m.files {
		f.here = true
	}
}

// turns has the Macs work, second by second.
func (w *simWorld) turns(n int) {
	for range n {
		w.now = w.now.Add(time.Second)
		for _, m := range w.macs {
			m.sync()
			m.carryAll()
		}
	}
}

// doubled are the texts more than one note has.
func (m *simMac) doubled() (all []string) {
	by := map[string]string{}
	for id, text := range m.all() {
		if other, ok := by[text]; ok {
			all = append(all, fmt.Sprintf("%s = %s: %q", other, id, text))
		}
		by[text] = id
	}
	return all
}

// --- Lost, or in the Trash wrongly ---

// A note deleted on another Mac stays when the text here is newer than any
// that Mac had, though iCloud let the deletion win.
func TestDeletionOfOlderText(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	w.now = w.now.Add(time.Minute)
	b.edit(id)
	text := b.read(id)
	for range 15 { // sent, and known to be
		w.now = w.now.Add(time.Second)
		b.sync()
		b.carryAll()
	}
	a.remove(id)
	a.s.Deleted(id)
	a.sync()
	w.phoneDeletes(id + ".md") // A's deletion, as iCloud has it
	delete(a.files, id+".md")
	w.turns(60)
	if b.read(id) != text {
		w.dump()
		t.Errorf("B's newer text is gone from the notes; in its Trash: %v", b.trash[text])
	}
}

// A note put back from the Trash stays when writing it to iCloud Drive
// fails at first, whatever another Mac says it deleted.
func TestPutBackThenWriteFails(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], oddly(w.macs[1])
	ids := w.some(3)
	w.settleDown()
	a.remove(ids[0])
	a.s.Deleted(ids[0])
	w.turns(60)
	if b.read(ids[0]) != "" {
		t.Fatal("not deleted on B")
	}
	b.write(ids[0], "<1>")
	b.writeErr = func(name string) error {
		if name == ids[0]+".md" {
			return errors.New("another app is using the file")
		}
		return nil
	}
	b.sync()
	b.writeErr = nil
	w.turns(60)
	if b.read(ids[0]) != "<1>" {
		w.dump()
		t.Error("the note put back is in the Trash again")
	}
}

// A deletion from before a note was put back is no reason for it to be gone
// from iCloud months later.
func TestOldDeletion(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(6)
	w.settleDown()
	for _, id := range ids[:4] {
		a.remove(id)
		a.s.Deleted(id)
	}
	w.turns(60)
	if len(b.ids()) != 2 {
		t.Fatal(b.ids())
	}
	w.macs = w.macs[1:] // A is gone
	for i, id := range ids[:4] {
		b.write(id, fmt.Sprintf("<%d>, put back", i+1))
	}
	w.settleDown()
	w.now = w.now.Add(90 * 24 * time.Hour)
	b.edit(ids[0])
	w.settleDown()
	w.lose(ids[:4])
	b.carryAll()
	b.sync()
	if len(b.ids()) != 6 {
		w.dump()
		t.Errorf("%d notes moved to the Trash at once, unasked", 6-len(b.ids()))
	}
}

// A text the note had before, come again with its old time, does not
// replace the newer one.
func TestOldTextAgain(t *testing.T) {
	w := newWorld(t, 1, 2)
	a := w.macs[0]
	id := w.some(1)[0]
	w.settleDown()
	old := w.files[id+".md"]
	w.now = w.now.Add(time.Hour)
	a.edit(id)
	w.settleDown()
	w.n++
	w.files[id+".md"] = simVersion{data: old.data, mod: old.mod, n: w.n}
	w.rest()
	w.check()
	if t.Failed() {
		w.dump()
	}
}

// Put Back on a Mac with an older text of a note does not cost another Mac
// its newer one.
func TestPutBackOlderText(t *testing.T) {
	for _, clickOnAToo := range []bool{false, true} {
		w := newWorld(t, 1, 2)
		a, b := w.macs[0], w.macs[1]
		ids := w.some(5)
		w.settleDown()
		w.now = w.now.Add(time.Hour)
		a.edit(ids[0])
		text := a.read(ids[0])
		a.settleAlone() // B is off
		for name := range w.files {
			w.phoneDeletes(name)
		}
		for _, m := range w.macs {
			m.carryAll()
			m.folder = false
		}
		a.wantStatus(Status{State: Missing, Notes: 5})
		b.wantStatus(Status{State: Missing, Notes: 5})
		b.s.do(putBack)
		b.sync()
		b.carryAll()
		if clickOnAToo {
			a.carryAll()
			a.s.do(putBack)
		}
		w.turns(60)
		if !slices.Contains(slices.Collect(maps.Values(a.all())), text) {
			w.dump()
			t.Errorf("clicked on A too %v: A's newer text is lost: %v", clickOnAToo, a.all())
		}
	}
}

// Started again just after a write, Gocast does not take iCloud's word that
// it sent the text, which may mean the one before.
func TestQuitThenSaidSent(t *testing.T) {
	w := newMore(t, 1, 1, may{lag: true})
	a := w.odds[0]
	id := w.some(1)[0]
	if !w.rest() {
		t.Fatal("no rest")
	}
	w.now = w.now.Add(time.Minute)
	a.edit(id)
	text := a.read(id)
	a.pass() // writes
	a.begin()
	w.now = w.now.Add(time.Second)
	a.pass() // "sent"
	a.files, a.drive = map[string]*simFile{}, false
	a.pass()
	a.drive = true
	if !w.rest() {
		t.Error("no rest")
	}
	if !slices.Contains(slices.Collect(maps.Values(a.all())), text) {
		w.dump()
		t.Errorf("the new text is lost: %v", a.all())
	}
}

// A text that loses is kept though another note has it too, which takes a
// new one in the same pass.
func TestKeptInANoteThatChanges(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	x, y := "2026-01-01-000001", "2026-01-01-000002"
	a.write(x, "x")
	a.write(y, "a list to copy")
	w.settleDown()
	w.now = w.now.Add(time.Minute)
	a.write(x, "a list to copy") // not sent yet
	w.now = w.now.Add(time.Minute)
	w.phone(x+".md", "x, on the iPhone")
	w.phone(y+".md", "y, on the iPhone")
	a.carryAll()
	a.download()
	w.settleDown()
	if !slices.Contains(slices.Collect(maps.Values(a.all())), "a list to copy") {
		w.dump()
		t.Errorf("the text is lost: %v", a.all())
	}
}

// The folder of the notes gone here, the notes come back, however few they
// were.
func TestLocalFolderGone(t *testing.T) {
	for n := 2; n > 0; n-- {
		w := newWorld(t, 1, 1)
		a := oddly(w.macs[0])
		w.some(n)
		w.settleDown()
		if err := os.RemoveAll(a.dir); err != nil {
			t.Fatal(err)
		}
		w.turns(60)
		have := 0
		for name, v := range w.files {
			if !v.gone && !strings.HasPrefix(name, metaDir) {
				have++
			}
		}
		if have != n {
			w.dump()
			t.Errorf("of %d notes, %d left in iCloud", n, have)
		}
	}
}

// How long a note is gone from iCloud counts anew after iCloud Drive was
// off.
func TestAbsentSinceBefore(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	ids := w.some(2)
	w.settleDown()
	a.hide = func(name string) bool { return name == ids[1]+".md" }
	a.sync()
	a.drive = false // signed out
	for range 5 {
		w.now = w.now.Add(time.Hour)
		a.sync()
	}
	a.drive = true
	a.sync()
	if len(a.ids()) != 2 {
		w.dump()
		t.Error("in the Trash at the first look")
	}
}

// Many notes gone from iCloud one after the other pause the sync as many at
// once do.
func TestGoneOneByOne(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	ids := w.some(12)
	w.settleDown()
	for _, id := range ids {
		w.phoneDeletes(id + ".md")
		w.turns(25)
		if a.s.st.Paused {
			return
		}
	}
	w.dump()
	t.Errorf("%d of 12 notes in the Trash, never paused", len(a.trash))
}

// Trash Too leaves a note edited since its text went from iCloud, which is
// sent again.
func TestTrashTooEdited(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	ids := w.some(5)
	w.settleDown()
	w.lose(ids[:4])
	w.turns(60)
	a.wantStatus(Status{State: Missing, Notes: 4})
	w.now = w.now.Add(time.Second)
	a.edit(ids[0])
	text := a.read(ids[0])
	a.s.do(trashToo)
	w.turns(30)
	if a.read(ids[0]) != text {
		t.Errorf("the note edited since is in the Trash: %v", a.trash[text])
	}
}

// --- Notes that come back ---

// Notes deleted in Gocast stay deleted when it quits before the next pass.
func TestDeletedThenQuit(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	ids := w.some(20)
	w.settleDown()
	for _, id := range ids[:15] {
		a.remove(id)
		a.s.Deleted(id)
	}
	a.start()
	w.turns(60)
	if len(a.ids()) != 5 {
		t.Errorf("%d notes, want 5: deleted ones are back", len(a.ids()))
	}
}

// --- Stuck ---

// A file that can't be read, wherever it is, stops no other note.
func TestOneUnreadableFile(t *testing.T) {
	for _, where := range []string{"iCloud", "here", "another Mac's record", "a link to a folder here"} {
		t.Run(where, func(t *testing.T) {
			w := newWorld(t, 1, 1)
			a := oddly(w.macs[0])
			id := w.some(1)[0]
			w.settleDown()
			bad := ""
			switch where {
			case "iCloud":
				bad = "locked.md"
			case "another Mac's record":
				bad = metaDir + "/other.json"
			case "here":
				a.write("locked", "x")
				if err := os.Chmod(a.path("locked"), 0); err != nil {
					t.Fatal(err)
				}
				if _, err := os.ReadFile(a.path("locked")); err == nil {
					t.Skip("root reads everything")
				}
			default:
				if err := os.Symlink(t.TempDir(), a.path("link")); err != nil {
					t.Fatal(err)
				}
			}
			if bad != "" {
				w.phone(bad, "{}")
				a.carryAll()
				a.download()
				a.readErr = func(name string) error {
					if name == bad {
						return syscall.EPERM
					}
					return nil
				}
			}
			a.edit(id)
			w.turns(60)
			if got := string(w.files[id+".md"].data); got != a.read(id) {
				_, err := a.sync()
				t.Errorf("another note is not sent, for good: %v", err)
			}
		})
	}
}

// A note renamed on an iPhone in capitals alone is the same note, where the
// disk takes the two names for one.
func TestNameInOtherCase(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	a.fold = true
	a.write("note", w.token())
	if _, err := os.Stat(a.path("NOTE")); err != nil {
		t.Skip("a disk that tells them apart")
	}
	w.settleDown()
	w.phoneDeletes("note.md")
	w.phone("Note.md", "<1>")
	w.turns(60)
	a.write("note", "<1>"+w.token())
	w.turns(60)
	if got := string(w.files["Note.md"].data); got != "<1><2>" {
		st, err := a.sync()
		w.dump()
		t.Errorf("iCloud has %q an edit later; the sync: %v, %v", got, st, err)
	}
}

// A file iCloud does not take, for another reason than room, is said after
// a minute, and no more once iCloud takes it.
func TestNotSentForGood(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	id := w.some(1)[0]
	a.folder = true
	a.itemErr = func(name string) error {
		if name == id+".md" {
			return errors.New("the name is not allowed")
		}
		return nil
	}
	begun := w.now
	for {
		w.now = w.now.Add(time.Second)
		st, err := a.sync()
		if err != nil {
			break
		}
		if st.State != Syncing || w.now.Sub(begun) > 2*refusedFor {
			t.Fatalf("%v after %v", st, w.now.Sub(begun))
		}
	}
	if d := w.now.Sub(begun); d < refusedFor {
		t.Errorf("said after %v", d)
	}
	a.itemErr = nil
	w.settleDown()
}

// A note with a name as long as the disk takes has its other copy under a
// shorter one.
func TestLongName(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	id := strings.Repeat("n", 250)
	w.phone(id+".md", "<1>")
	w.tokens = 1
	w.settleDown()
	w.now = w.now.Add(time.Minute)
	a.edit(id)
	w.now = w.now.Add(time.Minute)
	w.phone(id+".md", "<1>"+w.token())
	a.carryAll()
	w.turns(60)
	if st, err := a.sync(); err != nil {
		t.Errorf("%v, %v", st, len(err.Error()))
	}
}

// --- Doubled ---

// Two notes of one text become one the first time, wherever Gocast quits in
// between.
func TestMergeCutShort(t *testing.T) {
	for n := 1; n < 40; n++ {
		w := newWorld(t, 1, 2)
		a, b := w.macs[0], oddly(w.macs[1])
		a.write("2026-01-01-100000", "same")
		a.settleAlone()
		b.write("2026-01-01-200000", "same")
		b.carryAll()
		b.download()
		if !b.crash(n) {
			return
		}
		w.settleDown()
		if d := b.doubled(); len(d) > 0 {
			w.dump()
			t.Fatalf("quit at step %d: %v", n, d)
		}
	}
}

func (m *simMac) settleAlone() {
	for range 20 {
		m.w.now = m.w.now.Add(2 * time.Second)
		m.sync()
		m.carryAll()
	}
}

// Two Macs that begin to sync at once with the same text under two names
// end with one note.
func TestFirstTimeOnBothAtOnce(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	a.write("2026-01-01-100000", "same")
	b.write("2026-01-01-200000", "same")
	a.sync()
	b.sync()
	w.settleDown()
	if d := a.doubled(); len(d) > 0 {
		t.Error(d)
	}
}

// Of several texts iCloud put aside, the newest is in the note.
func TestNewestOfThree(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	id := w.some(1)[0]
	w.settleDown()
	mod := w.files[id+".md"].mod
	w.aside[id+".md"] = []Version{{[]byte("<1> newer"), mod.Add(time.Minute)}, {[]byte("<1> newest"), mod.Add(2 * time.Minute)}}
	w.settleDown()
	if a.read(id) != "<1> newest" {
		t.Errorf("%v", a.all())
	}
}

// A file iCloud named after a note, two Macs having made one of that name,
// leaves no text twice.
func TestStrayDoubled(t *testing.T) {
	w := newWorld(t, 1, 2)
	w.strays = true
	a, b := w.macs[0], w.macs[1]
	id := "2026-01-01-000000"
	b.write(id, w.token())
	w.now = w.now.Add(time.Minute)
	a.write(id, w.token())
	b.sync()
	a.sync()
	b.carryAll()
	a.carryAll()
	w.settleDown()
	if d := a.doubled(); len(d) > 0 {
		w.dump()
		t.Error(d)
	}
}

// A note typed in on two Macs at once makes a few copies, not one for each
// text.
func TestTypedOnBoth(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	for i := range 60 {
		w.now = w.now.Add(time.Second)
		for _, m := range []*simMac{a, b} {
			if i%2 == 0 { // the window saves as one types
				m.edit(id)
			}
			m.typing[id] = m.read(id)
			m.sync()
			m.carryAll()
			delete(m.typing, id)
		}
	}
	w.rest()
	if n := len(a.ids()); n > 4 {
		t.Errorf("one note became %d", n)
	}
}

// --- Times in whole seconds ---

// Two texts of one second, whose times each Mac knows by the second alone,
// settle the same way on both.
func TestWholeSeconds(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	w.now = w.now.Truncate(time.Second).Add(time.Hour + 500*time.Millisecond)
	a.edit(id)
	w.now = w.now.Add(300 * time.Millisecond)
	b.edit(id)
	for range 300 {
		w.now = w.now.Add(time.Second)
		for _, m := range w.macs {
			m.sync()
			m.carryAll()
			for name, v := range w.files { // before the other fetches it
				v.mod = v.mod.Truncate(time.Second)
				w.files[name] = v
			}
		}
	}
	w.settleDown()
	if n := w.n; n > 40 {
		t.Errorf("%d writes", n)
	}
	if d := a.doubled(); len(d) > 0 || len(a.ids()) != 2 {
		w.dump()
		t.Errorf("%v", a.all())
	}
}

// A text of the same size and time as the one before is seen.
func TestSameSizeSameSecond(t *testing.T) {
	w := newWorld(t, 1, 1)
	w.now = w.now.Truncate(time.Second)
	w.phone("list.md", "- [ ] milk")
	w.settleDown()
	at := w.files["list.md"].mod
	w.phone("list.md", "- [x] milk")
	v := w.files["list.md"]
	v.mod = at
	w.files["list.md"] = v
	w.settleDown() // checks that both are the same
}

// --- What Macs say ---

// Notes deleted as this Mac's own file is not downloaded go from iCloud
// once the others can know why.
func TestOwnFileNotHere(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(30)
	a.pinned = ids[29:] // for a to have a file there
	w.settleDown()
	for name, f := range a.files {
		if strings.HasPrefix(name, metaDir) {
			f.here = false
		}
	}
	for _, id := range ids[:20] {
		a.remove(id)
		a.s.Deleted(id)
	}
	a.sync()
	for name, f := range a.files { // the notes go first, then A sleeps
		if f.dirty {
			a.send(name, f)
		}
	}
	b.carryAll()
	b.sync()
	w.now = w.now.Add(time.Minute)
	if st, _ := b.sync(); st.State == Missing {
		t.Errorf("%v, for notes deleted in Gocast", st)
	}
}

// What another Mac says is waited for before its many deletions are taken
// for notes missing.
func TestOthersFileNotHere(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(30)
	w.settleDown()
	for _, id := range ids[:20] {
		a.remove(id)
		a.s.Deleted(id)
	}
	for range 10 {
		w.now = w.now.Add(time.Second)
		a.sync()
		a.carryAll()
	}
	b.start()
	for name := range w.files {
		for b.files[name] == nil || b.files[name].base != w.files[name].n {
			if !b.carry() {
				break
			}
		}
	}
	for name, f := range b.files {
		if strings.HasPrefix(name, metaDir) {
			f.here = false // on its way
		}
	}
	b.sync()
	w.now = w.now.Add(25 * time.Second)
	if st, _ := b.sync(); st.State == Missing {
		t.Errorf("%v, for notes deleted in Gocast", st)
	}
}

// That a note was kept twice is said though Gocast quit just after it kept
// it.
func TestKeptUnsaid(t *testing.T) {
	for n := 1; n < 40; n++ {
		w := newWorld(t, 1, 1)
		a := oddly(w.macs[0])
		id := w.some(1)[0]
		w.settleDown()
		w.now = w.now.Add(time.Minute)
		a.edit(id)
		w.now = w.now.Add(time.Minute)
		w.phone(id+".md", "<1>"+w.token())
		a.carryAll()
		if !a.crash(n) {
			return
		}
		w.settleDown()
		if len(a.ids()) == 2 && len(a.kept) == 0 {
			t.Fatalf("quit at step %d: two notes, nothing said", n)
		}
	}
}

// A note put back on another Mac, then deleted in the Files app, goes, though
// the record of the first deletion is still there.
func TestDeletedAgainInFiles(t *testing.T) {
	w := newWorld(t, 1, 3)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(6)
	w.settleDown()
	a.remove(ids[0])
	a.s.Deleted(ids[0])
	w.turns(60)
	a.online = false // it never says that the note is back
	b.write(ids[0], "<1>")
	w.macs = w.macs[1:]
	w.turns(60)
	if w.macs[1].read(ids[0]) != "<1>" {
		t.Fatal("not put back")
	}
	w.phoneDeletes(ids[0] + ".md")
	w.turns(60)
	if v := w.files[ids[0]+".md"]; !v.gone || w.macs[1].read(ids[0]) != "" {
		w.dump()
		t.Error("back again")
	}
}

// A new note with the name of one deleted in the Files app a while ago does
// not bring the old text back.
func TestNewNoteOfOldName(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	id := w.some(6)[0]
	w.settleDown()
	w.phoneDeletes(id + ".md")
	w.turns(60)
	if !a.trash["<1>"] {
		t.Fatal("not in the Trash")
	}
	w.now = w.now.Add(time.Hour)
	w.phone(id+".md", "a new note")
	w.turns(60)
	if a.read(id) != "a new note" || len(a.ids()) != 6 {
		w.dump()
		t.Error(a.all())
	}
}

// A note sent back, another Mac having deleted an older text of it, stays
// when the write fails or Gocast quits in it.
func TestSentBackThenCutShort(t *testing.T) {
	for n := range 12 { // 0: the write fails
		w := newWorld(t, 1, 2)
		a, b := oddly(w.macs[0]), oddly(w.macs[1])
		id := w.some(6)[0]
		w.settleDown()
		w.now = w.now.Add(time.Minute)
		b.edit(id)
		text := b.read(id)
		b.settleAlone()
		a.remove(id)
		a.s.Deleted(id)
		a.s.run()
		w.phoneDeletes(id + ".md") // A's deletion wins
		delete(a.files, id+".md")
		a.carryAll()
		b.carryAll()
		b.download()
		if n == 0 {
			b.writeErr = func(string) error { return errors.New("another app is using the file") }
			b.s.run()
			b.writeErr = nil
		} else {
			b.crash(n)
		}
		w.turns(60)
		if b.read(id) != text || string(w.files[id+".md"].data) != text {
			w.dump()
			t.Fatalf("cut short at %d: in the Trash %v", n, b.trash[text])
		}
	}
}
