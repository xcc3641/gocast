package notes

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui/richtext"
)

// Notes as people write them come back byte for byte.
func TestCodecKeepsNotes(t *testing.T) {
	for _, in := range []string{
		"Title\nline two\n\nafter a blank\n\n\n\nthree blanks\n",
		"a\n***\nb\n",
		"#tag line\n#tag #other #标签\n",
		"use * and _ and snake_case and 2*3 and **real bold**\n",
		"see https://example.com/a_b?x=1 ok\n",
		"[t](https://e.com) and <u>under</u>\n",
		"中文 **粗体** 和 *斜体*，还有_下划线_和 `代码`\n",
		"- a\n    - b\n        - c\n- d\n",
		"- [ ] todo\n- [x] done\n    - [ ] nested\n",
		"1. one\n2. two\n    1. sub\n",
		"> quote\n> two\n",
		"```\nfmt.Println(1)\n\n  indented\n```\nafter\n",
		"| a | b |\n|---|---|\n| 1 | 2 |\n",
		"<div>html</div>\nx <span>y</span> <c> a<b\n",
		"\ttab start\n    four spaces\n",
		"emoji 😀 and a \\ backslash\n",
	} {
		if got := Encode(Decode(in, nil)); got != in {
			t.Errorf("%q\n came back %q", in, got)
		}
	}
}

// What the codec normalizes, forms of the same meaning, is stable.
func TestCodecNormalizes(t *testing.T) {
	for _, c := range []struct{ in, out string }{
		{"* star\n+ plus\n", "- star\n- plus\n"},
		{"3. three\n4. four\n", "1. three\n2. four\n"},
		{"___\n* * *\n---\n- - -\n", "***\n***\n***\n***\n"},
		{"__b__ _i_\n", "**b** *i*\n"},
		{"```go\ncode\n```\n", "```\ncode\n```\n"},
		{"no newline at the end", "no newline at the end\n"},
	} {
		if got := Encode(Decode(c.in, nil)); got != c.out {
			t.Errorf("%q → %q, want %q", c.in, got, c.out)
		}
		if got := Encode(Decode(c.out, nil)); got != c.out {
			t.Errorf("%q is not stable: %q", c.out, got)
		}
	}
}

// A rule under a line of text is written ***, which no Markdown reader
// takes for a setext heading as it would ---, and reads back a rule.
func TestCodecRuleUnderText(t *testing.T) {
	for _, in := range []string{"text\n---\nmore\n", "text\n***\nmore\n", "text\n___\nmore\n", "> text\n> ---\n"} {
		t1 := Decode(in, nil)
		ps := paras(t1)
		if len(ps) < 2 || IsRuleParagraph(ps[0]) || !IsRuleParagraph(ps[1]) {
			t.Fatalf("%q: not text then a rule: %+v", in, ps)
		}
		md := Encode(t1)
		for _, l := range strings.Split(md, "\n") {
			if strings.Contains(l, "---") || strings.Contains(l, "___") {
				t.Errorf("%q written %q: a line a reader may take for a setext heading", in, md)
			}
		}
		if !strings.Contains(md, "text\n"+strings.Repeat("> ", strings.Count(in, "> ")/2)+"***\n") {
			t.Errorf("%q written %q, want the rule as ***", in, md)
		}
		if again := Encode(Decode(md, nil)); again != md {
			t.Errorf("%q: %q came back %q", in, md, again)
		}
		if got := paras(Decode(md, nil)); len(got) != len(ps) || plain(got[0]) != plain(ps[0]) || !IsRuleParagraph(got[1]) {
			t.Errorf("%q: read back %+v", in, got)
		}
	}
	// Text that is *** and not a rule keeps its escapes.
	text := Decode("\\*\\*\\*\n", nil)
	if IsRuleParagraph(paras(text)[0]) {
		t.Fatal("escaped stars read as a rule")
	}
	if md := Encode(text); IsRuleParagraph(paras(Decode(md, nil))[0]) {
		t.Errorf("text *** written %q, which reads as a rule", md)
	}
}

func paras(t richtext.Text) []richtext.Paragraph {
	var ps []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		ps = append(ps, p)
	}
	return ps
}

// The search finds a note by its title or its text, whatever the case;
// found in the text alone, it gives the line from about 12 characters
// before what it found (design.md 11.6).
func TestSearch(t *testing.T) {
	list := []*Note{
		noteOf("a", "Shopping List\nmilk\n", time.Time{}, 0),
		noteOf("b", "周会\n这周要发布 Gocast 1.30 的笔记功能，记得先跟 Hugo 确认 milk 的事\n", time.Time{}, 0),
		noteOf("c", "nothing here\n", time.Time{}, 0),
	}
	got := Search(list, "MILK")
	if len(got) != 2 || got[0].Note.ID != "a" || got[1].Note.ID != "b" {
		t.Fatalf("found %v", got)
	}
	if got[0].InTitle || got[0].Snippet != "milk" {
		t.Errorf("a short line whole: %+v", got[0])
	}
	if want := "…得先跟 Hugo 确认 milk 的事"; got[1].Snippet != want {
		t.Errorf("snippet %q, want %q", got[1].Snippet, want)
	}
	if got := Search(list, "shop"); len(got) != 1 || !got[0].InTitle {
		t.Errorf("in the title: %+v", got)
	}
	if got := Search(list, "  "); len(got) != 3 {
		t.Errorf("empty query: %d", len(got))
	}
}

// The folder is made with the first note written, not before, 0700, the
// notes 0600 (notes brief).
func TestStoreWritesLazily(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Notes")
	s := Open(dir)
	if changed, err := s.Scan(); err != nil || changed || s.Len() != 0 {
		t.Fatalf("no folder: %v %v %d", changed, err, s.Len())
	}
	id := s.NewID(time.Date(2026, 11, 17, 9, 30, 0, 0, time.Local))
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the folder made before a note is written")
	}
	info, err := Write(dir, id, "hello\n", time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	s.Written(id, "hello\n", info)
	for path, mode := range map[string]os.FileMode{dir: 0o700, s.Path(id): 0o600} {
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != mode {
			t.Errorf("%s: %v %v", path, fi.Mode(), err)
		}
	}
	if n := s.Note(id); n == nil || n.Title() != "hello" {
		t.Errorf("written: %+v", n)
	}
	if other := s.NewID(time.Date(2026, 11, 17, 9, 30, 0, 0, time.Local)); other == id {
		t.Errorf("two notes made in one second have one ID: %q", id)
	}
}

// The list has the notes pinned first, in the order they were pinned,
// then the others, those changed last first; the index keeps the pins
// and the note shown last for the next launch.
func TestStoreOrderAndIndex(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 11, 17, 9, 0, 0, 0, time.Local)
	for i, id := range []string{"old", "mid", "new"} {
		if _, err := Write(dir, id, id+"\n", time.Time{}); err != nil {
			t.Fatal(err)
		}
		at := base.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(dir, id+Ext), at, at); err != nil {
			t.Fatal(err)
		}
	}
	s := Open(dir)
	if _, err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	ids := func() []string {
		var out []string
		for _, n := range s.List() {
			out = append(out, n.ID)
		}
		return out
	}
	if got := ids(); !slices.Equal(got, []string{"new", "mid", "old"}) {
		t.Errorf("recent: %q", got)
	}
	_ = s.SetPinned("old", true)
	_ = s.SetPinned("mid", true)
	_ = s.SetLast("mid")
	if got := ids(); !slices.Equal(got, []string{"old", "mid", "new"}) {
		t.Errorf("pinned: %q", got)
	}
	again := Open(dir)
	if _, err := again.Scan(); err != nil {
		t.Fatal(err)
	}
	if got := again.PinnedIDs(); !slices.Equal(got, []string{"old", "mid"}) || again.Last() != "mid" {
		t.Errorf("index read back: %q, last %q", got, again.Last())
	}
}

// A note deleted goes to the Trash unpinned; put back there (the file
// back in the folder), the next scan lists it again, still unpinned
// (copy.md 16.6).
func TestStoreDeleteAndPutBack(t *testing.T) {
	dir, trash := t.TempDir(), t.TempDir()
	if _, err := Write(dir, "n", "note\n", time.Time{}); err != nil {
		t.Fatal(err)
	}
	s := Open(dir)
	s.Trash = func(path string) error { return os.Rename(path, filepath.Join(trash, filepath.Base(path))) }
	if _, err := s.Scan(); err != nil {
		t.Fatal(err)
	}
	_ = s.SetPinned("n", true)
	if err := s.Delete("n"); err != nil {
		t.Fatal(err)
	}
	if s.Len() != 0 || s.Pinned("n") {
		t.Fatalf("deleted: %d notes, pinned %v", s.Len(), s.Pinned("n"))
	}
	if err := os.Rename(filepath.Join(trash, "n"+Ext), filepath.Join(dir, "n"+Ext)); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.Scan(); err != nil || !changed || s.Note("n") == nil || s.Pinned("n") {
		t.Errorf("put back: changed %v, err %v, note %v, pinned %v", changed, err, s.Note("n"), s.Pinned("n"))
	}
	// The Trash refusing it, the note stays.
	s.Trash = func(string) error { return errors.New("no trash") }
	if err := s.Delete("n"); err == nil || s.Note("n") == nil {
		t.Errorf("refused: %v", err)
	}
}

// A note changed outside Gocast is read again at the next scan; one not
// changed is not.
func TestStoreScanReadsChanges(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(dir, "n", "before\n", time.Time{}); err != nil {
		t.Fatal(err)
	}
	s := Open(dir)
	_, _ = s.Scan()
	if changed, _ := s.Scan(); changed {
		t.Error("nothing changed, yet changed")
	}
	if _, err := Write(dir, "n", "after, longer\n", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if changed, _ := s.Scan(); !changed || s.Note("n").Title() != "after, longer" {
		t.Errorf("changed outside: %v %q", changed, s.Note("n").Title())
	}
	// Another text of the same size and time, as iCloud may bring it.
	at := s.Note("n").Modified
	if _, err := Write(dir, "n", "later, longer\n", at); err != nil {
		t.Fatal(err)
	}
	if changed, _ := s.Scan(); !changed || s.Note("n").Title() != "later, longer" {
		t.Errorf("changed outside, of the same size and time: %v %q", changed, s.Note("n").Title())
	}
	if _, err := Write(dir, "n", "later, longer\n", at); err != nil {
		t.Fatal(err)
	}
	if changed, _ := s.Scan(); changed {
		t.Error("written again as it was, yet changed")
	}
}

// A block of code whose lines hold a fence is fenced longer, so that
// they stay code when the note is read back.
func TestCodeFenceInCode(t *testing.T) {
	code := func(lines ...string) richtext.Text {
		var ps []richtext.Paragraph
		for _, l := range lines {
			p := richtext.Paragraph{Style: richtext.ParagraphStyle{CodeBlock: true}}
			if l != "" {
				p.Runs = []richtext.Run{{Text: l}}
			}
			ps = append(ps, p)
		}
		return richtext.TextOf(ps...)
	}
	for _, c := range []struct {
		lines []string
		md    string
	}{
		{[]string{"x"}, "```\nx\n```\n"},
		{[]string{"```", "x", "```"}, "````\n```\nx\n```\n````\n"},
		{[]string{"  ````go", "x"}, "`````\n  ````go\nx\n`````\n"},
	} {
		md := Encode(code(c.lines...))
		if md != c.md {
			t.Errorf("%q: wrote %q, want %q", c.lines, md, c.md)
		}
		var back []string
		for _, p := range Decode(md, nil).Paragraphs() {
			if !p.Style.CodeBlock {
				t.Errorf("%q: read back a paragraph not code", c.lines)
			}
			back = append(back, plain(p))
		}
		if !slices.Equal(back, c.lines) {
			t.Errorf("%q: read back %q", c.lines, back)
		}
	}
}

func TestPlainTitle(t *testing.T) {
	// The title of a file as another editor may write it: CRLF, a byte
	// order mark.
	for md, want := range map[string]string{
		"\uFEFF# BOM note\n\ntext": "BOM note",
		"# CRLF\r\n\r\nbody\r\n":   "CRLF",
	} {
		if got := Plain(md); len(got) == 0 || got[0] != want {
			t.Errorf("Plain(%q) = %q, want %q first", md, got, want)
		}
	}
}

func TestStoreCopies(t *testing.T) {
	// A text kept as the other copy of a note is one note however often it
	// is kept, never over another, with its own time; it is said to be one
	// as long as both are there and have one title.
	dir := t.TempDir()
	mod := time.Date(2026, 12, 30, 9, 0, 0, 0, time.Local)
	const id = "2026-12-30-194600"
	if _, err := Write(dir, id, "Plan\nmine\n", time.Time{}); err != nil {
		t.Fatal(err)
	}
	other, err := WriteCopy(dir, id, []byte("Plan\ntheirs\n"), mod)
	if err != nil || other == id {
		t.Fatalf("kept as %q, %v", other, err)
	}
	if again, err := WriteCopy(dir, id, []byte("Plan\ntheirs\n"), mod); err != nil || again != other {
		t.Errorf("kept again as %q, %v, want %q", again, err, other)
	}
	if of := CopyID(other, []byte("Plan\nthird\n")); !strings.HasPrefix(of, id+"-") || len(of) != len(other) {
		t.Errorf("a copy's copy: %q", of)
	}
	s := Open(dir)
	_, _ = s.Scan()
	if n := s.Note(other); n == nil || !n.Modified.Equal(mod) || n.Title() != "Plan" {
		t.Fatalf("the copy: %+v", n)
	}
	if err := s.SetCopy(other, id); err != nil {
		t.Fatal(err)
	}
	s = Open(dir)
	_, _ = s.Scan()
	if !s.Copy(other) || s.Copy(id) {
		t.Errorf("copy %v, the note %v", s.Copy(other), s.Copy(id))
	}
	for _, c := range []struct {
		md   string
		want bool
	}{{"Plan\nmine, more\n", true}, {"Plans\nmine\n", false}, {"Plan\n", true}} {
		if _, err := Write(dir, id, c.md, time.Time{}); err != nil {
			t.Fatal(err)
		}
		_, _ = s.Scan()
		if s.Copy(other) != c.want {
			t.Errorf("the note %q: a copy %v, want %v", c.md, !c.want, c.want)
		}
	}
	if err := os.Remove(s.Path(id)); err != nil {
		t.Fatal(err)
	}
	if _, _ = s.Scan(); s.Copy(other) {
		t.Error("still a copy, the note gone")
	}
	// The copy was changed: the text kept again goes beside it.
	if _, err := Write(dir, other, "Plan\ntheirs, more\n", time.Time{}); err != nil {
		t.Fatal(err)
	}
	if again, err := WriteCopy(dir, id, []byte("Plan\ntheirs\n"), mod); err != nil || again == other {
		t.Errorf("kept over a copy changed: %q, %v", again, err)
	}
}

func TestWriteCopyLongName(t *testing.T) {
	// The other copy of a note whose name is as long as a file's can be is
	// kept as well, and so is a copy's.
	for _, letter := range []string{"a", "é", "e\u0301", "记", "한"} {
		dir := t.TempDir()
		id := strings.Repeat(letter, (255-len(Ext))/len(letter))
		if _, err := Write(dir, id, "mine", time.Time{}); err != nil {
			t.Fatalf("%q: %v", letter, err)
		}
		other, err := WriteCopy(dir, id, []byte("theirs"), time.Now())
		if err != nil {
			t.Errorf("%q: %v", letter, err)
			continue
		}
		if _, err := WriteCopy(dir, other, []byte("third"), time.Now()); err != nil {
			t.Errorf("%q, a copy's: %v", letter, err)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 3 {
			t.Errorf("%q: %d files", letter, len(entries))
		}
	}
}
