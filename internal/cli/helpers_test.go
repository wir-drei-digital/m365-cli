package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testApp struct {
	t      *testing.T
	env    map[string]string
	stdin  string
	term   bool
	now    time.Time // fixed clock; zero means the real one
	prep   func(a *app)
	stdout strings.Builder
	stderr strings.Builder
}

func newTestApp(t *testing.T, kv ...string) *testApp {
	ta := &testApp{t: t, env: map[string]string{
		"M365_CONFIG": filepath.Join(t.TempDir(), "m365", "config.json"),
	}}
	for _, s := range kv {
		k, v, _ := strings.Cut(s, "=")
		ta.env[k] = v
	}
	return ta
}

type out struct {
	code           int
	stdout, stderr string
}

func (ta *testApp) run(args ...string) out {
	ta.t.Helper()
	ta.stdout.Reset()
	ta.stderr.Reset()
	a := &app{
		getenv: func(k string) string { return ta.env[k] },
		stdout: &ta.stdout, stderr: &ta.stderr,
		stdin:      strings.NewReader(ta.stdin),
		sleep:      func(time.Duration) {},
		isTerminal: func() bool { return ta.term },
	}
	if !ta.now.IsZero() {
		a.now = func() time.Time { return ta.now }
	}
	if ta.prep != nil {
		ta.prep(a)
	} else {
		defaultTestLocal(ta.t, a)
	}
	code := a.runContext(context.Background(), args)
	return out{code, ta.stdout.String(), ta.stderr.String()}
}

func (o out) err(t *testing.T) map[string]any {
	t.Helper()
	lines := strings.Split(strings.TrimRight(o.stderr, "\n"), "\n")
	var m map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &m); err != nil {
		t.Fatalf("stderr is not a JSON error line: %q", o.stderr)
	}
	return m
}

func (o out) wantErr(t *testing.T, code int, kind string) map[string]any {
	t.Helper()
	if o.code != code {
		t.Fatalf("exit %d, want %d: %s", o.code, code, o.stderr)
	}
	m := o.err(t)
	if m["kind"] != kind {
		t.Fatalf("kind %v, want %s: %s", m["kind"], kind, o.stderr)
	}
	if o.stdout != "" {
		t.Fatalf("stdout must be empty on error: %q", o.stdout)
	}
	return m
}

func (o out) ok(t *testing.T) out {
	t.Helper()
	if o.code != 0 {
		t.Fatalf("exit %d: %s", o.code, o.stderr)
	}
	return o
}

func (o out) json(t *testing.T) map[string]any {
	t.Helper()
	o.ok(t)
	var m map[string]any
	if err := json.Unmarshal([]byte(o.stdout), &m); err != nil {
		t.Fatalf("stdout not JSON: %q", o.stdout)
	}
	if m["schema_version"] != float64(1) {
		t.Fatalf("schema_version: %q", o.stdout)
	}
	return m
}
