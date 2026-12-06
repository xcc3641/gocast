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
	defer func(v func() (string, error), s func(string) (os.FileInfo, error)) {
		sysOSVersion, sysStat = v, s
	}(sysOSVersion, sysStat)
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
