package cli

import (
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

// Master categories live in the mailbox settings of the signed-in person;
// Microsoft has no delegated scope for another mailbox's, so --mailbox is
// refused.

// annotationRunnable marks a command group that also runs on its own.
const annotationRunnable = "runnable"

type masterCategory struct {
	ID    string `json:"id"`
	Name  string `json:"displayName"`
	Color string `json:"color"`
}

func (s *mailSession) masterCategories() ([]masterCategory, error) {
	resp, err := s.do("GET", "/outlook/masterCategories", nil, nil)
	if err != nil {
		return nil, err
	}
	var list struct {
		Value []masterCategory `json:"value"`
	}
	if err := s.decode(resp, "GET masterCategories", &list); err != nil {
		return nil, err
	}
	return list.Value, nil
}

// openOwnSettings opens the own mailbox for a mailbox-settings command.
func (a *app) openOwnSettings(cmd *cobra.Command, spec Spec) (*mailSession, error) {
	if strings.TrimSpace(flagString(cmd, "mailbox")) != "" {
		return nil, api.New(api.KindRefused, a.t("settings.own_mailbox_only", spec.Command))
	}
	s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
	return s, err
}

type categoryView struct {
	Name  string `json:"name"`
	Color string `json:"color"`
}

func (a *app) categoriesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Annotations: map[string]string{annotationRunnable: "true"},
		Use:         "categories",
		Short:       lookupSpec("categories").Summary,
		Long: "List the categories of the own mailbox with their colours. Not available with\n" +
			"--mailbox: Microsoft allows this only in the signed-in person's own mailbox.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := a.openOwnSettings(cmd, lookupSpec("categories"))
			if err != nil {
				return err
			}
			list, err := s.masterCategories()
			if err != nil {
				return err
			}
			views := make([]categoryView, 0, len(list))
			for _, c := range list {
				views = append(views, categoryView{c.Name, colorOf(c.Color)})
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Categories []categoryView `json:"categories"`
				}{views})
			}
			if len(views) == 0 {
				a.println("%s", a.t("categories.none"))
			}
			for _, v := range views {
				a.println("%s · %s", v.Name, v.Color)
			}
			return nil
		},
	}
	cmd.PersistentFlags().String("mailbox", "", "not supported: categories exist only in the own mailbox")
	cmd.AddCommand(a.categoriesCreateCommand())
	return cmd
}

func (a *app) categoriesCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <name> [--color <colour>]",
		Short: lookupSpec("categories create").Summary,
		Long:  "Add a category to the own mailbox. Colours: " + strings.Join(colorNames, ", ") + ".",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("categories create")
			name := strings.TrimSpace(args[0])
			if name == "" {
				return api.New(api.KindUsage, a.t("categories.need_name"))
			}
			body := map[string]string{"displayName": name}
			if c := flagString(cmd, "color"); c != "" {
				p, ok := presetOf(c)
				if !ok {
					return api.New(api.KindUsage, a.t("categories.bad_color", c, strings.Join(colorNames, ", ")))
				}
				body["color"] = p
			}
			s, err := a.openOwnSettings(cmd, spec)
			if err != nil {
				return err
			}
			resp, err := s.do(http.MethodPost, "/outlook/masterCategories", nil, body)
			if err != nil {
				return err
			}
			var c masterCategory
			if err := s.decode(resp, "POST masterCategories", &c); err != nil {
				return err
			}
			v := categoryView{c.Name, colorOf(c.Color)}
			if wantJSON(cmd) {
				return a.printJSON(v)
			}
			a.println("%s", a.t("categories.created", v.Name, v.Color))
			return nil
		},
	}
	cmd.Flags().String("color", "", "colour name, e.g. red, orange, blue")
	return cmd
}
