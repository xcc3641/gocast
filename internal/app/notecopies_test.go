package app

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
	"gocast/locales"
)

// capsuleShows reports whether the capsule says text.
func (nt *notesTest) capsuleShows(text string) bool {
	nt.tt.Advance(time.Second) // faded in, or out
	nt.frame()
	_, ok := nt.tt.AccessNamed(text)
	return ok
}

func TestNotesKeptBoth(t *testing.T) {
	// Its button goes back and forth between the two copies, the capsule
	// the same all along, and what shows is read out (design.md 11.14).
	nt := notesTester(t, "Plan\nhere\n", "Plan\nthere\n")
	nt.tt.UseScreenReader()
	said := locales.SyncKeptBoth("Plan")
	nt.keptBoth(noteID(0), noteID(1))
	if !nt.capsuleShows(said) || nt.curID() != noteID(0) {
		t.Fatalf("showing %s: %q", nt.curID(), nt.tt.Texts())
	}
	if got := nt.tt.Announcements(); !slices.Equal(got, []string{said}) {
		t.Errorf("said %q", got)
	}
	for _, want := range []string{noteID(1), noteID(0)} {
		click(t, nt.tt, locales.SyncOpenOther())
		if nt.curID() != want || !nt.capsuleShows(said) {
			t.Errorf("showing %s, want %s: %q", nt.curID(), want, nt.tt.Texts())
		}
		if got := nt.tt.Announcements(); !slices.Equal(got, []string{locales.SyncOtherSpoken("Plan")}) {
			t.Errorf("said %q", got)
		}
	}
}

func TestNotesKeptBothEnds(t *testing.T) {
	// The capsule stays until it is closed, another note is shown, or the
	// window is hidden, and does not come back (design.md 11.14).
	inLocale(t, "en")
	said := locales.SyncKeptBoth("Plan")
	for _, c := range []struct {
		name string
		end  func(nt *notesTest)
	}{
		{"closed", func(nt *notesTest) { click(t, nt.tt, locales.Dismiss()) }},
		{"another note", func(nt *notesTest) { nt.showNote(noteID(2)) }},
		{"hidden", func(nt *notesTest) { nt.hide(); nt.open(notesShow) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			nt := notesTester(t, "Plan\nhere\n", "Plan\nthere\n", "other\n")
			nt.keptBoth(noteID(0), noteID(1))
			nt.fire() // no timer ends it
			if !nt.capsuleShows(said) {
				t.Fatalf("not shown: %q", nt.tt.Texts())
			}
			c.end(nt)
			if nt.capsuleShows(said) {
				t.Error("still shows")
			}
			nt.showNote(noteID(0))
			if nt.capsuleShows(said) {
				t.Error("came back")
			}
		})
	}
}

func TestNotesKeptBothWaits(t *testing.T) {
	// The capsule waits for the window to show, and for another notice to
	// fade (design.md 11.14).
	nt := notesTester(t, "Plan\nhere\n", "Plan\nthere\n")
	said := locales.SyncKeptBoth("Plan")
	nt.hide()
	nt.tt.UseScreenReader()
	nt.keptBoth(noteID(0), noteID(1))
	if nt.capsuleShows(said) || len(nt.tt.Announcements()) != 0 {
		t.Error("shown or said in a hidden window")
	}
	nt.open(notesShow)
	if !nt.capsuleShows(said) {
		t.Fatalf("not as it opened: %q", nt.tt.Texts())
	}
	nt.key(ui.Cmd|ui.Shift, ui.KeyP)
	if nt.capsuleShows(said) || !nt.tt.HasText(locales.NotesPinned()) {
		t.Errorf("not the other notice: %q", nt.tt.Texts())
	}
	nt.fire()
	if !nt.capsuleShows(said) {
		t.Errorf("not back: %q", nt.tt.Texts())
	}
}

func TestNotesKeptSeveral(t *testing.T) {
	// Several notes are said in one capsule, whose button opens Browse
	// Notes and is done with it (design.md 11.14).
	nt := notesTester(t, "Plan\n", "Plan\nthere\n", "List\n", "List\nthere\n")
	nt.keptBoth(noteID(0), noteID(1))
	nt.keptBoth(noteID(2), noteID(3))
	nt.keptBoth(noteID(2), noteID(3)) // the same note again counts once
	said := locales.SyncKeptSeveral(2)
	if !nt.capsuleShows(said) {
		t.Fatalf("not shown: %q", nt.tt.Texts())
	}
	nt.browseKept()
	if !nt.browse.open || nt.capsuleShows(said) {
		t.Errorf("browse %v: %q", nt.browse.open, nt.tt.Texts())
	}
}

func TestNotesKeptBothDeleted(t *testing.T) {
	// Deleting a copy, the one showing or the other in Browse Notes, ends
	// the capsule: only Moved to Trash is said (design.md 11.14).
	for _, id := range []string{noteID(0), noteID(1)} {
		useFakeTrash(t)
		nt := notesTester(t, "Plan\nhere\n", "Plan\nthere\n")
		nt.keptBoth(noteID(0), noteID(1))
		nt.frame()
		nt.remove(id)
		nt.frame()
		if !nt.tt.HasText(locales.NotesTrashed()) {
			t.Errorf("%s deleted: %q", id, nt.tt.Texts())
		}
		nt.fire()
		if nt.capsuleShows(locales.SyncKeptBoth("Plan")) {
			t.Errorf("%s deleted: the capsule came back", id)
		}
	}
}

func TestNotesKeptBothLongTitle(t *testing.T) {
	// A long title is cut, not that both copies were kept, in the smallest
	// window's three lines (design.md 11.14).
	for _, c := range []struct{ locale, title string }{
		{"en", "Notes from the quarterly planning meeting with the whole team"},
		{"zh-Hans", "和整个团队一起开的季度计划会议的全部笔记和后续安排"},
	} {
		inLocale(t, c.locale)
		room := keptRoom(notesMinWidth, locales.SyncOpenOther())
		text := keptText(locales.SyncKeptBoth, c.title, room, keptLines)
		_, end, _ := strings.Cut(locales.SyncKeptBoth("|"), "|")
		if !strings.HasSuffix(text, "…"+end) || textLines(text, 12, room) > keptLines {
			t.Errorf("%s: %q in %d lines", c.locale, text, textLines(text, 12, room))
		}
	}
}

func TestNotesKeptFoot(t *testing.T) {
	// The page leaves room for the capsule under its text, 8 above it,
	// however many its lines are, until it is closed; not for a notice that
	// goes by itself (design.md 11.14).
	for _, c := range []struct {
		locale string
		width  float32
		title  string
		high   float32
	}{
		{"en", notesWidth, "Plan", 36},
		{"zh-Hans", notesMinWidth, "周会记录", 44},
		{"en", notesMinWidth, "Plan", 60},
	} {
		nt := notesTesterIn(t, c.locale, c.title+"\nhere\n", c.title+"\nthere\n")
		nt.pageLoaded = true // as if the page said Ready
		nt.tt.Resize(c.width, notesMinHeight)
		foot := func() float32 {
			nt.redraw()
			nt.frame()
			return nt.styled.Foot
		}
		nt.tell(notice{text: "gone soon"})
		if got := foot(); got != 0 {
			t.Errorf("%q: %v for a notice", c.title, got)
		}
		nt.fire()
		nt.keptBoth(noteID(0), noteID(1))
		if !nt.capsuleShows(locales.SyncKeptBoth(c.title)) {
			t.Fatalf("not shown: %q", nt.tt.Texts())
		}
		e, _ := nt.tt.AccessNamed(locales.SyncKeptBoth(c.title))
		// With what is under the page itself.
		if got := foot() + notePadBottom - notePadTop; e.Bounds.H != c.high || got != c.high+16 {
			t.Errorf("%q: %v for a capsule %v high, want %v", c.title, got, e.Bounds.H, c.high)
		}
		click(t, nt.tt, locales.Dismiss())
		if got := foot(); got != 0 {
			t.Errorf("%q: %v once closed", c.title, got)
		}
	}
}

func TestNotesKeptBothTip(t *testing.T) {
	// All of it is said by the pointer only where the title was cut: the
	// same again would cover the text (design.md 11.14).
	for title, tip := range map[string]bool{"Plan": false, strings.Repeat("Quarterly planning ", 5): true} {
		nt := notesTester(t, title+"\nhere\n", title+"\nthere\n")
		nt.keptBoth(noteID(0), noteID(1))
		said := locales.SyncKeptBoth(strings.TrimSpace(title))
		if !nt.capsuleShows(said) {
			t.Fatalf("not shown: %q", nt.tt.Texts())
		}
		count := func() (n int) {
			for _, s := range nt.tt.Texts() {
				if s == said {
					n++
				}
			}
			return n
		}
		before := count()
		e, _ := nt.tt.AccessNamed(said)
		nt.tt.MoveTo(ui.Point{X: e.Bounds.X + 40, Y: e.Bounds.Y + e.Bounds.H/2})
		nt.tt.Advance(2 * time.Second)
		if got := count() > before; got != tip {
			t.Errorf("%q: tip %v: %q", title, got, nt.tt.Texts())
		}
	}
}

func TestNotesBrowseOtherCopy(t *testing.T) {
	// Browse Notes marks the other copy, to tell two notes of one title
	// apart, edited or not, until their titles do (design.md 11.6).
	nt := notesTester(t, "Plan\nhere\n", "Plan\nthere\n")
	if err := nt.store.SetCopy(noteID(1), noteID(0)); err != nil {
		t.Fatal(err)
	}
	mark, _, _ := strings.Cut(locales.SyncOtherCopy("|"), "|")
	marked := func() bool {
		nt.key(ui.Cmd, ui.KeyP)
		defer nt.key(0, ui.KeyEscape)
		return slices.ContainsFunc(nt.tt.Texts(), func(s string) bool { return strings.HasPrefix(s, mark) })
	}
	if !marked() {
		t.Errorf("not marked: %q", nt.tt.Texts())
	}
	nt.showNote(noteID(1))
	nt.frame()
	nt.edit("Plan\nthere, more\n", true)
	nt.fire()
	if !marked() {
		t.Error("not marked any more, edited")
	}
	nt.edit("The plan\nthere, more\n", true)
	nt.fire()
	if marked() {
		t.Error("marked still, with a title of its own")
	}
}

func TestNotesBrowseLabels(t *testing.T) {
	// The other copy, pinned too, is read out without the mark's dot
	// (copy.md 25.6).
	nt := notesTester(t, "Plan\nhere\n", "Plan\nthere\n")
	if err := nt.store.SetCopy(noteID(1), noteID(0)); err != nil {
		t.Fatal(err)
	}
	r := browseRow{m: notes.Match{Note: nt.store.Note(noteID(1))}, pinned: true}
	if got, want := nt.browseLabel(r), locales.SyncRowLabelPinnedCopy("Plan", nt.noteWhen(r.m.Note)); got != want || strings.Contains(got, "·") {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestNotesDeletedElsewhereWraps(t *testing.T) {
	// In the smallest window all of what is said is to be seen, on up to
	// three lines, the title cut (design.md 11.14).
	for _, locale := range []string{"en", "zh-Hans"} {
		nt := notesTesterIn(t, locale, "one\n")
		nt.tt.Resize(notesMinWidth, notesMinHeight)
		nt.frame()
		nt.deletedElsewhere(strings.Repeat("Quarterly planning ", 5))
		_, end, _ := strings.Cut(locales.SyncDeletedElsewhere("|"), "|")
		room := float32(notesMinWidth - 2*noteNoticeIn - 2 - 2*noticeCapsulePadL - 14 - pillTextIconGap)
		if text := nt.notice.text; !strings.HasSuffix(text, "…"+end) || textLines(text, 12, room) > keptLines {
			t.Errorf("%q in %d lines", text, textLines(text, 12, room))
		}
		nt.capsuleShows(nt.notice.text)
		if e, ok := nt.tt.AccessNamed(nt.notice.text); !ok || e.Bounds.H <= capsuleHeight && locale == "en" {
			t.Errorf("%s: %v %+v", locale, ok, e.Bounds)
		}
	}
}
