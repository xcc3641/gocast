package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// SocketName is the socket Gocast listens on, in its data folder.
const SocketName = "command.sock"

// maxSocketPath is under the 104 bytes of a Unix socket's path on macOS.
const maxSocketPath = 100

// sharedTmp is where the folder of the sockets with a long path is. Not
// os.TempDir: a script's TMPDIR may not be Gocast's.
const sharedTmp = "/tmp"

// errForeign: the socket, its folder or the process at its other end is
// another user's.
var errForeign = errors.New("cli: another user's")

// SocketPath is where the Gocast of the data folder dir listens: in the
// folder (0700), or, when that path would be too long for a socket, in a
// folder of the user's own (0700) in /tmp, named after the data folder.
func SocketPath(dir string) string { return socketPathIn(dir, sharedTmp) }

func socketPathIn(dir, tmp string) string {
	p := filepath.Join(dir, SocketName)
	if len(p) < maxSocketPath {
		return p
	}
	sum := sha256.Sum256([]byte(dir))
	return filepath.Join(tmp, fmt.Sprintf("gocast-%d", os.Getuid()), fmt.Sprintf("c-%x.sock", sum[:4]))
}

// mine checks that the file at path is of the type typ and the user's,
// and a folder that nobody else can reach.
func mine(path string, typ os.FileMode) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if fi.Mode().Type() != typ || !ok || int(st.Uid) != os.Getuid() || typ == os.ModeDir && fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s", errForeign, path)
	}
	return nil
}

// Listen listens at path for commands, in place of the socket a Gocast
// that died left there; not of one that answers. The folder is made, when
// it isn't there, and must be the user's alone.
func Listen(path string) (*net.UnixListener, error) {
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if filepath.Dir(dir) != sharedTmp { // the data folder may be a link
		if real, err := filepath.EvalSymlinks(dir); err == nil {
			dir = real
		}
	}
	if err := mine(dir, os.ModeDir); err != nil {
		return nil, err
	}
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		c.Close()
		return nil, fmt.Errorf("cli: another Gocast listens at %s", path)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, err
	}
	l.SetUnlinkOnClose(false) // Server.Close removes it
	if err := os.Chmod(path, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// dial connects to the Gocast listening at path: errForeign when the
// socket or the process that listens is not the user's.
func dial(path string) (net.Conn, error) {
	if err := mine(path, os.ModeSocket); err != nil {
		return nil, err
	}
	c, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return nil, err
	}
	if err := checkPeer(c); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// checkPeer checks that the process at the other end of c is the user's.
func checkPeer(c net.Conn) error {
	sc, ok := c.(syscall.Conn)
	if !ok {
		return errForeign
	}
	raw, err := sc.SyscallConn()
	if err != nil {
		return err
	}
	uid := -1
	if cerr := raw.Control(func(fd uintptr) { uid, err = peerUID(int(fd)) }); cerr != nil {
		return cerr
	}
	if err != nil {
		return err
	}
	if uid != os.Getuid() {
		return fmt.Errorf("%w: user %d", errForeign, uid)
	}
	return nil
}
