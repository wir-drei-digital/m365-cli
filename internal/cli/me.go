package cli

import (
	"encoding/json"
	"net/url"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

type meView struct {
	DisplayName       string `json:"display_name"`
	UserPrincipalName string `json:"user_principal_name"`
	Mail              string `json:"mail"`
	ID                string `json:"id"`
}

// fetchMe calls GET /me with a narrow $select.
func (a *app) fetchMe(cmd *cobra.Command) (*meView, error) {
	spec := lookupSpec("me")
	if err := a.checkRisk(cmd, spec.Command, spec.Class, spec.LeavesMailbox, a.currentAccount(cmd)); err != nil {
		return nil, err
	}
	t, err := a.resolveTarget(cmd)
	if err != nil {
		return nil, err
	}
	c, err := a.graphClient(cmd, t)
	if err != nil {
		return nil, err
	}
	resp, err := c.Do(cmd.Context(), api.Request{
		Method: spec.Method, Path: spec.Path,
		Query: url.Values{"$select": {"displayName,userPrincipalName,mail,id"}},
	})
	if err != nil {
		return nil, err
	}
	var raw struct {
		DisplayName       string `json:"displayName"`
		UserPrincipalName string `json:"userPrincipalName"`
		Mail              string `json:"mail"`
		ID                string `json:"id"`
	}
	if err := json.Unmarshal(resp.Body, &raw); err != nil {
		return nil, api.New(api.KindServer, a.t("api.bad_json", "GET /me"))
	}
	return &meView{raw.DisplayName, raw.UserPrincipalName, raw.Mail, raw.ID}, nil
}

func (a *app) meCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "me",
		Short: lookupSpec("me").Summary,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			me, err := a.fetchMe(cmd)
			if err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(me)
			}
			a.println("%s <%s>", me.DisplayName, me.UserPrincipalName)
			return nil
		},
	}
}
