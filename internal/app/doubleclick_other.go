//go:build !darwin

package app

import "time"

// doubleClickInterval is the system's time for a double click.
func doubleClickInterval() time.Duration { return defaultDoubleClick }
