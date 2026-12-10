//go:build e2e

package app

// With the e2e build tag, GOCAST_NOTES_EVAL names a Unix socket where the
// notes page runs the scripts sent to it: the tests of the real window
// drive the editor and read it there, as mygo-automation's eval reaches
// the pages of windows alone, not a web view in native UI. A connection
// sends a script, closes its side, and reads back {"value", "error"} as
// JSON.

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
)

func notesE2E(n *notesWindow) {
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
					v, err = page.Eval(string(script))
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
