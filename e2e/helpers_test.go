// Package e2e drives the real binary as a subprocess, the way a user or an
// agent would: arguments in, stdout, stderr and exit code out. Every run gets
// its own HOME, config and state in a temp dir, and talks to a fake Graph
// and a fake identity provider on loopback. No test here reaches Microsoft.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

var binDefault, binProxyOnly string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "m365-e2e-")
	if err != nil {
		panic(err)
	}
	exe := ""
	if runtime.GOOS == "windows" {
		exe = ".exe"
	}
	binDefault = filepath.Join(dir, "m365"+exe)
	binProxyOnly = filepath.Join(dir, "m365-proxyonly"+exe)
	build := func(out string, tags ...string) {
		args := []string{"build", "-o", out}
		if len(tags) > 0 {
			args = append(args, "-tags", strings.Join(tags, ","))
		}
		args = append(args, "github.com/wir-drei-digital/m365-cli/cmd/m365")
		cmd := exec.Command("go", args...)
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if b, err := cmd.CombinedOutput(); err != nil {
			panic("build: " + err.Error() + "\n" + string(b))
		}
	}
	build(binDefault)
	build(binProxyOnly, "proxyonly")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// env is an isolated environment: no M365_* variable from the developer's
// shell, HOME and the config dirs in a temp dir, English messages.
type env struct {
	t    *testing.T
	home string
	vars []string
	bin  string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	home := t.TempDir()
	var vars []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case strings.HasPrefix(k, "M365_"), k == "HOME", k == "XDG_CONFIG_HOME", k == "AppData",
			k == "APPDATA", k == "LANG", k == "LC_ALL", k == "DISPLAY", k == "WAYLAND_DISPLAY":
			continue
		}
		vars = append(vars, kv)
	}
	vars = append(vars,
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, "config"),
		"AppData="+filepath.Join(home, "appdata"),
		"APPDATA="+filepath.Join(home, "appdata"),
		"LANG=C",
	)
	return &env{t: t, home: home, vars: vars, bin: binDefault}
}

func (e *env) set(kv ...string) *env {
	e.vars = append(e.vars, kv...)
	return e
}

type result struct {
	stdout, stderr string
	code           int
}

func (e *env) run(args ...string) result {
	return e.runStdin("", args...)
}

func (e *env) runStdin(stdin string, args ...string) result {
	e.t.Helper()
	cmd := exec.Command(e.bin, args...)
	cmd.Env = e.vars
	cmd.Stdin = strings.NewReader(stdin)
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	code := 0
	if ee, ok := err.(*exec.ExitError); ok {
		code = ee.ExitCode()
	} else if err != nil {
		e.t.Fatal(err)
	}
	return result{stdout.String(), stderr.String(), code}
}

// errLine parses stderr as exactly one line of JSON in the error contract.
func errLine(t *testing.T, r result) map[string]any {
	t.Helper()
	s := strings.TrimRight(r.stderr, "\n")
	if s == "" || strings.Contains(s, "\n") {
		t.Fatalf("stderr is not one line: %q", r.stderr)
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatalf("stderr is not JSON: %q", r.stderr)
	}
	for _, k := range []string{"kind", "error", "details"} {
		if _, ok := m[k]; !ok {
			t.Fatalf("error line lacks %q: %q", k, s)
		}
	}
	return m
}

// expectLoginErr is expectErr for the interactive sign-in commands, which
// print human instructions (device code) on stderr before the error line.
func expectLoginErr(t *testing.T, r result, code int, kind string) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimRight(r.stderr, "\n"), "\n")
	r.stderr = lines[len(lines)-1] + "\n"
	return expectErr(t, r, code, kind)
}

func expectErr(t *testing.T, r result, code int, kind string) map[string]any {
	t.Helper()
	if r.code != code {
		t.Fatalf("exit %d, want %d; stderr %q stdout %q", r.code, code, r.stderr, r.stdout)
	}
	m := errLine(t, r)
	if m["kind"] != kind {
		t.Fatalf("kind %v, want %s: %q", m["kind"], kind, r.stderr)
	}
	if r.stdout != "" {
		t.Fatalf("stdout must stay empty on error, got %q", r.stdout)
	}
	return m
}

func expectOK(t *testing.T, r result) {
	t.Helper()
	if r.code != 0 {
		t.Fatalf("exit %d; stderr %q", r.code, r.stderr)
	}
}

func jsonOut(t *testing.T, r result) map[string]any {
	t.Helper()
	expectOK(t, r)
	var m map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &m); err != nil {
		t.Fatalf("stdout is not JSON: %q", r.stdout)
	}
	if m["schema_version"] != float64(1) {
		t.Fatalf("schema_version missing: %q", r.stdout)
	}
	return m
}

func (e *env) configPath() string {
	e.t.Helper()
	r := e.run("config", "path")
	expectOK(e.t, r)
	return strings.TrimSpace(r.stdout)
}
