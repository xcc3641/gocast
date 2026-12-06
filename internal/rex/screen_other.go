//go:build !darwin

package rex

import "errors"

// Screen is a copy of a terminal's screen, on macOS only.
type Screen struct{}

// NewScreen fails: Rex runs on macOS.
func NewScreen() (*Screen, error) { return nil, errors.New("rex: screens are kept on macOS only") }

func (*Screen) Write([]byte)      {}
func (*Screen) Resize(int, int)   {}
func (*Screen) Corner(n int) bool { return false }
func (*Screen) Close()            {}
