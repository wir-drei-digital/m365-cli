package e2e

import (
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

func TestVersionCommandsUnknown(t *testing.T) {
	e := newEnv(t)
	r := e.run("version")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "m365 ") {
		t.Fatalf("version %q", r.stdout)
	}

	cat := jsonOut(t, e.run("commands", "--json"))
	cmds := cat["commands"].([]any)
	seen := map[string]map[string]any{}
	for _, c := range cmds {
		m := c.(map[string]any)
		seen[m["command"].(string)] = m
		for _, k := range []string{"command", "class", "scopes", "summary"} {
			if _, ok := m[k]; !ok {
				t.Fatalf("catalog entry lacks %s: %v", k, m)
			}
		}
	}
	if me := seen["me"]; me["class"] != "read" || me["method"] != "GET" || me["path"] != "/me" {
		t.Fatalf("me entry %v", me)
	}
	if seen["api"]["class"] != "by_path" || seen["auth login"] == nil {
		t.Fatal("catalog misses commands")
	}

	m := expectErr(t, e.run("frobnicate"), 2, "usage")
	if _, ok := m["status"]; ok {
		t.Fatal("status is omitted when no HTTP response was involved")
	}
	expectErr(t, e.run(), 2, "usage")
	expectErr(t, e.run("me", "--no-such-flag"), 2, "usage")
}

func TestConfigAndAccounts(t *testing.T) {
	e := newEnv(t)
	path := e.configPath()
	if !filepath.IsAbs(path) || !strings.HasPrefix(path, e.home) {
		t.Fatalf("config path %q must be inside the isolated HOME", path)
	}
	expectOK(t, e.run("config", "set", "account.work.login", "someone@example.com"))
	expectOK(t, e.run("config", "set", "account.work.mailboxes.office", "office@example.com"))
	expectOK(t, e.run("config", "set", "account.work.policy.send", "true"))
	expectOK(t, e.run("config", "set", "timezone", "Europe/Zurich"))
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		di, _ := os.Stat(filepath.Dir(path))
		if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
			t.Fatalf("modes %v %v", fi.Mode().Perm(), di.Mode().Perm())
		}
	}
	accts := jsonOut(t, e.run("accounts", "--json"))["accounts"].([]any)
	a := accts[0].(map[string]any)
	if len(accts) != 1 || a["name"] != "work" || a["default"] != true || a["policy"].(map[string]any)["send"] != true {
		t.Fatalf("accounts %v", accts)
	}
	r := e.run("accounts")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "* work") {
		t.Fatalf("text %q", r.stdout)
	}

	expectOK(t, e.run("config", "unset", "account.work.policy.send"))
	expectOK(t, e.run("config", "unset", "account.work.mailboxes.office"))
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "office@example.com") || strings.Contains(string(raw), `"send": true`) {
		t.Fatalf("unset: %s", raw)
	}
	m := expectErr(t, e.run("config", "set", "BEXIO_TOKEN", "x"), 2, "usage")
	if !strings.Contains(m["error"].(string), "account.<name>.login") {
		t.Fatalf("names valid keys: %v", m["error"])
	}
	expectErr(t, e.run("config", "set", "account.work.storage", "cloud"), 2, "usage")

	// M365_CONFIG relocates the file.
	alt := filepath.Join(t.TempDir(), "alt", "config.json")
	r = e.set("M365_CONFIG=" + alt).run("config", "path")
	expectOK(t, r)
	if strings.TrimSpace(r.stdout) != alt {
		t.Fatalf("M365_CONFIG: %q", r.stdout)
	}
}

func TestAuthStatusNoNetwork(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	e := newEnv(t).set("M365_GRAPH_BASE_URL="+g.URL(), "M365_ALLOW_CUSTOM_BASE=1")
	st := jsonOut(t, e.run("auth", "status"))
	missing := st["missing"].([]any)
	if st["mode"] != "local" || st["signed_in"] != false || len(missing) == 0 || st["hint"] == "" {
		t.Fatalf("status %v", st)
	}
	if strings.Count(e.run("auth", "status").stdout, "\n") != 1 {
		t.Fatal("status is exactly one line")
	}
	if n := len(g.Requests()); n != 0 {
		t.Fatalf("auth status made %d requests", n)
	}
}

func TestGuardrailsRefuseWithoutRequests(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	e := newEnv(t).set("M365_GRAPH_BASE_URL="+g.URL(), "M365_ALLOW_CUSTOM_BASE=1", "M365_CLIENT_ID="+testfake.ClientID)
	expectOK(t, e.run("config", "set", "account.work.storage", "file"))

	m := expectErr(t, e.run("api", "DELETE", "/me/messages/x"), 2, "refused")
	if !strings.Contains(m["error"].(string), "--force") {
		t.Fatalf("names --force: %v", m["error"])
	}
	// policy.send is false by default: --force does not help.
	m = expectErr(t, e.run("api", "POST", "/me/sendMail", "--force", "--data", "{}"), 2, "refused")
	if !strings.Contains(m["error"].(string), "policy.send") {
		t.Fatalf("names policy.send: %v", m["error"])
	}
	// An unknown mutation counts as send.
	expectErr(t, e.run("api", "POST", "/me/somethingNew", "--force", "--data", "{}"), 2, "refused")
	// Read-only allows only GET.
	ro := newEnv(t).set("M365_GRAPH_BASE_URL="+g.URL(), "M365_ALLOW_CUSTOM_BASE=1", "M365_READ_ONLY=1")
	expectOK(t, ro.run("config", "set", "account.work.storage", "file"))
	m = expectErr(t, ro.run("api", "POST", "/me/messages", "--data", "{}"), 2, "refused")
	if !strings.Contains(m["error"].(string), "M365_READ_ONLY") {
		t.Fatalf("names the source: %v", m["error"])
	}
	// --force cannot come from the environment.
	expectErr(t, e.set("M365_FORCE=1", "FORCE=1").run("api", "DELETE", "/me/messages/x"), 2, "refused")
	if n := len(g.Requests()); n != 0 {
		t.Fatalf("refusals sent %d requests", n)
	}
}

func TestCustomBaseNeedsOptIn(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	e := newEnv(t).set("M365_GRAPH_BASE_URL=" + g.URL())
	expectOK(t, e.run("config", "set", "account.work.storage", "file"))
	m := expectErr(t, e.run("me"), 2, "usage")
	if !strings.Contains(m["error"].(string), "M365_ALLOW_CUSTOM_BASE") {
		t.Fatalf("%v", m["error"])
	}
	e2 := newEnv(t).set("M365_GRAPH_BASE_URL=http://graph.example.com", "M365_ALLOW_CUSTOM_BASE=1")
	expectOK(t, e2.run("config", "set", "account.work.storage", "file"))
	m = expectErr(t, e2.run("me"), 2, "usage")
	if !strings.Contains(m["error"].(string), "non-HTTPS") {
		t.Fatalf("%v", m["error"])
	}
	if len(g.Requests()) != 0 {
		t.Fatal("nothing sent")
	}
}

func proxyEnv(t *testing.T, g *testfake.Graph) *env {
	return newEnv(t).set("M365_MODE=proxy", "M365_URL="+g.URL())
}

func TestProxyMode(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	e := proxyEnv(t, g)
	me := jsonOut(t, e.run("me", "--json"))
	if me["display_name"] != "Test User" {
		t.Fatalf("me %v", me)
	}
	r := e.run("api", "GET", "/me/mailFolders")
	expectOK(t, r)
	for _, req := range g.Requests() {
		if req.Authorization != "" {
			t.Fatalf("proxy mode sent Authorization %q", req.Authorization)
		}
		if !strings.Contains(req.Prefer, "ImmutableId") {
			t.Fatal("Prefer header")
		}
	}
	expectErr(t, e.run("auth", "login"), 2, "refused")
	expectErr(t, e.run("config", "set", "lang", "de"), 2, "refused")
	expectErr(t, e.run("api", "POST", "/me/messages/x/move", "--data", "{}"), 2, "refused")
	st := jsonOut(t, e.run("auth", "status"))
	if st["mode"] != "proxy" || st["proxy_url_set"] != true {
		t.Fatalf("status %v", st)
	}

	noURL := newEnv(t).set("M365_MODE=proxy")
	expectErr(t, noURL.run("me"), 1, "auth")
}

func TestProxyOnlyBuild(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-tags", "proxyonly", "github.com/wir-drei-digital/m365-cli/cmd/m365").CombinedOutput()
	if err != nil {
		t.Fatalf("go list: %v\n%s", err, out)
	}
	for _, bad := range []string{"microsoft-authentication-library-for-go", "go-keyring", "m365-cli/internal/auth", "m365-cli/internal/store"} {
		if strings.Contains(string(out), bad) {
			t.Errorf("proxyonly build links %s", bad)
		}
	}
	full, _ := exec.Command("go", "list", "-deps", "github.com/wir-drei-digital/m365-cli/cmd/m365").CombinedOutput()
	if !strings.Contains(string(full), "microsoft-authentication-library-for-go") {
		t.Fatal("the default build must contain MSAL (sanity check of this test)")
	}

	g := testfake.NewGraph()
	defer g.Close()
	e := newEnv(t).set("M365_URL=" + g.URL()) // no M365_MODE: proxyonly is always proxy
	e.bin = binProxyOnly
	me := jsonOut(t, e.run("me", "--json"))
	if me["display_name"] != "Test User" || g.Requests()[0].Authorization != "" {
		t.Fatalf("me %v", me)
	}
	expectErr(t, e.run("auth", "login"), 2, "refused")
	v := jsonOut(t, e.run("version", "--json"))
	if v["build"] != "proxyonly" {
		t.Fatalf("version %v", v)
	}
	e2 := newEnv(t)
	e2.bin = binProxyOnly
	expectErr(t, e2.run("me"), 1, "auth")
}

func TestRedirectRefused(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		http.Redirect(w, r, "https://elsewhere.example.com/v1.0/me", http.StatusFound)
		return true
	})
	m := expectErr(t, proxyEnv(t, g).run("me"), 1, "validation")
	if m["status"] != float64(302) || !strings.Contains(m["error"].(string), "elsewhere.example.com") {
		t.Fatalf("%v", m)
	}
	if len(g.Requests()) != 1 {
		t.Fatal("not followed")
	}
}

func TestRetryAfterThenSuccess(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	var n atomic.Int32
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(429)
			w.Write([]byte(`{"error":{"code":"ApplicationThrottled","message":"invented"}}`))
			return true
		}
		return false
	})
	start := time.Now()
	r := proxyEnv(t, g).run("me")
	expectOK(t, r)
	if time.Since(start) < time.Second || len(g.Requests()) != 2 {
		t.Fatalf("must wait Retry-After; took %s, %d requests", time.Since(start), len(g.Requests()))
	}
}

func TestRateLimitedThenFastFail(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Retry-After", "1")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(429)
		w.Write([]byte(`{"error":{"code":"ApplicationThrottled","message":"invented"}}`))
		return true
	})
	e := proxyEnv(t, g)
	m := expectErr(t, e.run("me"), 1, "rate_limited")
	if m["status"] != float64(429) || len(g.Requests()) != 3 {
		t.Fatalf("%v after %d requests", m, len(g.Requests()))
	}
	m = expectErr(t, e.run("me"), 1, "rate_limited")
	if _, ok := m["status"]; ok || len(g.Requests()) != 3 {
		t.Fatalf("the next call must fail fast without a request: %v, %d", m, len(g.Requests()))
	}
	st := jsonOut(t, e.run("auth", "status"))
	if st["throttled_until"] == nil {
		t.Fatalf("status remembers the throttle: %v", st)
	}
	time.Sleep(2100 * time.Millisecond)
	g.SetHandler(nil)
	expectOK(t, e.run("me"))
}

func TestInitNeedsTerminal(t *testing.T) {
	expectErr(t, newEnv(t).run("init"), 2, "usage")
}

func TestGermanMessages(t *testing.T) {
	m := expectErr(t, newEnv(t).set("M365_LANG=de").run("config", "set", "lang", "fr"), 2, "usage")
	if !strings.Contains(m["error"].(string), "muss") {
		t.Fatalf("%v", m["error"])
	}
}

// A sandbox may have no HOME and no config directory at all. Proxy mode and
// the proxyonly build must still work there, with throttle memory off.
func TestProxyWithoutHome(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	minimal := []string{"M365_URL=" + g.URL()}
	if v := os.Getenv("SYSTEMROOT"); v != "" { // Windows needs it for sockets
		minimal = append(minimal, "SYSTEMROOT="+v)
	}
	for _, tc := range []struct {
		bin  string
		vars []string
	}{
		{binProxyOnly, minimal},
		{binDefault, append([]string{"M365_MODE=proxy"}, minimal...)},
	} {
		e := &env{t: t, bin: tc.bin, vars: tc.vars}
		me := jsonOut(t, e.run("me", "--json"))
		if me["display_name"] != "Test User" {
			t.Fatalf("%s: %v", tc.bin, me)
		}
		st := jsonOut(t, e.run("auth", "status"))
		if st["mode"] != "proxy" {
			t.Fatalf("status %v", st)
		}
	}
}
