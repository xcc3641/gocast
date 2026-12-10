//go:build e2e

package app

// With the e2e build tag, GOCAST_NOTES_EVAL names a Unix socket where the
// notes page runs the scripts sent to it: the tests of the real window
// drive the editor and read it there, as mygo-automation's eval reaches
// the pages of windows alone, not a web view in native UI. A connection
// sends a script, closes its side, and reads back {"value", "error"} as
// JSON; a script "#ime {json}" composes as an input method does
// (notes_e2e_darwin.go), "#open" opens the window as its row in the
// search panel does (for a Mac whose panel cannot be driven: the screen
// locked); "#hit", "#mouse" and "#key" point and press in the window
// (notes_e2e_input_darwin.go). GOCAST_NOTES_TRASH names a folder the notes
// deleted move to, in place of the system's Trash, which a test's notes
// must stay out of.

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strings"
)

func notesE2E(n *notesWindow) {
	if dir := os.Getenv("GOCAST_NOTES_TRASH"); dir != "" {
		sysTrash = func(p string) error {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return err
			}
			return os.Rename(p, filepath.Join(dir, filepath.Base(p)))
		}
	}
	path := os.Getenv("GOCAST_NOTES_EVAL")
	if path == "" || n.web == nil {
		return
	}
	os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		log.Printf("notes e2e: %v", err)
		return
	}
	page := n.web.Page()
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				script, err := io.ReadAll(c)
				out := map[string]any{}
				if err == nil {
					var v any
					if cmd, ok := strings.CutPrefix(string(script), "#ime "); ok {
						v, err = notesIME(n, cmd)
					} else if strings.HasPrefix(string(script), "#hit ") || strings.HasPrefix(string(script), "#mouse ") || strings.HasPrefix(string(script), "#key ") {
						v, err = notesInput(n, string(script))
					} else if string(script) == "#open" {
						n.post(func() { n.open(notesShow) })
						v = true
					} else {
						v, err = page.Eval(string(script))
					}
					out["value"] = v
				}
				if err != nil {
					out["error"] = err.Error()
				}
				json.NewEncoder(c).Encode(out)
			}()
		}
	}()
}
