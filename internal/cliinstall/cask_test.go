package cliinstall

import (
	"path/filepath"
	"testing"

	"gocast/internal/cli"
)

// With a cask of before the command in the same folder as Install's link
// (Homebrew in /usr/local), Install ends well; the link looks like
// Homebrew's from then on.
func TestOldCaskSameFolder(t *testing.T) {
	root, i := mac(t)
	mkdir(t, filepath.Join(root, "usr/local/Caskroom/gocast"))
	if st := i.State(); st.Kind != None {
		t.Fatalf("before: %+v", st)
	}
	st, err := i.Install()
	if err != nil || st.Kind != Homebrew || !exists(filepath.Join(i.Dir, cli.Name)) {
		t.Errorf("Install: %+v, %v", st, err)
	}
}
