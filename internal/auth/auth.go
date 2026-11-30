//go:build !proxyonly

// Package auth signs a user in with MSAL (public client, no secret) and
// hands out access tokens from the cache, refreshing under a cross-process
// lock. It is not part of the proxyonly build.
package auth

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/cache"
	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/public"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/i18n"
	"github.com/wir-drei-digital/m365-cli/internal/store"
)

// AuthorityHost is the only identity host used outside tests.
const AuthorityHost = api.AuthorityHost

// FirstTenant is the authority of a first sign-in; afterwards the account's
// tenant is pinned.
const FirstTenant = "organizations"

// Endpoint describes where sign-in happens.
type Endpoint struct {
	// Host is the authority base, e.g. https://login.microsoftonline.com. An
	// http loopback URL is accepted for tests (with AllowCustom).
	Host        string
	AllowCustom bool
	Lang        string
}

// Check applies the credential confinement rule to the authority host.
func (e Endpoint) Check() *api.Error {
	return api.CheckAuthority(e.Lang, e.Host, e.AllowCustom)
}

func (e Endpoint) custom() bool {
	u, err := url.Parse(e.Host)
	return err != nil || !strings.EqualFold(u.Hostname(), AuthorityHost)
}

// authority returns the MSAL authority URL for a tenant. MSAL insists on
// https, so an http loopback host is given to MSAL as https and the HTTP
// client below downgrades exactly that host back to http.
func (e Endpoint) authority(tenant string) string {
	u, _ := url.Parse(e.Host)
	return "https://" + u.Host + "/" + tenant
}

// HTTPClient is the client MSAL uses: no redirects, a request timeout, and
// for an http loopback authority the scheme rewrite described above.
func (e Endpoint) HTTPClient() *http.Client {
	var rt http.RoundTripper = http.DefaultTransport
	if u, err := url.Parse(e.Host); err == nil && u.Scheme == "http" && api.IsLoopback(u.Hostname()) {
		rt = &downgrade{host: u.Host, next: http.DefaultTransport}
	}
	return &http.Client{
		Transport:     rt,
		Timeout:       30 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

type downgrade struct {
	host string
	next http.RoundTripper
}

func (d *downgrade) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" && strings.EqualFold(r.URL.Host, d.host) {
		r = r.Clone(r.Context())
		r.URL.Scheme = "http"
	}
	return d.next.RoundTrip(r)
}

func (e Endpoint) client(clientID, tenant string, acc cache.ExportReplace) (public.Client, error) {
	opts := []public.Option{
		public.WithAuthority(e.authority(tenant)),
		public.WithCache(acc),
		public.WithHTTPClient(e.HTTPClient()),
	}
	if e.custom() {
		opts = append(opts, public.WithInstanceDiscovery(false))
	}
	return public.New(clientID, opts...)
}

// cacheAccessor bridges MSAL's cache to a store, or to memory when store
// is nil (during login, before the account name is known).
type cacheAccessor struct {
	store store.Store
	data  []byte
}

func (c *cacheAccessor) Replace(_ context.Context, u cache.Unmarshaler, _ cache.ReplaceHints) error {
	if c.store != nil {
		b, err := c.store.Load()
		if err != nil {
			return err
		}
		c.data = b
	}
	if len(c.data) == 0 {
		return nil
	}
	return u.Unmarshal(c.data)
}

func (c *cacheAccessor) Export(_ context.Context, m cache.Marshaler, _ cache.ExportHints) error {
	b, err := m.Marshal()
	if err != nil {
		return err
	}
	c.data = b
	if c.store != nil {
		return c.store.Save(b)
	}
	return nil
}

var (
	aadstsRe   = regexp.MustCompile(`AADSTS\d+`)
	oauthErrRe = regexp.MustCompile(`"error"\s*:\s*"([a-z_]+)"`)
)

// codes extracts the AADSTS code and the OAuth error code from an MSAL
// error. Only these codes are ever shown: the full text can contain URLs,
// usernames and correlation data.
func codes(err error) (aadsts, oauth string) {
	s := err.Error()
	aadsts = aadstsRe.FindString(s)
	if m := oauthErrRe.FindStringSubmatch(s); m != nil {
		oauth = m[1]
	}
	return aadsts, oauth
}

// Phase tells MapError what was being attempted.
type Phase int

// Phases.
const (
	PhaseLogin Phase = iota
	PhaseDeviceCode
	PhaseSilent
)

// MapError turns an MSAL error into the CLI's error contract.
func MapError(lang string, phase Phase, err error) *api.Error {
	var apiErr *api.Error
	if errors.As(err, &apiErr) {
		return apiErr
	}
	t := func(k string, a ...any) string { return i18n.T(lang, k, a...) }
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		if phase == PhaseSilent {
			return api.New(api.KindTransport, t("auth.interrupted"))
		}
		return api.New(api.KindAuth, t("auth.login_timeout"))
	}
	var opErr *net.OpError
	var dnsErr *net.DNSError
	if errors.As(err, &opErr) || errors.As(err, &dnsErr) {
		return api.New(api.KindTransport, t("auth.network"))
	}
	if errors.Is(err, store.ErrKeyMissing) || errors.Is(err, store.ErrDecrypt) {
		return api.New(api.KindAuth, t("auth.cache_unreadable"))
	}
	if errors.Is(err, store.ErrKeychainUnusable) {
		return api.New(api.KindUsage, t("auth.keychain_unusable"))
	}
	aadsts, oauth := codes(err)
	var d map[string]string
	if aadsts != "" || oauth != "" {
		d = map[string]string{}
		if aadsts != "" {
			d["aadsts"] = aadsts
		}
		if oauth != "" {
			d["error"] = oauth
		}
	}
	mk := func(kind, msg string) *api.Error {
		e := &api.Error{Kind: kind, Message: msg}
		if d != nil {
			e.Details = d
		}
		return e
	}
	switch {
	case aadsts == "AADSTS65001" || aadsts == "AADSTS90094" || oauth == "consent_required":
		return mk(api.KindConsentRequired, t("auth.consent_required"))
	case aadsts == "AADSTS700082" || aadsts == "AADSTS70043" || aadsts == "AADSTS50173":
		return mk(api.KindAuth, t("auth.expired"))
	case phase == PhaseDeviceCode && (aadsts == "AADSTS53003" || aadsts == "AADSTS50199" || oauth == "invalid_client"):
		return mk(api.KindAuth, t("auth.device_code_blocked"))
	case oauth == "authorization_declined" || oauth == "access_denied":
		return mk(api.KindAuth, t("auth.declined"))
	case oauth == "expired_token":
		return mk(api.KindAuth, t("auth.device_code_expired"))
	case oauth == "invalid_grant" || oauth == "interaction_required" || aadsts != "":
		return mk(api.KindAuth, t("auth.sign_in_again"))
	}
	if phase == PhaseSilent {
		return mk(api.KindAuth, t("auth.sign_in_again"))
	}
	return mk(api.KindAuth, t("auth.login_failed"))
}
