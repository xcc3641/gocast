package notesync

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gocast/internal/notes"
)

// texts are all the texts there are anywhere: on the Macs, in their Trash
// and in iCloud.
func (w *simWorld) texts() map[string]bool {
	all := map[string]bool{}
	for _, m := range w.macs {
		for _, text := range m.all() {
			all[text] = true
		}
		maps.Copy(all, m.trash)
		for _, k := range m.s.st.Kept {
			if data, err := os.ReadFile(m.s.keptPath(k.Sum)); err == nil {
				all[string(data)] = true
			}
		}
	}
	for name, v := range w.files {
		if !v.gone && !strings.HasPrefix(name, metaDir) {
			all[string(v.data)] = true
		}
	}
	return all
}

// The notes' folder brought back from Time Machine as it was last week, the
// sync's state beside it left as it is: the few notes written since are still
// in iCloud, and are not removed from there.
func TestNotesFolderFromBackup(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	w.some(40)
	w.settleDown()
	week := a.all()
	var since []string
	for range 3 {
		w.now = w.now.Add(time.Hour)
		id := w.now.Format("2006-01-02-150405")
		a.write(id, w.token())
		since = append(since, a.read(id))
	}
	w.turns(60)
	for _, id := range a.ids() {
		if week[id] == "" {
			do(t, os.Remove(a.path(id)))
		}
	}
	w.turns(60)
	for _, text := range since {
		if !w.texts()[text] {
			t.Errorf("%s, written since, is nowhere any more", text)
		}
	}
}

// Likewise the notes changed since: iCloud has the newer text, which is kept
// somewhere.
func TestOlderTextsFromBackup(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	id := w.some(5)[0]
	w.settleDown()
	old := a.read(id)
	info, err := os.Stat(a.path(id))
	do(t, err)
	w.now = w.now.Add(24 * time.Hour)
	a.edit(id)
	text := a.read(id)
	w.turns(60)
	if _, err := notes.Write(a.dir, id, old, info.ModTime()); err != nil {
		t.Fatal(err)
	}
	w.turns(60)
	if !w.texts()[text] {
		t.Errorf("the newer text %s is nowhere any more", text)
	}
}

// An older text of a note, put beside it in iCloud Drive by hand (Finder's
// Keep Both names it "… 2"), is the user's: it is not removed.
func TestOlderTextBesideTheNote(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	id := w.some(3)[0]
	w.settleDown()
	old := a.read(id)
	w.now = w.now.Add(time.Hour)
	a.write(id, "written anew")
	w.turns(60)
	w.phone(id+" 2.md", old)
	w.turns(60)
	if !w.texts()[old] {
		t.Errorf("the older text %s is nowhere any more", old)
	}
}

// A note duplicated in Files, to go on in the copy, stays there.
func TestDuplicateInFiles(t *testing.T) {
	w := newWorld(t, 1, 1)
	id := w.some(3)[0]
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	w.phone(id+" 2.md", w.macs[0].read(id))
	w.turns(10)
	if w.files[id+" 2.md"].gone {
		t.Error("the duplicate is removed, whatever is being written in it on the iPhone")
	}
}

// A note's file here that lost its text (the power went as it was written)
// has it again from iCloud, which has it.
func TestEmptyHere(t *testing.T) {
	w := newWorld(t, 1, 2)
	a := oddly(w.macs[0])
	id := w.some(3)[0]
	w.settleDown()
	text := a.read(id)
	do(t, os.WriteFile(a.path(id), nil, 0o600))
	w.turns(300)
	if a.read(id) != text {
		st, err := a.sync()
		t.Errorf("the note has %q after 5 minutes, the sync says %v, %v", a.read(id), st.State, err)
	}
	// What the notes window does with an empty note as another shows.
	if a.read(id) == "" {
		do(t, os.Remove(a.path(id)))
		a.s.Deleted(id)
	}
	w.turns(60)
	if got := w.macs[1].read(id); got != text {
		t.Errorf("after a look at it, the other Mac has %q; gone from iCloud: %v", got, w.files[id+".md"].gone)
	}
}

// A note whose time is ahead, a Mac's clock having been wrong once, can be
// changed on the other Mac: nothing was changed on both.
func TestTimeAhead(t *testing.T) {
	for _, ahead := range []time.Duration{2 * time.Hour, 10 * 365 * 24 * time.Hour} {
		t.Run(ahead.String(), func(t *testing.T) { timeAhead(t, ahead) })
	}
}

func timeAhead(t *testing.T, ahead time.Duration) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(3)[0]
	w.settleDown()
	a.drift = ahead
	a.edit(id)
	a.drift = 0
	w.turns(60)
	for range 5 {
		w.now = w.now.Add(5 * time.Minute)
		b.edit(id)
		text := b.read(id)
		w.turns(60)
		if b.read(id) != text {
			t.Errorf("%v ahead: %q written on B is %q again", ahead, text, b.read(id))
		}
	}
	if n := len(a.ids()); n != 3 {
		t.Errorf("%v ahead: 3 notes are %d: %v", ahead, n, a.all())
	}
}

// Another Apple Account, whose iCloud Drive has a folder Gocast as well: the
// notes here were not deleted by anyone.
func TestAnotherAccount(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	ids := w.some(2)
	w.settleDown()
	a.drive = false
	for range 5 {
		w.now = w.now.Add(time.Second)
		a.sync()
	}
	w.files, w.aside = map[string]simVersion{}, map[string][]Version{}
	a.files, a.settled = map[string]*simFile{}, map[string]int{}
	w.phone("2025-01-01-100000.md", "of the other account")
	a.drive, a.account = true, "another"
	a.carryAll()
	w.turns(60)
	for _, id := range ids {
		if a.read(id) == "" {
			t.Errorf("%s is in the Trash, or gone", id)
		}
	}
}

// The text typed here gives way to a newer one from elsewhere, and another
// Mac kept it as the other copy, where it was changed since: it is still
// somewhere.
func TestKeptElsewhereAndChanged(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	id := w.some(3)[0]
	w.settleDown()
	a.online = false
	w.now = w.now.Add(time.Hour)
	a.write(id, "typed on this Mac")
	text := a.read(id)
	w.now = w.now.Add(time.Hour)
	other := notes.CopyID(id, []byte(text))
	said := device{Copies: map[string]copyOf{other: {Of: id, At: w.now, Sum: notes.Sum([]byte(text))}}}
	data, err := said.encode()
	do(t, err)
	w.phone(metaDir+"/other.json", string(data))
	w.phone(id+".md", "from elsewhere")
	w.phone(other+".md", "shorter")
	a.online = true
	a.carryAll()
	a.download()
	w.turns(120)
	if !w.texts()[text] {
		t.Errorf("%q is nowhere any more: %v", text, a.all())
	}
}

// Thousands of notes at once, both ways.
func TestThousands(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip()
	}
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	n := few(3000, 300)
	for i := range n {
		w.now = w.now.Add(time.Second)
		a.write(w.now.Format("2006-01-02-150405"), fmt.Sprintf("<%d>", i))
		w.now = w.now.Add(time.Second)
		w.phone(w.now.Format("2006-01-02-150405")+".md", fmt.Sprintf("<c%d>", i))
	}
	a.carryAll()
	var took []time.Duration
	for range 30 {
		w.now = w.now.Add(time.Second)
		start := time.Now()
		a.sync()
		took = append(took, time.Since(start).Round(time.Millisecond))
		for _, f := range a.files {
			if f.dirty {
				f.dirty = false
			}
			f.here = true
		}
	}
	t.Log(took)
	if got := len(a.ids()); got != 2*n {
		t.Errorf("%d notes, want %d", got, 2*n)
	}
	if slices.Max(took) > time.Minute {
		t.Errorf("a pass took %v", slices.Max(took))
	}
}
