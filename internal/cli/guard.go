package cli

import (
	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/config"
)

// checkRisk applies the guardrails to a Graph operation before any network
// I/O. Every refusal is kind refused: nothing was sent.
//
// Order matters for the advice given: read-only and proxy mode cannot be
// overridden, policy.send cannot be overridden by --force, and only then is
// --force asked for.
func (a *app) checkRisk(cmd *cobra.Command, what, class string, leaves bool, acct *config.Account) error {
	if class == ClassNone || class == ClassRead {
		return nil
	}
	if a.res.ReadOnly(acct) {
		return api.New(api.KindRefused, a.t("refused.read_only", what, a.readOnlySource()))
	}
	if a.res.Mode == config.ModeProxy && (class == ClassSend || leaves) {
		return api.New(api.KindRefused, a.t("refused.proxy", what))
	}
	if class == ClassSend && (acct == nil || !acct.Policy.Send) {
		return api.New(api.KindRefused, a.t("refused.policy_send", what))
	}
	if (class == ClassSend || class == ClassDelete) && !flagBool(cmd, "force") {
		return api.New(api.KindRefused, a.t("refused.force", what, class))
	}
	return nil
}

// refuseInProxy refuses login and config-writing commands in proxy mode.
func (a *app) refuseInProxy(what string) error {
	if a.res.Mode == config.ModeProxy {
		return api.New(api.KindRefused, a.t("refused.proxy_admin", what))
	}
	return nil
}

// readOnlySource names what switched read-only mode on.
func (a *app) readOnlySource() string {
	if a.res.ReadOnlyEnv {
		return "M365_READ_ONLY"
	}
	return "policy.read_only"
}
