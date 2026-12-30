//go:build !darwin

package cli

import (
	"errors"
	"time"
)

// The command is for macOS, as Gocast is.

func peerUID(int) (int, error) { return -1, errors.ErrUnsupported }

func appleLanguages(string) []string { return nil }

// RunningApp reports false outside macOS.
func RunningApp(Bundle, string) (bool, time.Time) { return false, time.Time{} }
