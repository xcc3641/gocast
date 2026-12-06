package app

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

// logMax is how large Gocast's log grows before it starts anew, the one
// before kept beside it as gocast.log.1.
const logMax = 1 << 20

// setUpLog writes Go's log to ~/Library/Logs/Gocast/gocast.log too, as
// well as to stderr, which an app opened from Finder sends nowhere: what
// went wrong connecting to Rex is there to read afterwards. The terminal
// host keeps its own.
func setUpLog() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	l, err := openRotatingLog(filepath.Join(home, "Library", "Logs", appName, "gocast.log"), logMax)
	if err != nil {
		log.Printf("log file: %v", err)
		return
	}
	log.SetOutput(io.MultiWriter(os.Stderr, l))
}

// rotatingLog is a log file that, past max bytes, is renamed with ".1"
// (replacing the one before) and started anew.
type rotatingLog struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func openRotatingLog(path string, max int64) (*rotatingLog, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	l := &rotatingLog{path: path, max: max}
	if err := l.open(); err != nil {
		return nil, err
	}
	return l, nil
}

func (l *rotatingLog) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	l.f, l.size = f, 0
	if fi, err := f.Stat(); err == nil {
		l.size = fi.Size()
	}
	return nil
}

func (l *rotatingLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		l.f.Close()
		if err := os.Rename(l.path, l.path+".1"); err != nil {
			os.Remove(l.path)
		}
		if err := l.open(); err != nil {
			return 0, err
		}
	}
	n, err := l.f.Write(p)
	l.size += int64(n)
	return n, err
}
