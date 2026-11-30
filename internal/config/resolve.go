package config

import (
	"strings"
)

// Resolved is the effective configuration: the file plus the environment.
type Resolved struct {
	Path string  // config file path
	File *Config // the file as loaded (never nil)

	Mode     string // ModeLocal or ModeProxy
	ProxyURL string // M365_URL

	EnvAccount  string // M365_ACCOUNT
	ReadOnlyEnv bool   // M365_READ_ONLY=1
	Lang        string // en or de
	Timezone    string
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

// Resolve loads the config file and overlays the environment.
func Resolve(getenv func(string) string) (*Resolved, error) {
	path, err := Path(getenv)
	if err != nil {
		return nil, err
	}
	r := &Resolved{Path: path, FromEnv: map[string]bool{}}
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
	r.ProxyURL = env("M365_URL")

	c, err := Load(path)
	if err != nil {
		return nil, err
	}
	r.File = c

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
		r.Timezone = c.Timezone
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
