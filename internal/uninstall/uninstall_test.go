package uninstall

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The system's apps, Apple's (Safari in /Applications too, whose link
// points under /System) and Gocast are never offered for uninstalling;
// other apps are.
func TestProtected(t *testing.T) {
	const self, selfPath = "com.hugo.gocast", "/Applications/Gocast.app"
	cases := []struct {
		id, path string
		want     bool
	}{
		{"com.apple.calculator", "/System/Applications/Calculator.app", true},
		{"", "/System/Applications/Utilities/Some Tool.app", true},
		{"com.apple.finder", "/System/Library/CoreServices/Finder.app", true},
		{"com.apple.Safari", "/Applications/Safari.app", true},
		{"com.apple.dt.Xcode", "/Applications/Xcode.app", true},
		{"com.hugo.gocast", "/Applications/Gocast.app", true},
		{"com.hugo.gocast.dev", "/Users/me/Projects/gocast/build/Gocast Dev.app", true},
		{"some.debug.build", "/applications/gocast.app", true}, // its bundle, by path
		{"dev.zed.Zed", "/Applications/Zed.app", false},
		{"com.applesauce.Juice", "/Applications/Juice.app", false},
		{"com.hugo.gocastle", "/Applications/Gocastle.app", false},
		{"com.netease.163music", "/Applications/NeteaseMusic.app", false},
		{"dev.zed.Zed", "", true}, // nothing to remove
	}
	for _, c := range cases {
		if got := Protected(c.id, c.path, self, selfPath); got != c.want {
			t.Errorf("Protected(%q, %q) = %v, want %v", c.id, c.path, got, c.want)
		}
	}

	// A link to one of the system's apps, as /Applications/Safari.app is,
	// whatever its bundle ID.
	target := "/System/Applications/Calculator.app"
	if _, err := os.Stat(target); err != nil {
		t.Skip("no Calculator here")
	}
	link := filepath.Join(t.TempDir(), "Calc.app")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if !Protected("x.calc", link, self, selfPath) {
		t.Errorf("a link to %s: not protected", target)
	}
}

func TestBundleOf(t *testing.T) {
	for exe, want := range map[string]string{
		"/Applications/Gocast.app/Contents/MacOS/gocast": "/Applications/Gocast.app",
		"/tmp/build/gocast": "",
	} {
		if got := BundleOf(exe); got != want {
			t.Errorf("BundleOf(%q) = %q, want %q", exe, got, want)
		}
	}
}

// The mo found is the first candidate that runs and says it is Mole: not
// another mo (a Mustache tool), nor a file that is not executable; each
// path is asked once.
func TestDetect(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	mustache := write("mustache-mo", 0o755)
	plain := write("not-executable-mo", 0o644)
	mole := write("mole-mo", 0o755)
	versions := map[string]string{
		mustache: "Mo version 3.0.5\n",
		plain:    "\nMole version 1.62.0\n",
		mole:     "\nMole version 1.62.0\nmacOS: 27.2.1\n",
	}
	var asked []string
	version := func(p string) ([]byte, error) {
		asked = append(asked, p)
		v, ok := versions[p]
		if !ok {
			return nil, errors.New("not found")
		}
		return []byte(v), nil
	}
	got := Detect([]string{"", mustache, plain, mustache, filepath.Join(dir, "gone"), mole}, isExecutable, version)
	if got != mole {
		t.Errorf("Detect = %q, want %q", got, mole)
	}
	if want := []string{mustache, mole}; !slices.Equal(asked, want) {
		t.Errorf("asked %q, want %q", asked, want)
	}
	asked = nil
	if got := Detect([]string{mustache, plain}, isExecutable, version); got != "" {
		t.Errorf("no Mole: %q", got)
	}
}

// The login shell's answer to command -v mo is its last line that is a
// path, past what the profile prints; nothing for no mo.
func TestShellPath(t *testing.T) {
	cases := map[string]string{
		"/opt/homebrew/bin/mo\n": "/opt/homebrew/bin/mo",
		"Welcome back!\n\x1b]2;title\x07\n/Users/me/.local/bin/mo\n": "/Users/me/.local/bin/mo",
		"mo: aliased to mole\n": "",
		"":                      "",
	}
	for out, want := range cases {
		if got := ShellPath([]byte(out)); got != want {
			t.Errorf("ShellPath(%q) = %q, want %q", out, got, want)
		}
	}
}

// listFixture is the output of mo uninstall --list piped, as Mole 1.62
// prints it, with lines before the array as an update notice would be,
// and a line that does not parse.
const listFixture = `Checking for updates...
⚠ A new version of Mole is available: 1.63.0
[
  {"name": "Reeder", "bundle_id": "com.reederapp.5.macOS", "source": "App", "uninstall_name": "Reeder", "path": "/Applications/Reeder.app", "size": "26.6MB"},
  {"name": "网易云音乐", "bundle_id": "com.netease.163music", "source": "App", "uninstall_name": "网易云音乐", "path": "/Applications/NeteaseMusic.app", "size": "24.7MB"},
  {"name": "Tiny Image", "bundle_id": "com.kyleduo.app.TinyPNG4Mac", "source": "Homebrew", "uninstall_name": "tinypng4mac", "path": "/Applications/Tiny Image.app", "size": "4.1MB"},
  {"name": "Broken, "bundle_id": ...},
  {"name": "Foo", "bundle_id": "com.example.foo", "source": "App", "uninstall_name": "Foo", "path": "/Applications/Foo.app", "size": "1MB"},
  {"name": "Foo", "bundle_id": "com.example.foo2", "source": "App", "uninstall_name": "Foo", "path": "/Users/me/Applications/Foo.app", "size": "1MB"},
  {"name": "Say \"Hi\"", "bundle_id": "com.example.hi", "source": "App", "uninstall_name": "Say \"Hi\"", "path": "/Applications/Say Hi.app", "size": "1MB"},
  {"name": "-rf", "bundle_id": "com.example.dash", "source": "App", "uninstall_name": "-rf", "path": "/Applications/Dash Thing.app", "size": "1MB"},
  {"name": "Gemini 2", "bundle_id": "com.macpaw.site.Gemini2", "source": "Homebrew", "uninstall_name": "gemini", "path": "/Applications/Gemini 2.app", "size": "96.1MB"},
  {"name": "Gemini", "bundle_id": "com.google.gemini", "source": "App", "uninstall_name": "Gemini", "path": "/Applications/Gemini.app", "size": "200MB"}
]
`

// The list is read past what comes before it and past a line that does
// not parse, every app with its names and path, Chinese ones too.
func TestParseList(t *testing.T) {
	list := ParseList([]byte(listFixture))
	if len(list) != 9 {
		t.Fatalf("%d apps: %+v", len(list), list)
	}
	want := Entry{Name: "网易云音乐", BundleID: "com.netease.163music", UninstallName: "网易云音乐", Path: "/Applications/NeteaseMusic.app"}
	if list[1] != want {
		t.Errorf("NeteaseMusic: %+v", list[1])
	}
	if list[5].Name != `Say "Hi"` {
		t.Errorf("quotes: %q", list[5].Name)
	}
	if got := ParseList([]byte("mo: command failed\n")); len(got) != 0 {
		t.Errorf("no list: %+v", got)
	}
}

// The name given to mo uninstall is the one Mole takes for this app
// alone, found by its path: 网易云音乐 for NeteaseMusic.app; the app's
// name where Mole's uninstall_name (a Homebrew cask's) is no name it
// matches, which would pick every app it is part of; nothing for an app
// whose names an app before it in the list has, or which Mole does not
// list.
func TestArg(t *testing.T) {
	list := ParseList([]byte(listFixture))
	cases := []struct {
		path string
		want string
		ok   bool
	}{
		{"/Applications/NeteaseMusic.app", "网易云音乐", true},
		{"/applications/neteasemusic.app/", "网易云音乐", true},
		{"/Applications/Reeder.app", "Reeder", true},
		{"/Applications/Tiny Image.app", "Tiny Image", true},
		{"/Applications/Gemini 2.app", "Gemini 2", true},
		{"/Applications/Gemini.app", "Gemini", true},
		{"/Applications/Foo.app", "Foo", true},
		{"/Users/me/Applications/Foo.app", "", false}, // "Foo" is the other one's
		{"/Applications/Say Hi.app", `Say "Hi"`, true},
		{"/Applications/Dash Thing.app", "Dash Thing", true}, // not an option
		{"/Applications/Zed.app", "", false},
	}
	for _, c := range cases {
		got, ok := Arg(list, c.path)
		if got != c.want || ok != c.ok {
			t.Errorf("Arg(%q) = %q, %v; want %q, %v", c.path, got, ok, c.want, c.ok)
		}
	}
}

// The command runs mo, wherever it is, with uninstall and the name as one
// word, whatever it holds (spaces, quotes, Chinese, $ and backquotes),
// in zsh, bash and sh alike; --dry-run before the name when asked.
func TestCommand(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "my bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	mo := filepath.Join(dir, "mo")
	if err := os.WriteFile(mo, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '<%s>\\n' \"$a\"; done\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"Zed", "Visual Studio Code", "网易云音乐", `Say "Hi"`, "Rock 'n' Roll", "$HOME `id` !x *"}
	for _, shell := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(shell); err != nil {
			continue
		}
		for _, name := range names {
			for _, dry := range []bool{false, true} {
				line := Command(mo, name, dry)
				out, err := exec.Command(shell, "-c", line).Output()
				if err != nil {
					t.Fatalf("%s -c %s: %v", shell, line, err)
				}
				want := "<uninstall>\n"
				if dry {
					want += "<--dry-run>\n"
				}
				want += "<" + name + ">\n"
				if string(out) != want {
					t.Errorf("%s -c %s:\n%s\nwant\n%s", shell, line, out, want)
				}
			}
		}
	}
	if got := Command("/opt/homebrew/bin/mo", "Zed", false); got != "/opt/homebrew/bin/mo uninstall Zed" {
		t.Errorf("plain: %s", got)
	}
	if got := Command("/opt/homebrew/bin/mo", "网易云音乐", false); !strings.HasSuffix(got, " '网易云音乐'") {
		t.Errorf("Chinese: %s", got)
	}
}
