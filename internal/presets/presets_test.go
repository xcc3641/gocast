package presets

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "presets.json")
	ps, err := Load(path)
	if err != nil || len(ps) != 0 {
		t.Fatalf("no file: %+v, %v", ps, err)
	}
}

func TestLoadGivesIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	os.WriteFile(path, []byte(`{"presets":[{"name":"a","dir":"~"},{"name":"b","dir":"~","default":true},{"name":"c","default":true}]}`), 0o644)
	ps, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 || ps[0].ID == "" || ps[0].ID == ps[1].ID {
		t.Fatalf("ids: %+v", ps)
	}
	if !ps[1].Default || ps[2].Default {
		t.Fatalf("one default: %+v", ps)
	}
	again, err := Load(path)
	if err != nil || !slices.EqualFunc(ps, again, func(a, b Preset) bool { return a.ID == b.ID && a.Name == b.Name }) {
		t.Fatalf("reload: %+v, %v", again, err)
	}
	if DefaultPreset(again) != 1 || Find(again, ps[2].ID) != 2 {
		t.Fatalf("find")
	}
}

func TestLoadBad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "presets.json")
	os.WriteFile(path, []byte("{nope"), 0o644)
	if _, err := Load(path); err == nil {
		t.Fatalf("bad file: no error")
	}
}

func TestValidate(t *testing.T) {
	ps := []Preset{{ID: "1", Name: "pi", Dir: "~"}}
	if n := Validate(Preset{ID: "2", Name: " ", Dir: ""}, ps); n != NameEmpty { // no folder is fine
		t.Errorf("empty: %v", n)
	}
	if n := Validate(Preset{ID: "2", Name: "PI", Dir: "~"}, ps); n != NameTaken {
		t.Errorf("taken: %v", n)
	}
	if n := Validate(Preset{ID: "1", Name: "pi", Dir: "~"}, ps); n != OK {
		t.Errorf("ok: %v", n)
	}
}

func TestEnv(t *testing.T) {
	env := ParseEnv("A=1\n\n# no\nexport B = two words \n=x\nC")
	if len(env) != 3 || env["A"] != "1" || env["B"] != "two words" || env["C"] != "" {
		t.Fatalf("parse: %q", env)
	}
	if got := FormatEnv(map[string]string{"B": "2", "A": "1"}); got != "A=1\nB=2" {
		t.Fatalf("format: %q", got)
	}
	if ParseEnv(" \n") != nil {
		t.Fatalf("empty env not nil")
	}
}

func TestArgv(t *testing.T) {
	if got := (Preset{}).Argv("/bin/zsh", After{}); got != nil {
		t.Errorf("empty command: %q", got)
	}
	got := Preset{Command: "pi --continue # x"}.Argv("/bin/zsh", After{})
	if len(got) != 3 || got[0] != "/bin/zsh" || got[1] != "-lic" || !strings.HasSuffix(got[2], "\npi --continue # x") || !strings.Contains(got[2], "\nexec /bin/zsh -li\n") {
		t.Errorf("argv: %q", got)
	}
	env := Preset{Env: map[string]string{"B": "2", "A": "1"}}.Environ()
	if !slices.Equal(env, []string{"A=1", "B=2"}) {
		t.Errorf("env: %q", env)
	}
	home, _ := os.UserHomeDir()
	if got := (Preset{Dir: "~/x"}).WorkDir(); got != filepath.Join(home, "x") {
		t.Errorf("workdir: %q", got)
	}
	if got := (Preset{Dir: "~/Projects/my-app/"}).LastDir(); got != "my-app" {
		t.Errorf("lastdir: %q", got)
	}
}

// A command that fails says so in its dim line, around its exit code, or
// without it (herdr's tabs: copy.md 23.4); one that ends well says
// nothing; either way the title says it ended.
func TestAfterFailed(t *testing.T) {
	run := func(command string, a After) string {
		t.Helper()
		argv := Preset{Command: command}.Argv("/bin/sh", a)
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin", "COLUMNS=40"}
		cmd.Dir = t.TempDir()
		out, _ := cmd.Output() // the shell after it reads no more: stdin is empty
		return string(out)
	}
	a := After{Failed: [2]string{"pi finished (exit code ", ")"}, Ended: "ended"}
	if out := run("exit 3", a); !strings.Contains(out, "\x1b[90mpi finished (exit code 3)\x1b[0m") || !strings.Contains(out, "\x1b]2;ended\a") {
		t.Errorf("with the code: %q", out)
	}
	a = After{Failed: [2]string{"pi finished", ""}, NoCode: true, Ended: "ended"}
	if out := run("exit 3", a); !strings.Contains(out, "\x1b[90mpi finished\x1b[0m") || strings.Contains(out, "3") {
		t.Errorf("without the code: %q", out)
	}
	if out := run("true", a); strings.Contains(out, "finished") || !strings.Contains(out, "\x1b]2;ended\a") {
		t.Errorf("ended well: %q", out)
	}
}
