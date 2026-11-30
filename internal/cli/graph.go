package cli

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/log"
	"github.com/wir-drei-digital/m365-cli/internal/refs"
)

// localAuth is everything that needs MSAL or the token store. The default
// build implements it in local.go; the proxyonly build has a stub, so no
// sign-in code is linked into it at all.
type localAuth interface {
	signIn(ctx context.Context, req signInRequest) (*signInResult, error)
	tokenSource(name string, acct *config.Account) func(context.Context) (string, error)
	saveCache(ctx context.Context, name string, acct *config.Account, cache []byte) error
	purge(name string) error
	describe(name string, acct *config.Account) (kind, location string, found bool)
}

type signInRequest struct {
	ClientID   string
	Tenant     string
	Scopes     []string
	LoginHint  string
	DeviceCode bool
}

type signInResult struct {
	Cache         []byte
	TenantID      string
	HomeAccountID string
	Username      string
	GrantedScopes []string
	ExpiresOn     time.Time
}

// target is the account (or no account) a Graph command runs as.
type target struct {
	name string
	acct *config.Account
}

// resolveTarget picks the account from --account, M365_ACCOUNT or the
// default. In local mode an account is required; proxy mode works without.
func (a *app) resolveTarget(cmd *cobra.Command) (target, error) {
	name := a.res.AccountName(flagString(cmd, "account"))
	acct := a.res.Account(name)
	if a.res.Mode == config.ModeProxy {
		return target{name: name, acct: acct}, nil
	}
	if name == "" {
		return target{}, api.New(api.KindAuth, a.t("auth.no_account"))
	}
	if acct == nil {
		return target{}, api.New(api.KindUsage, a.t("config.no_such_account", name))
	}
	return target{name: name, acct: acct}, nil
}

// currentAccount is the account the guardrails look at; nil when none is
// configured.
func (a *app) currentAccount(cmd *cobra.Command) *config.Account {
	return a.res.Account(a.res.AccountName(flagString(cmd, "account")))
}

// throttle is the remembered-throttle store; without a config location
// (proxy mode in a bare sandbox) the memory is off.
func (a *app) throttle() *api.Throttle {
	if a.res.Path == "" {
		return &api.Throttle{}
	}
	return &api.Throttle{Path: filepath.Join(config.StateDir(a.res.Path), "throttle.json"), Now: a.now}
}

// refsIndex is the short-ref index; without a config location it lives in
// memory for this process only.
func (a *app) refsIndex() *refs.Index {
	if a.res.Path == "" {
		return &refs.Index{}
	}
	return &refs.Index{Dir: filepath.Join(config.StateDir(a.res.Path), "refs")}
}

// graphClient builds the Graph client for a target.
func (a *app) graphClient(cmd *cobra.Command, t target) (*api.Client, error) {
	if a.res.TimezoneErr != nil {
		return nil, a.configErr(a.res.TimezoneErr)
	}
	c := &api.Client{
		Lang:      a.lang,
		Timezone:  a.res.Timezone,
		UserAgent: "m365-cli/" + Version,
		HTTP:      a.httpClient,
		Sleep:     a.sleep,
		Now:       a.now,
		Throttle:  a.throttle(),
	}
	if flagBool(cmd, "verbose") {
		c.Log = &log.Logger{W: a.stderr}
	}
	c.ThrottleScope = throttleScope(a.res.Mode, t.name)
	if a.res.Mode == config.ModeProxy {
		c.Proxy = true
		if a.res.ProxyURL != "" {
			c.BaseURL = strings.TrimRight(a.res.ProxyURL, "/") + config.GraphVersion
		}
		return c, nil
	}
	c.BaseURL = a.res.GraphBase + config.GraphVersion
	c.AllowCustomBase = a.res.AllowCustomBase
	if err := api.CheckBase(a.lang, c.BaseURL, api.GraphHost, c.AllowCustomBase); err != nil {
		return nil, err
	}
	c.TokenSource = a.local.tokenSource(t.name, t.acct)
	return c, nil
}

// throttleScope separates the remembered throttles of accounts, and of
// proxy mode, in a shared state directory.
func throttleScope(mode, account string) string {
	if mode == config.ModeProxy {
		return "proxy:" + account
	}
	return "account:" + account
}
