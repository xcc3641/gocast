//go:build !darwin

package rex

import "errors"

// GhosttyDecoder decodes snapshots with libghostty-vt, on macOS only.
type GhosttyDecoder struct{}

// Decode fails: Rex runs on macOS.
func (GhosttyDecoder) Decode(b []byte) (Snapshot, int, error) {
	return Snapshot{}, 0, errors.New("rex: snapshots are decoded on macOS only")
}
