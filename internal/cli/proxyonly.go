//go:build proxyonly

package cli

import (
	"context"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
)

// proxyOnlyBuild forces proxy mode. This build links no MSAL and no token
// store, so a misconfigured sandbox can never start a sign-in.
const proxyOnlyBuild = true

type noLocal struct{ a *app }

func newLocal(a *app) localAuth { return noLocal{a: a} }

func (n noLocal) refused() *api.Error {
	return api.New(api.KindRefused, n.a.t("refused.proxyonly_build"))
}

func (n noLocal) signIn(context.Context, signInRequest) (*signInResult, error) {
	return nil, n.refused()
}

func (n noLocal) tokenSource(string, *config.Account) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return "", n.refused() }
}

func (n noLocal) saveCache(string, *config.Account, []byte) error { return n.refused() }
func (n noLocal) purge(string) error                              { return n.refused() }
func (n noLocal) describe(string, *config.Account) (string, string, bool) {
	return "", "", false
}
