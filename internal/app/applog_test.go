package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// The log file starts anew once it would pass its size, the one before
// kept as .1 (replacing an older one), and goes on from where it was when
// Gocast opens it again.
func TestRotatingLog(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Logs", "gocast.log")
	l, err := openRotatingLog(path, 100)
	if err != nil {
		t.Fatal(err)
	}
	line := bytes.Repeat([]byte("a"), 39)
	line = append(line, '\n')
	for range 2 {
		l.Write(line)
	}
	l.f.Close()
	if l, err = openRotatingLog(path, 100); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(path); fi.Size() != 80 {
		t.Fatalf("reopened at %d bytes, want 80", fi.Size())
	}
	l.Write([]byte("b\n")) // 82: still fits
	l.Write(line)          // would pass 100
	if b, _ := os.ReadFile(path + ".1"); len(b) != 82 {
		t.Errorf("kept %d bytes in .1, want 82", len(b))
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, line) {
		t.Errorf("started anew with %q", b)
	}
	for range 3 {
		l.Write(line)
	}
	if b, _ := os.ReadFile(path + ".1"); len(b) != 80 {
		t.Errorf("after the second start, .1 has %d bytes, want the 80 before", len(b))
	}
}
