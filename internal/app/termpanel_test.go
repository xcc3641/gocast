package app

import (
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
)

// Plain terminals and presets without a folder start in the default
// folder of Settings; presets with one, in theirs (copy.md 4.3).
func TestDefaultFolder(t *testing.T) {
	home := presets.ExpandHome("~")
	g := &gocast{}
	if got := g.workDir(presets.Preset{}); got != home {
		t.Errorf("unset: %q", got)
	}
	g.settings.TerminalDir = "~/Work"
	if got, short := g.workDir(presets.Preset{}), g.shortDir(presets.Preset{}); got != home+"/Work" || short != "~/Work" {
		t.Errorf("set: %q %q", got, short)
	}
	pr := presets.Preset{Dir: "/tmp"}
	if got, short := g.workDir(pr), g.shortDir(pr); got != "/tmp" || short != "/tmp" {
		t.Errorf("own folder: %q %q", got, short)
	}
	if got := g.presetSubtitle(presets.Preset{Command: "pi"}); !strings.Contains(got, "~/Work") {
		t.Errorf("subtitle: %q", got)
	}
}

// typedConn is idleConn noting what the terminal sends its program.
type typedConn struct {
	*idleConn
	mu    sync.Mutex
	typed []byte
}

func (c *typedConn) Write(b []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.typed = append(c.typed, b...)
	return len(b), nil
}

func (c *typedConn) sent() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return string(c.typed)
}

// ⌘, in the floating terminal, its terminal having the focus, hides the
// panel and opens Settings on the floating terminal's page; the program
// gets nothing of it. It did nothing: the panel had no ⌘,, the
// application menu has none, and the terminal leaves Command keys it has
// no keybind for to the app.
func TestCmdCommaInTerminalOpensItsSettings(t *testing.T) {
	if err := terminal.Load(); err != nil {
		t.Skip("no libghostty-vt: ", err)
	}
	inLocale(t, "en")
	var pages []string
	old := sysShowSettings
	sysShowSettings = func(_ *prefsWindow, page string) { pages = append(pages, page) }
	t.Cleanup(func() { sysShowSettings = old })

	g := &gocast{}
	p := &termPanel{g: g, shown: true}
	g.term = p
	p.keys++
	s := &session{key: p.keys, fontSize: 13}
	p.tabs = append(p.tabs, tabsOf(s)...)
	tt := ui.NewTester(p.view, 1000, 600)
	tt.Frame()
	conn := &typedConn{idleConn: newIdleConn()}
	term, err := terminal.New(terminal.Options{Conn: conn, Font: p.look.font(s.fontSize), Transparent: true, NoExitMessage: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { term.Close() })
	s.term = term
	p.activate(0)
	tt.Frame()

	tt.Type("x") // the terminal has the keyboard
	tt.Frame()
	// The terminal writes to its program on a goroutine.
	for end := time.Now().Add(5 * time.Second); conn.sent() == "" && time.Now().Before(end); {
		time.Sleep(time.Millisecond)
	}
	if got := conn.sent(); got != "x" {
		t.Fatalf("typed x, the program got %q: the terminal has not the focus", got)
	}
	tt.Key(ui.Cmd, ui.KeyComma)
	tt.Frame()
	if !slices.Equal(pages, []string{pagePresets}) || p.shown {
		t.Fatalf("⌘,: Settings on %q, panel shown %v; want [%q], hidden", pages, p.shown, pagePresets)
	}
	time.Sleep(20 * time.Millisecond)
	if got := conn.sent(); got != "x" {
		t.Fatalf("⌘, reached the program: it got %q", got)
	}
}
