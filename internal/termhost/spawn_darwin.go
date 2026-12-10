package termhost

import (
	"os"
	"runtime"
	"sync"
	"syscall"

	"github.com/ebitengine/purego"
)

// posix_spawn's flags (sys/spawn.h).
const (
	spawnSetSigDef      = 0x0004 // POSIX_SPAWN_SETSIGDEF
	spawnSetSigMask     = 0x0008 // POSIX_SPAWN_SETSIGMASK
	spawnSetSID         = 0x0400 // POSIX_SPAWN_SETSID
	spawnCloexecDefault = 0x4000 // POSIX_SPAWN_CLOEXEC_DEFAULT
)

// spawnLib is libSystem's posix_spawn, loaded once. posix_spawnattr_t and
// posix_spawn_file_actions_t are pointers on macOS, which the init
// functions allocate.
var spawnLib struct {
	once sync.Once
	ok   bool

	spawn          func(pid *int32, path *byte, actions, attr *uintptr, argv, envp **byte) int32
	attrInit       func(attr *uintptr) int32
	attrDestroy    func(attr *uintptr) int32
	attrSetFlags   func(attr *uintptr, flags int16) int32
	attrSetSigMask func(attr *uintptr, set *uint32) int32
	attrSetSigDef  func(attr *uintptr, set *uint32) int32
	actInit        func(actions *uintptr) int32
	actDestroy     func(actions *uintptr) int32
	actOpen        func(actions *uintptr, fd int32, path *byte, flags int32, mode uint16) int32
	actDup2        func(actions *uintptr, fd, to int32) int32
	actChdir       func(actions *uintptr, path *byte) int32
}

func loadSpawn() bool {
	l := &spawnLib
	l.once.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
		if err != nil {
			return
		}
		for _, f := range []struct {
			fn   any
			name string
		}{
			{&l.spawn, "posix_spawn"},
			{&l.attrInit, "posix_spawnattr_init"},
			{&l.attrDestroy, "posix_spawnattr_destroy"},
			{&l.attrSetFlags, "posix_spawnattr_setflags"},
			{&l.attrSetSigMask, "posix_spawnattr_setsigmask"},
			{&l.attrSetSigDef, "posix_spawnattr_setsigdefault"},
			{&l.actInit, "posix_spawn_file_actions_init"},
			{&l.actDestroy, "posix_spawn_file_actions_destroy"},
			{&l.actOpen, "posix_spawn_file_actions_addopen"},
			{&l.actDup2, "posix_spawn_file_actions_adddup2"},
			{&l.actChdir, "posix_spawn_file_actions_addchdir_np"}, // macOS 10.15
		} {
			if _, err := purego.Dlsym(lib, f.name); err != nil {
				return
			}
			purego.RegisterLibFunc(f.fn, lib, f.name)
		}
		l.ok = true
	})
	return l.ok
}

// StartDetached starts argv[0] with argv and env in a session of its own,
// in /, its input /dev/null and its output out, and with no other
// descriptor of Gocast's: posix_spawn with POSIX_SPAWN_CLOEXEC_DEFAULT,
// which closes in the child, at once, every descriptor no file action
// names. Go's fork and exec pass on whatever lacks close-on-exec, which
// the frameworks' threads open all the time (Metal's shader cache with
// fopen), and the host can't safely close them itself (Main). Its
// signals start at their defaults, unblocked. The host starts so, and
// so does the herdr server Gocast starts (package herdr).
func StartDetached(argv, env []string, out *os.File) (*os.Process, error) {
	if !loadSpawn() {
		return startDetachedExec(argv, env, out)
	}
	l := &spawnLib
	var pin runtime.Pinner
	defer pin.Unpin()
	cstr := func(s string) *byte {
		b := append([]byte(s), 0)
		pin.Pin(&b[0])
		return &b[0]
	}
	cvec := func(ss []string) **byte {
		v := make([]*byte, len(ss)+1)
		for i, s := range ss {
			v[i] = cstr(s)
		}
		pin.Pin(&v[0])
		return &v[0]
	}
	fail := func(op string, e int32) error {
		return &os.PathError{Op: op, Path: argv[0], Err: syscall.Errno(e)}
	}

	var attr, actions uintptr
	if e := l.attrInit(&attr); e != 0 {
		return nil, fail("posix_spawnattr_init", e)
	}
	defer l.attrDestroy(&attr)
	if e := l.actInit(&actions); e != 0 {
		return nil, fail("posix_spawn_file_actions_init", e)
	}
	defer l.actDestroy(&actions)

	none, all := uint32(0), ^uint32(0)
	fd := int32(out.Fd())
	for _, e := range []int32{
		l.attrSetFlags(&attr, spawnSetSID|spawnCloexecDefault|spawnSetSigMask|spawnSetSigDef),
		l.attrSetSigMask(&attr, &none),
		l.attrSetSigDef(&attr, &all),
		l.actOpen(&actions, 0, cstr(os.DevNull), int32(os.O_RDONLY), 0),
		l.actDup2(&actions, fd, 1),
		l.actDup2(&actions, fd, 2),
		l.actChdir(&actions, cstr("/")),
	} {
		if e != 0 {
			return nil, fail("posix_spawn", e)
		}
	}
	var pid int32
	e := l.spawn(&pid, cstr(argv[0]), &actions, &attr, cvec(argv), cvec(env))
	runtime.KeepAlive(out)
	if e != 0 {
		return nil, fail("posix_spawn", e)
	}
	return os.FindProcess(int(pid))
}
