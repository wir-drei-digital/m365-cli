package cli

import (
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

func (a *app) newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "m365",
		Short: "Microsoft 365 Outlook from the shell, built for agents and humans",
		Long: "Microsoft 365 Outlook (mail, calendar, contacts) from the shell, built for agents and humans.\n\n" +
			"stdout carries only the result; errors are one line of JSON on stderr.\n" +
			"Exit codes: 0 success, 1 API or network error, 2 usage error or refusal.\n\n" +
			"Run `m365 commands --json` for the machine-readable catalog.",
		RunE:          a.groupRunE,
		SilenceErrors: true,
		SilenceUsage:  true,
	}
	// Every command is in the catalog; cobra's generated completion command
	// is not, so it is switched off.
	root.CompletionOptions.DisableDefaultCmd = true
	pf := root.PersistentFlags()
	pf.String("account", "", "account to use (default: M365_ACCOUNT, then default_account)")
	pf.Bool("json", false, "machine-readable output (schema_version 1)")
	pf.Bool("verbose", false, "log requests to stderr (tokens and addresses redacted)")
	pf.Bool("force", false, "confirm send- and delete-class operations")
	root.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return api.New(api.KindUsage, err.Error())
	})
	root.AddCommand(
		a.versionCommand(),
		a.commandsCommand(),
		a.configCommand(),
		a.accountsCommand(),
		a.authCommand(),
		a.initCommand(),
		a.meCommand(),
		a.mailCommand(),
		a.categoriesCommand(),
		a.rulesCommand(),
		a.todayCommand(),
		a.weekCommand(),
		a.eventsCommand(),
		a.eventCommand(),
		a.freebusyCommand(),
		a.contactsCommand(),
		a.peopleCommand(),
		a.apiCommand(),
	)
	return root
}

// groupRunE answers a bare group command (`m365`, `m365 auth`) or an unknown
// subcommand with a usage error instead of help on stdout and exit 0.
func (a *app) groupRunE(cmd *cobra.Command, args []string) error {
	var subs []string
	for _, c := range cmd.Commands() {
		if c.IsAvailableCommand() {
			subs = append(subs, c.Name())
		}
	}
	if len(args) > 0 {
		return api.New(api.KindUsage, a.t("usage.unknown_command", args[0], cmd.CommandPath(), strings.Join(subs, ", ")))
	}
	return api.New(api.KindUsage, a.t("usage.need_subcommand", cmd.CommandPath(), strings.Join(subs, ", ")))
}

func flagString(cmd *cobra.Command, name string) string {
	v, _ := cmd.Flags().GetString(name)
	return v
}

func flagBool(cmd *cobra.Command, name string) bool {
	v, _ := cmd.Flags().GetBool(name)
	return v
}
