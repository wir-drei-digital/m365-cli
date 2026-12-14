//go:build !proxyonly

package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/store"
	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

// noKeychain fails the test on any keychain access: unit tests never touch
// the real OS keychain, and those that need one inject store.MemKeychain.
type noKeychain struct{ t *testing.T }

func (k noKeychain) Get(string, string) (string, error) {
	k.t.Error("real keychain path reached")
	return "", store.ErrNotFound
}
func (k noKeychain) Set(string, string, string) error {
	k.t.Error("real keychain path reached")
	return nil
}
func (k noKeychain) Delete(string, string) error { k.t.Error("real keychain path reached"); return nil }

func defaultTestLocal(t *testing.T, a *app) { a.local = &local{a: a, keychain: noKeychain{t}} }

func (ta *testApp) configPath() string { return ta.env["M365_CONFIG"] }

// The catalog is public API: any change to a class, scope or path shows up
// as a diff of this golden file in review. Regenerate with
// UPDATE_GOLDEN=1 go test ./internal/cli -run TestCatalogGolden.
func TestCatalogGolden(t *testing.T) {
	var buf bytes.Buffer
	if err := json.Indent(&buf, []byte(newTestApp(t).run("commands", "--json").ok(t).stdout), "", "  "); err != nil {
		t.Fatal(err)
	}
	got := buf.String()
	path := filepath.Join("testdata", "catalog.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(path, []byte(got), 0o644)
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Fatalf("catalog changed; review and run with UPDATE_GOLDEN=1\n got: %s\nwant: %s", got, want)
	}
}

// Every runnable command is in the registry and every registry entry is a
// command, so the catalog cannot drift from the tree.
func TestRegistryMatchesTree(t *testing.T) {
	a := &app{res: &config.Resolved{File: &config.Config{}}, lang: "en"}
	a.local = newLocal(a)
	var leaves []string
	var walk func(c *cobra.Command, prefix string)
	walk = func(c *cobra.Command, prefix string) {
		for _, sub := range c.Commands() {
			if !sub.IsAvailableCommand() {
				continue
			}
			name := strings.TrimSpace(prefix + " " + sub.Name())
			if sub.HasAvailableSubCommands() {
				// A group that is also a command of its own (categories,
				// rules) is in the registry too.
				if sub.Annotations[annotationRunnable] == "true" {
					leaves = append(leaves, name)
				}
				walk(sub, name)
				continue
			}
			leaves = append(leaves, name)
		}
	}
	walk(a.newRoot(), "")
	sort.Strings(leaves)
	var reg []string
	for _, s := range registry {
		reg = append(reg, s.Command)
		if s.Class == "" || s.Scopes == nil || s.Summary == "" {
			t.Errorf("%s: incomplete registry entry", s.Command)
		}
	}
	if strings.Join(leaves, ",") != strings.Join(reg, ",") {
		t.Fatalf("tree %v\nregistry %v", leaves, reg)
	}
}

func TestVersionAndUnknown(t *testing.T) {
	ta := newTestApp(t)
	if o := ta.run("version").ok(t); o.stdout != "m365 dev\n" {
		t.Fatalf("%q", o.stdout)
	}
	if m := ta.run("version", "--json").json(t); m["version"] != "dev" || m["build"] != "default" {
		t.Fatalf("%v", m)
	}
	ta.run("nope").wantErr(t, 2, "usage")
	ta.run("completion", "bash").wantErr(t, 2, "usage")
	ta.run().wantErr(t, 2, "usage")
	ta.run("auth").wantErr(t, 2, "usage")
	ta.run("me", "--bogus").wantErr(t, 2, "usage")
	ta.run("config", "set", "onlykey").wantErr(t, 2, "usage")
}

func TestConfigCommands(t *testing.T) {
	ta := newTestApp(t)
	if o := ta.run("config", "path").ok(t); strings.TrimSpace(o.stdout) != ta.configPath() {
		t.Fatalf("path %q", o.stdout)
	}
	ta.run("config", "set", "account.work.login", "someone@example.com").ok(t)
	ta.run("config", "set", "account.work.mailboxes.office", "office@example.com").ok(t)
	ta.run("config", "set", "account.private.storage", "file").ok(t)
	m := ta.run("accounts", "--json").json(t)
	list := m["accounts"].([]any)
	if len(list) != 2 {
		t.Fatalf("%v", m)
	}
	first := list[1].(map[string]any)
	if first["name"] != "work" || first["default"] != true || first["login"] != "someone@example.com" {
		t.Fatalf("work: %v", first)
	}
	o := ta.run("accounts").ok(t)
	if !strings.Contains(o.stdout, "* work") || !strings.Contains(o.stdout, "  private") {
		t.Fatalf("text: %q", o.stdout)
	}
	e := ta.run("config", "set", "account.work.colour", "blue").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), "account.<name>.policy.send") {
		t.Fatalf("names valid keys: %v", e["error"])
	}
	ta.run("config", "unset", "account.private").ok(t)
	if m := ta.run("accounts", "--json").json(t); len(m["accounts"].([]any)) != 1 {
		t.Fatal("unset account")
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(ta.configPath())
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", fi.Mode().Perm())
		}
	}
	// German messages.
	ta.env["M365_LANG"] = "de"
	if e := ta.run("config", "set", "lang", "fr").wantErr(t, 2, "usage"); !strings.Contains(e["error"].(string), "muss en oder de sein") {
		t.Fatalf("de: %v", e["error"])
	}
}

func TestCorruptConfig(t *testing.T) {
	ta := newTestApp(t)
	os.MkdirAll(filepath.Dir(ta.configPath()), 0o700)
	os.WriteFile(ta.configPath(), []byte("{"), 0o600)
	e := ta.run("accounts").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), ta.configPath()) {
		t.Fatalf("names the path: %v", e["error"])
	}
}

func TestStatusStates(t *testing.T) {
	ta := newTestApp(t)
	m := ta.run("auth", "status").json(t)
	if m["mode"] != "local" || m["signed_in"] != false || !strings.Contains(m["hint"].(string), "auth login") {
		t.Fatalf("empty: %v", m)
	}
	missing := m["missing"].([]any)
	if len(missing) != 2 || missing[0] != "client_id" || missing[1] != "sign_in" {
		t.Fatalf("missing %v", missing)
	}

	ta.env["M365_CLIENT_ID"] = testfake.ClientID
	ta.run("config", "set", "account.work.storage", "file").ok(t)
	m = ta.run("auth", "status").json(t)
	if m["client_id_set"] != true || m["account"] != "work" || len(m["missing"].([]any)) != 1 || m["storage"] != "file" {
		t.Fatalf("configured, not signed in: %v", m)
	}

	ta.env["M365_READ_ONLY"] = "1"
	if m := ta.run("auth", "status").json(t); m["read_only"] != true {
		t.Fatal("read_only")
	}

	ta.env = map[string]string{"M365_CONFIG": ta.configPath(), "M365_MODE": "proxy"}
	m = ta.run("auth", "status").json(t)
	if m["mode"] != "proxy" || m["proxy_url_set"] != false || m["missing"].([]any)[0] != "M365_URL" {
		t.Fatalf("proxy: %v", m)
	}
	ta.env["M365_URL"] = "http://127.0.0.1:1"
	if m := ta.run("auth", "status").json(t); m["proxy_url_set"] != true || len(m["missing"].([]any)) != 0 {
		t.Fatalf("proxy with url: %v", m)
	}
}

func TestConsentURL(t *testing.T) {
	ta := newTestApp(t)
	ta.run("auth", "consent-url", "--tenant", "example.com").wantErr(t, 2, "usage") // no client id
	ta.env["M365_CLIENT_ID"] = testfake.ClientID
	ta.run("auth", "consent-url").wantErr(t, 2, "usage")
	ta.run("config", "set", "account.work.policy.send", "true").ok(t)
	o := ta.run("auth", "consent-url", "--tenant", "example.com").ok(t)
	u := strings.TrimSpace(o.stdout)
	if !strings.HasPrefix(u, "https://login.microsoftonline.com/example.com/v2.0/adminconsent?") ||
		!strings.Contains(u, "client_id="+testfake.ClientID) ||
		!strings.Contains(u, "https%3A%2F%2Fgraph.microsoft.com%2FMail.Send") ||
		strings.Contains(u, "Shared") {
		t.Fatalf("url %q", u)
	}
}

// riskApp is an app whose account has the given policy, with a fake Graph
// that counts requests.
func riskApp(t *testing.T, policy string, kv ...string) (*testApp, *testfake.Graph) {
	g := testfake.NewGraph()
	t.Cleanup(g.Close)
	ta := newTestApp(t, append([]string{"M365_MODE=proxy", "M365_URL=" + g.URL()}, kv...)...)
	if policy != "" {
		os.MkdirAll(filepath.Dir(ta.configPath()), 0o700)
		os.WriteFile(ta.configPath(), []byte(`{"default_account":"work","accounts":{"work":{"policy":`+policy+`}}}`), 0o600)
	}
	return ta, g
}

func TestCheckRiskMatrix(t *testing.T) {
	cases := []struct {
		name    string
		mode    string
		class   string
		leaves  bool
		ro      bool
		policy  config.Policy
		force   bool
		refused bool
	}{
		{"read always", config.ModeLocal, ClassRead, false, true, config.Policy{}, false, false},
		{"write ok", config.ModeLocal, ClassWrite, false, false, config.Policy{}, false, false},
		{"write read-only", config.ModeLocal, ClassWrite, false, true, config.Policy{}, false, true},
		{"delete needs force", config.ModeLocal, ClassDelete, false, false, config.Policy{}, false, true},
		{"delete forced", config.ModeLocal, ClassDelete, false, false, config.Policy{}, true, false},
		{"send policy off even forced", config.ModeLocal, ClassSend, true, false, config.Policy{}, true, true},
		{"send needs force", config.ModeLocal, ClassSend, true, false, config.Policy{Send: true}, false, true},
		{"send allowed", config.ModeLocal, ClassSend, true, false, config.Policy{Send: true}, true, false},
		{"send policy read-only", config.ModeLocal, ClassSend, true, false, config.Policy{Send: true, ReadOnly: true}, true, true},
		{"proxy refuses send", config.ModeProxy, ClassSend, true, false, config.Policy{Send: true}, true, true},
		{"proxy refuses moves", config.ModeProxy, ClassWrite, true, false, config.Policy{}, false, true},
		{"proxy allows drafts", config.ModeProxy, ClassWrite, false, false, config.Policy{}, false, false},
		{"proxy allows delete with force", config.ModeProxy, ClassDelete, false, false, config.Policy{}, true, false},
	}
	for _, tc := range cases {
		a := &app{lang: "en", res: &config.Resolved{Mode: tc.mode, ReadOnlyEnv: tc.ro, File: &config.Config{}}}
		cmd := &cobra.Command{}
		cmd.Flags().Bool("force", tc.force, "")
		err := a.checkRisk(cmd, "x", tc.class, tc.leaves, &config.Account{Policy: tc.policy})
		if (err != nil) != tc.refused {
			t.Errorf("%s: %v", tc.name, err)
		}
		if err != nil && !strings.Contains(err.Error(), "nothing was sent") {
			t.Errorf("%s: refusals say nothing was sent: %v", tc.name, err)
		}
	}
}

func TestClassifyAPI(t *testing.T) {
	cases := []struct {
		method, path, class string
		leaves              bool
	}{
		{"GET", "/me/messages", ClassRead, false},
		{"GET", "/anything/at/all", ClassRead, false},
		{"POST", "/me/calendar/getSchedule", ClassRead, false},
		{"POST", "/me/translateExchangeIds", ClassRead, false},
		{"POST", "/me/messages", ClassWrite, false},
		{"PATCH", "/me/messages/AAMk", ClassWrite, false},
		{"PATCH", "/users/office@example.com/messages/AAMk", ClassWrite, false},
		{"POST", "/me/messages/AAMk/createReply", ClassWrite, false},
		{"POST", "/me/messages/AAMk/move", ClassDelete, true},
		{"POST", "/me/mailFolders/AAMk/move", ClassDelete, true},
		{"DELETE", "/me/messages/AAMk", ClassDelete, false},
		{"POST", "/me/messages/AAMk/send", ClassSend, true},
		{"POST", "/users/office@example.com/messages/AAMk/send", ClassSend, true},
		{"POST", "/v1.0/me/sendMail", ClassSend, true},
		{"POST", "/me/sendMail?x=1", ClassSend, true},
		{"POST", "/me/events", ClassSend, true},
		{"DELETE", "/me/events/AAMk", ClassSend, true},
		{"POST", "/me/events/AAMk/accept", ClassSend, true},
		{"POST", "/me/somethingNew", ClassSend, true},
		{"PUT", "/me/messages/AAMk", ClassSend, true},
		{"DELETE", "/me/unknown/thing", ClassSend, true},
	}
	for _, tc := range cases {
		class, leaves, _ := classifyAPI(tc.method, tc.path)
		if class != tc.class || leaves != tc.leaves {
			t.Errorf("%s %s = %s/%v, want %s/%v", tc.method, tc.path, class, leaves, tc.class, tc.leaves)
		}
	}
}

func TestAPIGuardrailsSendNothing(t *testing.T) {
	ta, g := riskApp(t, `{"send":false}`)
	ta.run("api", "DELETE", "/me/messages/x").wantErr(t, 2, "refused")
	ta.run("api", "POST", "/me/unknown", "--data", "{}").wantErr(t, 2, "refused")
	ta.run("api", "POST", "/me/sendMail", "--force", "--data", "{}").wantErr(t, 2, "refused")
	ta.run("api", "POST", "/me/messages/x/move", "--data", "{}").wantErr(t, 2, "refused") // proxy: moves
	ta.env["M365_READ_ONLY"] = "1"
	e := ta.run("api", "POST", "/me/calendar/getSchedule", "--data", "{}").wantErr(t, 2, "refused")
	if !strings.Contains(e["error"].(string), "only GET") {
		t.Fatalf("%v", e["error"])
	}
	if n := len(g.Requests()); n != 0 {
		t.Fatalf("%d requests sent", n)
	}
	// GET still works in read-only mode.
	if o := ta.run("api", "GET", "/me").ok(t); !strings.Contains(o.stdout, "Test User") {
		t.Fatalf("%q", o.stdout)
	}
}

func TestAPIRequests(t *testing.T) {
	ta, g := riskApp(t, `{"send":false}`)
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != "GET" {
			w.WriteHeader(204)
			return true
		}
		return false
	})
	ta.run("api", "DELETE", "/me/messages/x", "--force").ok(t)
	ta.run("api", "PATCH", "/me/messages/x", "--data", `{"isRead":true}`).ok(t)
	ta.run("api", "GET", "/v1.0/me", "--query", "$select=id", "--query", "$top=1").ok(t)
	reqs := g.Requests()
	if len(reqs) != 3 || reqs[0].Method != "DELETE" || reqs[1].Body != `{"isRead":true}` ||
		reqs[2].Path != "/v1.0/me" || reqs[2].RawQuery != "%24select=id&%24top=1" {
		t.Fatalf("%+v", reqs)
	}
	for _, r := range reqs {
		if r.Authorization != "" {
			t.Fatal("proxy mode sends no Authorization")
		}
	}

	f := filepath.Join(t.TempDir(), "body.json")
	os.WriteFile(f, []byte(`{"a":1}`), 0o600)
	ta.run("api", "PATCH", "/me/messages/x", "--data", "@"+f).ok(t)
	ta.stdin = `{"b":2}`
	ta.run("api", "PATCH", "/me/messages/x", "--data", "-").ok(t)
	reqs = g.Requests()
	if reqs[3].Body != `{"a":1}` || reqs[4].Body != `{"b":2}` {
		t.Fatalf("bodies %q %q", reqs[3].Body, reqs[4].Body)
	}
	ta.run("api", "PATCH", "/me/messages/x", "--data", "{nope").wantErr(t, 2, "usage")
	ta.run("api", "FETCH", "/me").wantErr(t, 2, "usage")
	ta.run("api", "GET", "me").wantErr(t, 2, "usage")
	ta.run("api", "GET", "/beta/me").wantErr(t, 2, "usage")
	ta.run("api", "GET", "/me", "--query", "novalue").wantErr(t, 2, "usage")
}

func TestProxyRefusesAdmin(t *testing.T) {
	ta := newTestApp(t, "M365_MODE=proxy", "M365_URL=http://127.0.0.1:1")
	for _, args := range [][]string{
		{"auth", "login"}, {"auth", "logout"}, {"config", "set", "lang", "de"},
		{"config", "unset", "lang"}, {"init"},
	} {
		ta.run(args...).wantErr(t, 2, "refused")
	}
	if _, err := os.Stat(ta.configPath()); !os.IsNotExist(err) {
		t.Fatal("nothing written in proxy mode")
	}
	ta.env["M365_URL"] = ""
	ta.run("me").wantErr(t, 1, "auth")
}

func TestMeProxyAndVerbose(t *testing.T) {
	ta, g := riskApp(t, "")
	o := ta.run("me", "--verbose").ok(t)
	if o.stdout != "Test User <someone@example.com>\n" {
		t.Fatalf("%q", o.stdout)
	}
	if !strings.Contains(o.stderr, "GET /me -> 200") || strings.Contains(o.stderr, "someone@example.com") {
		t.Fatalf("verbose %q", o.stderr)
	}
	m := ta.run("me", "--json").json(t)
	if m["display_name"] != "Test User" || m["user_principal_name"] != "someone@example.com" {
		t.Fatalf("%v", m)
	}
	if len(g.Requests()) != 2 {
		t.Fatal("two requests")
	}
}

func TestInitNeedsTerminal(t *testing.T) {
	ta := newTestApp(t)
	e := ta.run("init").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), "terminal") {
		t.Fatalf("%v", e["error"])
	}
}

// localApp wires the fake identity provider and Graph and an in-memory
// keychain into an app.
func localApp(t *testing.T, idp *testfake.IdP, g *testfake.Graph) (*testApp, *store.MemKeychain) {
	kc := &store.MemKeychain{}
	ta := newTestApp(t,
		"M365_ALLOW_CUSTOM_BASE=1", "M365_AUTHORITY_HOST="+idp.URL(),
		"M365_GRAPH_BASE_URL="+g.URL(), "M365_CLIENT_ID="+testfake.ClientID,
	)
	ta.prep = func(a *app) {
		a.local = &local{a: a, keychain: kc, openURL: testfake.Browser(func(err error) { t.Error(err) })}
	}
	return ta, kc
}

func TestInitInteractive(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	ta, kc := localApp(t, idp, g)
	ta.term = true
	ta.stdin = strings.Join([]string{
		"work",                      // account name
		"someone@example.com",       // login
		"bad entry",                 // rejected mailbox line
		"office=office@example.com", // shared mailbox
		"",                          // done with mailboxes
		"n",                         // sending
		"de",                        // language
	}, "\n") + "\n"
	o := ta.run("init", "--device-code").ok(t)
	if !strings.Contains(o.stdout, "Test User") || !strings.Contains(o.stdout, "Fertig") {
		t.Fatalf("stdout %q", o.stdout)
	}
	c, _ := config.Load(ta.configPath())
	a := c.Accounts["work"]
	if a == nil || a.Login != "someone@example.com" || a.Mailboxes["office"] != "office@example.com" ||
		a.Policy.Send || c.Lang != "de" || a.Tenant != testfake.TenantID {
		t.Fatalf("config %+v %+v", c, a)
	}
	if kc.Len() != 1 {
		t.Fatal("auto storage used the (fake) keychain")
	}
	if !strings.Contains(idp.Requests()[1], "devicecode") {
		t.Fatalf("%v", idp.Requests())
	}
	// Shared mailboxes add the .Shared scopes to the sign-in.
	m := ta.run("auth", "status").json(t)
	if !strings.Contains(strings.Join(toStrings(m["scopes"]), " "), "Mail.ReadWrite.Shared") || len(m["missing"].([]any)) != 0 {
		t.Fatalf("status %v", m)
	}
}

func toStrings(v any) []string {
	var out []string
	for _, x := range v.([]any) {
		out = append(out, x.(string))
	}
	return out
}

func TestLoginBrowserAndKeychainStorage(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	ta, kc := localApp(t, idp, g)
	m := ta.run("auth", "login", "--json").json(t)
	if m["account"] != "someone" || m["storage"] != "keychain" || kc.Len() != 1 {
		t.Fatalf("login %v", m)
	}
	if idp.Count("authorize") != 1 || idp.Count("devicecode") != 0 {
		t.Fatalf("browser flow: %v", idp.Requests())
	}
	ta.run("me").ok(t)
	ta.run("auth", "logout").ok(t)
	if kc.Len() != 0 {
		t.Fatal("logout removes the keychain key")
	}
	ta.run("me").wantErr(t, 1, "auth")
}

func TestLoginNeedsClientID(t *testing.T) {
	ta := newTestApp(t)
	e := ta.run("auth", "login").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), "M365_CLIENT_ID") {
		t.Fatalf("hint: %v", e["error"])
	}
}

func TestLoginTwoAccountsNoDefault(t *testing.T) {
	ta := newTestApp(t, "M365_CLIENT_ID="+testfake.ClientID)
	ta.run("config", "set", "account.a.storage", "file").ok(t)
	ta.run("config", "set", "account.b.storage", "file").ok(t)
	ta.run("config", "unset", "default_account").ok(t)
	e := ta.run("auth", "login").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), "--account") {
		t.Fatalf("%v", e["error"])
	}
}

func TestLocalPart(t *testing.T) {
	for in, want := range map[string]string{
		"someone@example.com":    "someone",
		"First.Last@example.com": "first.last",
		"x+tag@example.com":      "xtag",
		"@example.com":           "work",
		"äöü@example.com":        "work",
	} {
		if got := localPart(in); got != want {
			t.Errorf("%q -> %q", in, got)
		}
	}
}

// `api` classifies exactly the path it sends; anything that a client or
// server could reinterpret (fragments, encoded slashes, dot segments) is
// refused before classification.
func TestAPIPathRules(t *testing.T) {
	bad := []string{
		"/me/mailFolders/x#/messages",
		"/me/messages/a%2Fb/send",
		"/me/messages/a%2fb/send",
		"/me/messages/a%5Cb",
		"/me/messages/a%5cb",
		`/me/messages/a\b`,
		"/me/messages/./send",
		"/me/messages/x/../../sendMail",
		"/me/messages/%2e%2e/sendMail",
		"/me/messages/%2E/send",
		"/me/./messages",
	}
	for _, p := range bad {
		if _, _, err := parseAPIPath(p); err == nil {
			t.Errorf("%q must be refused", p)
		}
	}
	good := []struct{ in, path, query string }{
		{"/me/messages/AAMk=/send?x=1", "/me/messages/AAMk=/send", "x=1"},
		{"/me/mailFolders/Inbox Folder/messages", "/me/mailFolders/Inbox%20Folder/messages", ""},
		{"/users/office@example.com/messages", "/users/office@example.com/messages", ""},
		{"/me/messages/a..b", "/me/messages/a..b", ""},
	}
	for _, tc := range good {
		p, q, err := parseAPIPath(tc.in)
		if err != nil || p != tc.path || q != tc.query {
			t.Errorf("%q -> %q %q %v", tc.in, p, q, err)
		}
	}

	ta, g := riskApp(t, `{"send":false}`)
	for _, p := range bad {
		ta.run("api", "POST", p, "--data", "{}").wantErr(t, 2, "usage")
	}
	if len(g.Requests()) != 0 {
		t.Fatal("nothing sent")
	}
	// What is classified is what is sent.
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool { w.WriteHeader(201); return true })
	ta.run("api", "POST", "/me/mailFolders/Inbox Folder/messages?x=1", "--data", "{}").ok(t)
	r := g.Requests()[0]
	if r.Path != "/v1.0/me/mailFolders/Inbox Folder/messages" || r.RawQuery != "x=1" {
		t.Fatalf("sent %+v", r)
	}
}

// One account's throttle does not leak into another account's status.
func TestThrottleScopeInStatus(t *testing.T) {
	ta := newTestApp(t, "M365_CLIENT_ID="+testfake.ClientID)
	ta.run("config", "set", "account.a.storage", "file").ok(t)
	ta.run("config", "set", "account.b.storage", "file").ok(t)
	th := &api.Throttle{Path: filepath.Join(config.StateDir(ta.configPath()), "throttle.json")}
	th.Remember("account:a|me", time.Now().Add(time.Minute))
	if m := ta.run("auth", "status", "--account", "a").json(t); m["throttled_until"] == nil {
		t.Fatalf("a: %v", m)
	}
	if m := ta.run("auth", "status", "--account", "b").json(t); m["throttled_until"] != nil {
		t.Fatalf("b: %v", m)
	}
}

func TestConsentURLAuthorityLoopbackOnly(t *testing.T) {
	ta := newTestApp(t, "M365_CLIENT_ID="+testfake.ClientID, "M365_ALLOW_CUSTOM_BASE=1",
		"M365_AUTHORITY_HOST=https://login.example.com")
	e := ta.run("auth", "consent-url", "--tenant", "example.com").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), "loopback") {
		t.Fatalf("%v", e["error"])
	}
	ta.env["M365_AUTHORITY_HOST"] = "http://127.0.0.1:9"
	if o := ta.run("auth", "consent-url", "--tenant", "example.com").ok(t); !strings.HasPrefix(o.stdout, "http://127.0.0.1:9/example.com/") {
		t.Fatalf("%q", o.stdout)
	}
}

func signedInApp(t *testing.T) (*testApp, string) {
	idp := testfake.NewIdP(3600)
	t.Cleanup(idp.Close)
	g := testfake.NewGraph()
	t.Cleanup(g.Close)
	ta, _ := localApp(t, idp, g)
	ta.run("config", "set", "account.work.storage", "file").ok(t)
	ta.run("auth", "login", "--device-code").ok(t)
	cache := filepath.Join(config.TokenDir(ta.configPath()), "work.json")
	if _, err := os.Stat(cache); err != nil {
		t.Fatal(err)
	}
	return ta, cache
}

// Removing an account removes its tokens too.
func TestUnsetAccountPurgesTokens(t *testing.T) {
	ta, cache := signedInApp(t)
	ta.run("config", "unset", "account.work").ok(t)
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("tokens left behind")
	}
	if config.LoadMeta(config.MetaPath(ta.configPath(), "work")) != nil {
		t.Fatal("metadata left behind")
	}
}

// A different login invalidates the stored sign-in; the same login (any
// case) keeps it.
func TestChangingLoginSignsOut(t *testing.T) {
	ta, cache := signedInApp(t)
	ta.run("config", "set", "account.work.login", "SOMEONE@example.com").ok(t)
	if m := ta.run("auth", "status").json(t); m["signed_in"] != true {
		t.Fatalf("same login: %v", m)
	}
	ta.run("config", "set", "account.work.login", "other@example.com").ok(t)
	c, _ := config.Load(ta.configPath())
	if a := c.Accounts["work"]; a.Tenant != "" || a.HomeAccountID != "" || a.Login != "other@example.com" {
		t.Fatalf("%+v", a)
	}
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("tokens of the old login left behind")
	}
	if m := ta.run("auth", "status").json(t); m["signed_in"] != false {
		t.Fatalf("status %v", m)
	}
}

// Creating an account by setting one of its keys says so on stderr, so a
// typo in the name is visible.
func TestConfigSetNotesNewAccount(t *testing.T) {
	ta := newTestApp(t)
	o := ta.run("config", "set", "account.wrok.storage", "file").ok(t)
	if !strings.Contains(o.stderr, "created account wrok") {
		t.Fatalf("stderr %q", o.stderr)
	}
	if o = ta.run("config", "set", "account.wrok.storage", "auto").ok(t); o.stderr != "" {
		t.Fatalf("no note for an existing account: %q", o.stderr)
	}
	ta.env["M365_LANG"] = "de"
	if o = ta.run("config", "set", "account.work.storage", "file").ok(t); !strings.Contains(o.stderr, "Konto work angelegt") {
		t.Fatalf("de: %q", o.stderr)
	}
}

func TestLoginFallsBackToFileWhenKeychainLocked(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	ta, _ := localApp(t, idp, g)
	kc := &store.MemKeychain{ReadOnly: true}
	prep := ta.prep
	ta.prep = func(a *app) { prep(a); a.local.(*local).keychain = kc }
	o := ta.run("auth", "login", "--device-code", "--json")
	m := o.json(t)
	if m["storage"] != "file" || !strings.Contains(o.stderr, "0600 file") {
		t.Fatalf("%v %q", m, o.stderr)
	}
	ta.run("me").ok(t)
}

// init with a different login removes the previous person's tokens even
// when the new sign-in fails.
func TestInitNewLoginPurgesOldTokens(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	g := testfake.NewGraph()
	defer g.Close()
	ta, _ := localApp(t, idp, g)
	ta.run("config", "set", "account.work.storage", "file").ok(t)
	ta.run("auth", "login", "--device-code").ok(t)
	cache := filepath.Join(config.TokenDir(ta.configPath()), "work.json")
	if _, err := os.Stat(cache); err != nil {
		t.Fatal(err)
	}
	idp.SetConsentRequired(true)
	ta.term = true
	ta.stdin = "work\nother@example.com\n\nn\nen\n"
	ta.run("init", "--device-code").wantErr(t, 1, "consent_required")
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatal("previous tokens left behind")
	}
}
