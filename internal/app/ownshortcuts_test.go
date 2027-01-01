package app

import (
	"testing"

	"gocast/internal/settings"
)

// Each of Gocast's own shortcuts is in both of its tables, with a place of its
// own for its keys: one registered is not taken for another's.
func TestOwnShortcutsAreWhole(t *testing.T) {
	if len(ownShortcuts) != len(settings.Shortcuts) {
		t.Fatalf("%d in package app, %d in settings", len(ownShortcuts), len(settings.Shortcuts))
	}
	var k ownKeys
	seen := map[*string]bool{}
	for i, o := range ownShortcuts {
		if seen[o.key(&k)] || settings.Shortcuts[i].Default == "" {
			t.Errorf("row %d has another's keys, or no default", i+1)
		}
		seen[o.key(&k)] = true
	}
}
