package app

import (
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

var (
	selContentView   = objc.RegisterName("contentView")
	selSubviews      = objc.RegisterName("subviews")
	selLayer         = objc.RegisterName("layer")
	selSublayers     = objc.RegisterName("sublayers")
	selCount         = objc.RegisterName("count")
	selObjectAt      = objc.RegisterName("objectAtIndex:")
	selIsKindOfClass = objc.RegisterName("isKindOfClass:")
	selMouseExited   = objc.RegisterName("mouseExited:")
	selUpdateLayer   = objc.RegisterName("updateLayer")
)

// drawNow has the window draw what it shows now, at once, also when it
// hid, or was ordered in in this turn: MyGo otherwise holds the frame until
// the window server tells that the window shows, 15 ms or more after AppKit
// ordered it in with the frame it drew last. MyGo draws out of sight only
// what input changed: the pointer leaving the window, which it does not
// care about as it shows or hides, stands for that.
//
// Not to be called while a handler of the window runs.
func drawNow(win *mygo.Window) {
	if win == nil {
		return
	}
	w := objc.ID(win.NativeHandle())
	if w == 0 {
		return
	}
	metal := objc.GetClass("CAMetalLayer")
	views := w.Send(selContentView).Send(selSubviews)
	for i := range objc.Send[int](views, selCount) {
		view := views.Send(selObjectAt, i)
		layers := view.Send(selLayer).Send(selSublayers)
		for j := range objc.Send[int](layers, selCount) {
			if objc.Send[bool](layers.Send(selObjectAt, j), selIsKindOfClass, metal) {
				view.Send(selMouseExited, 0)
				view.Send(selUpdateLayer)
				return
			}
		}
	}
}
