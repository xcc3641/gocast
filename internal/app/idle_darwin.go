//go:build darwin

package app

import (
	"log"
	"math"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
)

// What relaunching by itself asks the system (design.md 4.5), through
// CoreGraphics and CoreFoundation, which need no permission: the window
// server's idle time, CGEventSourceSecondsSinceLastEventType(state,
// type), and the mode the main run loop runs in. Any of them missing, it
// takes someone to be at the Mac, or nothing open.
var sysLib struct {
	once sync.Once
	// CoreGraphics
	since func(state int32, typ uint32) float64
	// CoreFoundation
	mainLoop    func() uintptr
	copyMode    func(loop uintptr) uintptr
	equal       func(a, b uintptr) bool // purego reads a Boolean's byte
	release     func(cf uintptr)
	defaultMode uintptr // kCFRunLoopDefaultMode
}

const (
	cgCombinedSessionState = 0          // kCGEventSourceStateCombinedSessionState
	cgAnyInputEvent        = 0xFFFFFFFF // kCGAnyInputEventType
)

// loadSysLib finds the functions, logging what it can't.
func loadSysLib() {
	l := &sysLib
	open := func(path string) uintptr {
		lib, err := purego.Dlopen(path, purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			log.Printf("updates: %v", err)
			return 0
		}
		return lib
	}
	// fn registers the function name of lib in fptr, unless lib or it is
	// missing.
	fn := func(lib uintptr, fptr any, name string) bool {
		if lib == 0 {
			return false
		}
		p, err := purego.Dlsym(lib, name)
		if err != nil || p == 0 {
			log.Printf("updates: no %s: %v", name, err)
			return false
		}
		purego.RegisterFunc(fptr, p)
		return true
	}
	cg := open("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics")
	fn(cg, &l.since, "CGEventSourceSecondsSinceLastEventType")

	cf := open("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation")
	if !fn(cf, &l.mainLoop, "CFRunLoopGetMain") || !fn(cf, &l.copyMode, "CFRunLoopCopyCurrentMode") ||
		!fn(cf, &l.equal, "CFEqual") || !fn(cf, &l.release, "CFRelease") {
		l.copyMode = nil
		return
	}
	p, err := purego.Dlsym(cf, "kCFRunLoopDefaultMode")
	if err != nil || p == 0 {
		log.Printf("updates: no kCFRunLoopDefaultMode: %v", err)
		l.copyMode = nil
		return
	}
	// p is the address of the constant, a CFStringRef (as MyGo reads
	// kCFRunLoopCommonModes).
	l.defaultMode = **(**uintptr)(unsafe.Pointer(&p))
	if l.defaultMode == 0 {
		l.copyMode = nil
	}
}

// systemIdle is how long ago the keyboard, the mouse or the trackpad was
// last used, in this login session; 0 when it can't be known, which
// counts as in use.
func systemIdle() time.Duration {
	sysLib.once.Do(loadSysLib)
	if sysLib.since == nil {
		return 0
	}
	s := sysLib.since(cgCombinedSessionState, cgAnyInputEvent)
	if math.IsNaN(s) || math.IsInf(s, 0) || s <= 0 || s > 100*365*24*3600 {
		return 0
	}
	return time.Duration(s * float64(time.Second))
}

// systemModal reports whether the main run loop, on which it is called,
// runs in a mode of its own rather than the default one: an alert or
// panel of Gocast's runs application modal (NSModalPanelRunLoopMode),
// which quitting would abort; or a menu of Gocast's, the tray's, is open,
// or a window is dragged or resized (NSEventTrackingRunLoopMode). Unknown,
// it takes none to be.
func systemModal() bool {
	sysLib.once.Do(loadSysLib)
	l := &sysLib
	if l.copyMode == nil {
		return false
	}
	mode := l.copyMode(l.mainLoop())
	if mode == 0 { // not running: nothing open either
		return false
	}
	defer l.release(mode)
	return !l.equal(mode, l.defaultMode)
}
