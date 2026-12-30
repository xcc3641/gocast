package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Opened by a command, Gocast doesn't take on the terminal's environment
// (open passes it on, man open), which it would give every shell of the
// floating terminal, and its terminal host for as long as that runs. It
// really runs /usr/bin/open, on a program of its own with no window, so
// only with GOCAST_REAL_OPEN=1.
func TestReviewOpenEnvironment(t *testing.T) {
	if os.Getenv("GOCAST_REAL_OPEN") != "1" {
		t.Skip("GOCAST_REAL_OPEN=1 to run")
	}
	dir := shortDir(t)
	app, out := filepath.Join(dir, "Probe.app"), filepath.Join(dir, "env")
	mac := filepath.Join(app, "Contents", "MacOS")
	if err := os.MkdirAll(mac, 0o755); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "main.go")
	for p, s := range map[string]string{
		filepath.Join(app, "Contents", "Info.plist"): `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>test.gocast.probe</string><key>CFBundleExecutable</key><string>probe</string><key>CFBundlePackageType</key><string>APPL</string><key>LSBackgroundOnly</key><true/></dict></plist>`,
		src: `package main
import ("os"; "strings")
func main() { os.WriteFile("` + out + `.tmp", []byte(strings.Join(os.Environ(), "\n")), 0o600); os.Rename("` + out + `.tmp", "` + out + `") }`,
	} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if b, err := exec.Command("go", "build", "-o", filepath.Join(mac, "probe"), src).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	t.Cleanup(func() {
		_ = exec.Command("/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister", "-u", app).Run()
	})
	t.Setenv("REVIEW_SECRET", "token")
	if err := OpenBundle(app); err != nil {
		t.Fatal(err)
	}
	var env []byte
	for range 50 {
		if env, _ = os.ReadFile(out); env != nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if env == nil {
		t.Fatal("the program didn't run")
	}
	if strings.Contains(string(env), "REVIEW_SECRET=token") {
		t.Error("the app opened has the command's environment")
	}
}
