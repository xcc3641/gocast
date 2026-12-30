package cli

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"gocast/internal/termhost"
)

// RunningApp reports whether the app of the bundle b runs, from there or
// from another copy with its identifier, and since when. It looks at the
// user's processes rather than ask NSRunningApplication, whose list stays
// as it was in a process without a run loop. The terminal host, the same
// executable, is no app.
func RunningApp(b Bundle, exe string) (running bool, since time.Time) {
	procs, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return false, time.Time{}
	}
	name := []byte(filepath.Base(exe))
	for _, p := range procs {
		comm := p.Proc.P_comm[:]
		if i := bytes.IndexByte(comm, 0); i >= 0 {
			comm = comm[:i]
		}
		if len(comm) == 0 || !bytes.HasPrefix(name, comm) || p.Proc.P_stat == zombie {
			continue
		}
		path, args, err := processArgs(int(p.Proc.P_pid))
		if err != nil { // it only starts, or is about to be gone
			return true, time.Unix(p.Proc.P_starttime.Unix())
		}
		if !strings.Contains(path, ".app/Contents/MacOS/") || slices.Contains(args, termhost.Flag) {
			continue
		}
		if other, ok := BundleOf(path); path != exe && (!ok || other.ID != b.ID) {
			continue
		}
		return true, time.Unix(p.Proc.P_starttime.Unix())
	}
	return false, time.Time{}
}

const zombie = 5 // SZOMB (sys/proc.h)

// processArgs is the path the process pid was started with, and its
// arguments: the count of them, the path, zeros, the arguments, each
// ended by a zero (KERN_PROCARGS2).
func processArgs(pid int) (path string, args []string, err error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return "", nil, err
	}
	if len(b) < 4 {
		return "", nil, unix.EINVAL
	}
	n := int(binary.LittleEndian.Uint32(b))
	p, rest, _ := bytes.Cut(b[4:], []byte{0})
	rest = bytes.TrimLeft(rest, "\x00")
	for range n {
		a, r, ok := bytes.Cut(rest, []byte{0})
		if !ok {
			break
		}
		args, rest = append(args, string(a)), r
	}
	return string(p), args, nil
}
