package app

import (
	"testing"

	"gocast/locales"
)

// A switch of the settings saves what it is turned to, also one whose setting
// says that it is off.
func TestSettingSwitches(t *testing.T) {
	p, tt, _ := hotkeyPrefs(t, "en")
	useFakeUpdater(t, p.g)
	useFakeSync(t, p.g)
	p.page = pageGeneral
	p.changed()
	tt.Frame()
	for _, turned := range []bool{true, false} {
		click(t, tt, locales.GeneralSearchOnly())
		click(t, tt, locales.GeneralCalculator())
		s := savedSettings(t, p.g)
		if s.SearchOnly != turned || s.CalculatorOff != turned || p.g.settings.SearchOnly != turned || p.g.settings.CalculatorOff != turned {
			t.Fatalf("turned %v: saved %v, %v", turned, s.SearchOnly, s.CalculatorOff)
		}
	}
}
