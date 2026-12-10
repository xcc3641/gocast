package herdr

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"
)

type fakeFileInfo struct {
	mode fs.FileMode
}

func (f fakeFileInfo) Name() string       { return "herdr" }
func (f fakeFileInfo) Size() int64        { return 0 }
func (f fakeFileInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeFileInfo) ModTime() time.Time { return time.Time{} }
func (f fakeFileInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeFileInfo) Sys() any           { return nil }

// useFakeSystem has Find see the files in files (executable or not), the
// PATH's herdr path (none when ""), and the environment env.
func useFakeSystem(t *testing.T, files map[string]bool, path string, env map[string]string) {
	t.Helper()
	s, h, g, l := sysStat, sysHome, sysGetenv, sysLookPath
	t.Cleanup(func() { sysStat, sysHome, sysGetenv, sysLookPath = s, h, g, l })
	sysStat = func(p string) (os.FileInfo, error) {
		x, ok := files[p]
		if !ok {
			return nil, os.ErrNotExist
		}
		if x {
			return fakeFileInfo{0o755}, nil
		}
		return fakeFileInfo{0o644}, nil
	}
	sysHome = func() (string, error) { return "/Users/u", nil }
	sysGetenv = func(k string) string { return env[k] }
	sysLookPath = func(string) (string, error) {
		if path == "" {
			return "", errors.New("not found")
		}
		return path, nil
	}
}

// herdr is found on the PATH, else where its installers put it (an app
// started from the Finder has little PATH), and offered when found; the
// environment overrides both.
func TestFind(t *testing.T) {
	for _, c := range []struct {
		files map[string]bool
		path  string
		want  string
	}{
		{map[string]bool{"/opt/homebrew/bin/herdr": true}, "/Users/u/bin/herdr", "/Users/u/bin/herdr"},
		{map[string]bool{"/opt/homebrew/bin/herdr": true, "/Users/u/.local/bin/herdr": true}, "", "/opt/homebrew/bin/herdr"},
		{map[string]bool{"/usr/local/bin/herdr": false, "/Users/u/.local/bin/herdr": true}, "", "/Users/u/.local/bin/herdr"},
		{map[string]bool{"/usr/local/bin/herdr": false}, "", ""},
	} {
		useFakeSystem(t, c.files, c.path, nil)
		got, err := Find()
		if got != c.want || (err == nil) != (c.want != "") || Available() != (c.want != "") {
			t.Errorf("%v, PATH %q: %q, %v", c.files, c.path, got, err)
		}
	}

	env := map[string]string{EnvBin: "/tmp/h/herdr"}
	useFakeSystem(t, map[string]bool{"/opt/homebrew/bin/herdr": true}, "", env)
	if _, err := Find(); !errors.Is(err, ErrNotInstalled) {
		t.Fatalf("missing override: %v", err)
	}
	env[EnvAvailable] = "1"
	if !Available() {
		t.Fatal("forced on: not available")
	}
	env[EnvAvailable] = "0"
	env[EnvBin] = ""
	if Available() {
		t.Fatal("forced off: available")
	}
}

// Versions from 0.9.0 on speak the client protocol this package does.
func TestSupported(t *testing.T) {
	for v, want := range map[string]bool{
		"0.9.0": true, "0.9.5": true, "0.10.0": true, "1.0.0-preview.3": true,
		"0.8.2": false, "0.6.10": false, "": false, "0.9": false, "x.y.z": false,
	} {
		if Supported(v) != want {
			t.Errorf("%q: %v", v, !want)
		}
	}
}

// The session's folder is where herdr looks for it: in EnvConfigHome's
// folder, else XDG_CONFIG_HOME's, else ~/.config, named after the session.
func TestDir(t *testing.T) {
	useFakeSystem(t, nil, "", nil)
	for _, c := range []struct {
		home, session string
		env           []string
		want          string
	}{
		{"", "", []string{"HOME=/Users/u"}, "/Users/u/.config/herdr/sessions/Gocast"},
		{"", "", []string{"HOME=/Users/u", "XDG_CONFIG_HOME=/x"}, "/x/herdr/sessions/Gocast"},
		{"/tmp/t", "", []string{"HOME=/Users/u", "XDG_CONFIG_HOME=/x"}, "/tmp/t/herdr/sessions/Gocast"},
		{"/tmp/t", "Gocast-dev", nil, "/tmp/t/herdr/sessions/Gocast-dev"},
	} {
		s := &Server{ConfigHome: c.home, Env: c.env, Session: c.session}
		if got := s.Dir(); got != c.want {
			t.Errorf("%q %q: %s", c.home, c.env, got)
		}
	}
}
