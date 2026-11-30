package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
)

func (a *app) configCommand() *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Manage the config file", RunE: a.groupRunE}
	cmd.AddCommand(&cobra.Command{
		Use:   "path",
		Short: lookupSpec("config path").Summary,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if a.res.Path == "" {
				return api.New(api.KindUsage, a.t("config.no_location"))
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Path string `json:"path"`
				}{a.res.Path})
			}
			a.println("%s", a.res.Path)
			return nil
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "set <key> <value>",
		Short: lookupSpec("config set").Summary,
		Long: lookupSpec("config set").Summary + ".\n\nKeys:\n  " + strings.Join(config.ValidKeys, "\n  ") +
			"\n\nEnvironment variables win over the file.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.editConfig(cmd, "config set", args[0], func(c *config.Config) error {
				return config.Set(c, args[0], args[1])
			})
		},
	})
	cmd.AddCommand(&cobra.Command{
		Use:   "unset <key>",
		Short: lookupSpec("config unset").Summary,
		Long: lookupSpec("config unset").Summary + ".\n\nKeys: as for `config set`, plus account.<name> to remove an account.\n" +
			"Removing a key that is not set succeeds and changes nothing.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.editConfig(cmd, "config unset", args[0], func(c *config.Config) error {
				return config.Unset(c, args[0])
			})
		},
	})
	return cmd
}

// editConfig loads the file (not the environment overlay), applies edit and
// saves it.
func (a *app) editConfig(cmd *cobra.Command, what, key string, edit func(*config.Config) error) error {
	if err := a.refuseInProxy(what); err != nil {
		return err
	}
	c, err := config.Load(a.res.Path)
	if err != nil {
		return a.configErr(err)
	}
	signedIn := map[string]bool{}
	for n, ac := range c.Accounts {
		signedIn[n] = ac.HomeAccountID != ""
	}
	if err := edit(c); err != nil {
		return a.configErr(err)
	}
	// An account that is gone, or whose sign-in the edit invalidated (a
	// different login), loses its tokens too.
	for n, was := range signedIn {
		if ac := c.Accounts[n]; was && (ac == nil || ac.HomeAccountID == "") {
			if err := a.local.purge(n); err != nil {
				return err
			}
			_ = config.RemoveMeta(config.MetaPath(a.res.Path, n))
		}
	}
	if err := a.saveConfig(c); err != nil {
		return a.configErr(err)
	}
	for _, n := range c.AccountNames() {
		if _, existed := signedIn[n]; !existed {
			fmt.Fprintln(a.stderr, a.t("config.created_account", n))
		}
	}
	if wantJSON(cmd) {
		return a.printJSON(struct {
			Key  string `json:"key"`
			Path string `json:"path"`
		}{key, a.res.Path})
	}
	a.println("%s", a.t("config.saved", key))
	return nil
}

type accountView struct {
	Name      string            `json:"name"`
	Default   bool              `json:"default"`
	Login     string            `json:"login"`
	SignedIn  bool              `json:"signed_in"`
	Storage   string            `json:"storage"`
	Mailboxes map[string]string `json:"mailboxes"`
	Policy    config.Policy     `json:"policy"`
}

func (a *app) accountsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "accounts",
		Short: lookupSpec("accounts").Summary,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := a.res.File
			views := []accountView{}
			for _, n := range c.AccountNames() {
				ac := c.Accounts[n]
				mb := ac.Mailboxes
				if mb == nil {
					mb = map[string]string{}
				}
				views = append(views, accountView{
					Name: n, Default: n == c.DefaultAccount, Login: ac.Login,
					SignedIn: ac.HomeAccountID != "", Storage: ac.StorageKind(),
					Mailboxes: mb, Policy: ac.Policy,
				})
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Accounts []accountView `json:"accounts"`
				}{views})
			}
			if len(views) == 0 {
				a.println("%s", a.t("accounts.none"))
				return nil
			}
			for _, v := range views {
				mark := " "
				if v.Default {
					mark = "*"
				}
				state := a.t("accounts.signed_out")
				if v.SignedIn {
					state = a.t("accounts.signed_in")
				}
				login := v.Login
				if login == "" {
					login = "-"
				}
				a.println("%s %-12s %-32s %s", mark, v.Name, login, state)
			}
			return nil
		},
	}
}

// saveConfig writes the config file. In the default location the m365
// directory is tightened to 0700; a path chosen with M365_CONFIG is left as
// the user set it up.
func (a *app) saveConfig(c *config.Config) error {
	if !a.res.CustomPath {
		if err := config.PrivateDir(config.Dir(a.res.Path)); err != nil {
			return err
		}
	}
	return config.Save(a.res.Path, c)
}
