package notesync

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Findings of the third review; each test fails until its finding is fixed.

// replacedBy is a Mac where typed was typed in a note, and now came in its
// place from elsewhere, iCloud saying nothing of a conflict.
func replacedBy(t *testing.T, typed, now string) (*simWorld, *odd) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000002", "a third")
	w.phone(keptNote+".md", "begun elsewhere")
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.write(keptNote, typed)
	w.turns(30)
	w.elsewhere(b, now)
	w.turns(3)
	if b.read(keptNote) != now {
		t.Fatalf("the note has %q", b.read(keptNote))
	}
	return w, b
}

// Rule 1: before anything from elsewhere replaces a text here, that is kept.
func TestThirdKeptWhateverTheDifference(t *testing.T) {
	for _, c := range []struct{ what, typed, now string }{
		{"the order", "first: call the bank\nthen: sign the contract", "then: sign the contract\nfirst: call the bank"},
		{"indentation of code", "```\nif ok:\n    pay()\n    leave()\n```", "```\nif ok:\npay()\nleave()\n```"},
		{"a nested list made flat", "- Paris\n  - hotel\n- Rome\n  - train", "- Paris\n- hotel\n- Rome\n- train"},
		{"a number changed", "Room 1", "Room 12"},
		{"an amount changed", "rent\nowes me 5", "rent\nowes me 50"},
		{"a line there twice", "10 push-ups\nrest\n10 push-ups", "10 push-ups\nrest"},
	} {
		t.Run(c.what, func(t *testing.T) {
			_, b := replacedBy(t, c.typed, c.now)
			if !b.hasKept(c.typed, false) {
				t.Errorf("%q gave way to %q and is nowhere", c.typed, c.now)
			}
		})
	}
}

// Rule 2: the note deleted, what was typed here and is in no note is in the
// Trash.
func TestThirdLinesTakenForOthers(t *testing.T) {
	for _, c := range []struct{ what, typed, now string }{
		{"a date", "begun elsewhere\n10. May dentist", "begun elsewhere\n12. May dentist"},
		{"a number at the end", "begun elsewhere\nowes me 5", "begun elsewhere\nowes me 50"},
		// Two words of one FNV-1a sum.
		{"one sum of two words", "begun elsewhere\ncostarring", "begun elsewhere\nliquid"},
	} {
		t.Run(c.what, func(t *testing.T) {
			w, b := replacedBy(t, c.typed, c.now)
			if c.what == "one sum of two words" {
				b.write("2026-01-01-000002", "liquid")
				w.turns(3)
			}
			w.deletedElsewhere(b)
			w.turns(30)
			if b.times(c.typed) != 1 {
				t.Errorf("%q is not in the Trash: %q", c.typed, b.thrown)
			}
		})
	}
}

// Rule 1 says 30 days, rule 3 that only what no Mac read may be lost: a text
// read here, though written elsewhere, is not to go after 50 others.
func TestThirdKeptThirtyDays(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	const lost = "begun\nthe long paragraph written on the iPhone"
	w.phone(keptNote+".md", lost)
	w.settleDown()
	if b.read(keptNote) != lost {
		t.Fatal("not here")
	}
	w.elsewhere(b, "begun") // of the iPad, which had not got it
	w.turns(3)
	if !b.hasKept(lost, false) {
		t.Fatal("not kept at all")
	}
	for i := range keptOfEach + 1 { // the note goes on being written there
		w.elsewhere(b, fmt.Sprintf("begun\ndraft %d of it", i))
		w.turns(1)
	}
	if !b.hasKept(lost, false) {
		t.Errorf("gone after %d minutes", keptOfEach+1)
	}
}

// How many files land in the Trash besides the note, one used on this Mac and
// on the iPhone each day for four weeks and then deleted in Gocast. No text is
// lost whatever the number: it is about what the user finds there.
func TestThirdHowManyInTheTrash(t *testing.T) {
	t.Parallel()
	line := func(day int) string { return fmt.Sprintf("- [ ] thing %c%c of the Mac", 'a'+day/26, 'a'+day%26) }
	for _, c := range []struct {
		what   string
		mac    func(day int, lines []string) []string // nil for only at first
		iPhone func(day int, lines []string) []string
		most   int
	}{
		{"the iPhone adds a line", nil, func(day int, l []string) []string { return append(l, fmt.Sprint("of the iPhone ", day)) }, 0},
		{"the iPhone ticks one", nil, func(day int, l []string) []string {
			l[day] = strings.Replace(l[day], "[ ]", "[x]", 1)
			return l
		}, 0},
		{"the iPhone removes one", nil, func(_ int, l []string) []string { return l[1:] }, 1},
		{"the iPhone rewords one", nil, func(day int, l []string) []string { l[day] = fmt.Sprint("reworded ", day); return l }, 1},
		{"the Mac adds one, the iPhone removes it once done", func(day int, l []string) []string { return append(l, line(30+day)) },
			func(_ int, l []string) []string { return l[:len(l)-1] }, 1},
		{"the Mac adds one, the iPhone rewords it", func(day int, l []string) []string { return append(l, line(30+day)) },
			func(day int, l []string) []string { l[len(l)-1] = fmt.Sprint("reworded ", day); return l }, 1},
	} {
		w := newWorld(t, 1, 1)
		b := oddly(w.macs[0])
		var lines []string
		for i := range 29 {
			lines = append(lines, line(i))
		}
		b.write(keptNote, strings.Join(lines, "\n"))
		w.settleDown()
		for day := range 28 {
			w.now = w.now.Add(20 * time.Hour)
			if c.mac != nil {
				lines = c.mac(day, lines)
				b.write(keptNote, strings.Join(lines, "\n"))
				w.turns(40)
			}
			lines = c.iPhone(day, lines)
			w.elsewhere(b, strings.Join(lines, "\n"))
			w.turns(3)
		}
		b.throw(keptNote, b.read(keptNote))
		b.remove(keptNote)
		b.s.Deleted(keptNote)
		w.turns(30)
		n := len(b.thrown) - 1
		t.Logf("%s: %d files besides the note", c.what, n)
		if n > c.most {
			t.Errorf("%s: %d files in the Trash besides the note, want %d at most", c.what, n, c.most)
		}
	}
}

// The text on its way to the Trash, and changed as it goes: the change stays.
func TestThirdTypedAsItGoesToTheTrash(t *testing.T) {
	w, b := givesWay(t, "theirs")
	w.turns(1)
	b.remove(keptNote)
	b.s.Deleted(keptNote)
	l := &savesFirst{odd: b}
	b.s.local, b.s.o.Local = l, l
	w.turns(30)
	if l.id == "" {
		t.Fatal("nothing went")
	}
	if !slices.ContainsFunc(b.ids(), func(id string) bool { return strings.Contains(b.read(id), "typed in it") }) {
		t.Errorf("what was typed is nowhere: %q, in the Trash %q", b.all(), b.thrown)
	}
}

// savesFirst is a window with that text open in it (Gocast quit half way, and
// was opened again), which saves as the sync comes to move it.
type savesFirst struct {
	*odd
	id string
}

func (l *savesFirst) Trash(id string, was []byte) error {
	if l.id == "" && strings.HasPrefix(id, keptNote+"-") {
		l.id = id
		if err := os.WriteFile(l.path(id), append(slices.Clone(was), "\ntyped in it"...), 0o600); err != nil {
			return err
		}
	}
	return l.odd.Trash(id, was)
}

// Rule 1's 30 days: the Mac's clock a year ahead for a moment (set by hand,
// or a battery that ran out) does not end them.
func TestThirdClockAheadForAMoment(t *testing.T) {
	_, b := replacedBy(t, "typed here", "of the iPhone")
	b.drift = 366 * 24 * time.Hour
	b.s.purge()
	b.drift = 0
	if !b.hasKept("typed here", false) {
		t.Error("gone after a moment")
	}
}

// What was typed here is still that after the note was away and came back
// from iCloud: another text in its place then, and the note deleted, it goes
// to the Trash like any other.
func TestThirdTypedHereAndBackFromICloud(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000002", "a third")
	b.write(keptNote, keptTyped)
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	for _, id := range b.ids() { // the notes' folder lost; no Trash has it
		b.remove(id)
	}
	w.turns(40)
	if b.read(keptNote) != keptTyped {
		t.Fatalf("not back: %q", b.all())
	}
	w.now = w.now.Add(time.Hour)
	w.elsewhere(b, "Shopping")
	w.turns(5)
	w.deletedElsewhere(b)
	w.turns(30)
	if b.times(keptTyped) != 1 {
		t.Errorf("in the Trash %q", b.thrown)
	}
}

// The sync turned off as it takes many notes from iCloud keeps those it read,
// which may be gone from there before it is on again: the disk is waited for
// once for each, and what the sync knows is not written once for each.
func TestThirdTurnedOffAtFirst(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	for i := range 1000 {
		w.now = w.now.Add(time.Second)
		w.phone(w.now.Format("2006-01-02-150405")+".md", fmt.Sprintf("note %d", i))
	}
	b.carryAll()
	b.download()
	b.s.started = true // and off by the time the notes are looked at
	flushed := 0
	was := flush
	defer func() { flush = was }()
	flush = func(*os.File) error { flushed++; return nil }
	b.s.run()
	if len(b.s.st.Kept) != 1000 || flushed > 1100 {
		t.Errorf("%d texts kept, the disk waited for %d times", len(b.s.st.Kept), flushed)
	}
}
