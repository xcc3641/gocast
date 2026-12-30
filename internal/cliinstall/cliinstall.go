// Package cliinstall puts the gocast command (package cli) on the PATH,
// for Settings (copy.md 26.5): a link in /usr/local/bin to the one in the
// app bundle. The folder is root's on most Macs, so macOS asks for an
// administrator then. It never replaces or removes anything but a link to
// a Gocast.
package cliinstall

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"gocast/internal/cli"
)

// Kind is what a Mac has for the gocast command.
type Kind int

const (
	None      Kind = iota // no command, or a link to a Gocast that isn't this one: Install puts it right
	Installed             // linked to this Gocast by Install
	Homebrew              // linked by Homebrew, which removes it too
	Other                 // another command of the name, at State.Path
)

// State is the gocast command on this Mac.
type State struct {
	Kind Kind
	Path string // of the command found, "" for None
}

// Installer installs the command of one Gocast.
type Installer struct {
	// Bundle is the Gocast.app the command is linked to, "" for a build
	// without one, which can't be.
	Bundle string
	// Dir is the folder the link goes in, on everybody's PATH.
	Dir string
	// Brews are the folders Homebrew is in.
	Brews []string
	// Admin runs a shell script as root, once an administrator allows it;
	// errCanceled when the user doesn't.
	Admin func(script string) error
}

// New is the installer for the Gocast at bundle.
func New(bundle string) *Installer {
	return &Installer{
		Bundle: bundle,
		Dir:    "/usr/local/bin",
		Brews:  []string{"/opt/homebrew", "/usr/local"},
		Admin:  asAdmin,
	}
}

var errCanceled = errors.New("cliinstall: canceled")

func (i *Installer) link() string { return filepath.Join(i.Dir, cli.Name) }

// State looks for the command.
func (i *Installer) State() State {
	link := i.link()
	found := i.look(link)
	if found == Other || found == Installed && !i.brewed(link) {
		return State{found, link}
	}
	for _, brew := range i.Brews {
		p := filepath.Join(brew, "bin", cli.Name)
		switch kind := i.look(p); {
		case kind == Other:
			return State{Other, p}
		case kind == Installed, kind == None && exists(p) && i.brewed(p):
			return State{Homebrew, p}
		}
	}
	return State{}
}

// brewed reports whether Homebrew made the link at p: a link in the
// folder of a Homebrew that has Gocast's cask. The link itself is the
// same as Install's.
func (i *Installer) brewed(p string) bool {
	for _, brew := range i.Brews {
		if filepath.Join(brew, "bin", cli.Name) == p && exists(filepath.Join(brew, "Caskroom", cli.Name)) {
			return true
		}
	}
	return false
}

// look tells what is at p: Installed for a link to this Gocast, None for
// nothing or a link to another Gocast, else Other.
func (i *Installer) look(p string) Kind {
	fi, err := os.Lstat(p)
	if err != nil {
		return None
	}
	if fi.Mode()&fs.ModeSymlink == 0 {
		return Other
	}
	to, err := os.Readlink(p)
	if err != nil {
		return Other
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(filepath.Dir(p), to)
	}
	const in = ".app/Contents/Resources/bin/" + cli.Name
	if !strings.HasSuffix(to, in) {
		return Other
	}
	bundle := strings.TrimSuffix(to, in) + ".app"
	if i.Bundle != "" && sameFile(bundle, i.Bundle) {
		return Installed
	}
	// A Gocast moved or deleted since has only its name left to go by.
	if b, ok := cli.ReadBundle(bundle); ok && !strings.HasPrefix(b.ID, "com.hugo.gocast") ||
		!ok && filepath.Base(bundle) != "Gocast.app" {
		return Other
	}
	return None
}

// Install links the command to this Gocast, asking for an administrator
// when it must, and returns the state it leaves. The user canceling is no
// error, nor is another command there, which stays: the state says so. It
// waits for the user, so not on the main thread.
func (i *Installer) Install() (State, error) {
	st := i.State()
	if st.Kind != None {
		return st, nil
	}
	to, err := i.target()
	if err != nil {
		return st, err
	}
	link := i.link()
	old, _ := os.Readlink(link) // of another Gocast, or ""
	err = os.MkdirAll(i.Dir, 0o755)
	if err == nil && old != "" {
		err = os.Remove(link)
	}
	if err == nil {
		err = os.Symlink(to, link)
	}
	if errors.Is(err, fs.ErrPermission) {
		err = i.Admin(installScript(i.Dir, link, to, old))
	}
	return i.after(err, Installed)
}

// Remove removes the link Install made, as Install does.
func (i *Installer) Remove() (State, error) {
	st := i.State()
	if st.Kind != Installed {
		return st, nil
	}
	old, err := os.Readlink(st.Path)
	if err == nil {
		err = os.Remove(st.Path)
	}
	if errors.Is(err, fs.ErrPermission) {
		err = i.Admin(removeScript(st.Path, old))
	}
	return i.after(err, None)
}

// after is what an Install or a Remove that ended with err returns. What
// is there now counts, not err: someone else may have changed it.
func (i *Installer) after(err error, want Kind) (State, error) {
	st := i.State()
	switch {
	case errors.Is(err, errCanceled), st.Kind == want, st.Kind == Other,
		// In the folder of a Homebrew that has the cask, it looks like its.
		want == Installed && st.Kind == Homebrew:
		return st, nil
	case want == None && st.Kind == Homebrew: // Homebrew's is left
		return st, nil
	case err == nil:
		err = errors.New("cliinstall: the link is not as it was left")
	}
	return st, err
}

// target is what the link leads to: the command in the bundle, which must
// be where the app stays, not on a disk image or in the folder macOS runs
// a quarantined app from.
func (i *Installer) target() (string, error) {
	if i.Bundle == "" || strings.HasPrefix(i.Bundle, "/Volumes/") || strings.Contains(i.Bundle, "/AppTranslocation/") {
		return "", fmt.Errorf("cliinstall: Gocast isn't in a folder it stays in: %q", i.Bundle)
	}
	to := cli.LinkIn(i.Bundle)
	if _, err := os.Stat(to); err != nil {
		return "", err
	}
	return to, nil
}

// installScript is what Install does, for root. The user took a while to
// allow it: it goes on only when link is still the link to old, or still
// not there when old is "".
func installScript(dir, link, to, old string) string {
	return "set -e; umask 022; /bin/mkdir -p " + quote(dir) + "\n" +
		checkScript(link, old) + "\n" +
		"/bin/ln -s " + quote(to) + " " + quote(link)
}

// removeScript is what Remove does, for root.
func removeScript(link, old string) string {
	return "set -e\n" + checkScript(link, old)
}

// checkScript removes the link to old, and fails when anything else is
// there.
func checkScript(link, old string) string {
	l := quote(link)
	return "if [ -L " + l + ` ] && [ "$(/usr/bin/readlink ` + l + `)" = ` + quote(old) + " ]; then /bin/rm " + l +
		"; elif [ -L " + l + " ] || [ -e " + l + " ]; then exit 3; fi"
}

// quote quotes s for sh.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// asAdmin has macOS ask for an administrator, and runs the script. The
// script is an argument, not a part of the AppleScript, which would need
// quotes of its own.
func asAdmin(script string) error {
	out, err := exec.Command("/usr/bin/osascript",
		"-e", "on run argv",
		"-e", "do shell script (item 1 of argv) with administrator privileges",
		"-e", "end run",
		script).CombinedOutput()
	return adminError(string(out), err)
}

// adminError is the error of osascript, which ended with err and said
// out: "... User canceled. (-128)", in the user's language, for a cancel.
func adminError(out string, err error) error {
	switch out = strings.TrimSpace(out); {
	case err == nil:
		return nil
	case strings.HasSuffix(out, "(-128)"):
		return errCanceled
	}
	return fmt.Errorf("cliinstall: osascript: %w: %s", err, out)
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

func sameFile(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	fa, erra := os.Stat(a)
	fb, errb := os.Stat(b)
	return erra == nil && errb == nil && os.SameFile(fa, fb)
}
