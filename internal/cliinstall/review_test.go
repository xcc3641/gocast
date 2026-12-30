package cliinstall

import (
	"path/filepath"
	"testing"

	"gocast/internal/cli"
)

// With a cask of before the command in the same folder as Install's link
// (Homebrew in /usr/local), Install ends well, and can be undone.
func TestReviewOldCaskSameFolder(t *testing.T) {
	root, i := mac(t)
	mkdir(t, filepath.Join(root, "usr/local/Caskroom/gocast"))
	if st := i.State(); st.Kind != None {
		t.Fatalf("before: %+v", st)
	}
	st, err := i.Install()
	if err != nil || st.Kind != Installed {
		t.Errorf("Install: %+v, %v", st, err)
	}
	if st, _ := i.Remove(); st.Kind != None || exists(filepath.Join(i.Dir, cli.Name)) {
		t.Errorf("Remove leaves the link: %+v", st)
	}
}
