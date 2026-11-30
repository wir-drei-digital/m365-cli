package config

import (
	"errors"
	"strings"
)

// Resolved is the effective configuration: the file plus the environment.
type Resolved struct {
	Path       string  // config file path; "" in proxy mode without a location
	CustomPath bool    // M365_CONFIG chose the path
	File       *Config // the file as loaded (never nil)

	Mode     string // ModeLocal or ModeProxy
	ProxyURL string // M365_URL

	EnvAccount  string // M365_ACCOUNT
	ReadOnlyEnv bool   // M365_READ_ONLY=1
	Lang        string // en or de
	Timezone    string
	// TimezoneErr is set when the file names a timezone that is not a real
	// IANA zone; Timezone then stays the default and Graph commands refuse
	// until it is fixed (config commands keep working to fix it).
	TimezoneErr *Err
	ClientIDEnv string // M365_CLIENT_ID

	GraphBase       string // effective Graph base URL (local mode)
	CustomGraphBase bool   // M365_GRAPH_BASE_URL was set
	AuthorityHost   string // e.g. https://login.microsoftonline.com
	CustomAuthority bool   // M365_AUTHORITY_HOST was set
	AllowCustomBase bool   // M365_ALLOW_CUSTOM_BASE=1

	// FromEnv names the M365_* variables that were set (names only, never
	// values).
	FromEnv map[string]bool
}

// Resolve loads the config file and overlays the environment. forceProxy
// selects proxy mode whatever M365_MODE says (the proxyonly build).
//
// In proxy mode the config file is optional: a sandbox may have no HOME and
// no config directory. Then Path is "" and File is empty, and everything
// that would live in the state directory is off or in memory.
func Resolve(getenv func(string) string, forceProxy bool) (*Resolved, error) {
	r := &Resolved{FromEnv: map[string]bool{}}
	env := func(name string) string {
		v := strings.TrimSpace(getenv(name))
		if v != "" {
			r.FromEnv[name] = true
		}
		return v
	}

	r.Mode = ModeLocal
	switch m := strings.ToLower(env("M365_MODE")); m {
	case "", ModeLocal:
	case ModeProxy:
		r.Mode = ModeProxy
	default:
		return nil, &Err{MsgKey: "config.bad_mode", Args: []any{m}}
	}
	if forceProxy {
		r.Mode = ModeProxy
	}
	r.ProxyURL = env("M365_URL")

	path, err := Path(getenv)
	var c *Config
	switch {
	case err != nil && r.Mode == ModeProxy:
		path, c = "", &Config{}
	case err != nil:
		return nil, err
	default:
		c, err = Load(path)
		if err != nil {
			var ce *Err
			if r.Mode != ModeProxy || errors.As(err, &ce) {
				return nil, err // a corrupt file is reported in every mode
			}
			// Unreadable location: proxy mode does without, and with no path
			// the state falls back to memory instead of an unusable directory.
			path, c = "", &Config{}
		}
	}
	r.Path, r.File = path, c
	r.CustomPath = getenv("M365_CONFIG") != ""

	r.EnvAccount = env("M365_ACCOUNT")
	r.ReadOnlyEnv = env("M365_READ_ONLY") == "1"
	r.ClientIDEnv = env("M365_CLIENT_ID")
	r.AllowCustomBase = env("M365_ALLOW_CUSTOM_BASE") == "1"

	r.Lang = NormalizeLang(c.Lang)
	if c.Lang == "" {
		r.Lang = NormalizeLang(getenv("LANG"))
	}
	if v := env("M365_LANG"); v != "" {
		r.Lang = NormalizeLang(v)
	}

	r.Timezone = DefaultTimezone
	if c.Timezone != "" {
		if ValidTimezone(c.Timezone) {
			r.Timezone = c.Timezone
		} else {
			r.TimezoneErr = &Err{MsgKey: "config.bad_timezone", Args: []any{c.Timezone}}
		}
	}

	r.GraphBase = DefaultGraphBase
	if v := env("M365_GRAPH_BASE_URL"); v != "" {
		r.GraphBase = strings.TrimRight(v, "/")
		r.CustomGraphBase = true
	}
	r.AuthorityHost = DefaultAuthority
	if v := env("M365_AUTHORITY_HOST"); v != "" {
		r.AuthorityHost = strings.TrimRight(v, "/")
		r.CustomAuthority = true
	}
	return r, nil
}

// AccountName picks the account for this process: the --account flag, then
// M365_ACCOUNT, then default_account, then the only account if there is
// exactly one. "" means none could be chosen.
func (r *Resolved) AccountName(flag string) string {
	switch {
	case flag != "":
		return flag
	case r.EnvAccount != "":
		return r.EnvAccount
	case r.File.DefaultAccount != "":
		return r.File.DefaultAccount
	case len(r.File.Accounts) == 1:
		return r.File.AccountNames()[0]
	}
	return ""
}

// Account returns the named account or nil.
func (r *Resolved) Account(name string) *Account {
	if name == "" || r.File.Accounts == nil {
		return nil
	}
	return r.File.Accounts[name]
}

// ClientID returns the client ID for an account: M365_CLIENT_ID, then the
// account's client_id, then the build-time default.
func (r *Resolved) ClientID(a *Account) string {
	if r.ClientIDEnv != "" {
		return r.ClientIDEnv
	}
	if a != nil && a.ClientID != "" {
		return a.ClientID
	}
	return DefaultClientID
}

// ReadOnly reports whether only read-class commands may run for an account.
func (r *Resolved) ReadOnly(a *Account) bool {
	return r.ReadOnlyEnv || (a != nil && a.Policy.ReadOnly)
}
