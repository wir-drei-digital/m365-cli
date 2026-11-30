//go:build !proxyonly

package cli

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/auth"
	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/lockfile"
	"github.com/wir-drei-digital/m365-cli/internal/store"
)

const proxyOnlyBuild = false

type local struct {
	a *app
	// Test seams.
	keychain  store.Keychain
	openURL   func(string) error
	loginWait time.Duration
}

func newLocal(a *app) localAuth { return &local{a: a, keychain: store.OSKeychain{}} }

func (l *local) endpoint() auth.Endpoint {
	return auth.Endpoint{Host: l.a.res.AuthorityHost, AllowCustom: l.a.res.AllowCustomBase, Lang: l.a.lang}
}

func (l *local) tokenDir() string { return config.TokenDir(l.a.res.Path) }

func (l *local) lockPath(name string) string { return filepath.Join(l.tokenDir(), name+".lock") }

func (l *local) storeErr(err error) *api.Error {
	if errors.Is(err, store.ErrKeychainUnusable) {
		return api.New(api.KindUsage, l.a.t("auth.keychain_unusable"))
	}
	return api.New(api.KindAuth, l.a.t("auth.store_failed", err.Error()))
}

func (l *local) signIn(ctx context.Context, req signInRequest) (*signInResult, error) {
	res, err := auth.Login(ctx, auth.LoginParams{
		Endpoint:   l.endpoint(),
		ClientID:   req.ClientID,
		Tenant:     req.Tenant,
		Scopes:     req.Scopes,
		LoginHint:  req.LoginHint,
		DeviceCode: req.DeviceCode,
		OpenURL:    l.openURL,
		Stderr:     l.a.stderr,
		Wait:       l.loginWait,
	})
	if err != nil {
		return nil, err
	}
	return &signInResult{
		Cache: res.Cache, TenantID: res.TenantID, HomeAccountID: res.HomeAccountID,
		Username: res.Username, GrantedScopes: res.GrantedScopes, ExpiresOn: res.ExpiresOn,
	}, nil
}

func (l *local) saveCache(ctx context.Context, name string, acct *config.Account, cache []byte) error {
	release, err := lockfile.Acquire(ctx, l.lockPath(name), 90*time.Second, 60*time.Second, nil)
	if err != nil {
		return api.New(api.KindTransport, l.a.t("auth.lock_busy"))
	}
	defer release()
	// A new sign-in replaces whatever was stored, in either kind.
	if err := store.Purge(l.tokenDir(), name, l.keychain); err != nil {
		return l.storeErr(err)
	}
	s, err := store.Open(acct.StorageKind(), l.tokenDir(), name, l.keychain)
	if err != nil {
		return l.storeErr(err)
	}
	if err := s.Save(cache); err != nil {
		return l.storeErr(err)
	}
	if fb, ok := s.(interface{ FellBack() bool }); ok && fb.FellBack() {
		fmt.Fprintln(l.a.stderr, l.a.t("auth.keychain_fallback", s.Location()))
	}
	return nil
}

func (l *local) purge(name string) error {
	if err := store.Purge(l.tokenDir(), name, l.keychain); err != nil {
		return l.storeErr(err)
	}
	return nil
}

func (l *local) describe(name string, acct *config.Account) (string, string, bool) {
	return store.Describe(acct.StorageKind(), l.tokenDir(), name)
}

func (l *local) tokenSource(name string, acct *config.Account) func(context.Context) (string, error) {
	a := l.a
	clientID := a.res.ClientID(acct)
	scopes := config.Scopes(acct)
	metaPath := config.MetaPath(a.res.Path, name)
	var src *auth.Source
	return func(ctx context.Context) (string, error) {
		if acct.HomeAccountID == "" || acct.Tenant == "" {
			return "", api.New(api.KindAuth, a.t("auth.not_signed_in_account", name))
		}
		if clientID == "" {
			return "", api.New(api.KindUsage, a.t("auth.no_client_id", name))
		}
		meta := config.LoadMeta(metaPath)
		if meta != nil && meta.LoginScopes != nil {
			if missing := config.MissingScopes(scopes, meta.LoginScopes); len(missing) > 0 {
				return "", api.New(api.KindAuth, a.t("auth.scopes_changed", joinSpace(missing)))
			}
		}
		if src == nil {
			kind, _, _ := store.Describe(acct.StorageKind(), l.tokenDir(), name)
			if kind == config.StorageAuto {
				return "", api.New(api.KindAuth, a.t("auth.not_signed_in_account", name))
			}
			s, err := store.Open(kind, l.tokenDir(), name, l.keychain)
			if err != nil {
				return "", l.storeErr(err)
			}
			src = &auth.Source{
				Endpoint: l.endpoint(), ClientID: clientID, Tenant: acct.Tenant,
				HomeAccountID: acct.HomeAccountID, Scopes: scopes, Store: s,
				LockPath: l.lockPath(name), Sleep: a.sleep, Now: a.now,
				OnToken: func(granted []string, exp time.Time) {
					m := config.LoadMeta(metaPath)
					if m == nil {
						m = &config.AuthMeta{}
					}
					if len(granted) > 0 {
						m.GrantedScopes = granted
					}
					m.LastTokenAt = time.Now().UTC()
					m.AccessExpiresAt = exp.UTC()
					_ = config.SaveMeta(metaPath, m)
				},
			}
		}
		return src.Token(ctx)
	}
}
