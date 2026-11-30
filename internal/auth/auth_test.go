//go:build !proxyonly

package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/public"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/store"
	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

func endpoint(idp *testfake.IdP) Endpoint {
	return Endpoint{Host: idp.URL(), AllowCustom: true, Lang: "en"}
}

func params(idp *testfake.IdP) LoginParams {
	return LoginParams{
		Endpoint: endpoint(idp), ClientID: testfake.ClientID,
		Scopes: config.Scopes(nil), DeviceCode: true, Wait: 20 * time.Second,
	}
}

func TestLoginDeviceCode(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	var stderr strings.Builder
	p := params(idp)
	p.Stderr = &stderr
	res, err := Login(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if res.TenantID != testfake.TenantID || res.Username != testfake.Username ||
		res.HomeAccountID != testfake.UserOID+"."+testfake.TenantID || len(res.Cache) == 0 {
		t.Fatalf("result %+v", res)
	}
	if !strings.Contains(stderr.String(), "TESTCODE1") {
		t.Fatalf("instructions %q", stderr.String())
	}
	if idp.Count("/organizations/oauth2/v2.0/devicecode") != 1 {
		t.Fatalf("first sign-in against organizations: %v", idp.Requests())
	}

	// A pinned tenant signs in against the tenant authority.
	p.Tenant = testfake.TenantID
	if _, err := Login(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if idp.Count("/"+testfake.TenantID+"/oauth2/v2.0/devicecode") != 1 {
		t.Fatalf("pinned tenant: %v", idp.Requests())
	}
}

func TestLoginBrowser(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	p := params(idp)
	p.DeviceCode = false
	p.OpenURL = testfake.Browser(func(err error) { t.Error(err) })
	p.LoginHint = "someone@example.com"
	res, err := Login(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if res.TenantID != testfake.TenantID || idp.Count("/organizations/oauth2/v2.0/authorize") != 1 || idp.Count("devicecode") != 0 {
		t.Fatalf("browser flow: %+v %v", res, idp.Requests())
	}
}

func TestLoginBrowserFailsFallsBackToDeviceCode(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	var stderr strings.Builder
	p := params(idp)
	p.DeviceCode = false
	p.Stderr = &stderr
	p.OpenURL = func(string) error { return errors.New("no browser here") }
	if _, err := Login(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	if idp.Count("devicecode") != 1 || !strings.Contains(stderr.String(), "device code") {
		t.Fatalf("fallback: %v %q", idp.Requests(), stderr.String())
	}
}

func TestLoginErrors(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	p := params(idp)
	p.AllowCustom = false
	_, err := Login(context.Background(), p)
	if e := api.New("", ""); !errors.As(err, &e) || e.Kind != api.KindUsage || len(idp.Requests()) != 0 {
		t.Fatalf("custom authority without opt-in: %v", err)
	}

	idp.SetConsentRequired(true)
	_, err = Login(context.Background(), params(idp))
	var ae *api.Error
	if !errors.As(err, &ae) || ae.Kind != api.KindConsentRequired {
		t.Fatalf("consent: %v", err)
	}
}

func newStore(t *testing.T) store.Store {
	s, err := store.Open(config.StorageKeychain, filepath.Join(t.TempDir(), "tokens"), "work", &store.MemKeychain{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func signedIn(t *testing.T, idp *testfake.IdP, s store.Store) {
	t.Helper()
	res, err := Login(context.Background(), params(idp))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Save(res.Cache); err != nil {
		t.Fatal(err)
	}
}

func source(idp *testfake.IdP, s store.Store, lock string) *Source {
	return &Source{
		Endpoint: endpoint(idp), ClientID: testfake.ClientID, Tenant: testfake.TenantID,
		HomeAccountID: testfake.UserOID + "." + testfake.TenantID, Scopes: config.Scopes(nil),
		Store: s, LockPath: lock,
	}
}

func TestSourceSilentRefreshUsesTenant(t *testing.T) {
	idp := testfake.NewIdP(60)
	defer idp.Close()
	s := newStore(t)
	signedIn(t, idp, s)
	src := source(idp, s, filepath.Join(t.TempDir(), "work.lock"))
	var granted []string
	src.OnToken = func(g []string, _ time.Time) { granted = g }

	tok, err := src.Token(context.Background())
	if err != nil || !strings.HasPrefix(tok, "access-token-") {
		t.Fatalf("token %q %v", tok, err)
	}
	if idp.Count("POST /"+testfake.TenantID+"/oauth2/v2.0/token") != 1 {
		t.Fatalf("refresh against the tenant: %v", idp.Requests())
	}
	if len(granted) == 0 {
		t.Fatal("OnToken gets the granted scopes")
	}
	// The rotated refresh token was written back: the next silent call from a
	// fresh process presents the newest one.
	src2 := source(idp, s, src.LockPath)
	if _, err := src2.Token(context.Background()); err != nil {
		t.Fatal(err)
	}
	if idp.StaleRefreshes() != 0 {
		t.Fatal("a rotated-out refresh token was used")
	}
}

func TestSourceCachesInProcess(t *testing.T) {
	idp := testfake.NewIdP(3600)
	defer idp.Close()
	s := newStore(t)
	signedIn(t, idp, s)
	src := source(idp, s, filepath.Join(t.TempDir(), "work.lock"))
	for range 3 {
		if _, err := src.Token(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if n := idp.Count("POST /" + testfake.TenantID + "/oauth2/v2.0/token"); n != 1 {
		t.Fatalf("refreshes %d, want 1", n)
	}
}

// Two processes refreshing at once: the lock serialises them and the second
// re-reads the cache, so only one refresh happens and no stale refresh token
// is ever presented.
func TestSourceCrossProcessLock(t *testing.T) {
	idp := testfake.NewIdP(600)
	defer idp.Close()
	dir := filepath.Join(t.TempDir(), "tokens")
	kc := &store.MemKeychain{}
	s1, _ := store.Open(config.StorageKeychain, dir, "work", kc)
	signedIn(t, idp, s1)
	lock := filepath.Join(dir, "work.lock")

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, _ := store.Open(config.StorageKeychain, dir, "work", kc)
			_, err := source(idp, s, lock).Token(context.Background())
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if n := idp.Count("POST /" + testfake.TenantID + "/oauth2/v2.0/token"); n != 1 {
		t.Fatalf("refreshes %d, want 1", n)
	}
	if idp.StaleRefreshes() != 0 {
		t.Fatal("stale refresh token presented")
	}
}

func TestSourceErrors(t *testing.T) {
	idp := testfake.NewIdP(60)
	defer idp.Close()
	s := newStore(t)
	lock := filepath.Join(t.TempDir(), "work.lock")

	src := source(idp, s, lock)
	src.HomeAccountID = ""
	if _, err := src.Token(context.Background()); kindOf(err) != api.KindAuth {
		t.Fatalf("not signed in: %v", err)
	}

	signedIn(t, idp, s)
	src = source(idp, s, lock)
	src.HomeAccountID = "someone-else." + testfake.TenantID
	_, err := src.Token(context.Background())
	if kindOf(err) != api.KindAuth || !strings.Contains(err.Error(), "auth logout") {
		t.Fatalf("account not in cache: %v", err)
	}

	idp.SetRefreshError("AADSTS700082")
	_, err = source(idp, s, lock).Token(context.Background())
	if kindOf(err) != api.KindAuth || !strings.Contains(err.Error(), "90 days") {
		t.Fatalf("expired: %v", err)
	}
}

func kindOf(err error) string {
	var e *api.Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return fmt.Sprintf("not an api error: %v", err)
}

func TestMapError(t *testing.T) {
	body := func(code, desc string) error {
		return fmt.Errorf(`http call(https://login.example/x)(POST) error: reply status code was 400:
{"error":"%s","error_description":"%s: something for someone@example.com"}`, code, desc)
	}
	cases := []struct {
		phase Phase
		err   error
		kind  string
		msg   string
	}{
		{PhaseLogin, body("invalid_grant", "AADSTS65001"), api.KindConsentRequired, "auth consent-url"},
		{PhaseLogin, body("invalid_grant", "AADSTS90094"), api.KindConsentRequired, "auth consent-url"},
		{PhaseSilent, body("invalid_grant", "AADSTS700082"), api.KindAuth, "sign in again"},
		{PhaseSilent, body("interaction_required", "AADSTS50076"), api.KindAuth, "auth login"},
		{PhaseDeviceCode, body("invalid_request", "AADSTS53003"), api.KindAuth, "SSH port forwarding"},
		{PhaseDeviceCode, body("expired_token", "AADSTS70020"), api.KindAuth, "auth login"},
		{PhaseLogin, body("access_denied", "AADSTS50126"), api.KindAuth, "declined"},
		{PhaseLogin, context.DeadlineExceeded, api.KindAuth, "not completed"},
		{PhaseSilent, context.Canceled, api.KindTransport, "interrupted"},
		{PhaseSilent, store.ErrKeyMissing, api.KindAuth, "auth logout"},
		{PhaseSilent, errors.New("weird"), api.KindAuth, "auth login"},
	}
	for _, tc := range cases {
		e := MapError("en", tc.phase, tc.err)
		if e.Kind != tc.kind || !strings.Contains(e.Message, tc.msg) {
			t.Errorf("%v: %+v", tc.err, e)
		}
		if strings.Contains(e.Message, "someone@example.com") || strings.Contains(fmt.Sprint(e.Details), "someone@example.com") {
			t.Errorf("leaks the description: %+v", e)
		}
	}
	if e := MapError("de", PhaseLogin, body("invalid_grant", "AADSTS65001")); !strings.Contains(e.Message, "Administrator") {
		t.Errorf("German: %q", e.Message)
	}
}

func TestSelectAccount(t *testing.T) {
	home := "oid.tid"
	accts := []public.Account{
		{HomeAccountID: "other.tid", Realm: "tid"},
		{HomeAccountID: home, Realm: "organizations"},
		{HomeAccountID: home, Realm: "tid"},
	}
	a, ok := SelectAccount(accts, home, "tid")
	if !ok || a.Realm != "tid" || a.HomeAccountID != home {
		t.Fatalf("prefers the pinned tenant: %+v", a)
	}
	a, ok = SelectAccount(accts[:2], home, "tid")
	if !ok || a.Realm != "organizations" {
		t.Fatalf("falls back to the same person: %+v", a)
	}
	if _, ok := SelectAccount(accts[:1], home, "tid"); ok {
		t.Fatal("never someone else, never the first")
	}
}

func TestDowngradeOnlyConfiguredHost(t *testing.T) {
	d := &downgrade{host: "127.0.0.1:9", next: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New(r.URL.Scheme + "://" + r.URL.Host)
	})}
	for in, want := range map[string]string{
		"https://127.0.0.1:9/x":             "http://127.0.0.1:9",
		"https://login.microsoftonline.com": "https://login.microsoftonline.com",
		"https://127.0.0.1:10/x":            "https://127.0.0.1:10",
	} {
		req, _ := http.NewRequest("GET", in, nil)
		_, err := d.RoundTrip(req)
		if err.Error() != want {
			t.Errorf("%s -> %s", in, err)
		}
	}
	if (Endpoint{Host: "https://login.microsoftonline.com"}).HTTPClient().Transport != http.DefaultTransport {
		t.Fatal("no downgrade for the real authority")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A custom sign-in host is a phishing vector (a login page or device code
// from someone else's server), so only loopback hosts are accepted, and only
// with the opt-in.
func TestAuthorityHostLoopbackOnly(t *testing.T) {
	cases := []struct {
		host  string
		allow bool
		ok    bool
	}{
		{"https://login.microsoftonline.com", false, true},
		{"https://evil.example.com", true, false},
		{"http://evil.example.com", true, false},
		{"https://127.0.0.1:8443", true, true},
		{"http://127.0.0.1:8080", true, true},
		{"http://localhost:8080", true, true},
		{"http://127.0.0.1:8080", false, false},
	}
	for _, tc := range cases {
		err := Endpoint{Host: tc.host, AllowCustom: tc.allow, Lang: "en"}.Check()
		if (err == nil) != tc.ok {
			t.Errorf("%s allow=%v: %v", tc.host, tc.allow, err)
		}
	}
	if (Endpoint{Host: "http://evil.example.com"}).HTTPClient().Transport != http.DefaultTransport {
		t.Fatal("no downgrade for a non-loopback host")
	}
}
