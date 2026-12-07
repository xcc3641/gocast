package ghosttyconf

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// home is a home folder of the test's own, with the files of files under
// it, by their path from it, and the env that reads it; its Ghostty
// resources in res.
func home(t *testing.T, files map[string]string) Env {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		write(t, filepath.Join(dir, name), data)
	}
	return Env{Home: dir, Resources: []string{filepath.Join(dir, "res")}}
}

func write(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

const (
	xdgLegacy  = ".config/ghostty/config"
	xdgFile    = ".config/ghostty/config.ghostty"
	appLegacy  = "Library/Application Support/com.mitchellh.ghostty/config"
	appSupport = "Library/Application Support/com.mitchellh.ghostty/config.ghostty"
)

func col(h string) *Color {
	c, ok := ParseColor(h)
	if !ok {
		panic(h)
	}
	return &c
}

// config-file includes a file relative to the file naming it, or the home
// folder; after the four files, in the order named, each once, a missing
// one skipped, no deeper than maxDepth.
func TestLoadConfigFile(t *testing.T) {
	env := home(t, map[string]string{
		xdgFile:                 "config-file = inc/a\nconfig-file = ?missing\nconfig-file = missing-too\nconfig-file = ~/abs\nfont-size = 11\n",
		appSupport:              "font-size = 12\nbackground = #000001\n",
		".config/ghostty/inc/a": "background = #000002\nconfig-file = b\n",
		".config/ghostty/inc/b": "foreground = #000003\nconfig-file = a\nconfig-file = ../config.ghostty\n", // cycles
		"abs":                   "font-size = 13\n",
	})
	c := Load(env).Light
	// a, after both files, over App Support's background; ~/abs after a;
	// config.ghostty again, as Ghostty reads it, its font-size last.
	if *c.Background != *col("#000002") || *c.Foreground != *col("#000003") || c.FontSize != 11 {
		t.Errorf("%+v", c)
	}

	// A chain: each file includes the next, setting its depth as font-size.
	files := map[string]string{xdgFile: "config-file = c1\n"}
	for i := 1; i <= 15; i++ {
		files[".config/ghostty/c"+strconv.Itoa(i)] = "font-size = " + strconv.Itoa(i) + "\nconfig-file = c" + strconv.Itoa(i+1) + "\n"
	}
	if c := Load(home(t, files)).Light; c.FontSize != maxDepth {
		t.Errorf("chain: font-size %v, want %v", c.FontSize, maxDepth)
	}

	// config-file = resets the files named so far.
	env = home(t, map[string]string{xdgFile: "config-file = x\nconfig-file =\n", ".config/ghostty/x": "font-size = 19\n"})
	if c := Load(env).Light; c.FontSize != 0 {
		t.Errorf("reset: font-size %v", c.FontSize)
	}
}

// A file over maxFileSize is skipped, as one that isn't a file.
func TestLoadLarge(t *testing.T) {
	env := home(t, map[string]string{
		xdgLegacy: "font-size = 12\n",
		xdgFile:   "font-size = 14\n" + strings.Repeat("# padding\n", maxFileSize/10+1),
	})
	if c := Load(env).Light; c.FontSize != 12 {
		t.Errorf("font-size %v, want the smaller file's 12", c.FontSize)
	}
	env = home(t, nil)
	if err := os.MkdirAll(filepath.Join(env.Home, xdgFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if c := Load(env).Light; c.Applied() {
		t.Errorf("a folder: %+v", c)
	}
}

// A file of the chain that isn't a regular file, a FIFO above all, is
// skipped without being opened: opening a FIFO waits for a writer.
func TestLoadNotRegular(t *testing.T) {
	env := home(t, map[string]string{
		appSupport:         "font-size = 12\nconfig-file = fifo\ntheme = Fifo\n",
		"res/themes/Other": "background = #000001\n",
	})
	fifo := func(name string) {
		path := filepath.Join(env.Home, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(path, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fifo(xdgFile)
	fifo("Library/Application Support/com.mitchellh.ghostty/fifo")
	fifo("res/themes/Fifo")
	done := make(chan *Result)
	go func() { done <- Load(env) }()
	select {
	case r := <-done:
		if c := r.Light; c.FontSize != 12 || c.Background != nil || !reflect.DeepEqual(c.Unrecognized, []string{"theme"}) {
			t.Errorf("%+v", c)
		}
		if r.Changed() {
			t.Error("changed as read")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Load blocked on a FIFO")
	}
}

// One of the four files that a file includes is read again where it is
// included, as Ghostty reads it: its keys over those of the files after
// it; once only, though it include itself.
func TestLoadMainIncluded(t *testing.T) {
	c := Load(home(t, map[string]string{
		xdgFile:    "font-size = 11\nfont-family = A\nconfig-file = config.ghostty\n",
		appSupport: "font-size = 12\n",
	})).Light
	if c.FontSize != 11 || !reflect.DeepEqual(c.FontFamily, []string{"A", "A"}) {
		t.Errorf("itself: font-size %v, families %v", c.FontSize, c.FontFamily)
	}
	c = Load(home(t, map[string]string{
		xdgLegacy:  "font-size = 11\n",
		appSupport: "font-size = 12\nconfig-file = ~/.config/ghostty/config\n",
	})).Light
	if c.FontSize != 11 {
		t.Errorf("another: font-size %v, want 11, read again last", c.FontSize)
	}
}
