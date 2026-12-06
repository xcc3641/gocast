package rex

import (
	"errors"
	"os"
	"testing"
)

type fakeFileInfo struct {
	os.FileInfo
	dir bool
}

func (f fakeFileInfo) IsDir() bool { return f.dir }

// Rex is offered from macOS 15 on, with Rex.app installed, and not
// otherwise.
func TestAvailable(t *testing.T) {
	defer func(v func() (string, error), s func(string) (os.FileInfo, error), g func(string) string) {
		sysOSVersion, sysStat, sysGetenv = v, s, g
	}(sysOSVersion, sysStat, sysGetenv)
	sysGetenv = func(string) string { return "" }
	for _, c := range []struct {
		version   string
		installed bool
		want      bool
	}{
		{"14.7.1", true, false},
		{"15.0", true, true},
		{"26.1", true, true},
		{"15.2", false, false},
		{"", true, false},
	} {
		sysOSVersion = func() (string, error) { return c.version + "\n", nil }
		sysStat = func(path string) (os.FileInfo, error) {
			if path != AppPath || !c.installed {
				return nil, os.ErrNotExist
			}
			return fakeFileInfo{dir: true}, nil
		}
		if got := Available(); got != c.want {
			t.Errorf("macOS %q, installed %v: %v", c.version, c.installed, got)
		}
	}
	sysOSVersion = func() (string, error) { return "", errors.New("no sysctl") }
	if Available() {
		t.Error("no version: available")
	}
}

// The environment overrides what Available finds, both ways, and points
// SocketPath at another server: an instance of Gocast run apart never
// reaches the user's.
func TestEnvironment(t *testing.T) {
	defer func(v func() (string, error), s func(string) (os.FileInfo, error), g func(string) string, h func() (string, error)) {
		sysOSVersion, sysStat, sysGetenv, sysHome = v, s, g, h
	}(sysOSVersion, sysStat, sysGetenv, sysHome)
	env := map[string]string{}
	sysGetenv = func(k string) string { return env[k] }
	sysHome = func() (string, error) { return "/Users/u", nil }
	sysOSVersion = func() (string, error) { return "14.0", nil }
	sysStat = func(string) (os.FileInfo, error) { return nil, os.ErrNotExist }

	if Available() {
		t.Fatal("macOS 14 without Rex: available")
	}
	if got := SocketPath(); got != "/Users/u/Library/Application Support/rex/server.sock" {
		t.Fatalf("socket %s", got)
	}
	env[EnvAvailable], env[EnvSocket] = "1", "/tmp/x/s.sock"
	if !Available() || SocketPath() != "/tmp/x/s.sock" {
		t.Fatalf("forced: available %v, socket %s", Available(), SocketPath())
	}
	sysOSVersion = func() (string, error) { return "26.0", nil }
	sysStat = func(string) (os.FileInfo, error) { return fakeFileInfo{dir: true}, nil }
	env[EnvAvailable] = "0"
	if Available() {
		t.Fatal("forced off: available")
	}
}
