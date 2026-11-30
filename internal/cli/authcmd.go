package cli

import (
	"context"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
)

func (a *app) authCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Sign in, sign out, inspect the sign-in", RunE: a.groupRunE}
	cmd.AddCommand(a.authLoginCommand(), a.authLogoutCommand(), a.authStatusCommand(), a.authConsentURLCommand())
	return cmd
}

func joinSpace(s []string) string { return strings.Join(s, " ") }

type loginOutcome struct {
	Account  string   `json:"account"`
	Login    string   `json:"login"`
	Tenant   string   `json:"tenant"`
	Storage  string   `json:"storage"`
	Scopes   []string `json:"scopes"`
	Expires  string   `json:"expires_at"`
	Location string   `json:"storage_location"`
}

// localPart derives an account name from a login address.
func localPart(login string) string {
	lp, _, _ := strings.Cut(login, "@")
	lp = strings.ToLower(lp)
	var b strings.Builder
	for _, r := range lp {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		}
	}
	name := strings.Trim(b.String(), ".-_")
	if !config.ValidName(name) {
		return "work"
	}
	return name
}

// login runs the sign-in for the named account (or a new one when name is
// empty) and persists the result.
func (a *app) login(ctx context.Context, name string, deviceCode bool) (*loginOutcome, error) {
	if err := a.refuseInProxy("auth login"); err != nil {
		return nil, err
	}
	cfg, err := config.Load(a.res.Path)
	if err != nil {
		return nil, a.configErr(err)
	}
	if name == "" && len(cfg.Accounts) > 0 {
		return nil, api.New(api.KindUsage, a.t("auth.choose_account", joinSpace(cfg.AccountNames())))
	}
	if name != "" && !config.ValidName(name) {
		return nil, api.New(api.KindUsage, a.t("config.bad_name", name))
	}
	acct := cfg.Accounts[name] // nil for a new account
	clientID := a.res.ClientID(acct)
	if clientID == "" {
		return nil, api.New(api.KindUsage, a.t("auth.no_client_id", orDash(name)))
	}
	scopes := config.Scopes(acct)
	req := signInRequest{ClientID: clientID, Scopes: scopes, DeviceCode: deviceCode}
	if acct != nil {
		req.Tenant = acct.Tenant
		req.LoginHint = acct.Login
	}
	res, err := a.local.signIn(ctx, req)
	if err != nil {
		return nil, err
	}

	if acct != nil && acct.Login != "" && !strings.EqualFold(acct.Login, res.Username) {
		return nil, api.New(api.KindRefused, a.t("auth.wrong_account", res.Username, name, acct.Login))
	}
	if name == "" {
		name = localPart(res.Username)
	}
	acct = cfg.EnsureAccount(name)
	if acct.Login == "" {
		acct.Login = res.Username
	}
	acct.Tenant = res.TenantID
	acct.HomeAccountID = res.HomeAccountID
	if err := a.local.saveCache(name, acct, res.Cache); err != nil {
		return nil, err
	}
	if err := config.Save(a.res.Path, cfg); err != nil {
		return nil, a.configErr(err)
	}
	now := time.Now().UTC()
	_ = config.SaveMeta(config.MetaPath(a.res.Path, name), &config.AuthMeta{
		LoginScopes: scopes, GrantedScopes: res.GrantedScopes,
		SignedInAt: now, LastTokenAt: now, AccessExpiresAt: res.ExpiresOn.UTC(),
	})
	kind, loc, _ := a.local.describe(name, acct)
	// The resolved view must see the new account for anything that follows
	// in this process (init verifies with GET /me).
	a.res.File = cfg
	return &loginOutcome{
		Account: name, Login: acct.Login, Tenant: acct.Tenant, Storage: kind, Location: loc,
		Scopes: scopes, Expires: res.ExpiresOn.UTC().Format(time.RFC3339),
	}, nil
}

func nameOr(s string) string {
	if s == "" {
		return "<name>"
	}
	return s
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func (a *app) authLoginCommand() *cobra.Command {
	var deviceCode bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: lookupSpec("auth login").Summary,
		Long: "Sign in to Microsoft 365. Opens the browser (auth code with PKCE, loopback redirect);\n" +
			"--device-code, or a machine without a browser, uses the device code flow instead.\n" +
			"Without any account configured, the account is created and named after the login.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			name := a.res.AccountName(flagString(cmd, "account"))
			out, err := a.login(cmd.Context(), name, deviceCode)
			if err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(out)
			}
			a.println("%s", a.t("auth.logged_in", out.Login, out.Account, out.Storage))
			return nil
		},
	}
	cmd.Flags().BoolVar(&deviceCode, "device-code", false, "use the device code flow instead of the browser")
	return cmd
}

func (a *app) authLogoutCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: lookupSpec("auth logout").Summary,
		Long: "Remove the account's tokens from this machine and forget its tenant and account ids.\n" +
			"Values you set (login, mailboxes, policy) stay. To revoke the sign-in everywhere, see SECURITY.md.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.refuseInProxy("auth logout"); err != nil {
				return err
			}
			name := a.res.AccountName(flagString(cmd, "account"))
			cfg, err := config.Load(a.res.Path)
			if err != nil {
				return a.configErr(err)
			}
			if name == "" || cfg.Accounts[name] == nil {
				return api.New(api.KindUsage, a.t("config.no_such_account", orDash(name)))
			}
			if err := a.local.purge(name); err != nil {
				return err
			}
			acct := cfg.Accounts[name]
			acct.Tenant, acct.HomeAccountID = "", ""
			if err := config.Save(a.res.Path, cfg); err != nil {
				return a.configErr(err)
			}
			_ = config.RemoveMeta(config.MetaPath(a.res.Path, name))
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Account   string `json:"account"`
					SignedOut bool   `json:"signed_out"`
				}{name, true})
			}
			a.println("%s", a.t("auth.logged_out", name))
			return nil
		},
	}
}

type authStatus struct {
	Mode           string            `json:"mode"`
	Build          string            `json:"build"`
	Account        string            `json:"account"`
	Login          string            `json:"login,omitempty"`
	Tenant         string            `json:"tenant,omitempty"`
	ClientIDSet    bool              `json:"client_id_set"`
	ProxyURLSet    *bool             `json:"proxy_url_set,omitempty"`
	SignedIn       bool              `json:"signed_in"`
	Storage        string            `json:"storage,omitempty"`
	Location       string            `json:"storage_location,omitempty"`
	Scopes         []string          `json:"scopes"`
	GrantedScopes  []string          `json:"granted_scopes,omitempty"`
	ReadOnly       bool              `json:"read_only"`
	Policy         *config.Policy    `json:"policy,omitempty"`
	ExpiresAt      string            `json:"expires_at,omitempty"`
	RefreshExpires string            `json:"refresh_expires_at,omitempty"`
	ThrottledUntil map[string]string `json:"throttled_until,omitempty"`
	Missing        []string          `json:"missing"`
	Hint           string            `json:"hint,omitempty"`
}

func (a *app) authStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: lookupSpec("auth status").Summary,
		Long: "One line of JSON describing the sign-in, without any network call and without the keychain.\n" +
			"`missing` names what is needed before Graph commands can work; `hint` says how to supply it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.printJSON(a.status(flagString(cmd, "account")))
		},
	}
}

func (a *app) status(flag string) authStatus {
	name := a.res.AccountName(flag)
	acct := a.res.Account(name)
	st := authStatus{
		Mode: a.res.Mode, Build: buildName(), Account: name,
		Scopes: config.Scopes(acct), Missing: []string{},
		ReadOnly: a.res.ReadOnly(acct),
	}
	if acct != nil {
		p := acct.Policy
		st.Policy = &p
		st.Login = acct.Login
		st.Tenant = acct.Tenant
	}
	prefix := throttleScope(a.res.Mode, name) + "|"
	for k, u := range a.throttle().Active() {
		if mailbox, ok := strings.CutPrefix(k, prefix); ok {
			if st.ThrottledUntil == nil {
				st.ThrottledUntil = map[string]string{}
			}
			st.ThrottledUntil[mailbox] = u.Format(time.RFC3339)
		}
	}

	if a.res.Mode == config.ModeProxy {
		set := a.res.ProxyURL != ""
		st.ProxyURLSet = &set
		st.Scopes = []string{}
		if !set {
			st.Missing = append(st.Missing, "M365_URL")
			st.Hint = a.t("status.hint_proxy_url")
		}
		return st
	}

	st.ClientIDSet = a.res.ClientID(acct) != ""
	if !st.ClientIDSet {
		st.Missing = append(st.Missing, "client_id")
	}
	if acct == nil {
		st.Missing = append(st.Missing, "sign_in")
		st.Hint = a.t("status.hint_login_new")
		if !st.ClientIDSet {
			st.Hint = a.t("status.hint_client_id", nameOr(name)) + " " + st.Hint
		}
		return st
	}
	kind, loc, found := a.local.describe(name, acct)
	st.Storage, st.Location = kind, loc
	st.SignedIn = found && acct.HomeAccountID != "" && acct.Tenant != ""
	meta := config.LoadMeta(config.MetaPath(a.res.Path, name))
	if meta != nil {
		st.GrantedScopes = meta.GrantedScopes
		if !meta.AccessExpiresAt.IsZero() {
			st.ExpiresAt = meta.AccessExpiresAt.Format(time.RFC3339)
		}
		if !meta.LastTokenAt.IsZero() {
			st.RefreshExpires = meta.LastTokenAt.Add(config.RefreshLifetime).Format(time.RFC3339)
		}
	}
	var hints []string
	if !st.ClientIDSet {
		hints = append(hints, a.t("status.hint_client_id", name))
	}
	if !st.SignedIn {
		st.Missing = append(st.Missing, "sign_in")
		hints = append(hints, a.t("status.hint_login", name))
	} else if meta != nil && meta.LoginScopes != nil {
		missing := config.MissingScopes(st.Scopes, meta.LoginScopes)
		sort.Strings(missing)
		for _, m := range missing {
			st.Missing = append(st.Missing, "scope:"+m)
		}
		if len(missing) > 0 {
			hints = append(hints, a.t("status.hint_scopes", name, joinSpace(missing)))
		}
	}
	st.Hint = strings.Join(hints, " ")
	return st
}

// ConsentURL builds the v2 admin consent link for exactly the given scopes.
func ConsentURL(authorityHost, tenant, clientID string, scopes []string) string {
	full := make([]string, 0, len(scopes))
	for _, s := range scopes {
		full = append(full, "https://graph.microsoft.com/"+s)
	}
	q := url.Values{}
	q.Set("client_id", clientID)
	q.Set("scope", strings.Join(full, " "))
	q.Set("redirect_uri", "http://localhost")
	return strings.TrimRight(authorityHost, "/") + "/" + url.PathEscape(tenant) + "/v2.0/adminconsent?" + q.Encode()
}

func (a *app) authConsentURLCommand() *cobra.Command {
	var tenant string
	cmd := &cobra.Command{
		Use:   "consent-url --tenant <domain|id>",
		Short: lookupSpec("auth consent-url").Summary,
		Long: "Print the link an administrator of the tenant opens to grant admin consent for exactly\n" +
			"the scopes this account's configuration needs. No network call.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(tenant) == "" || strings.ContainsAny(tenant, "/?#") {
				return api.New(api.KindUsage, a.t("auth.consent_need_tenant"))
			}
			name := a.res.AccountName(flagString(cmd, "account"))
			acct := a.res.Account(name)
			clientID := a.res.ClientID(acct)
			if clientID == "" {
				return api.New(api.KindUsage, a.t("auth.no_client_id", orDash(name)))
			}
			if err := api.CheckBase(a.lang, a.res.AuthorityHost, "login.microsoftonline.com", a.res.AllowCustomBase); err != nil {
				return err
			}
			scopes := config.Scopes(acct)
			u := ConsentURL(a.res.AuthorityHost, tenant, clientID, scopes)
			if wantJSON(cmd) {
				return a.printJSON(struct {
					URL    string   `json:"url"`
					Scopes []string `json:"scopes"`
				}{u, scopes})
			}
			a.println("%s", u)
			return nil
		},
	}
	cmd.Flags().StringVar(&tenant, "tenant", "", "tenant domain or id (required)")
	return cmd
}
