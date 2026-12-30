package cliinstall

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"gocast/internal/cli"
)

// mac is a folder that stands in for a Mac's disk, and the installer of
// the Gocast in its Applications. Asking for an administrator fails the
// test unless the test sets Admin.
func mac(t *testing.T) (root string, i *Installer) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "it's a Mac") // to be quoted
	brews := []string{filepath.Join(root, "opt/homebrew"), filepath.Join(root, "usr/local")}
	mkdir(t, brews[1])
	return root, &Installer{
		Bundle: bundle(t, filepath.Join(root, "Applications/Gocast.app"), "com.hugo.gocast"),
		Dir:    filepath.Join(brews[1], "bin"),
		Brews:  brews,
		Admin:  func(string) error { t.Error("asked for an administrator"); return errCanceled },
	}
}

// bundle makes an app bundle with a gocast command.
func bundle(t *testing.T, path, id string) string {
	t.Helper()
	write(t, filepath.Join(path, "Contents/Info.plist"), `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>`+id+`</string></dict></plist>`)
	write(t, filepath.Join(path, "Contents/MacOS/Gocast"), "")
	symlink(t, "../../MacOS/Gocast", cli.LinkIn(path))
	return path
}

func mkdir(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, p, s string) {
	t.Helper()
	mkdir(t, filepath.Dir(p))
	if err := os.WriteFile(p, []byte(s), 0o755); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, to, p string) {
	t.Helper()
	mkdir(t, filepath.Dir(p))
	if err := os.Symlink(to, p); err != nil {
		t.Fatal(err)
	}
}

// The command found is told apart: this Gocast's link, Homebrew's, one of
// a Gocast no longer there, which Install replaces, and what isn't ours,
// which both Install and Remove leave alone.
func TestStates(t *testing.T) {
	for name, c := range map[string]struct {
		set       func(t *testing.T, root string, i *Installer)
		want      Kind
		path      string // of what is found
		installed Kind   // after Install
	}{
		"nothing": {
			set:       func(*testing.T, string, *Installer) {},
			installed: Installed,
		},
		"this Gocast's": {
			set:  func(t *testing.T, _ string, i *Installer) { symlink(t, cli.LinkIn(i.Bundle), i.link()) },
			want: Installed, path: "usr/local/bin/gocast", installed: Installed,
		},
		"a Gocast deleted": {
			set: func(t *testing.T, root string, i *Installer) {
				symlink(t, cli.LinkIn(filepath.Join(root, "Users/a/Applications/Gocast.app")), i.link())
			},
			installed: Installed,
		},
		"a Gocast elsewhere": {
			set: func(t *testing.T, root string, i *Installer) {
				symlink(t, cli.LinkIn(bundle(t, filepath.Join(root, "dev/Gocast.app"), "com.hugo.gocast-dev")), i.link())
			},
			installed: Installed,
		},
		"Homebrew's": {
			set: func(t *testing.T, root string, i *Installer) {
				symlink(t, cli.LinkIn(i.Bundle), filepath.Join(root, "opt/homebrew/bin/gocast"))
			},
			want: Homebrew, path: "opt/homebrew/bin/gocast", installed: Homebrew,
		},
		"Homebrew's, in the same folder": {
			set: func(t *testing.T, root string, i *Installer) {
				mkdir(t, filepath.Join(root, "usr/local/Caskroom/gocast"))
				symlink(t, cli.LinkIn(i.Bundle), i.link())
			},
			want: Homebrew, path: "usr/local/bin/gocast", installed: Homebrew,
		},
		"a cask without the command": {
			set: func(t *testing.T, root string, i *Installer) {
				mkdir(t, filepath.Join(root, "opt/homebrew/Caskroom/gocast"))
			},
			installed: Installed,
		},
		"another program": {
			set:  func(t *testing.T, _ string, i *Installer) { write(t, i.link(), "theirs") },
			want: Other, path: "usr/local/bin/gocast", installed: Other,
		},
		"another program, of Homebrew": {
			set: func(t *testing.T, root string, i *Installer) {
				symlink(t, "../Cellar/gocast/1.0/bin/gocast", filepath.Join(root, "opt/homebrew/bin/gocast"))
			},
			want: Other, path: "opt/homebrew/bin/gocast", installed: Other,
		},
		"another app": {
			set: func(t *testing.T, root string, i *Installer) {
				symlink(t, cli.LinkIn(bundle(t, filepath.Join(root, "Applications/GoCast TV.app"), "tv.gocast")), i.link())
			},
			want: Other, path: "usr/local/bin/gocast", installed: Other,
		},
	} {
		t.Run(name, func(t *testing.T) {
			root, i := mac(t)
			c.set(t, root, i)
			want := State{Kind: c.want}
			if c.path != "" {
				want.Path = filepath.Join(root, c.path)
			}
			if got := i.State(); got != want {
				t.Fatalf("found %+v, want %+v", got, want)
			}
			before, _ := os.Readlink(want.Path)
			if got, err := i.Install(); err != nil || got.Kind != c.installed {
				t.Fatalf("Install: %+v, %v, want %v", got, err, c.installed)
			}
			got, err := i.Remove()
			if err != nil {
				t.Fatalf("Remove: %v", err)
			}
			if c.installed == Installed {
				if got.Kind != None || exists(i.link()) {
					t.Errorf("left after Remove: %+v", got)
				}
				return
			}
			if after, _ := os.Readlink(want.Path); got != want || after != before {
				t.Errorf("not left alone: %+v, a link to %q, not %q", got, after, before)
			}
		})
	}
}

// In a folder of root's, Install and Remove go through an administrator,
// and check again as root: what came there meanwhile stays. The user
// canceling is no error and changes nothing.
func TestAdmin(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can write anywhere")
	}
	root, i := mac(t)
	symlink(t, cli.LinkIn(filepath.Join(root, "old/Gocast.app")), i.link()) // replaced
	lock := func(mode os.FileMode) {
		if err := os.Chmod(i.Dir, mode); err != nil {
			t.Fatal(err)
		}
	}
	lock(0o555)
	t.Cleanup(func() { lock(0o755) })
	asked := 0
	meanwhile := func() {}
	i.Admin = func(script string) error {
		asked++
		lock(0o755)
		defer lock(0o555)
		meanwhile()
		return exec.Command("/bin/sh", "-c", script).Run()
	}
	run := i.Admin
	canceled := func(string) error { return errCanceled }

	i.Admin = canceled
	if st, err := i.Install(); err != nil || st.Kind != None {
		t.Errorf("Install canceled: %+v, %v", st, err)
	}
	i.Admin = run
	if st, err := i.Install(); err != nil || st.Kind != Installed || asked != 1 {
		t.Fatalf("Install: %+v, %v, asked %d times", st, err, asked)
	}
	i.Admin = canceled
	if st, err := i.Remove(); err != nil || st.Kind != Installed {
		t.Errorf("Remove canceled: %+v, %v", st, err)
	}
	i.Admin = func(string) error { return errors.New("no") }
	if st, err := i.Remove(); err == nil || st.Kind != Installed {
		t.Errorf("Remove failed: %+v, %v", st, err)
	}
	i.Admin = run
	if st, err := i.Remove(); err != nil || st.Kind != None || asked != 2 {
		t.Fatalf("Remove: %+v, %v, asked %d times", st, err, asked)
	}

	meanwhile = func() { write(t, i.link(), "theirs") }
	if st, err := i.Install(); err != nil || st.Kind != Other {
		t.Errorf("Install over another: %+v, %v", st, err)
	}
	if b, _ := os.ReadFile(i.link()); string(b) != "theirs" {
		t.Errorf("replaced by root: %q", b)
	}
}

// A Gocast on a disk image, translocated by macOS, or without the command
// is never linked to: the link would soon lead nowhere.
func TestInstallRefuses(t *testing.T) {
	root, i := mac(t)
	noCommand := filepath.Join(root, "Gocast.app")
	mkdir(t, noCommand)
	for _, b := range []string{
		"", "/Volumes/Gocast/Gocast.app", noCommand,
		bundle(t, filepath.Join(root, "AppTranslocation/1/d/Gocast.app"), "com.hugo.gocast"),
	} {
		i.Bundle = b
		if st, err := i.Install(); err == nil || st.Kind != None || exists(i.link()) {
			t.Errorf("%q: %+v, %v", b, st, err)
		}
	}
}

// Canceling the administrator prompt is told from failing by its number,
// as the words are in the user's language.
func TestAdminError(t *testing.T) {
	failed := errors.New("exit status 1")
	for out, canceled := range map[string]bool{
		"70:128: execution error: 用户已取消。 (-128)\n":                true,
		"70:128: execution error: exit 3 on “/a (-128)/b”. (3)\n": false,
	} {
		if err := adminError(out, failed); err == nil || errors.Is(err, errCanceled) != canceled {
			t.Errorf("%q: %v", out, err)
		}
	}
	if err := adminError("", nil); err != nil {
		t.Error(err)
	}
}
