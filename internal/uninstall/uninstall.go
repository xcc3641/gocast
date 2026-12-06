// Package uninstall is what the search panel's Uninstall… needs without
// its UI (design.md 2.5c): which apps may be uninstalled, finding Mole
// (the mo command, github.com/tw93/Mole), reading the apps it knows
// (mo uninstall --list), the name it takes for an app, and the command
// that has it uninstall one in the floating terminal.
package uninstall

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gocast/internal/presets"
)

// Protected reports whether the app with the bundle ID id, at path, is
// one Gocast offers no Uninstall… for: the system's (anything under
// /System, by its path or where its link points, as /Applications/
// Safari.app does; and Apple's, which macOS protects), and Gocast itself
// (its identifier self, a dev build's too, or the bundle at selfPath).
func Protected(id, path, self, selfPath string) bool {
	if path == "" {
		return true
	}
	lower := strings.ToLower(id)
	if strings.HasPrefix(lower, "com.apple.") {
		return true
	}
	if self != "" && (lower == strings.ToLower(self) || strings.HasPrefix(lower, strings.ToLower(self)+".")) {
		return true
	}
	if underSystem(path) {
		return true
	}
	real, err := filepath.EvalSymlinks(path)
	if err == nil && underSystem(real) {
		return true
	}
	return selfPath != "" && (sameFile(path, selfPath) || err == nil && sameFile(real, selfPath))
}

func underSystem(path string) bool {
	return strings.HasPrefix(filepath.Clean(path)+"/", "/System/")
}

// sameFile reports whether two paths are one, as the case-insensitive
// file systems of macOS have them.
func sameFile(a, b string) bool {
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// BundleOf is the .app bundle the executable exe is in, or "".
func BundleOf(exe string) string {
	for dir := filepath.Clean(exe); dir != "/" && dir != "."; dir = filepath.Dir(dir) {
		if strings.HasSuffix(strings.ToLower(dir), ".app") {
			return dir
		}
	}
	return ""
}

// --- Finding Mole ---

// FixedPaths are where Mole is looked for besides the login shell's PATH:
// Homebrew's, on Apple silicon and on Intel.
var FixedPaths = []string{"/opt/homebrew/bin/mo", "/usr/local/bin/mo"}

// IsMole reports whether the output of mo --version is Mole's: another
// mo (a Mustache tool is one) says something else.
func IsMole(version []byte) bool {
	return bytes.Contains(version, []byte("Mole version"))
}

// ShellPath is the path of mo that `command -v mo`, run in the user's
// login shell, printed in out: the last line that is an absolute path,
// past what the shell's startup files may print; "" for none.
func ShellPath(out []byte) string {
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); strings.HasPrefix(l, "/") && !strings.ContainsAny(l, " \t") {
			return l
		}
	}
	return ""
}

// Detect is the first of candidates that is an executable file and Mole,
// as version (which runs a path with --version) says; "" for none. Each
// path is tried once.
func Detect(candidates []string, executable func(string) bool, version func(string) ([]byte, error)) string {
	var tried []string
	for _, c := range candidates {
		if c == "" || slices.Contains(tried, c) {
			continue
		}
		tried = append(tried, c)
		if !executable(c) {
			continue
		}
		if out, err := version(c); err == nil && IsMole(out) {
			return c
		}
	}
	return ""
}

// Find finds Mole on this Mac: on the PATH of the user's login shell
// (shell, run as presets are, so their profile applies), else at
// FixedPaths. It runs programs: call it off the main thread.
func Find(shell string) string {
	var candidates []string
	if shell != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, shell, "-lic", "command -v mo")
		cmd.WaitDelay = time.Second // a program the profile started may keep the output open
		out, _ := cmd.Output()
		cancel()
		candidates = append(candidates, ShellPath(out))
	}
	candidates = append(candidates, FixedPaths...)
	return Detect(candidates, isExecutable, func(path string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, path, "--version")
		cmd.WaitDelay = time.Second
		return cmd.CombinedOutput()
	})
}

func isExecutable(path string) bool {
	fi, err := os.Stat(path)
	return err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0
}

// --- Mole's list ---

// Entry is an app of mo uninstall --list.
type Entry struct {
	Name          string `json:"name"`
	BundleID      string `json:"bundle_id"`
	UninstallName string `json:"uninstall_name"`
	Path          string `json:"path"`
}

// ParseList reads the output of mo uninstall --list, piped: a JSON array
// with an app on each line. What is not an app's line (a notice before
// the array, its brackets) is left out, and a line that does not parse
// too, so one odd name does not lose the others.
func ParseList(out []byte) []Entry {
	var list []Entry
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		line = strings.TrimPrefix(line, "[")
		line = strings.TrimSuffix(strings.TrimSuffix(line, "]"), ",")
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") || !strings.HasSuffix(line, "}") {
			continue
		}
		var e Entry
		if json.Unmarshal([]byte(line), &e) == nil && e.Path != "" {
			list = append(list, e)
		}
	}
	return list
}

// List runs mo uninstall --list, which only reads, and parses what it
// prints. It runs without Homebrew on the PATH: the list comes in a few
// seconds, not twenty, with the apps' names for uninstall_name, which is
// what mo uninstall matches. Call it off the main thread.
func List(mo string) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, mo, "uninstall", "--list")
	env := []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	for _, k := range []string{"HOME", "USER", "LOGNAME", "TMPDIR", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	cmd.Env = env
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if list := ParseList(out); len(list) > 0 {
		return list, nil
	}
	return nil, err
}

// Arg is the name to give mo uninstall for the app at path, of Mole's
// list: its uninstall_name, else its name, else its bundle's file name,
// the first that mo uninstall takes for this app and no other. It takes
// a name that is an app's name or file name exactly, the first such app
// of its list (which is in the order of --list); and a name matching
// none exactly, every app it is part of, which Gocast never gives it.
// false: Mole does not list the app, or has no name for it alone.
func Arg(list []Entry, path string) (string, bool) {
	at := slices.IndexFunc(list, func(e Entry) bool { return sameFile(e.Path, path) })
	if at < 0 {
		return "", false
	}
	e := list[at]
	for _, name := range []string{e.UninstallName, e.Name, bundleName(e.Path)} {
		name = strings.TrimSpace(name)
		if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "\x00\n\r\\") {
			continue // empty, an option to mo, or what fish would unquote (\\)
		}
		if first := exactMatch(list, name); first == at {
			return name, true
		}
	}
	return "", false
}

// exactMatch is the index of the app mo uninstall takes for name, which
// it matches exactly: the first of the list with that name or file name,
// either case; -1 for none.
func exactMatch(list []Entry, name string) int {
	low := strings.ToLower(name)
	return slices.IndexFunc(list, func(e Entry) bool {
		return strings.ToLower(e.Name) == low || strings.ToLower(bundleName(e.Path)) == low
	})
}

// bundleName is the file name of the bundle at path without .app.
func bundleName(path string) string {
	b := filepath.Base(path)
	if ext := filepath.Ext(b); strings.EqualFold(ext, ".app") {
		b = b[:len(b)-len(ext)]
	}
	return b
}

// Command is the command line that has Mole (at mo) uninstall the app it
// takes for arg, quoted for the user's shell; with dryRun, it only shows
// what it would do (mo uninstall --dry-run).
func Command(mo, arg string, dryRun bool) string {
	parts := []string{presets.Quote(mo), "uninstall"}
	if dryRun {
		parts = append(parts, "--dry-run")
	}
	return strings.Join(append(parts, presets.Quote(arg)), " ")
}
