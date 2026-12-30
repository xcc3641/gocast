package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocast/internal/cli"
	"gocast/internal/keepawake"
	"gocast/internal/notes"
	"gocast/locales"
)

// commandTest is a Gocast that answers the gocast command, over the notes
// of notesTester, and the command: this test binary run through a link
// named gocast, with a home folder of the test's. The test's goroutine is
// the main thread, while run waits.
type commandTest struct {
	*notesTest
	t     *testing.T
	link  string
	home  string
	calls chan func()
}

func commandTester(t *testing.T, locale string, md ...string) *commandTest {
	t.Helper()
	nt := notesTesterIn(t, locale, md...)
	// A short path, for the socket.
	home, err := os.MkdirTemp("/tmp", "gc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	ct := &commandTest{notesTest: nt, t: t, home: home, link: filepath.Join(home, "gocast"), calls: make(chan func(), 100)}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(exe, ct.link); err != nil {
		t.Fatal(err)
	}
	old := sysCommandPost
	t.Cleanup(func() { sysCommandPost = old })
	sysCommandPost = func(_ *gocast, fn func()) { ct.calls <- fn }
	nt.g.notes = nt.notesWindow
	now, as := awakeNow, newAssertions()
	nt.g.awakeNow = func() time.Time { return now }
	oldPost, oldClock := sysAwakePost, sysClock
	t.Cleanup(func() { sysAwakePost, sysClock = oldPost, oldClock })
	sysAwakePost = func(_ *gocast, fn func()) {}
	sysClock = func(t time.Time, _ string) string { return t.Format("15:04") }
	nt.g.newAwake(keepawake.Options{Backend: as, After: func(time.Duration) <-chan time.Time { return nil }})
	t.Cleanup(nt.g.awake.Close)

	dir := termHostDir(filepath.Join(home, "Library", "Application Support", identifier), "", true)
	s, err := cli.Serve(cli.SocketPath(dir), "test", nt.g.command)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(false) })
	return ct
}

// ran is what a command printed, and its exit code.
type ran struct {
	out, err string
	code     int
}

// start starts the command with args, its input stdin; the result comes
// once it is done.
func (ct *commandTest) start(stdin string, args ...string) <-chan ran {
	cmd := exec.Command(ct.link, args...)
	cmd.Env = []string{"HOME=" + ct.home, "PATH=/usr/bin:/bin", "MYGO_LOCALE=en"}
	cmd.Stdin = strings.NewReader(stdin)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	done := make(chan ran, 1)
	go func() {
		err := cmd.Run()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			errs.WriteString(err.Error())
		}
		done <- ran{out.String(), errs.String(), cmd.ProcessState.ExitCode()}
	}()
	return done
}

// wait is the main thread until the command is done.
func (ct *commandTest) wait(done <-chan ran) ran {
	for {
		select {
		case fn := <-ct.calls:
			fn()
		case r := <-done:
			return r
		}
	}
}

func (ct *commandTest) run(args ...string) ran { return ct.wait(ct.start("", args...)) }

// ok runs a command that must succeed, saying nothing on stderr, and
// returns what it printed.
func (ct *commandTest) ok(args ...string) string {
	ct.t.Helper()
	r := ct.run(args...)
	if r.code != 0 || r.err != "" {
		ct.t.Fatalf("gocast %q: exit %d, %q", args, r.code, r.err)
	}
	return r.out
}

func TestCommandNotes(t *testing.T) {
	// A note made by the command, from its argument or a pipe, is on the
	// disk as given, less a pipe's last line end; show prints it as it
	// is, and the window goes on showing what it did.
	ct := commandTester(t, "en", "# Shopping list\nmilk\n")
	cur := ct.cur
	out := ct.ok("note", "Buy *milk*")
	id := notesNow.Format("2006-01-02-150405")
	if out != "Created “Buy milk”, ID "+id+"\n" {
		t.Errorf("made: %q", out)
	}
	if r := ct.wait(ct.start("diff\n+a\n\n", "note")); r.code != 0 || !strings.Contains(r.out, id+"-2") {
		t.Errorf("piped: %+v", r)
	}
	files := ct.files(t)
	if files[id] != "Buy *milk*" || files[id+"-2"] != "diff\n+a\n" || len(files) != 3 {
		t.Errorf("files: %q", files)
	}
	if out := ct.ok("note", "show", id); out != "Buy *milk*" {
		t.Errorf("shown: %q", out)
	}
	if ct.cur != cur {
		t.Error("the window shows another note")
	}
}

func TestCommandJSON(t *testing.T) {
	// The JSON's keys and values are what scripts read: the notes as the
	// list orders them, those pinned first, [] for none found, times with
	// their zone, no title an empty one (copy.md 26.4).
	ct := commandTester(t, "zh-Hans", "one\ninvoice 12\n", "", "three\n")
	if err := ct.store.SetPinned(noteID(2), true); err != nil {
		t.Fatal(err)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(ct.ok("note", "list", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	at := func(i int) string {
		return notesNow.Add(-time.Duration(i+1) * time.Minute).Format(time.RFC3339)
	}
	want := []map[string]any{
		{"id": noteID(2), "title": "three", "modified": at(2), "pinned": true},
		{"id": noteID(0), "title": "one", "modified": at(0), "pinned": false},
		{"id": noteID(1), "title": "", "modified": at(1), "pinned": false},
	}
	if got, exp := asJSON(list), asJSON(want); got != exp {
		t.Errorf("list: %s\nwant %s", got, exp)
	}
	if err := json.Unmarshal([]byte(ct.ok("note", "search", "INVOICE", "12", "--json")), &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["snippet"] != "invoice 12" || list[0]["id"] != noteID(0) {
		t.Errorf("search: %v", list)
	}
	if out := ct.ok("note", "search", "nothing", "--json"); out != "[]\n" {
		t.Errorf("none found: %q", out)
	}
	var one map[string]any
	if err := json.Unmarshal([]byte(ct.ok("note", "show", "one", "--json")), &one); err != nil {
		t.Fatal(err)
	}
	if one["text"] != "one\ninvoice 12\n" || one["id"] != noteID(0) {
		t.Errorf("show: %v", one)
	}
	// Without --json, none found is said beside the output, in Gocast's
	// language, not the command's.
	if r := ct.run("note", "search", "nothing"); r.code != 0 || r.out != "" || r.err != locales.In("zh-Hans").CliNoMatches()+"\n" {
		t.Errorf("none found: %+v", r)
	}
}

func asJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestCommandFindsNote(t *testing.T) {
	// A note is named by its ID, its title, or its title in other letter
	// case; one title of several notes lists them all, and nothing is
	// written (brief, rule 3).
	ct := commandTester(t, "en", "# Eggs\n", "eggs\n", "Same\na\n", "Same\nb\n", noteID(0)+"\n")
	for _, c := range []struct{ input, text string }{
		{noteID(0), "# Eggs\n"}, // not the note titled so
		{"Eggs", "# Eggs\n"},
		{"eggs", "eggs\n"},
	} {
		if out := ct.ok("note", "show", c.input); out != c.text {
			t.Errorf("%s: %q, want %q", c.input, out, c.text)
		}
	}
	before := ct.files(t)
	for _, c := range []struct {
		input string
		ids   []string
	}{
		{"Same", []string{noteID(2), noteID(3)}},
		{"EGGS", []string{noteID(0), noteID(1)}},
	} {
		r := ct.run("note", "append", c.input, "more")
		lines := strings.Split(strings.TrimSpace(r.err), "\n")
		if r.code == 0 || r.out != "" || len(lines) != 3 || !strings.HasPrefix(lines[1], c.ids[0]) || !strings.HasPrefix(lines[2], c.ids[1]) {
			t.Errorf("%s: %+v", c.input, r)
		}
	}
	if r := ct.run("note", "append", "Sam", "more"); r.code == 0 || r.err != "gocast: "+locales.In("en").CliNotFound("Sam")+"\n" {
		t.Errorf("part of a title: %+v", r)
	}
	if after := ct.files(t); asJSON(after) != asJSON(before) {
		t.Errorf("written: %q", after)
	}
}

func TestCommandAppends(t *testing.T) {
	// Appended one after the other, every line lands, in order; at the
	// same time, every one too.
	ct := commandTester(t, "en", "other\n", "log")
	want := "log"
	for i := range 20 {
		ct.ok("note", "append", "log", "line "+strconv.Itoa(i))
		want += "\nline " + strconv.Itoa(i)
	}
	if got := ct.files(t)[noteID(1)]; got != want {
		t.Fatalf("in turn: %q", got)
	}
	var all []<-chan ran
	for i := range 12 {
		all = append(all, ct.start("", "note", "append", "log", "more "+strconv.Itoa(i)))
	}
	for _, done := range all {
		if r := ct.wait(done); r.code != 0 {
			t.Errorf("%+v", r)
		}
	}
	got := strings.Split(ct.files(t)[noteID(1)], "\n")
	slices.Sort(got[21:])
	for i := range 12 {
		if !slices.Contains(got, "more "+strconv.Itoa(i)) {
			t.Errorf("more %d is lost", i)
		}
	}
	if len(got) != 33 {
		t.Errorf("%d lines", len(got))
	}
}

func TestCommandAppendsToOpenNote(t *testing.T) {
	// Added to the note showing, the text comes after what was typed and
	// not written yet, on the disk and on the page at once; an edit the
	// page made before it saw it is not taken over it.
	ct := commandTester(t, "en", "list\n- milk")
	old := sysPageNow
	t.Cleanup(func() { sysPageNow = old })
	typed := "list\n- milk and"
	sysPageNow = func(n *notesWindow) (pageNow, bool) {
		ct.seq++
		return pageNow{Key: n.cur.key, Seq: ct.seq, Base: n.cur.base, Text: typed + " honey"}, true
	}
	ct.edit(typed, true)
	base := ct.cur.base
	want := typed + " honey\n- eggs"
	if out := ct.ok("note", "append", "list", "- eggs"); out != "Added to “list”\n" {
		t.Errorf("said %q", out)
	}
	if got := ct.files(t)[noteID(0)]; got != want {
		t.Errorf("on the disk: %q", got)
	}
	show, _ := ct.last("notes.show").(pageShow)
	if show.Text != want || show.Base != base+1 || show.Key != ct.cur.key {
		t.Errorf("on the page: %+v", show)
	}
	ct.pageEdited(ct.cur.key, ct.seq+1, base, "stale", true)
	ct.fire()
	if got := ct.files(t)[noteID(0)]; got != want || ct.text() != want {
		t.Errorf("after: %q, %q", got, ct.text())
	}
}

func TestCommandSaveFails(t *testing.T) {
	// Text that can't be written is said not to be, and isn't kept to be
	// written later: the user tries again.
	ct := commandTester(t, "en", "open\n")
	dir := ct.store.Dir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	want := "gocast: " + locales.In("en").CliSaveFailed() + "\n"
	for _, args := range [][]string{{"note", "new"}, {"note", "append", "open", "more"}} {
		if len(args) == 2 {
			args = append(args, "x")
		}
		if r := ct.run(args...); r.code != 1 || r.err != want || r.out != "" {
			t.Errorf("%q: %+v", args, r)
		}
	}
	os.Chmod(dir, 0o700)
	ct.fire()
	if got := ct.files(t); len(got) != 1 || got[noteID(0)] != "open\n" || ct.text() != "open\n" {
		t.Errorf("after: %q, open %q", got, ct.text())
	}
}

func TestAppended(t *testing.T) {
	// Text goes on a line of its own, in the note's line ends.
	for _, c := range []struct{ md, text, want string }{
		{"", "a", "a"},
		{"a", "b", "a\nb"},
		{"a\n", "b", "a\nb\n"},
		{"a\n\n", "b\nc", "a\n\nb\nc\n"},
		{"a\r\nb", "c\nd", "a\r\nb\r\nc\r\nd"},
		{"a\r\n", "b\r\nc", "a\r\nb\r\nc\r\n"},
		{"a\n", "b\r\nc", "a\nb\nc\n"},
	} {
		if got := appended(c.md, c.text); got != c.want {
			t.Errorf("%q and %q: %q, want %q", c.md, c.text, got, c.want)
		}
	}
}

func TestCommandOpensNote(t *testing.T) {
	// note open shows the notes window with that note, any card closed.
	ct := commandTester(t, "en", "one\n", "two\n")
	ct.hide()
	if out := ct.ok("note", "open", "two"); out != "" {
		t.Errorf("printed %q", out)
	}
	if !ct.shown || ct.curID() != noteID(1) || ct.browse.open {
		t.Errorf("shown %v, %q", ct.shown, ct.curID())
	}
}

func TestCommandAwake(t *testing.T) {
	// awake keeps the Mac awake as the search panel does, written down to
	// go on with; status and stop say how it is.
	ct := commandTester(t, "en")
	en := locales.In("en")
	if out := ct.ok("awake", "stop"); out != en.CliAwakeOff()+"\n" {
		t.Errorf("stopped, never on: %q", out)
	}
	if out := ct.ok("awake", "1h30m"); out != "Keeping awake, 1 hr 30 min left\n" {
		t.Errorf("started: %q", out)
	}
	ends := awakeNow.Add(90 * time.Minute)
	if s := savedSettings(t, ct.g).Awake; s == nil || !s.Ends.Equal(ends) {
		t.Errorf("saved: %+v", s)
	}
	var got struct {
		Active bool
		Ends   *time.Time
	}
	if err := json.Unmarshal([]byte(ct.ok("awake", "status", "--json")), &got); err != nil || !got.Active || got.Ends == nil || !got.Ends.Equal(ends) {
		t.Errorf("status: %+v, %v", got, err)
	}
	if out := ct.ok("awake"); out != en.AwakeNoticeForever()+"\n" || !ct.g.awake.State().Deadline.IsZero() {
		t.Errorf("until stopped: %q", out)
	}
	if out := ct.ok("awake", "status", "--json"); !strings.Contains(out, `"ends": null`) {
		t.Errorf("until stopped: %q", out)
	}
	if out := ct.ok("awake", "stop"); out != en.AwakeNoticeStopped()+"\n" || ct.g.awakeActive() {
		t.Errorf("stopped: %q", out)
	}
}

func TestCommandGivenUp(t *testing.T) {
	// A request the main thread has no time for is answered so, and not
	// carried out later, when nobody waits for it: the user may have
	// written the note again.
	nt := notesTester(t)
	nt.g.notes = nt.notesWindow
	oldWait, oldPost := remoteWait, sysCommandPost
	t.Cleanup(func() { remoteWait, sysCommandPost = oldWait, oldPost })
	remoteWait = time.Millisecond
	var late func()
	sysCommandPost = func(_ *gocast, fn func()) { late = fn }
	rep := nt.g.command(cli.Request{Op: cli.OpAdd, Text: "late"})
	if rep.Error != cli.CodeTimeout {
		t.Errorf("answered %+v", rep)
	}
	late()
	if got := nt.files(t); len(got) != 0 {
		t.Errorf("written: %q", got)
	}
}

func TestCommandChecksText(t *testing.T) {
	// Gocast refuses what is no text itself, whatever asks.
	nt := notesTester(t, "one\n")
	nt.g.notes = nt.notesWindow
	for text, want := range map[string]cli.Code{" \n": cli.CodeEmpty, "a\x00": cli.CodeNotText, "\xff": cli.CodeNotText} {
		for _, op := range []cli.Op{cli.OpAdd, cli.OpAppend} {
			nt.g.carryOut(cli.Request{Op: op, Note: "one", Text: text}, func(rep cli.Reply) {
				if rep.Error != want {
					t.Errorf("%s %q: %+v", op, text, rep)
				}
			})
		}
	}
	if got := nt.files(t); len(got) != 1 || got[noteID(0)] != "one\n" {
		t.Errorf("written: %q", got)
	}
}

func TestCommandSeesUnsavedText(t *testing.T) {
	// The notes are listed and found as the window has them, before what
	// is typed is written.
	nt := notesTester(t, "old title\n")
	nt.g.notes = nt.notesWindow
	nt.edit("new title\n", false)
	nt.g.carryOut(cli.Request{Op: cli.OpShow, Note: "new title"}, func(rep cli.Reply) {
		if rep.Note == nil || rep.Note.Text != "new title\n" || rep.Note.ID != noteID(0) {
			t.Errorf("%+v", rep)
		}
	})
	if _, err := os.Stat(filepath.Join(nt.store.Dir(), noteID(0)+notes.Ext)); err != nil {
		t.Fatal(err)
	}
}

func TestWithCommand(t *testing.T) {
	// The command's folder comes last on the PATH a terminal starts with,
	// the preset's own PATH if it has one, once; a build without the
	// command leaves the environment alone.
	old := sysCommandDir
	t.Cleanup(func() { sysCommandDir = old })
	t.Setenv("PATH", "/usr/bin:/bin")
	sysCommandDir = func() string { return "" }
	if got := withCommand([]string{"A=1"}); !slices.Equal(got, []string{"A=1"}) {
		t.Errorf("without: %q", got)
	}
	sysCommandDir = func() string { return "/G.app/Contents/Resources/bin" }
	for _, c := range []struct{ env, want []string }{
		{nil, []string{"PATH=/usr/bin:/bin:/G.app/Contents/Resources/bin"}},
		{[]string{"PATH=/mine", "A=1"}, []string{"A=1", "PATH=/mine:/G.app/Contents/Resources/bin"}},
		{[]string{"PATH=/G.app/Contents/Resources/bin:/x"}, []string{"PATH=/G.app/Contents/Resources/bin:/x"}},
	} {
		if got := withCommand(c.env); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q", c.env, got)
		}
	}
}
