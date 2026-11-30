package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
)

func (a *app) terminal() bool {
	if a.isTerminal != nil {
		return a.isTerminal()
	}
	f, ok := a.stdin.(*os.File)
	return ok && term.IsTerminal(int(f.Fd()))
}

// prompter asks questions on stderr and reads answers from stdin.
type prompter struct {
	a  *app
	sc *bufio.Scanner
}

func (p *prompter) ask(question, def string) (string, error) {
	if def != "" {
		fmt.Fprintf(p.a.stderr, "%s [%s]: ", question, def)
	} else {
		fmt.Fprintf(p.a.stderr, "%s: ", question)
	}
	if !p.sc.Scan() {
		return "", api.New(api.KindUsage, p.a.t("init.aborted"))
	}
	v := strings.TrimSpace(p.sc.Text())
	if v == "" {
		v = def
	}
	return v, nil
}

func (p *prompter) yesNo(question string, def bool) (bool, error) {
	d := "n"
	if def {
		d = "y"
	}
	for {
		v, err := p.ask(question+" (y/n)", d)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(v) {
		case "y", "yes", "j", "ja":
			return true, nil
		case "n", "no", "nein":
			return false, nil
		}
	}
}

func (a *app) initCommand() *cobra.Command {
	var deviceCode bool
	cmd := &cobra.Command{
		Use:   "init",
		Short: lookupSpec("init").Summary,
		Long: "Interactive setup: asks for the account name, login, shared mailboxes, whether sending\n" +
			"is allowed and the language, signs in, and verifies the result with GET /me.\n" +
			"Needs a terminal; agents never run it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.refuseInProxy("init"); err != nil {
				return err
			}
			if !a.terminal() {
				return api.New(api.KindUsage, a.t("init.needs_terminal"))
			}
			p := &prompter{a: a, sc: bufio.NewScanner(a.stdin)}
			cfg, err := config.Load(a.res.Path)
			if err != nil {
				return a.configErr(err)
			}
			defName := cfg.DefaultAccount
			if defName == "" {
				defName = "work"
			}

			var name string
			for {
				if name, err = p.ask(a.t("init.q_name"), defName); err != nil {
					return err
				}
				if config.ValidName(name) {
					break
				}
				fmt.Fprintln(a.stderr, a.t("config.bad_name", name))
			}
			var existing config.Account
			if ac := cfg.Accounts[name]; ac != nil {
				existing = *ac
			}
			var login string
			for {
				if login, err = p.ask(a.t("init.q_login"), existing.Login); err != nil {
					return err
				}
				if strings.Contains(login, "@") {
					break
				}
				fmt.Fprintln(a.stderr, a.t("config.bad_address", "login"))
			}
			mailboxes := map[string]string{}
			for {
				line, err := p.ask(a.t("init.q_mailbox"), "")
				if err != nil {
					return err
				}
				if line == "" {
					break
				}
				alias, addr, ok := strings.Cut(line, "=")
				alias, addr = strings.TrimSpace(alias), strings.TrimSpace(addr)
				if !ok || !config.ValidName(alias) || !strings.Contains(addr, "@") {
					fmt.Fprintln(a.stderr, a.t("init.bad_mailbox"))
					continue
				}
				mailboxes[alias] = addr
			}
			send, err := p.yesNo(a.t("init.q_send"), existing.Policy.Send)
			if err != nil {
				return err
			}
			lang, err := p.ask(a.t("init.q_lang"), a.lang)
			if err != nil {
				return err
			}
			if lang != "en" && lang != "de" {
				lang = a.lang
			}

			acct := cfg.EnsureAccount(name)
			if acct.Login != "" && !strings.EqualFold(acct.Login, login) {
				// A new login invalidates the stored sign-in of the old one;
				// its tokens go now, so a failed sign-in leaves none behind.
				acct.Tenant, acct.HomeAccountID = "", ""
				if err := a.local.purge(name); err != nil {
					return err
				}
				_ = config.RemoveMeta(config.MetaPath(a.res.Path, name))
			}
			acct.Login = login
			if len(mailboxes) > 0 {
				acct.Mailboxes = mailboxes
			}
			acct.Policy.Send = send
			cfg.Lang = lang
			if err := a.saveConfig(cfg); err != nil {
				return a.configErr(err)
			}
			a.res.File = cfg
			a.lang = lang

			out, err := a.login(cmd.Context(), name, deviceCode)
			if err != nil {
				return err
			}
			me, err := a.fetchMeAs(cmd, out.Account)
			if err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					*loginOutcome
					DisplayName string `json:"display_name"`
				}{out, me.DisplayName})
			}
			a.println("%s", a.t("init.done", me.DisplayName, out.Account))
			return nil
		},
	}
	cmd.Flags().BoolVar(&deviceCode, "device-code", false, "use the device code flow instead of the browser")
	return cmd
}

// fetchMeAs runs GET /me for a named account.
func (a *app) fetchMeAs(cmd *cobra.Command, name string) (*meView, error) {
	if err := cmd.Flags().Set("account", name); err != nil {
		return nil, err
	}
	return a.fetchMe(cmd)
}
