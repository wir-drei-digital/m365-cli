//go:build !proxyonly

package auth

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"

	"github.com/AzureAD/microsoft-authentication-library-for-go/apps/public"

	"github.com/wir-drei-digital/m365-cli/internal/i18n"
)

// RedirectURI is the loopback redirect registered for the public client.
// MSAL picks a random free port.
const RedirectURI = "http://localhost"

// LoginParams configures one interactive sign-in.
type LoginParams struct {
	Endpoint
	ClientID string
	// Tenant is the pinned tenant, or "" for a first sign-in.
	Tenant    string
	Scopes    []string
	LoginHint string
	// DeviceCode skips the browser.
	DeviceCode bool
	// OpenURL opens the sign-in page; nil means the system browser. An error
	// falls back to the device code flow.
	OpenURL func(string) error
	// Stderr receives the device code instructions and progress lines.
	Stderr io.Writer
	// Wait bounds the whole sign-in; 0 means 10 minutes.
	Wait time.Duration
}

// LoginResult is what a successful sign-in produced.
type LoginResult struct {
	Cache         []byte
	TenantID      string
	HomeAccountID string
	Username      string
	GrantedScopes []string
	ExpiresOn     time.Time
}

// errNoBrowser marks a browser that could not be opened.
var errNoBrowser = errors.New("no browser")

// Login signs the user in and returns the resulting token cache. Nothing is
// persisted here: the caller checks the account first.
func Login(ctx context.Context, p LoginParams) (*LoginResult, error) {
	if err := p.Check(); err != nil {
		return nil, err
	}
	wait := p.Wait
	if wait == 0 {
		wait = 10 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	tenant := p.Tenant
	if tenant == "" {
		tenant = FirstTenant
	}
	acc := &cacheAccessor{}
	client, err := p.client(p.ClientID, tenant, acc)
	if err != nil {
		return nil, MapError(p.Lang, PhaseLogin, err)
	}
	stderr := p.Stderr
	if stderr == nil {
		stderr = io.Discard
	}

	var res public.AuthResult
	// An explicit opener is trusted; the system browser only where one is
	// plausible.
	useDevice := p.DeviceCode || (p.OpenURL == nil && !browserLikely())
	if !useDevice {
		open := p.OpenURL
		if open == nil {
			open = openBrowser
		}
		browserFailed := false
		opts := []public.AcquireInteractiveOption{
			public.WithRedirectURI(RedirectURI),
			public.WithOpenURL(func(u string) error {
				fmt.Fprintln(stderr, i18n.T(p.Lang, "auth.browser_opening", u))
				if err := open(u); err != nil {
					browserFailed = true
					return errNoBrowser
				}
				return nil
			}),
		}
		if p.LoginHint != "" {
			opts = append(opts, public.WithLoginHint(p.LoginHint))
		}
		res, err = client.AcquireTokenInteractive(ctx, p.Scopes, opts...)
		if err != nil && browserFailed {
			fmt.Fprintln(stderr, i18n.T(p.Lang, "auth.browser_failed"))
			useDevice = true
		} else if err != nil {
			return nil, MapError(p.Lang, PhaseLogin, err)
		}
	}
	if useDevice {
		dc, err := client.AcquireTokenByDeviceCode(ctx, p.Scopes)
		if err != nil {
			return nil, MapError(p.Lang, PhaseDeviceCode, err)
		}
		fmt.Fprintln(stderr, dc.Result.Message)
		res, err = dc.AuthenticationResult(ctx)
		if err != nil {
			return nil, MapError(p.Lang, PhaseDeviceCode, err)
		}
	}

	tid := res.IDToken.TenantID
	if tid == "" {
		tid = res.Account.Realm
	}
	return &LoginResult{
		Cache:         acc.data,
		TenantID:      tid,
		HomeAccountID: res.Account.HomeAccountID,
		Username:      res.Account.PreferredUsername,
		GrantedScopes: res.GrantedScopes,
		ExpiresOn:     res.ExpiresOn,
	}, nil
}

// browserLikely reports whether a browser can plausibly be opened. On Linux
// and BSD without a display there is none, so the device code flow starts
// directly instead of failing first.
func browserLikely() bool {
	switch runtime.GOOS {
	case "darwin", "windows":
		return true
	}
	return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
}

// openBrowser opens u in the system browser. Its output is discarded so
// nothing reaches stdout.
func openBrowser(u string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", u)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", u)
	default:
		cmd = exec.Command("xdg-open", u)
	}
	return cmd.Run()
}
