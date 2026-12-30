package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
	"gocast/locales"
)

// notesNow is the tests' clock: the notes' times are said from it.
var notesNow = time.Date(2026, 11, 13, 15, 0, 0, 0, time.Local)

// notesTest is the notes window without its window, over a folder of the
// test's, its timers held until fire runs them. Its page is the test: it
// keeps what the page is sent, and edits as the page would.
type notesTest struct {
	*notesWindow
	tt     *ui.Tester
	timers []*func()
	// late are those of the lines added from outside, run by giveUp.
	late   []*func()
	events []pageEvent
	seq    int
}

// pageEvent is an event sent to the page.
type pageEvent struct {
	name    string
	payload any
}

// notesTester opens the notes window over the notes md (by ID, written
// with mtimes a minute apart, the first newest), in English.
func notesTester(t *testing.T, md ...string) *notesTest {
	t.Helper()
	return notesTesterIn(t, "en", md...)
}

func notesTesterIn(t *testing.T, locale string, md ...string) *notesTest {
	t.Helper()
	inLocale(t, locale)
	g := &gocast{dir: t.TempDir()}
	dir := filepath.Join(g.dir, "Notes")
	for i, s := range md {
		writeNote(t, dir, noteID(i), s, notesNow.Add(-time.Duration(i+1)*time.Minute))
	}
	n := newNotesState(g, dir)
	n.now = func() time.Time { return notesNow }
	nt := &notesTest{notesWindow: n}
	n.sent = func(name string, payload any) { nt.events = append(nt.events, pageEvent{name, payload}) }
	n.after = func(d time.Duration, fn func()) func() {
		f := &fn
		if d == appendWait {
			nt.late = append(nt.late, f)
		} else {
			nt.timers = append(nt.timers, f)
		}
		return func() { *f = nil }
	}
	nt.tt = ui.NewTester(n.view, notesWidth, notesHeight)
	nt.tt.SetVibrancy(true)
	n.open(notesShow)
	nt.frame()
	return nt
}

func noteID(i int) string { return "2026-11-0" + string(rune('1'+i)) + "-120000" }

// writeNote writes a note's file as another app would, at mtime.
func writeNote(t *testing.T, dir, id, md string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, id+notes.Ext)
	if err := os.WriteFile(path, []byte(md), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

// fire runs the timers due: the saves waiting, the notices fading.
func (nt *notesTest) fire() { nt.run(&nt.timers) }

// giveUp has appendWait pass.
func (nt *notesTest) giveUp() { nt.run(&nt.late) }

func (nt *notesTest) run(timers *[]*func()) {
	ts := *timers
	*timers = nil
	for _, f := range ts {
		if *f != nil {
			(*f)()
		}
	}
	nt.frame()
}

// frame draws two frames: one for what the last did, one for what it
// asked (the focus).
func (nt *notesTest) frame() {
	nt.tt.Frame()
	nt.tt.Frame()
}

func (nt *notesTest) key(mods ui.Modifiers, key ui.Key) {
	nt.tt.Key(mods, key)
	nt.frame()
}

// typ types s at the end of the note showing, a rune at a time, as the
// page tells each key's text.
func (nt *notesTest) typ(s string) {
	for _, r := range s {
		nt.edit(nt.cur.text+string(r), true)
	}
}

// edit is the page saying the note showing's text is text now.
func (nt *notesTest) edit(text string, typed bool) {
	nt.seq++
	nt.pageEdited(nt.cur.key, nt.seq, nt.cur.base, text, typed)
	nt.frame()
}

// last is the last event named name sent to the page, nil for none.
func (nt *notesTest) last(name string) any {
	for i := len(nt.events) - 1; i >= 0; i-- {
		if nt.events[i].name == name {
			return nt.events[i].payload
		}
	}
	return nil
}

// files are the notes' files in the folder, as they are, by ID.
func (nt *notesTest) files(t *testing.T) map[string]string {
	t.Helper()
	got := map[string]string{}
	entries, _ := os.ReadDir(nt.store.Dir())
	for _, e := range entries {
		if id, ok := strings.CutSuffix(e.Name(), notes.Ext); ok {
			data, err := os.ReadFile(filepath.Join(nt.store.Dir(), e.Name()))
			if err != nil {
				t.Fatal(err)
			}
			got[id] = string(data)
		}
	}
	return got
}

// text is the note showing's text.
func (nt *notesTest) text() string {
	if nt.cur == nil {
		return "<none>"
	}
	return nt.cur.text
}

// useFakeTrash moves the notes deleted to a folder of the test's, and
// returns it.
func useFakeTrash(t *testing.T) string {
	t.Helper()
	trash := t.TempDir()
	old := sysTrash
	sysTrash = func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) }
	t.Cleanup(func() { sysTrash = old })
	return trash
}

func TestNotesTypingSaves(t *testing.T) {
	// What is typed is written once the typing pauses, the page's text as
	// it is; the top bar's title follows the first line, without its
	// marks (design.md 11.3, 11.13, copy.md 16.2).
	nt := notesTester(t)
	nt.typ("# Groceries\n- milk")
	if got := nt.files(t); len(got) != 0 {
		t.Fatalf("written before the pause: %q", got)
	}
	nt.fire()
	got := nt.files(t)
	if len(got) != 1 || got[nt.cur.id] != "# Groceries\n- milk" {
		t.Fatalf("written: %q", got)
	}
	if h, ok := nt.tt.AccessByRole(ui.RoleHeading, "Groceries"); !ok {
		t.Errorf("title: %q", nt.tt.Texts())
	} else if mid := h.Bounds.X + h.Bounds.W/2; mid < notesWidth/2-1 || mid > notesWidth/2+1 {
		t.Errorf("title centered at %v, want %v ± 1", mid, notesWidth/2)
	}
	if nt.store.Last() != nt.cur.id {
		t.Errorf("last: %q, want %q", nt.store.Last(), nt.cur.id)
	}
	// Edited while it waits: written once, as it is last.
	nt.typ(" and eggs")
	nt.typ("!")
	nt.fire()
	if got := nt.files(t)[nt.cur.id]; got != "# Groceries\n- milk and eggs!" {
		t.Errorf("again: %q", got)
	}
	// No notice for a save (copy.md 16: normal saves show no text).
	if nt.notice != nil {
		t.Errorf("a notice: %+v", nt.notice)
	}
}

func TestNotesEmptiedForgotten(t *testing.T) {
	// A note emptied is forgotten as it is left: its file gone, not in
	// the Trash (design.md 11.1).
	trash := useFakeTrash(t)
	nt := notesTester(t, "keep\n")
	nt.key(ui.Cmd, ui.KeyN)
	nt.typ("x")
	nt.fire()
	id := nt.cur.id
	if _, ok := nt.files(t)[id]; !ok {
		t.Fatal("not written")
	}
	nt.edit("", false)
	nt.key(ui.Cmd, ui.KeyN) // left for a new note
	nt.fire()
	if _, ok := nt.files(t)[id]; ok || nt.store.Note(id) != nil {
		t.Error("an emptied note kept")
	}
	if entries, _ := os.ReadDir(trash); len(entries) != 0 {
		t.Errorf("in the Trash: %v", entries)
	}
	// ⌘N on a new note with no text keeps it.
	cur := nt.cur
	nt.key(ui.Cmd, ui.KeyN)
	if nt.cur != cur {
		t.Error("another new note")
	}
}

func TestNotesDelete(t *testing.T) {
	// ⌃X moves the note to the Trash without asking, says so, and shows
	// the one after it; the last gone, the empty state, where ⌘P
	// does nothing and Return makes a note (copy.md 16.5, design.md 11.8).
	trash := useFakeTrash(t)
	nt := notesTester(t, "one\n", "two\n")
	nt.key(ui.Ctrl, ui.KeyX)
	if _, err := os.Stat(filepath.Join(trash, noteID(0)+notes.Ext)); err != nil {
		t.Fatalf("not in the Trash: %v", err)
	}
	if nt.notice == nil || nt.notice.text != locales.NotesTrashed() || !nt.tt.HasText(locales.NotesTrashed()) {
		t.Errorf("notice: %+v", nt.notice)
	}
	if nt.cur == nil || nt.cur.id != noteID(1) {
		t.Fatalf("showing %+v, want the other", nt.cur)
	}
	nt.key(ui.Ctrl, ui.KeyX)
	if nt.cur != nil || !nt.tt.HasText(locales.NotesEmptyTitle()) || !nt.tt.HasText(locales.NotesEmptyBody()) {
		t.Fatalf("not the empty state: %q", nt.tt.Texts())
	}
	nt.key(ui.Cmd, ui.KeyP)
	if nt.browse.open {
		t.Error("⌘P opened Browse Notes in the empty state")
	}
	nt.key(ui.Cmd, ui.KeyK)
	as := nt.menuActions()
	for i, a := range as {
		if a.dim != (i > 0) {
			t.Errorf("%s dim %v in the empty state", a.label, a.dim)
		}
	}
	nt.key(0, ui.KeyEscape)
	nt.key(0, ui.KeyEnter)
	if nt.cur == nil || nt.cur.id != "" {
		t.Errorf("Return: %+v", nt.cur)
	}
	// The notice fades.
	nt.fire()
	if nt.notice != nil {
		t.Error("the notice stays")
	}
}

func TestNotesPin(t *testing.T) {
	// ⇧⌘P pins the note, the top bar's pin showing; ⌘1 opens the first
	// pinned; ⌘n with none says so (design.md 11.8).
	nt := notesTester(t, "one\n", "two\n")
	nt.key(ui.Cmd|ui.Shift, ui.KeyP)
	if !nt.store.Pinned(noteID(0)) || nt.notice == nil || nt.notice.text != locales.NotesPinned() {
		t.Fatalf("not pinned: %+v", nt.notice)
	}
	if _, ok := nt.tt.AccessNamed(locales.NotesPinnedTip()); !ok {
		t.Error("no pin in the top bar")
	}
	nt.showNote(noteID(1))
	nt.frame()
	nt.key(ui.Cmd, ui.Key1)
	if nt.cur.id != noteID(0) {
		t.Errorf("⌘1 showed %q", nt.cur.id)
	}
	nt.key(ui.Cmd, ui.Key2)
	if nt.notice == nil || nt.notice.text != locales.NotesNoPinned("2") {
		t.Errorf("⌘2: %+v", nt.notice)
	}
	nt.key(ui.Cmd|ui.Shift, ui.KeyP)
	if nt.store.Pinned(noteID(0)) || nt.notice.text != locales.NotesUnpinned() {
		t.Error("not unpinned")
	}
}

func TestNotesSaveFailed(t *testing.T) {
	// A write that fails shows the banner and says it, the text kept;
	// Try Again that succeeds takes it away and says Saved; quitting with
	// it asks (design.md 11.5, copy.md 16.7).
	nt := notesTester(t)
	tt := nt.tt
	tt.UseScreenReader()
	if err := os.WriteFile(nt.store.Dir(), nil, 0o644); err != nil { // the folder a file
		t.Fatal(err)
	}
	nt.typ("hello")
	nt.fire()
	if !tt.HasText(locales.NotesSaveFailed()) || !tt.HasText(locales.NotesTryAgain()) {
		t.Fatalf("no banner: %q", tt.Texts())
	}
	if !slices.Contains(tt.Announcements(), locales.NotesSaveFailed()) {
		t.Errorf("not said: %q", tt.Announcements())
	}
	asked := 0
	old := sysConfirmQuitUnsaved
	sysConfirmQuitUnsaved = func() bool { asked++; return false }
	t.Cleanup(func() { sysConfirmQuitUnsaved = old })
	e := &mygo.QuitEvent{}
	nt.quitting(e)
	if asked != 1 || !e.DefaultPrevented() {
		t.Errorf("quit: asked %d, prevented %v", asked, e.DefaultPrevented())
	}
	os.Remove(nt.store.Dir())
	if err := tt.Click(locales.NotesTryAgain()); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if tt.HasText(locales.NotesSaveFailed()) || nt.notice == nil || nt.notice.text != locales.NotesSaved() {
		t.Errorf("after Try Again: %q, notice %+v", tt.Texts(), nt.notice)
	}
	if got := nt.files(t)[nt.cur.id]; got != "hello" {
		t.Errorf("written %q", got)
	}
	e = &mygo.QuitEvent{}
	nt.quitting(e)
	if asked != 1 || e.DefaultPrevented() {
		t.Error("asked with all written")
	}
}

func TestNotesQuitWrites(t *testing.T) {
	// Quitting writes what waits to be written, at once.
	nt := notesTester(t)
	nt.typ("not yet")
	e := &mygo.QuitEvent{}
	nt.quitting(e)
	if e.DefaultPrevented() || nt.files(t)[nt.cur.id] != "not yet" {
		t.Errorf("prevented %v, files %q", e.DefaultPrevented(), nt.files(t))
	}
}

func TestNotesQuitKey(t *testing.T) {
	// ⌘Q is the application menu's Quit, which has the key before any
	// window: in the notes window it hides it, Gocast staying; anywhere
	// else Gocast quits (design.md 11.2).
	nt := notesTester(t, "Groceries\n")
	g := nt.g
	g.notes = nt.notesWindow
	quits := 0
	key := true
	oldQuit, oldKey := sysAppQuit, sysNotesKey
	sysAppQuit = func() { quits++ }
	sysNotesKey = func(*notesWindow) bool { return key }
	t.Cleanup(func() { sysAppQuit, sysNotesKey = oldQuit, oldKey })

	quit := g.appMenu().ItemByID("quit")
	if quit == nil || quit.Accelerator != "Cmd+Q" {
		t.Fatalf("no ⌘Q in the application menu: %+v", quit)
	}
	nt.typ("x")
	quit.Click(quit, nil)
	if nt.shown || quits != 0 {
		t.Fatalf("⌘Q in the notes window: shown %v, quit %d times", nt.shown, quits)
	}
	if got := nt.files(t)[noteID(0)]; got != "Groceries\nx" {
		t.Errorf("not written as it hid: %q", got)
	}
	// Another window has the keyboard, the notes showing behind it.
	nt.open(notesShow)
	nt.frame()
	key = false
	quit.Click(quit, nil)
	if quits != 1 || !nt.shown {
		t.Errorf("⌘Q elsewhere: quit %d times, notes shown %v", quits, nt.shown)
	}
	// The notes hidden: whatever had the keyboard last, Gocast quits.
	nt.hide()
	key = true
	quit.Click(quit, nil)
	if quits != 2 {
		t.Errorf("⌘Q with the notes hidden: quit %d times", quits)
	}
}

func TestPanelQuitKey(t *testing.T) {
	// The search panel takes no ⌘Q (design.md 2.5a): with it showing and
	// having the keyboard, the menu's Quit does nothing, the panel staying
	// as it is, even with the notes window showing behind it. The tray's
	// Quit still quits.
	nt := notesTester(t, "Groceries\n")
	g := nt.g
	g.notes = nt.notesWindow
	l := &launcher{g: g, shown: true, query: ui.NewSignal("term")}
	g.launcher = l
	quits := 0
	panelKey, notesKey := true, false
	oldQuit, oldPanel, oldNotes := sysAppQuit, sysPanelKey, sysNotesKey
	sysAppQuit = func() { quits++ }
	sysPanelKey = func(*launcher) bool { return panelKey }
	sysNotesKey = func(*notesWindow) bool { return notesKey }
	t.Cleanup(func() { sysAppQuit, sysPanelKey, sysNotesKey = oldQuit, oldPanel, oldNotes })

	quit := g.appMenu().ItemByID("quit")
	quit.Click(quit, nil)
	if quits != 0 || !l.shown || l.query.Peek() != "term" || !nt.shown {
		t.Fatalf("⌘Q in the panel: quit %d times, panel shown %v with %q, notes shown %v", quits, l.shown, l.query.Peek(), nt.shown)
	}
	// The panel hidden, it has the keyboard no more: the notes window's
	// ⌘Q hides it, then Gocast quits.
	l.shown, panelKey, notesKey = false, false, true
	quit.Click(quit, nil)
	if quits != 0 || nt.shown {
		t.Errorf("⌘Q in the notes window: quit %d times, notes shown %v", quits, nt.shown)
	}
	quit.Click(quit, nil)
	if quits != 1 {
		t.Errorf("⌘Q elsewhere: quit %d times", quits)
	}
}

func TestNotesOpenWritesNothing(t *testing.T) {
	// A note opened and left as it was is not written: its file keeps
	// its bytes and its time, CRLF, a BOM, no final newline and all; the
	// page gets the file's text as it is (design.md 11.13).
	files := []string{
		"# Plan\r\n\r\n- [ ] one\r\n- [x] two\r\n",
		"\uFEFF# BOM\n\ntext",
		"no final newline\n***\nSetext\n===\n\ttab  \n",
	}
	nt := notesTester(t, files...)
	before := map[string]time.Time{}
	for i := range files {
		info, err := os.Stat(nt.store.Path(noteID(i)))
		if err != nil {
			t.Fatal(err)
		}
		before[noteID(i)] = info.ModTime()
	}
	for i := range files {
		nt.showNote(noteID(i))
		nt.frame()
		show, _ := nt.last("notes.show").(pageShow)
		if show.Text != files[i] || show.Key != nt.cur.key {
			t.Errorf("shown %q (key %d), want %q (key %d)", show.Text, show.Key, files[i], nt.cur.key)
		}
		// The page says the text it has, as it does once composing ends.
		nt.edit(files[i], false)
	}
	nt.hide()
	nt.fire()
	e := &mygo.QuitEvent{}
	nt.quitting(e)
	for i, want := range files {
		id := noteID(i)
		if got := nt.files(t)[id]; got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
		info, _ := os.Stat(nt.store.Path(id))
		if !info.ModTime().Equal(before[id]) {
			t.Errorf("%s written: mtime %v, was %v", id, info.ModTime(), before[id])
		}
	}
}

func TestNotesWritesTheText(t *testing.T) {
	// An edit writes the page's text byte for byte: its line breaks, its
	// BOM, its spaces.
	nt := notesTester(t, "\uFEFFa\r\nb\r\n")
	nt.edit("\uFEFFa\r\nb\r\nc  \r\n", true)
	nt.fire()
	if got := nt.files(t)[noteID(0)]; got != "\uFEFFa\r\nb\r\nc  \r\n" {
		t.Errorf("written %q", got)
	}
	// An edit the page sent before the last, come after it, is dropped.
	key := nt.cur.key
	nt.pageEdited(key, nt.seq-1, 1, "stale", true)
	if nt.cur.text == "stale" {
		t.Error("an older edit taken")
	}
	// An edit of a note left is its, written at once.
	nt.key(ui.Cmd, ui.KeyN)
	nt.seq++
	nt.pageEdited(key, nt.seq, 1, "late", true)
	nt.fire()
	if got := nt.files(t)[noteID(0)]; got != "late" {
		t.Errorf("late edit: %q", got)
	}
}

func TestNotesPageLoadedAgain(t *testing.T) {
	// A page loaded again (its process gone) counts its edits from 1
	// again: they are taken, and it is shown the note as Gocast has it.
	nt := notesTester(t, "one")
	nt.typ("!?")
	nt.pageReady()
	if s, _ := nt.last("notes.show").(pageShow); s.Text != "one!?" {
		t.Errorf("shown %+v", s)
	}
	nt.seq = 0
	nt.edit("one!?.", true)
	nt.fire()
	if got := nt.files(t)[noteID(0)]; nt.text() != "one!?." || got != "one!?." {
		t.Errorf("after the page loaded again: %q, written %q", nt.text(), got)
	}
}

func TestNotesEditsOfABase(t *testing.T) {
	// An edit the page made before it was shown the note read again from
	// its file (changed outside Gocast) is dropped: the text read is
	// kept, and written as it is edited next.
	nt := notesTester(t, "one", "two")
	a := nt.cur.key
	writeNote(t, nt.store.Dir(), noteID(0), "one, changed", notesNow.Add(time.Hour))
	nt.hide()
	nt.open(notesShow)
	nt.frame()
	if s, _ := nt.last("notes.show").(pageShow); s.Key != a || s.Base != 2 || s.Text != "one, changed" {
		t.Fatalf("shown %+v", s)
	}
	nt.seq++
	nt.pageEdited(a, nt.seq, 1, "one!", true) // typed before the page was shown it
	nt.fire()
	if got := nt.files(t)[noteID(0)]; nt.text() != "one, changed" || got != "one, changed" {
		t.Errorf("an edit of the text before taken: %q, written %q", nt.text(), got)
	}
	nt.edit("one, changed!", true)
	nt.fire()
	if got := nt.files(t)[noteID(0)]; got != "one, changed!" {
		t.Errorf("written %q", got)
	}

	// A note shown again before its last edit came: the page keeps its
	// text (the base the same), and the edit is taken as it comes.
	nt.seq++
	late := nt.seq // "one, changed!?", on its way
	nt.showNote(noteID(1))
	nt.frame()
	nt.showNote(noteID(0))
	nt.frame()
	if s, _ := nt.last("notes.show").(pageShow); s.Key != a || s.Base != 2 {
		t.Errorf("shown again %+v", s)
	}
	nt.pageEdited(a, late, 2, "one, changed!?", true)
	nt.fire()
	if got := nt.files(t)[noteID(0)]; nt.text() != "one, changed!?" || got != "one, changed!?" {
		t.Errorf("the late edit: %q, written %q", nt.text(), got)
	}
}

func TestNotesQuitTakesThePage(t *testing.T) {
	// Quitting asks the page for its text: an edit not come yet, or what
	// an input method composes, is written; the edits sent before it,
	// come after, are dropped.
	nt := notesTester(t, "one")
	nt.typ("!")
	key, base, seq := nt.cur.key, nt.cur.base, nt.seq
	old := sysPageNow
	sysPageNow = func(*notesWindow) (pageNow, bool) {
		return pageNow{Key: key, Seq: seq + 2, Base: base, Text: "one!?测试"}, true
	}
	t.Cleanup(func() { sysPageNow = old })
	e := &mygo.QuitEvent{}
	nt.quitting(e)
	if got := nt.files(t)[noteID(0)]; e.DefaultPrevented() || got != "one!?测试" {
		t.Errorf("prevented %v, written %q", e.DefaultPrevented(), got)
	}
	nt.pageEdited(key, seq+1, base, "one!?", true)
	if nt.text() != "one!?测试" {
		t.Errorf("an older edit taken: %q", nt.text())
	}
}

func TestNotesSaveUnderWay(t *testing.T) {
	// A save under way off the main thread as the note is written on it
	// (quitting, deleting) does not write its older text after, nor
	// bring back a note deleted.
	trash := useFakeTrash(t)
	nt := notesTester(t, "one", "two")
	var works []func() func()
	old := sysNotesBackground
	sysNotesBackground = func(_ *notesWindow, work func() func()) { works = append(works, work) }
	t.Cleanup(func() { sysNotesBackground = old })
	nt.typ("!")
	nt.fire() // the save of "one!" under way
	nt.typ("?")
	nt.quitting(&mygo.QuitEvent{})
	if len(works) != 1 {
		t.Fatalf("%d saves under way", len(works))
	}
	works[0]()()
	if got := nt.files(t)[noteID(0)]; got != "one!?" || nt.cur.dirty() {
		t.Errorf("written %q, dirty %v", got, nt.cur.dirty())
	}
	if note := nt.store.Note(noteID(0)); note == nil || note.Title() != "one!?" {
		t.Errorf("listed %+v", note)
	}

	works = nil
	nt.typ(".")
	nt.fire() // the save of "one!?." under way
	nt.key(ui.Ctrl, ui.KeyX)
	for _, w := range works {
		w()()
	}
	if got, ok := nt.files(t)[noteID(0)]; ok {
		t.Errorf("deleted, then written: %q", got)
	}
	if data, err := os.ReadFile(filepath.Join(trash, noteID(0)+notes.Ext)); err != nil || string(data) != "one!?." {
		t.Errorf("in the Trash: %q, %v", data, err)
	}
}

func TestNotesPageShows(t *testing.T) {
	// The page is shown each note by its key, which keeps its undo and
	// place there; a note deleted is forgotten there too.
	useFakeTrash(t)
	nt := notesTester(t, "one", "two")
	first := nt.cur.key
	nt.showNote(noteID(1))
	nt.frame()
	if s := nt.last("notes.show").(pageShow); s.Text != "two" || s.Key == first || !s.Focus {
		t.Errorf("shown %+v", s)
	}
	nt.showNote(noteID(0))
	nt.frame()
	if s := nt.last("notes.show").(pageShow); s.Key != first {
		t.Errorf("shown again with key %d, want %d", s.Key, first)
	}
	nt.key(ui.Ctrl, ui.KeyX)
	if f, _ := nt.last("notes.forget").(pageKey); f.Key != first {
		t.Errorf("forget: %+v", nt.last("notes.forget"))
	}
	// A note changed outside Gocast is shown anew as the window opens.
	writeNote(t, nt.store.Dir(), noteID(1), "two, changed", notesNow.Add(time.Hour))
	nt.hide()
	nt.open(notesShow)
	nt.frame()
	if s := nt.last("notes.show").(pageShow); s.Text != "two, changed" {
		t.Errorf("after an outside change: %+v", s)
	}
}

func TestNotesPageStyle(t *testing.T) {
	// The page is told the look: the zoom, the colors, the names; again
	// as the zoom changes.
	nt := notesTester(t, "one")
	nt.pageLoaded = true // as if the page said Ready
	nt.styled = pageStyle{}
	nt.redraw()
	nt.frame()
	s, ok := nt.last("notes.style").(pageStyle)
	if !ok || s.Zoom != 1 || s.Vars["accent"] == "" || s.Vars["text"] != "#1d1d1f" || s.Placeholder != locales.NotesPlaceholder() {
		t.Fatalf("style: %+v", s)
	}
	if s.Editor != locales.NotesEditorLabel("one") || s.TodoDone != locales.NotesTodoDone() {
		t.Errorf("names: %+v", s)
	}
	nt.key(ui.Cmd, ui.KeyEqual)
	if s := nt.last("notes.style").(pageStyle); s.Zoom <= 1 {
		t.Errorf("zoom: %v", s.Zoom)
	}
}

func TestNotesFind(t *testing.T) {
	// ⌘F asks the page to find; its count shows; Return steps, wrapping;
	// Esc closes the bar, the match shown selected (design.md 11.4).
	nt := notesTester(t, "milk, more milk")
	nt.pageReport(NotesReport{Key: nt.cur.key, Current: -1, Selected: "milk"})
	nt.key(ui.Cmd, ui.KeyF)
	f, _ := nt.last("notes.find").(pageFind)
	if !nt.find.open || f.Query != "milk" || f.Key != nt.cur.key || !f.Scroll {
		t.Fatalf("find: open %v, sent %+v", nt.find.open, f)
	}
	nt.pageFound(nt.cur.key, "milk", 2, 0)
	nt.frame()
	if !slices.Contains(nt.tt.Texts(), locales.NotesFindCountSpoken("1", "2")) {
		t.Errorf("count: %q", nt.tt.Texts())
	}
	nt.stepFind(1)
	nt.stepFind(1)
	if f := nt.last("notes.find").(pageFind); f.Current != 0 || nt.find.match != 0 {
		t.Errorf("wrapped to %d (%d)", f.Current, nt.find.match)
	}
	// What the page found of another query is not this one's.
	nt.pageFound(nt.cur.key, "mil", 5, 0)
	if nt.find.count != 2 {
		t.Errorf("count of another query: %d", nt.find.count)
	}
	nt.stepFind(-1)
	nt.closeFind()
	if f := nt.last("notes.find").(pageFind); !f.Select || f.Query != "milk" || f.Current != 1 || nt.find.open {
		t.Errorf("close: %+v", f)
	}
}

func TestNotesContents(t *testing.T) {
	// The dashes show the page's headings; a click on a row asks the
	// page to glide; typing hides them until the pointer moves (11.4a).
	nt := notesTester(t, "# A\n## B\n")
	heads := []NotesHead{{Level: 1, Text: "A"}, {Level: 2, Text: "B"}}
	nt.pageReport(NotesReport{Key: nt.cur.key, Heads: heads, Current: 1, Scrolled: true})
	nt.frame()
	label := locales.NotesContentsLabel(2)
	if _, ok := nt.tt.AccessNamed(label); !ok {
		t.Fatalf("no contents: %q", nt.tt.Texts())
	}
	if !nt.scrolled {
		t.Error("not scrolled")
	}
	nt.jumpTo(0)
	if j, _ := nt.last("notes.jump").(pageJump); j.Index != 0 || nt.last("notes.jump") == nil {
		t.Errorf("jump: %+v", nt.last("notes.jump"))
	}
	nt.typ("x")
	if _, ok := nt.tt.AccessNamed(label); ok {
		t.Error("contents shown while typing")
	}
	(&NotesPage{n: nt.notesWindow}).PointerMoved()
	nt.frame()
	if _, ok := nt.tt.AccessNamed(label); !ok {
		t.Error("contents not back as the pointer moved")
	}
	// A report of a note not showing is not this one's.
	nt.pageReport(NotesReport{Key: nt.cur.key + 1, Heads: nil})
	if len(nt.toc.heads) != 2 {
		t.Error("another note's report taken")
	}
}

func TestNoteTitle(t *testing.T) {
	for in, want := range map[string]string{
		"# Groceries\r\n- milk": "Groceries",
		"\uFEFF## Plan\n":       "Plan",
		"- [ ] call mom":        "call mom",
		"> **quoted** words":    "quoted words",
		"":                      "",
		"\nsecond":              "",
	} {
		if got := noteTitle(in); got != want {
			t.Errorf("noteTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTrimPageMenu(t *testing.T) {
	// The page's context menu keeps the system's Cut, Copy, Paste, Look
	// Up and Translate alone, a separator between groups (11.13).
	items := []*mygo.MenuItem{
		{ID: mygo.ContextMenuLookUp}, {ID: "WKMenuItemIdentifierTranslateMenu"}, {ID: mygo.ContextMenuSearchWeb},
		mygo.Separator(),
		{ID: mygo.ContextMenuCut}, {ID: mygo.ContextMenuCopy}, {ID: mygo.ContextMenuPaste},
		mygo.Separator(),
		{ID: mygo.ContextMenuReload}, {ID: mygo.ContextMenuInspect}, {Label: "Services"},
		mygo.Separator(),
	}
	trimPageMenu(items)
	var shown []string
	for _, it := range items {
		if !it.Hidden {
			if it.Type == mygo.MenuItemSeparator {
				shown = append(shown, "-")
			} else {
				shown = append(shown, it.ID)
			}
		}
	}
	want := []string{mygo.ContextMenuLookUp, "WKMenuItemIdentifierTranslateMenu", "-", mygo.ContextMenuCut, mygo.ContextMenuCopy, mygo.ContextMenuPaste}
	if !slices.Equal(shown, want) {
		t.Errorf("shown %q, want %q", shown, want)
	}
}

func TestPageLink(t *testing.T) {
	for href, ok := range map[string]bool{
		"https://go.dev": true, "http://x.y": true, "mailto:a@b.c": true,
		"javascript:alert(1)": false, "file:///etc/passwd": false, "https://": false, "/relative": false,
	} {
		if got := pageLink(href) != ""; got != ok {
			t.Errorf("pageLink(%q): %v, want %v", href, got, ok)
		}
	}
}
