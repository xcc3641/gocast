package app

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// fakeCLI stands for the installer of the gocast command: what it is
// asked waits for end.
type fakeCLI struct {
	st   cliStatus
	did  []string
	done func(cliResult)
}

func (f *fakeCLI) Status() cliStatus { return f.st }
func (f *fakeCLI) Install(done func(cliResult)) {
	f.did, f.done = append(f.did, "install"), done
}
func (f *fakeCLI) Remove(done func(cliResult)) {
	f.did, f.done = append(f.did, "remove"), done
}

// cliPrefs is Settings › General over a fakeCLI, the command as st says.
func cliPrefs(t *testing.T, st cliStatus) (*prefsWindow, *ui.Tester, *fakeCLI) {
	t.Helper()
	p, tt, _ := prefsOn(t, pageGeneral)
	f := &fakeCLI{st: st}
	p.g.cliInstall = f
	p.enterGeneral()
	p.scrollOf(pageGeneral).ScrollTo(0, 99999)
	tt.Frame()
	return p, tt, f
}

func TestCLIInstallRow(t *testing.T) {
	// The button installs the command, then removes it; it takes no click
	// while the password is asked for (design.md 4.4).
	_, tt, f := cliPrefs(t, cliStatus{})
	end := func(st cliState, r cliResult) {
		f.st.state = st
		f.done(r)
		tt.Frame()
		tt.Frame()
	}
	click(t, tt, locales.CliInstall())
	tt.Click(locales.CliInstall())
	if !slices.Equal(f.did, []string{"install"}) {
		t.Fatalf("asked %q", f.did)
	}
	end(cliOurs, cliDone)
	if !tt.HasText(locales.CliInstalled()) {
		t.Errorf("installed: %q", tt.Texts())
	}
	click(t, tt, locales.CliRemove())
	end(cliNone, cliDone)
	if !slices.Equal(f.did, []string{"install", "remove"}) || !tt.HasText(locales.CliHint()) {
		t.Errorf("removed: asked %q, %q", f.did, tt.Texts())
	}
}

func TestCLIInstallFails(t *testing.T) {
	// A password dialog cancelled says nothing; a failure is said until
	// the page is opened again (copy.md 26.5).
	inLocale(t, "en")
	for _, c := range []struct {
		state                 cliState
		button, plain, failed string
	}{
		{cliNone, locales.CliInstall(), locales.CliHint(), locales.CliInstallFailed()},
		{cliOurs, locales.CliRemove(), locales.CliInstalled(), locales.CliRemoveFailed()},
	} {
		p, tt, f := cliPrefs(t, cliStatus{state: c.state})
		click(t, tt, c.button)
		f.done(cliCancelled)
		tt.Frame()
		if !tt.HasText(c.plain) || tt.HasText(c.failed) {
			t.Errorf("%s cancelled: %q", c.button, tt.Texts())
		}
		click(t, tt, c.button)
		f.done(cliFailed)
		tt.Frame()
		if !tt.HasText(c.failed) {
			t.Errorf("%s failed: %q", c.button, tt.Texts())
		}
		p.enterGeneral()
		tt.Frame()
		if !tt.HasText(c.plain) || tt.HasText(c.failed) {
			t.Errorf("%s, opened again: %q", c.button, tt.Texts())
		}
	}
}

func TestCLIInstallAnother(t *testing.T) {
	// Another gocast command is not written over: Install only looks
	// again, and installs once it was moved (design.md 4.4).
	const path = "/usr/local/bin/gocast"
	_, tt, f := cliPrefs(t, cliStatus{state: cliAnother, path: path})
	click(t, tt, locales.CliInstall())
	if len(f.did) != 0 || !tt.HasText(locales.CliOther(path)) {
		t.Fatalf("asked %q: %q", f.did, tt.Texts())
	}
	f.st = cliStatus{}
	click(t, tt, locales.CliInstall())
	if !slices.Equal(f.did, []string{"install"}) {
		t.Errorf("moved: asked %q", f.did)
	}
}
