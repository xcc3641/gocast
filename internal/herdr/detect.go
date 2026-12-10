package herdr

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SessionName is herdr's named session Gocast's terminals run in: a
// server of its own, apart from the user's default session and any other
// (`herdr --session Gocast`), which the user can attach to as well.
const SessionName = "Gocast"

// MinVersion is the first version of herdr whose client protocol is
// ProtocolVersion: 0.9.0.
var MinVersion = [3]int{0, 9, 0}

// The environment that points Gocast at another herdr, as tests and an
// instance of Gocast run apart from the user's do: EnvBin, the herdr
// binary in place of the one found; EnvAvailable, "1" or "0", says
// whether herdr is offered, whatever is installed; EnvConfigHome, the
// XDG_CONFIG_HOME herdr's server is started with and found in, so that
// its sessions are apart from the user's.
const (
	EnvBin        = "GOCAST_HERDR_BIN"
	EnvAvailable  = "GOCAST_HERDR_AVAILABLE"
	EnvConfigHome = "GOCAST_HERDR_CONFIG_HOME"
)

// What Find, Available and Version ask the system, which tests replace.
var (
	sysStat     = os.Stat
	sysHome     = os.UserHomeDir
	sysGetenv   = os.Getenv
	sysLookPath = exec.LookPath
	sysVersion  = runVersion
)

// ErrNotInstalled is Find's error when there is no herdr.
var ErrNotInstalled = errors.New("herdr: not installed")

// searchDirs are where herdr's installers put it, besides the PATH,
// which an app started from the Finder has little of: Homebrew's, on
// Apple silicon and Intel, herdr's install script's (~/.local/bin),
// mise's shims, cargo's and Nix's.
var searchDirs = []string{
	"/opt/homebrew/bin",
	"/usr/local/bin",
	"~/.local/bin",
	"~/.local/share/mise/shims",
	"~/.cargo/bin",
	"~/.nix-profile/bin",
	"/run/current-system/sw/bin",
}

// Find is the path of the herdr binary: EnvBin's when set, else the
// first on the PATH or in searchDirs.
func Find() (string, error) {
	if bin := sysGetenv(EnvBin); bin != "" {
		if !isExecutable(bin) {
			return "", fmt.Errorf("%w: %s", ErrNotInstalled, bin)
		}
		return bin, nil
	}
	if bin, err := sysLookPath("herdr"); err == nil && filepath.IsAbs(bin) {
		return bin, nil
	}
	home, _ := sysHome()
	for _, dir := range searchDirs {
		if rest, ok := strings.CutPrefix(dir, "~/"); ok {
			if home == "" {
				continue
			}
			dir = filepath.Join(home, rest)
		}
		if bin := filepath.Join(dir, "herdr"); isExecutable(bin) {
			return bin, nil
		}
	}
	return "", ErrNotInstalled
}

func isExecutable(path string) bool {
	fi, err := sysStat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0
}

// Available reports whether the floating terminal can run in herdr: with
// herdr installed; as EnvAvailable says, when set. It doesn't run herdr:
// a version too old is found connecting (VersionError).
func Available() bool {
	switch sysGetenv(EnvAvailable) {
	case "1":
		return true
	case "0":
		return false
	}
	_, err := Find()
	return err == nil
}

// Version is the version of the herdr binary bin, as `herdr --version`
// says it ("0.9.5").
func Version(ctx context.Context, bin string) (string, error) {
	out, err := sysVersion(ctx, bin)
	if err != nil {
		return "", fmt.Errorf("herdr: %s --version: %w", bin, err)
	}
	f := strings.Fields(out)
	if len(f) < 2 || f[0] != "herdr" {
		return "", fmt.Errorf("herdr: %s --version said %q", bin, strings.TrimSpace(out))
	}
	return f[1], nil
}

func runVersion(ctx context.Context, bin string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "--version")
	cmd.Env = serverEnv(os.Environ(), "")
	out, err := cmd.Output()
	return string(out), err
}

// Supported reports whether herdr's version v ("0.9.5", "0.10.0-preview")
// is MinVersion or later. A newer protocol is found connecting.
func Supported(v string) bool {
	v, _, _ = strings.Cut(v, "-")
	parts := strings.SplitN(v, ".", 3)
	if len(parts) != 3 {
		return false
	}
	var n [3]int
	for i, p := range parts {
		x, err := strconv.Atoi(p)
		if err != nil {
			return false
		}
		n[i] = x
	}
	for i := range n {
		if n[i] != MinVersion[i] {
			return n[i] > MinVersion[i]
		}
	}
	return true
}

// configHome is the folder herdr keeps its configuration and sessions in,
// with the environment env (os.Environ's, or the server's): EnvConfigHome's
// when set, else XDG_CONFIG_HOME's, else ~/.config, as herdr finds it
// (src/config/io.rs config_dir), "herdr" in it.
func configHome(getenv func(string) string) (string, error) {
	if d := getenv(EnvConfigHome); d != "" {
		return filepath.Join(d, "herdr"), nil
	}
	if d := getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "herdr"), nil
	}
	home := getenv("HOME")
	if home == "" {
		h, err := sysHome()
		if err != nil {
			return "", err
		}
		home = h
	}
	return filepath.Join(home, ".config", "herdr"), nil
}

// serverEnv is env for herdr: without what would point it at another
// session or server (HERDR_SOCKET_PATH, HERDR_SESSION..., set in a herdr
// pane), or drive Gocast (MYGO_AUTOMATION); XDG_CONFIG_HOME set to
// configHome, when not "".
func serverEnv(env []string, configHome string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "HERDR_") || k == "MYGO_AUTOMATION" || k == EnvConfigHome ||
			configHome != "" && k == "XDG_CONFIG_HOME" {
			continue
		}
		out = append(out, kv)
	}
	if configHome != "" {
		out = append(out, "XDG_CONFIG_HOME="+configHome)
	}
	return out
}
