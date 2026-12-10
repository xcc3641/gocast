//go:build !darwin

package app

import "time"

// systemIdle is how long ago the keyboard or the mouse was last used:
// macOS alone knows (idle_darwin.go); 0 counts as in use.
func systemIdle() time.Duration { return 0 }
