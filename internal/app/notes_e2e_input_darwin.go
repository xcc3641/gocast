//go:build e2e && darwin

package app

// The e2e build's pointer and keys (notes_e2e.go), for the tests of the
// real window: events made in Gocast and put in its own queue (NSApp
// postEvent:atStart:), never the system's, so they reach the notes window
// as the user's would, through AppKit's hit testing, and nothing else on
// the Mac. "#hit x y" names the class of the view a click at x, y (DIPs
// from the window's top left) would go to; "#mouse kind x y clicks"
// posts a mouse event there, kind one of down, up, rdown, rup, move,
// drag (a move goes straight to the view under it, as its tracking area
// would send it); "#key name" posts a key's press and release (down, up,
// return, escape), which a menu open takes.

import (
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type nsPoint struct{ X, Y float64 }

type nsRect struct {
	Origin nsPoint
	Size   struct{ W, H float64 }
}

var (
	inputLoad  sync.Once
	inputErr   error
	msgFrame   func(v objc.ID, sel objc.SEL) nsRect
	msgHit     func(v objc.ID, sel objc.SEL, p nsPoint) objc.ID
	msgMouse   func(cls objc.ID, sel objc.SEL, typ uint, loc nsPoint, flags uint, ts float64, wn int, ctx objc.ID, en, clicks int, pressure float32) objc.ID
	msgUptime  func(v objc.ID, sel objc.SEL) float64
	cgKey      func(source uintptr, code uint16, down bool) uintptr
	clsEvent   objc.ID
	clsApp     objc.ID
	clsProcess objc.ID
)

func inputInit() error {
	inputLoad.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			inputErr = err
			return
		}
		send, err := purego.Dlsym(lib, "objc_msgSend")
		if err != nil {
			inputErr = err
			return
		}
		purego.RegisterFunc(&msgFrame, send)
		purego.RegisterFunc(&msgHit, send)
		purego.RegisterFunc(&msgMouse, send)
		purego.RegisterFunc(&msgUptime, send)
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			inputErr = err
			return
		}
		purego.RegisterLibFunc(&cgKey, cg, "CGEventCreateKeyboardEvent")
		clsEvent = objc.ID(objc.GetClass("NSEvent"))
		clsApp = objc.ID(objc.GetClass("NSApplication"))
		clsProcess = objc.ID(objc.GetClass("NSProcessInfo"))
	})
	return inputErr
}

// notesInput runs a "#hit", "#mouse" or "#key" script.
func notesInput(n *notesWindow, script string) (any, error) {
	if err := inputInit(); err != nil {
		return nil, err
	}
	f := strings.Fields(script)
	num := func(i int) float64 {
		if i >= len(f) {
			return 0
		}
		v, _ := strconv.ParseFloat(f[i], 64)
		return v
	}
	app := clsApp.Send(objc.RegisterName("sharedApplication"))
	post := func(ev objc.ID) {
		app.Send(objc.RegisterName("postEvent:atStart:"), ev, false)
	}
	switch f[0] {
	case "#hit", "#mouse":
		var out any
		var err error
		mygo.RunOnMain(func() {
			win := objc.ID(n.win.NativeHandle())
			frame := msgFrame(win, objc.RegisterName("frame"))
			if f[0] == "#hit" {
				view := win.Send(objc.RegisterName("contentView"))
				hit := msgHit(view, objc.RegisterName("hitTest:"), nsPoint{num(1), frame.Size.H - num(2)})
				if hit == 0 {
					out = "none"
					return
				}
				out = objc.Send[string](hit.Send(objc.RegisterName("className")), objc.RegisterName("UTF8String"))
				return
			}
			types := map[string]uint{"down": 1, "up": 2, "rdown": 3, "rup": 4, "move": 5, "drag": 6}
			typ, ok := types[f[1]]
			if !ok {
				err = errors.New("unknown mouse event " + f[1])
				return
			}
			clicks := max(int(num(4)), 1)
			ts := msgUptime(clsProcess.Send(objc.RegisterName("processInfo")), objc.RegisterName("systemUptime"))
			wn := objc.Send[int](win, objc.RegisterName("windowNumber"))
			ev := msgMouse(clsEvent, objc.RegisterName("mouseEventWithType:location:modifierFlags:timestamp:windowNumber:context:eventNumber:clickCount:pressure:"),
				typ, nsPoint{num(2), frame.Size.H - num(3)}, 0, ts, wn, 0, 0, clicks, 1)
			if typ == 5 {
				// AppKit gives a posted move to the first responder, the
				// page, not to the view under it as a real one's tracking
				// area would; so the move goes to that view itself.
				view := win.Send(objc.RegisterName("contentView"))
				hit := msgHit(view, objc.RegisterName("hitTest:"), nsPoint{num(2), frame.Size.H - num(3)})
				if hit != 0 {
					hit.Send(objc.RegisterName("mouseMoved:"), ev)
				}
				out = hit != 0
				return
			}
			post(ev)
			out = true
		})
		return out, err
	case "#key":
		codes := map[string]uint16{"down": 125, "up": 126, "return": 36, "escape": 53}
		if len(f) < 2 {
			return nil, errors.New("no key")
		}
		code, ok := codes[f[1]]
		if !ok {
			return nil, errors.New("unknown key " + f[1])
		}
		// Posted from here: a menu tracking holds the main thread.
		for _, down := range []bool{true, false} {
			cg := cgKey(0, code, down)
			post(clsEvent.Send(objc.RegisterName("eventWithCGEvent:"), cg))
		}
		return true, nil
	}
	return nil, errors.New("unknown input " + f[0])
}
