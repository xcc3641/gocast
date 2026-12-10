package app

import (
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// doubleClickInterval is the system's time for a double click
// (NSEvent.doubleClickInterval), which the user sets in System Settings;
// defaultDoubleClick where AppKit is not there to say.
func doubleClickInterval() time.Duration {
	class := objc.GetClass("NSEvent")
	if class == 0 {
		return defaultDoubleClick
	}
	var send func(objc.Class, objc.SEL) float64
	purego.RegisterLibFunc(&send, purego.RTLD_DEFAULT, "objc_msgSend")
	s := send(class, objc.RegisterName("doubleClickInterval"))
	if s <= 0 || s > 5 {
		return defaultDoubleClick
	}
	return time.Duration(s * float64(time.Second))
}
