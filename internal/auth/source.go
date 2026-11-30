//go:build !proxyonly

package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/public"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/i18n"
	"github.com/wir-drei-digital/m365-cli/internal/lockfile"
	"github.com/wir-drei-digital/m365-cli/internal/store"
)

// Lock timings form one invariant: a holder must release before its lock
// becomes stale, and a waiter should outlast the stale window.
//
//	refreshTimeout < lockStale < lockWait
//
// In practice the per-attempt timeout of the Graph client (30s) ends a wait
// earlier; Ctrl-C ends it at once.
const (
	refreshTimeout = 30 * time.Second
	lockStale      = 60 * time.Second
	lockWait       = 90 * time.Second
)

// Source hands out access tokens for one account, silently from the MSAL
// cache. The read-refresh-write cycle runs under a cross-process lock,
// because refresh tokens rotate, and under a mutex so a process asks only
// once at a time.
type Source struct {
	Endpoint
	ClientID      string
	Tenant        string
	HomeAccountID string
	Scopes        []string
	Store         store.Store
	LockPath      string
	// OnToken is called after each token acquisition (to remember expiry and
	// granted scopes for `auth status`). Optional.
	OnToken func(granted []string, expires time.Time)
	Sleep   func(time.Duration)
	Now     func() time.Time

	mu      sync.Mutex
	token   string
	expires time.Time
}

func (s *Source) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Token returns a valid access token. Errors are *api.Error.
func (s *Source) Token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := func(k string, a ...any) string { return i18n.T(s.Lang, k, a...) }

	if s.token != "" && s.expires.After(s.now().Add(5*time.Minute)) {
		return s.token, nil
	}
	if err := s.Check(); err != nil {
		return "", err
	}
	if s.HomeAccountID == "" || s.Tenant == "" {
		return "", api.New(api.KindAuth, t("auth.not_signed_in"))
	}

	release, err := lockfile.Acquire(ctx, s.LockPath, lockWait, lockStale, s.Sleep)
	if err != nil {
		if errors.Is(err, lockfile.ErrTimeout) {
			return "", api.New(api.KindTransport, t("auth.lock_busy"))
		}
		return "", api.New(api.KindTransport, t("auth.interrupted"))
	}
	defer release()

	rctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()

	client, err := s.client(s.ClientID, s.Tenant, &cacheAccessor{store: s.Store})
	if err != nil {
		return "", MapError(s.Lang, PhaseSilent, err)
	}
	accounts, err := client.Accounts(rctx)
	if err != nil {
		return "", MapError(s.Lang, PhaseSilent, err)
	}
	acct, ok := SelectAccount(accounts, s.HomeAccountID, s.Tenant)
	if !ok {
		return "", api.New(api.KindAuth, t("auth.cache_unreadable"))
	}
	res, err := client.AcquireTokenSilent(rctx, s.Scopes, public.WithSilentAccount(acct))
	if err != nil {
		return "", MapError(s.Lang, PhaseSilent, err)
	}
	s.token, s.expires = res.AccessToken, res.ExpiresOn
	if s.OnToken != nil {
		s.OnToken(res.GrantedScopes, res.ExpiresOn)
	}
	return s.token, nil
}

// SelectAccount picks the cache account by home account id, never "the
// first". The cache can hold one entry per authority for the same person;
// the entry of the pinned tenant is preferred.
func SelectAccount(accounts []public.Account, homeAccountID, tenant string) (public.Account, bool) {
	var found *public.Account
	for i := range accounts {
		a := accounts[i]
		if !strings.EqualFold(a.HomeAccountID, homeAccountID) {
			continue
		}
		if strings.EqualFold(a.Realm, tenant) {
			return a, true
		}
		if found == nil {
			found = &accounts[i]
		}
	}
	if found != nil {
		return *found, true
	}
	return public.Account{}, false
}
