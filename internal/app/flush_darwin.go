package app

import "github.com/ebitengine/purego/objc"

// flushAnimations commits the changes of the main thread's Core Animation
// transaction, as a frame presented with it, at once.
func flushAnimations() {
	objc.ID(objc.GetClass("CATransaction")).Send(objc.RegisterName("flush"))
}
