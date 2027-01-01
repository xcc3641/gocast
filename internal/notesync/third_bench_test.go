package notesync

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// longNote is a note of about a megabyte, in lines of width characters.
func longNote(width int, what string) string {
	var b strings.Builder
	for i := 0; b.Len() < 1<<20; i++ {
		line := fmt.Sprintf("%d %s ", i, what)
		b.WriteString(line + strings.Repeat("x", max(0, width-len(line))) + "\n")
	}
	return b.String()
}

// A note of 1 MB gives way to another text: how long the pass takes that
// keeps it.
func TestThirdLongNote(t *testing.T) {
	for _, width := range []int{20, 80} {
		for _, other := range []bool{false, true} {
			w := newWorld(t, 1, 1)
			b := oddly(w.macs[0])
			text := longNote(width, "a line")
			b.write(keptNote, text)
			w.settleDown()
			now := strings.Replace(text, "a line", "another", 1)
			if other {
				now = longNote(width, "of theirs")
			}
			w.elsewhere(b, now)
			start := time.Now()
			b.s.run()
			took := time.Since(start)
			if b.read(keptNote) != now {
				t.Fatal("not taken")
			}
			t.Logf("lines of %d, all others %v: %v", width, other, took.Round(time.Millisecond))
			if took > 2*time.Second {
				t.Errorf("lines of %d, all others %v: a pass took %v", width, other, took.Round(time.Millisecond))
			}
		}
	}
}

// Three thousand notes of 40 lines each, from iCloud: the state, written with
// each note sent, and a quiet pass.
func TestThirdThreeThousand(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip()
	}
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	for i := range few(3000, 300) {
		w.now = w.now.Add(time.Second)
		var text strings.Builder
		for j := range 40 {
			fmt.Fprintf(&text, "note %d, line %d of some length, as they are\n", i, j)
		}
		w.phone(w.now.Format("2006-01-02-150405")+".md", text.String())
	}
	b.carryAll()
	b.download()
	w.now = w.now.Add(time.Minute)
	for range 5 {
		start := time.Now()
		st, err := b.s.run()
		t.Log("a pass", time.Since(start).Round(time.Millisecond), st, err)
		w.now = w.now.Add(time.Minute)
	}
	info, err := os.Stat(b.state)
	if err != nil {
		t.Fatal(err)
	}
	id := b.ids()[0]
	b.write(id, b.read(id)+"more")
	start := time.Now()
	b.s.run()
	t.Logf("state %d KB; a pass with one note sent %v", info.Size()>>10, time.Since(start).Round(time.Millisecond))
	kept, _ := filepath.Glob(b.s.keptPath("*"))
	t.Logf("%d texts kept", len(kept))
}
