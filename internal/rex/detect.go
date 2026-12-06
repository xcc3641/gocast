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

// What Available asks the system, which tests replace.
var (
	sysOSVersion = func() (string, error) { return syscall.Sysctl("kern.osproductversion") }
	sysStat      = os.Stat
	sysHome      = os.UserHomeDir
)

// Available reports whether the floating terminal can run in Rex: on
// macOS 15 or later, with Rex.app installed.
func Available() bool {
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
// starts it.
func SocketPath() string {
	home, err := sysHome()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
}
