//go:build darwin

package app

import (
	"math"
	"sync"
	"time"

	"github.com/ebitengine/purego"
)

// The window server's idle time, through CoreGraphics, which needs no
// permission: CGEventSourceSecondsSinceLastEventType(state, type).
var idleLib struct {
	once  sync.Once
	since func(state int32, typ uint32) float64
}

const (
	cgCombinedSessionState = 0          // kCGEventSourceStateCombinedSessionState
	cgAnyInputEvent        = 0xFFFFFFFF // kCGAnyInputEventType
)

// systemIdle is how long ago the keyboard, the mouse or the trackpad was
// last used, in this login session; 0 when it can't be known, which
// counts as in use.
func systemIdle() time.Duration {
	idleLib.once.Do(func() {
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&idleLib.since, cg, "CGEventSourceSecondsSinceLastEventType")
	})
	if idleLib.since == nil {
		return 0
	}
	s := idleLib.since(cgCombinedSessionState, cgAnyInputEvent)
	if s <= 0 || math.IsNaN(s) {
		return 0
	}
	return time.Duration(s * float64(time.Second))
}
