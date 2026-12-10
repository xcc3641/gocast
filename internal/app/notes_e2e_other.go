//go:build e2e && !darwin

package app

import "errors"

// notesIME composes as an input method does: macOS alone
// (notes_e2e_darwin.go).
func notesIME(*notesWindow, string) (any, error) { return nil, errors.New("no input method here") }
