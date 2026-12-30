package cli

import (
	"os"
	"path/filepath"
	"strings"

	"howett.net/plist"
)

// Bundle is the app bundle a command belongs to. It is read here rather
// than by MyGo: run through a link, the process has no main bundle.
type Bundle struct {
	Path, ID, Version string
}

// LinkIn is where the gocast command is in an app bundle.
func LinkIn(bundle string) string {
	return filepath.Join(bundle, "Contents", "Resources", "bin", Name)
}

// BundleOf is the bundle of the executable exe, its links resolved; false
// for one of go build's.
func BundleOf(exe string) (Bundle, bool) {
	i := strings.LastIndex(exe, ".app/Contents/MacOS/")
	if i < 0 {
		return Bundle{}, false
	}
	return ReadBundle(exe[:i+len(".app")])
}

// ReadBundle reads the app bundle at path; false when it isn't one.
func ReadBundle(path string) (Bundle, bool) {
	b := Bundle{Path: path}
	data, err := os.ReadFile(filepath.Join(b.Path, "Contents", "Info.plist"))
	if err != nil {
		return Bundle{}, false
	}
	var info struct {
		ID      string `plist:"CFBundleIdentifier"`
		Version string `plist:"CFBundleShortVersionString"`
	}
	if _, err := plist.Unmarshal(data, &info); err != nil || info.ID == "" {
		return Bundle{}, false
	}
	b.ID, b.Version = info.ID, info.Version
	return b, true
}
