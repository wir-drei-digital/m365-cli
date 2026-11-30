package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

// loginEnv points the binary at the fake identity provider and the fake
// Graph. The account uses file storage, so the OS keychain is never touched.
func loginEnv(t *testing.T, idp *testfake.IdP, g *testfake.Graph) *env {
	t.Helper()
	e := newEnv(t).set(
		"M365_ALLOW_CUSTOM_BASE=1",
		"M365_AUTHORITY_HOST="+idp.URL(),
		"M365_GRAPH_BASE_URL="+g.URL(),
		"M365_CLIENT_ID="+testfake.ClientID,
	)
	expectOK(t, e.run("config", "set", "account.work.storage", "file"))
	return e
}

// The whole local path as a user walks it: device code sign-in against
// "organizations", the tenant pinned afterwards, a silent refresh against the
// tenant authority, GET /me with the fresh token, status, logout.
func TestLoginDeviceCodeEndToEnd(t *testing.T) {
	idp := testfake.NewIdP(60) // expires within MSAL's 5 min window: every call refreshes
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	e := loginEnv(t, idp, g)

	r := e.run("auth", "login", "--device-code", "--json")
	out := jsonOut(t, r)
	if out["account"] != "work" || out["login"] != testfake.Username || out["tenant"] != testfake.TenantID || out["storage"] != "file" {
		t.Fatalf("login output %v", out)
	}
	if !strings.Contains(r.stderr, "TESTCODE1") {
		t.Fatalf("device code instructions must go to stderr: %q", r.stderr)
	}
	if idp.Count("POST /organizations/oauth2/v2.0/devicecode") != 1 || idp.Count("POST /organizations/oauth2/v2.0/token") < 1 {
		t.Fatalf("first sign-in must use organizations: %v", idp.Requests())
	}

	// The cache is a 0600 file holding the tokens; the config holds ids only.
	cfgPath := e.configPath()
	cache := filepath.Join(filepath.Dir(cfgPath), "tokens", "work.json")
	fi, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600 {
		t.Fatalf("cache mode %v", fi.Mode().Perm())
	}
	cfg, _ := os.ReadFile(cfgPath)
	if strings.Contains(string(cfg), "access-token") || strings.Contains(string(cfg), "refresh-token") {
		t.Fatal("tokens must not be in the config file")
	}
	if !strings.Contains(string(cfg), testfake.TenantID) || !strings.Contains(string(cfg), testfake.UserOID) {
		t.Fatalf("tenant and home account id must be pinned: %s", cfg)
	}

	before := idp.Count("/" + testfake.TenantID + "/oauth2/v2.0/token")
	me := jsonOut(t, e.run("me", "--json"))
	if me["user_principal_name"] != testfake.Username || me["display_name"] != "Test User" {
		t.Fatalf("me %v", me)
	}
	if idp.Count("/"+testfake.TenantID+"/oauth2/v2.0/token") != before+1 {
		t.Fatalf("silent refresh must use the tenant authority: %v", idp.Requests())
	}
	reqs := g.Requests()
	last := reqs[len(reqs)-1]
	if !strings.HasPrefix(last.Authorization, "Bearer access-token-") {
		t.Fatalf("Graph got %q", last.Authorization)
	}
	if !strings.Contains(last.Prefer, `IdType="ImmutableId"`) {
		t.Fatalf("Prefer %q", last.Prefer)
	}
	if last.RawQuery != "%24select=displayName%2CuserPrincipalName%2Cmail%2Cid" {
		t.Fatalf("query %q", last.RawQuery)
	}

	// The raw escape hatch uses the same path.
	r = e.run("api", "GET", "/me/mailFolders")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Inbox") {
		t.Fatalf("api stdout %q", r.stdout)
	}
	if idp.StaleRefreshes() != 0 {
		t.Fatal("a rotated-out refresh token was presented")
	}

	st := jsonOut(t, e.run("auth", "status"))
	if st["signed_in"] != true || len(st["missing"].([]any)) != 0 || st["storage"] != "file" {
		t.Fatalf("status %v", st)
	}

	r = e.run("auth", "logout")
	expectOK(t, r)
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("logout must remove the cache")
	}
	st = jsonOut(t, e.run("auth", "status"))
	if st["signed_in"] != false || !strings.Contains(st["hint"].(string), "auth login") {
		t.Fatalf("status after logout %v", st)
	}
	cfg, _ = os.ReadFile(cfgPath)
	if strings.Contains(string(cfg), testfake.UserOID) || !strings.Contains(string(cfg), testfake.Username) {
		t.Fatalf("logout keeps the login and forgets the ids: %s", cfg)
	}
	expectErr(t, e.run("me"), 1, "auth")
}

// Without any account, login creates one named after the login's local part
// and makes it the default.
func TestLoginCreatesAccount(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	e := newEnv(t).set(
		"M365_ALLOW_CUSTOM_BASE=1", "M365_AUTHORITY_HOST="+idp.URL(),
		"M365_GRAPH_BASE_URL="+g.URL(), "M365_CLIENT_ID="+testfake.ClientID,
	)
	// Pin file storage through the account the login will create, so the
	// binary never reaches the real OS keychain. Creating the account from a
	// truly empty config (storage auto) is covered in-process with
	// store.MemKeychain: internal/cli TestLoginBrowserAndKeychainStorage.
	expectOK(t, e.run("config", "set", "account.someone.storage", "file"))
	expectOK(t, e.run("config", "unset", "default_account"))
	// One account and no default: it is still chosen.
	out := jsonOut(t, e.run("auth", "login", "--device-code", "--json"))
	if out["account"] != "someone" {
		t.Fatalf("account %v", out["account"])
	}
	accts := jsonOut(t, e.run("accounts", "--json"))
	list := accts["accounts"].([]any)
	if len(list) != 1 || list[0].(map[string]any)["signed_in"] != true {
		t.Fatalf("accounts %v", accts)
	}
}

// A configured login protects against storing someone else's tokens.
func TestLoginWrongAccountRefused(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	e := loginEnv(t, idp, g)
	expectOK(t, e.run("config", "set", "account.work.login", "other@example.com"))

	m := expectLoginErr(t, e.run("auth", "login", "--device-code"), 2, "refused")
	msg := m["error"].(string)
	if !strings.Contains(msg, testfake.Username) || !strings.Contains(msg, "other@example.com") {
		t.Fatalf("the message must name both accounts: %q", msg)
	}
	cache := filepath.Join(filepath.Dir(e.configPath()), "tokens", "work.json")
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("nothing may be stored for the wrong account")
	}
}

func TestLoginConsentRequired(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	idp.SetConsentRequired(true)
	e := loginEnv(t, idp, g)

	m := expectLoginErr(t, e.run("auth", "login", "--device-code"), 1, "consent_required")
	if !strings.Contains(m["error"].(string), "auth consent-url") {
		t.Fatalf("message must name auth consent-url: %v", m["error"])
	}
	if d, _ := m["details"].(map[string]any); d["aadsts"] != "AADSTS65001" {
		t.Fatalf("details %v", m["details"])
	}
}

// An expired refresh token (90 days unused) asks for a new sign-in.
func TestSilentRefreshExpired(t *testing.T) {
	idp := testfake.NewIdP(60)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	e := loginEnv(t, idp, g)
	expectOK(t, e.run("auth", "login", "--device-code"))
	idp.SetRefreshError("AADSTS700082")

	m := expectErr(t, e.run("me"), 1, "auth")
	if !strings.Contains(m["error"].(string), "auth login") {
		t.Fatalf("message %v", m["error"])
	}
	for _, r := range g.Requests() {
		if r.Path == "/v1.0/me" {
			t.Fatal("no Graph request without a token")
		}
	}
}

// Enabling sending adds Mail.Send; until the next sign-in, status names the
// missing scope and Graph commands refuse to run with a stale grant.
func TestScopeChangeNeedsLogin(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	e := loginEnv(t, idp, g)
	expectOK(t, e.run("auth", "login", "--device-code"))
	expectOK(t, e.run("config", "set", "account.work.policy.send", "true"))

	st := jsonOut(t, e.run("auth", "status"))
	missing := st["missing"].([]any)
	if len(missing) != 1 || missing[0] != "scope:Mail.Send" || !strings.Contains(st["hint"].(string), "auth login") {
		t.Fatalf("status %v", st)
	}
	expectErr(t, e.run("me"), 1, "auth")
}
