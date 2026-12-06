package rex

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// AppPath is where Rex.app is installed.
const AppPath = "/Applications/Rex.app"

// BundleID is Rex.app's bundle identifier, by which the system finds it
// and its icon.
const BundleID = "com.superlogical.rex"

// The environment that points Gocast at another Rex server, as tests and
// an instance of Gocast run apart from the user's do: EnvSocket, the
// server's socket in place of the user's; EnvAvailable, "1" or "0", says
// whether Rex is offered, whatever the system and Rex.app say.
const (
	EnvSocket    = "GOCAST_REX_SOCK"
	EnvAvailable = "GOCAST_REX_AVAILABLE"
)

// What Available and SocketPath ask the system, which tests replace.
var (
	sysOSVersion = func() (string, error) { return syscall.Sysctl("kern.osproductversion") }
	sysStat      = os.Stat
	sysHome      = os.UserHomeDir
	sysGetenv    = os.Getenv
)

// Available reports whether the floating terminal can run in Rex: on
// macOS 15 or later, with Rex.app installed; as EnvAvailable says, when
// set.
func Available() bool {
	switch sysGetenv(EnvAvailable) {
	case "1":
		return true
	case "0":
		return false
	}
	v, err := sysOSVersion()
	if err != nil {
		return false
	}
	major, _, _ := strings.Cut(strings.TrimSpace(v), ".")
	if n, err := strconv.Atoi(major); err != nil || n < 15 {
		return false
	}
	fi, err := sysStat(AppPath)
	return err == nil && fi.IsDir()
}

// SocketPath is the Unix socket of the user's Rex server, where Rex.app
// starts it; EnvSocket's, when set.
func SocketPath() string {
	if sock := sysGetenv(EnvSocket); sock != "" {
		return sock
	}
	home, err := sysHome()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
}
