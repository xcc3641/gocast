package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gocast/locales"
)

// The arguments mean what copy.md 26 says: text may start with a dash,
// "--" ends the options, and a word too many is an error, never text.
func TestParse(t *testing.T) {
	en := locales.In("en")
	for _, c := range []struct {
		args string // separated by |
		want command
		err  string
	}{
		{args: "", want: command{help: true}},
		{args: "help", want: command{help: true}},
		{args: "note|help", want: command{help: true, name: "note", req: Request{Op: OpAdd}}},
		{args: "note|Buy milk|--help", want: command{help: true}},
		{args: "--version", want: command{version: true}},
		{args: "note", want: command{name: "note", input: true, req: Request{Op: OpAdd}}},
		{args: "note|Buy milk", want: command{name: "note", req: Request{Op: OpAdd, Text: "Buy milk"}}},
		{args: "note|- milk", want: command{name: "note", req: Request{Op: OpAdd, Text: "- milk"}}},
		{args: "note|--|--json", want: command{name: "note", req: Request{Op: OpAdd, Text: "--json"}}},
		{args: "note|--|list", want: command{name: "note", req: Request{Op: OpAdd, Text: "list"}}},
		{args: "note|new|list", want: command{name: "note new", req: Request{Op: OpAdd, Text: "list"}}},
		{args: "note|Buy|milk", err: en.CliExtra("note", "milk")},
		{args: "note|lst|--jsn", err: en.CliUnknownOption("--jsn")},
		{args: "note|Buy milk|--json", err: en.CliExtra("note", "--json")},
		{args: "note|append|Groceries|- eggs", want: command{name: "note append", req: Request{Op: OpAppend, Note: "Groceries", Text: "- eggs"}}},
		{args: "note|append|Groceries", want: command{name: "note append", input: true, req: Request{Op: OpAppend, Note: "Groceries"}}},
		{args: "note|append|Groceries|a|b", err: en.CliExtra("note append", "b")},
		{args: "note|append", err: en.CliNoNote()},
		{args: "note|show| ", err: en.CliNoNote()},
		{args: "note|list|--json", want: command{name: "note list", json: true, req: Request{Op: OpList}}},
		{args: "note|list|of things", err: en.CliListExtra()},
		{args: "note|search|two|words", want: command{name: "note search", req: Request{Op: OpSearch, Query: "two words"}}},
		{args: "note|search", err: en.CliNoQuery()},
		{args: "awake", want: command{name: "awake", req: Request{Op: OpAwake}}},
		{args: "awake|1h30m", want: command{name: "awake", req: Request{Op: OpAwake, Minutes: 90}}},
		{args: "awake|2|hours", want: command{name: "awake", req: Request{Op: OpAwake, Minutes: 120}}},
		{args: "awake|100h", err: en.CliBadDuration("100h")},
		{args: "awake|stop|now", err: en.CliExtra("awake stop", "now")},
		{args: "awake|status|--json", want: command{name: "awake status", json: true, req: Request{Op: OpAwakeStatus}}},
		{args: "clipboard", err: en.CliUnknownCommand("clipboard")},
	} {
		var args []string
		if c.args != "" {
			args = strings.Split(c.args, "|")
		}
		got, f := parse(args)
		if c.err != "" {
			if f == nil || f.say(en) != c.err || f.status != statusUsage {
				t.Errorf("%q: %+v, %v, want the error %q", c.args, got, f, c.err)
			}
			continue
		}
		if f != nil || got != c.want {
			t.Errorf("%q: %+v, %v, want %+v", c.args, got, f, c.want)
		}
	}
}

// Text from a pipe is a note without the newline that ends it, and what
// can't be a note never reaches Gocast.
func TestPipedText(t *testing.T) {
	en := locales.In("en")
	path := filepath.Join(shortDir(t), SocketName)
	var got []string
	serve(t, path, func(r Request) Reply {
		got = append(got, r.Text)
		return Reply{Note: &Note{ID: "1", Title: "x"}}
	})
	for _, c := range []struct{ in, sent, err string }{
		{in: "a\nb\n\n", sent: "a\nb\n"},
		{in: "a\r\n", sent: "a"},
		{in: " \n\n", err: en.CliNoText()},
		{in: "PNG\xff\xfe", err: en.CliNotText()},
		{in: "a\x00b", err: en.CliNotText()},
		{in: strings.Repeat("a", MaxText+1), err: en.CliTooLong()},
	} {
		got = nil
		var out, errs bytes.Buffer
		cmd := &Command{Args: []string{"note"}, Stdin: file(t, c.in), Stdout: &out, Stderr: &errs, Locale: "en", Gocast: &Gocast{Path: path}}
		code := cmd.Run()
		if c.err != "" {
			if code == 0 || errs.String() != "gocast: "+c.err+"\n" || out.Len() > 0 || got != nil {
				t.Errorf("%.20q: exit %d, %q, %d requests, want the error %q", c.in, code, errs.String(), len(got), c.err)
			}
			continue
		}
		if code != 0 || len(got) != 1 || got[0] != c.sent {
			t.Errorf("%.20q: exit %d, %q, Gocast got %q, want %q", c.in, code, errs.String(), got, c.sent)
		}
	}
}

// Only a link named gocast is the command: not the app's executable, nor
// a development build of that name.
func TestInvokedAs(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "Gocast.app", "Contents", "MacOS", "Gocast")
	in := LinkIn(filepath.Join(dir, "Gocast.app"))
	dev := filepath.Join(dir, "dev", "gocast")
	other := filepath.Join(dir, "other")
	installed := filepath.Join(dir, "gocast")
	chain := filepath.Join(dir, "gc")
	for _, p := range []string{exe, in, dev} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{exe, dev} {
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for link, to := range map[string]string{in: "../../MacOS/Gocast", installed: in, other: exe, chain: "gocast"} {
		if err := os.Symlink(to, link); err != nil {
			t.Fatal(err)
		}
	}
	for p, want := range map[string]string{in: exe, installed: exe, chain: exe, exe: "", dev: "", other: ""} {
		if got, ok := invokedAs(p); got != want || ok != (want != "") {
			t.Errorf("%s: %q, %v, want %q", p, got, ok, want)
		}
	}
}

// Without a Gocast to say its language, the command speaks the one Gocast
// would show.
func TestLocaleOf(t *testing.T) {
	supported := []string{"en", "zh-Hans"}
	for _, c := range []struct {
		env       string
		own, user []string
		want      string
	}{
		{user: []string{"zh-Hans-CN", "en-US"}, want: "zh-Hans"},
		{user: []string{"fr-FR", "zh-Hans-CN"}, want: "zh-Hans"},
		{own: []string{"en"}, user: []string{"zh-Hans-CN"}, want: "en"},
		{env: "zh-Hans", own: []string{"en"}, user: []string{"en-US"}, want: "zh-Hans"},
		{user: []string{"fr-FR"}, want: "en"},
		{want: "en"},
	} {
		if got := localeOf(c.env, c.own, c.user, supported); got != c.want {
			t.Errorf("%+v: %s", c, got)
		}
	}
}

// file is a file that holds s, open to be read.
func file(t *testing.T, s string) *os.File {
	t.Helper()
	p := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// shortDir is a folder of the test's own with a path short enough for a
// socket, which t.TempDir's may not be.
func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "gocast-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

// begun is a Handler that begins at once.
func begun(handle func(Request) Reply) Handler {
	return func(req Request, begin func() bool) Reply {
		if !begin() {
			return Reply{}
		}
		return handle(req)
	}
}

func serve(t *testing.T, path string, handle func(Request) Reply) *Server {
	t.Helper()
	s, err := Serve(path, "2.0.0", begun(handle))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(false) })
	return s
}
