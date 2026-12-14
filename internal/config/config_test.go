package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func envMap(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestPathDefaultAndOverride(t *testing.T) {
	dir := t.TempDir()
	old := userConfigDir
	userConfigDir = func() (string, error) { return dir, nil }
	defer func() { userConfigDir = old }()

	p, err := Path(envMap(nil))
	if err != nil || p != filepath.Join(dir, "m365", "config.json") {
		t.Fatalf("default path %q %v", p, err)
	}
	alt := filepath.Join(dir, "alt.json")
	p, _ = Path(envMap(map[string]string{"M365_CONFIG": alt}))
	if p != alt {
		t.Fatalf("override %q", p)
	}
	if StateDir(alt) != filepath.Join(dir, "state") || TokenDir(alt) != filepath.Join(dir, "tokens") {
		t.Fatal("state and tokens live next to the config")
	}
}

func TestLoadMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	c, err := Load(filepath.Join(dir, "none.json"))
	if err != nil || c == nil || len(c.Accounts) != 0 {
		t.Fatalf("missing file: %v %v", c, err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("{nope"), 0o600)
	_, err = Load(bad)
	var ce *Err
	if !errors.As(err, &ce) || ce.MsgKey != "config.corrupt" || ce.Args[0] != bad {
		t.Fatalf("corrupt: %v", err)
	}
}

func TestSaveRoundTripAndPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "m365")
	p := filepath.Join(dir, "config.json")
	c := &Config{Timezone: "Europe/Zurich"}
	a := c.EnsureAccount("work")
	a.Login = "someone@example.com"
	a.Mailboxes = map[string]string{"office": "office@example.com"}
	a.Policy.Send = true
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	got, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, c) {
		t.Fatalf("round trip\n got %+v\nwant %+v", got, c)
	}
	if c.DefaultAccount != "work" {
		t.Fatal("the first account becomes the default")
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(p)
		di, _ := os.Stat(dir)
		if fi.Mode().Perm() != 0o600 || di.Mode().Perm() != 0o700 {
			t.Fatalf("modes file %v dir %v", fi.Mode().Perm(), di.Mode().Perm())
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Fatalf("temp files left behind: %v", entries)
	}
}

func TestResolveEnvPrecedence(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config.json")
	c := &Config{Lang: "en", Timezone: "Europe/Berlin"}
	a := c.EnsureAccount("work")
	a.ClientID = "00000000-0000-0000-0000-00000000000a"
	c.EnsureAccount("private")
	Save(p, c)

	r, err := Resolve(envMap(map[string]string{"M365_CONFIG": p}), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Mode != ModeLocal || r.Lang != "en" || r.Timezone != "Europe/Berlin" || r.GraphBase != DefaultGraphBase {
		t.Fatalf("defaults %+v", r)
	}
	if r.AccountName("") != "work" || r.AccountName("private") != "private" {
		t.Fatal("account selection")
	}
	if r.ClientID(r.Account("work")) != a.ClientID || r.ClientID(r.Account("private")) != DefaultClientID {
		t.Fatal("client id from account")
	}

	r, err = Resolve(envMap(map[string]string{
		"M365_CONFIG": p, "M365_MODE": "proxy", "M365_URL": "http://proxy:8080",
		"M365_ACCOUNT": "private", "M365_READ_ONLY": "1", "M365_LANG": "de_CH.UTF-8",
		"M365_CLIENT_ID":      "00000000-0000-0000-0000-00000000000b",
		"M365_GRAPH_BASE_URL": "http://127.0.0.1:9/", "M365_ALLOW_CUSTOM_BASE": "1",
		"M365_AUTHORITY_HOST": "http://127.0.0.1:8",
	}), false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Mode != ModeProxy || r.ProxyURL != "http://proxy:8080" || !r.ReadOnly(nil) || r.Lang != "de" {
		t.Fatalf("env overlay %+v", r)
	}
	if r.AccountName("") != "private" || r.AccountName("work") != "work" {
		t.Fatal("--account beats M365_ACCOUNT beats default")
	}
	if r.ClientID(r.Account("work")) != "00000000-0000-0000-0000-00000000000b" {
		t.Fatal("M365_CLIENT_ID wins")
	}
	if r.GraphBase != "http://127.0.0.1:9" || !r.CustomGraphBase || !r.AllowCustomBase || r.AuthorityHost != "http://127.0.0.1:8" {
		t.Fatalf("bases %+v", r)
	}
	if !r.FromEnv["M365_MODE"] || r.FromEnv["M365_CONFIG"] {
		// M365_CONFIG is read by Path, not recorded; the rest are.
		t.Fatalf("FromEnv %v", r.FromEnv)
	}

	if _, err := Resolve(envMap(map[string]string{"M365_CONFIG": p, "M365_MODE": "cloud"}), false); err == nil {
		t.Fatal("unknown mode must fail")
	}
}

func TestLangFallback(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.json")
	r, _ := Resolve(envMap(map[string]string{"M365_CONFIG": p, "LANG": "de_DE.UTF-8"}), false)
	if r.Lang != "de" {
		t.Fatal("LANG is the fallback")
	}
	r, _ = Resolve(envMap(map[string]string{"M365_CONFIG": p}), false)
	if r.Lang != "en" {
		t.Fatal("English is the default")
	}
	Save(p, &Config{Lang: "en"})
	r, _ = Resolve(envMap(map[string]string{"M365_CONFIG": p, "LANG": "de_DE.UTF-8"}), false)
	if r.Lang != "en" {
		t.Fatal("config beats LANG")
	}
	r, _ = Resolve(envMap(map[string]string{"M365_CONFIG": p, "M365_LANG": "de"}), false)
	if r.Lang != "de" {
		t.Fatal("M365_LANG beats config")
	}
}

func TestSetUnset(t *testing.T) {
	c := &Config{}
	ok := []struct{ key, val string }{
		{"account.work.login", "someone@example.com"},
		{"account.work.client_id", "00000000-0000-0000-0000-000000000000"},
		{"account.work.storage", "file"},
		{"account.work.policy.send", "true"},
		{"account.work.policy.read_only", "false"},
		{"account.work.policy.signoff", "Best"},
		{"account.work.mailboxes.office", "office@example.com"},
		{"default_account", "work"},
		{"timezone", "America/New_York"},
		{"lang", "de"},
	}
	for _, tc := range ok {
		if err := Set(c, tc.key, tc.val); err != nil {
			t.Fatalf("set %s: %v", tc.key, err)
		}
	}
	a := c.Accounts["work"]
	if a.Login != "someone@example.com" || a.Storage != "file" || !a.Policy.Send || a.Policy.Signoff != "Best" ||
		a.Mailboxes["office"] != "office@example.com" || c.Timezone != "America/New_York" || c.Lang != "de" {
		t.Fatalf("after set: %+v %+v", c, a)
	}

	bad := []struct{ key, val, msg string }{
		{"token", "x", "config.unknown_key"},
		{"account.work.tenant", "x", "config.unknown_key"},
		{"account.work", "x", "config.unknown_key"},
		{"account.work.storage", "cloud", "config.bad_storage"},
		{"account.work.policy.send", "yes please", "config.bad_bool"},
		{"account.work.login", "nobody", "config.bad_address"},
		{"account.a/b.login", "someone@example.com", "config.bad_name"},
		{"default_account", "ghost", "config.no_such_account"},
		{"timezone", "Mars/Olympus", "config.bad_timezone"},
		{"timezone", "Local", "config.bad_timezone"},
		{"timezone", "", "config.bad_timezone"},
		{"lang", "fr", "config.bad_lang"},
		{"account.work.mailboxes.work", "office@example.com", "config.alias_is_account"},
	}
	for _, tc := range bad {
		err := Set(c, tc.key, tc.val)
		var ce *Err
		if !errors.As(err, &ce) || ce.MsgKey != tc.msg {
			t.Fatalf("set %s=%s: %v, want %s", tc.key, tc.val, err, tc.msg)
		}
	}
	if err := Set(c, "nope", "x"); err == nil || !strings.Contains(err.(*Err).Args[1].(string), "account.<name>.storage") {
		t.Fatal("unknown key names the valid keys")
	}
	if _, ok := c.Accounts["a/b"]; ok {
		t.Fatal("an invalid set must not create an account")
	}

	for _, k := range []string{"account.work.mailboxes.office", "account.work.policy.send", "account.work.login", "lang", "account.ghost.login"} {
		if err := Unset(c, k); err != nil {
			t.Fatalf("unset %s: %v", k, err)
		}
	}
	if len(a.Mailboxes) != 0 || a.Policy.Send || a.Login != "" || c.Lang != "" {
		t.Fatalf("after unset %+v", a)
	}
	if err := Unset(c, "account.work"); err != nil || c.Accounts["work"] != nil || c.DefaultAccount != "" {
		t.Fatal("unset account removes it and the default")
	}
	if err := Unset(c, "bogus"); err == nil {
		t.Fatal("unknown key")
	}
}

func TestScopes(t *testing.T) {
	base := []string{"Calendars.ReadWrite", "Contacts.Read", "Mail.ReadWrite", "MailboxSettings.ReadWrite", "People.Read", "User.Read"}
	if got := Scopes(nil); !reflect.DeepEqual(got, base) {
		t.Fatalf("default %v", got)
	}
	a := &Account{}
	if got := Scopes(a); !reflect.DeepEqual(got, base) {
		t.Fatalf("no send, no mailboxes %v", got)
	}
	a.Policy.Send = true
	if got := Scopes(a); !reflect.DeepEqual(got, append(append([]string{}, base[:3]...), "Mail.Send", "MailboxSettings.ReadWrite", "People.Read", "User.Read")) {
		t.Fatalf("send %v", got)
	}
	a.Policy.Send = false
	a.Mailboxes = map[string]string{"office": "office@example.com"}
	got := Scopes(a)
	if !contains(got, "Mail.ReadWrite.Shared") || !contains(got, "Calendars.ReadWrite.Shared") || contains(got, "Mail.Send.Shared") || contains(got, "Mail.Send") {
		t.Fatalf("shared without send %v", got)
	}
	a.Policy.Send = true
	if got := Scopes(a); !contains(got, "Mail.Send.Shared") || !contains(got, "Mail.Send") {
		t.Fatalf("shared with send %v", got)
	}

	if m := MissingScopes([]string{"User.Read", "Mail.Send"}, []string{"user.read", "https://graph.microsoft.com/Mail.ReadWrite"}); !reflect.DeepEqual(m, []string{"Mail.Send"}) {
		t.Fatalf("missing %v", m)
	}
	if m := MissingScopes([]string{"Mail.ReadWrite"}, []string{"https://graph.microsoft.com/Mail.ReadWrite"}); len(m) != 0 {
		t.Fatalf("prefix %v", m)
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestMeta(t *testing.T) {
	p := MetaPath(filepath.Join(t.TempDir(), "config.json"), "work")
	if LoadMeta(p) != nil {
		t.Fatal("missing meta is nil")
	}
	if err := SaveMeta(p, &AuthMeta{LoginScopes: []string{"User.Read"}}); err != nil {
		t.Fatal(err)
	}
	if m := LoadMeta(p); m == nil || m.LoginScopes[0] != "User.Read" {
		t.Fatal("round trip")
	}
	RemoveMeta(p)
	if LoadMeta(p) != nil || RemoveMeta(p) != nil {
		t.Fatal("remove is idempotent")
	}
}

func TestNormalizeLangAndNames(t *testing.T) {
	for in, want := range map[string]string{"de": "de", "de_CH.UTF-8": "de", "DE": "de", "en_US": "en", "fr": "en", "": "en", "C": "en"} {
		if got := NormalizeLang(in); got != want {
			t.Errorf("%q -> %q", in, got)
		}
	}
	for _, n := range []string{"work", "office-2", "a.b_c"} {
		if !ValidName(n) {
			t.Errorf("%q should be valid", n)
		}
	}
	for _, n := range []string{"", "a/b", "-x", "a b", strings.Repeat("x", 65)} {
		if ValidName(n) {
			t.Errorf("%q should be invalid", n)
		}
	}
}

// Proxy mode works without any config location; local mode does not.
func TestResolveWithoutConfigDir(t *testing.T) {
	old := userConfigDir
	userConfigDir = func() (string, error) { return "", errors.New("$HOME is not defined") }
	defer func() { userConfigDir = old }()

	if _, err := Resolve(envMap(nil), false); err == nil {
		t.Fatal("local mode needs a config location")
	}
	for _, r := range []func() (*Resolved, error){
		func() (*Resolved, error) { return Resolve(envMap(map[string]string{"M365_MODE": "proxy"}), false) },
		func() (*Resolved, error) { return Resolve(envMap(nil), true) },
	} {
		res, err := r()
		if err != nil || res.Path != "" || res.File == nil || res.Mode != ModeProxy {
			t.Fatalf("%+v %v", res, err)
		}
	}
	// A corrupt file is still reported in proxy mode.
	userConfigDir = old
	p := filepath.Join(t.TempDir(), "c.json")
	os.WriteFile(p, []byte("{"), 0o600)
	if _, err := Resolve(envMap(map[string]string{"M365_CONFIG": p}), true); err == nil {
		t.Fatal("corrupt config in proxy mode")
	}
}

func TestLoadRejectsBadNames(t *testing.T) {
	dir := t.TempDir()
	for _, body := range []string{
		`{"accounts":{"../evil":{}}}`,
		`{"accounts":{"work":{"mailboxes":{"..":"office@example.com"}}}}`,
		`{"accounts":{"a\\b":{}}}`,
	} {
		p := filepath.Join(dir, "c.json")
		os.WriteFile(p, []byte(body), 0o600)
		_, err := Load(p)
		var ce *Err
		if !errors.As(err, &ce) || ce.MsgKey != "config.bad_name_in_file" {
			t.Errorf("%s: %v", body, err)
		}
	}
}

func TestPrivateDirTightens(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows relies on profile ACLs")
	}
	dir := filepath.Join(t.TempDir(), "tokens")
	os.MkdirAll(dir, 0o755)
	if err := WritePrivate(filepath.Join(dir, "x"), []byte("1")); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(dir); fi.Mode().Perm() != 0o700 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

// On Windows a rename onto a file another process has open fails; the write
// retries until the reader is gone. Elsewhere this simply succeeds.
func TestWriteWhileTargetOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.json")
	WriteFileAtomic(p, []byte("old"))
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(60 * time.Millisecond); f.Close() }()
	if err := WriteFileAtomic(p, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(p); string(b) != "new" {
		t.Fatalf("%q", b)
	}
}

func TestSetLoginClearsSignIn(t *testing.T) {
	c := &Config{}
	a := c.EnsureAccount("work")
	a.Login, a.Tenant, a.HomeAccountID = "someone@example.com", "t", "h"
	Set(c, "account.work.login", "Someone@Example.com")
	if a.Tenant != "t" || a.HomeAccountID != "h" {
		t.Fatal("same login keeps the sign-in")
	}
	Set(c, "account.work.login", "other@example.com")
	if a.Tenant != "" || a.HomeAccountID != "" {
		t.Fatal("a different login clears the sign-in")
	}
}

// An unreadable config location (here: a directory where the file should
// be) in proxy mode drops the path, so state stays in memory.
func TestResolveUnreadableLocationInProxyMode(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	os.Mkdir(p, 0o700)
	r, err := Resolve(envMap(map[string]string{"M365_CONFIG": p}), true)
	if err != nil || r.Path != "" || r.File == nil {
		t.Fatalf("%+v %v", r, err)
	}
	if _, err := Resolve(envMap(map[string]string{"M365_CONFIG": p}), false); err == nil {
		t.Fatal("local mode reports it")
	}
}

// A timezone in the file that is not a real IANA zone ("Local", unknown)
// does not stop the CLI (config set must still work to fix it), but is
// reported, and the default stays in effect.
func TestResolveRejectsBadTimezone(t *testing.T) {
	for _, tz := range []string{"Local", "Mars/Olympus"} {
		dir := t.TempDir()
		path := filepath.Join(dir, "config.json")
		if err := Save(path, &Config{Timezone: tz}); err != nil {
			t.Fatal(err)
		}
		r, err := Resolve(func(k string) string {
			if k == "M365_CONFIG" {
				return path
			}
			return ""
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		if r.Timezone != DefaultTimezone || r.TimezoneErr == nil || r.TimezoneErr.MsgKey != "config.bad_timezone" {
			t.Fatalf("%s: %q %v", tz, r.Timezone, r.TimezoneErr)
		}
	}
	for _, tz := range []string{"UTC", "Europe/Zurich", "America/New_York"} {
		if !ValidTimezone(tz) {
			t.Errorf("%s should be valid", tz)
		}
	}
}

func TestScopesIncludeMailboxSettings(t *testing.T) {
	for _, a := range []*Account{nil, {}} {
		found := false
		for _, s := range Scopes(a) {
			if s == "MailboxSettings.ReadWrite" {
				found = true
			}
		}
		if !found {
			t.Fatal(Scopes(a))
		}
	}
}
