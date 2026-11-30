package cli

import (
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/refs"
)

// Contacts and people: read-only lookups in the account's own contacts and
// in Microsoft's list of people the user works with. Names and addresses
// appear on stdout only, never in errors.

const contactSelect = "displayName,givenName,surname,emailAddresses,companyName,jobTitle,businessPhones,mobilePhone"

const peopleSelect = "displayName,scoredEmailAddresses,companyName,jobTitle"

type graphContact struct {
	DisplayName    string `json:"displayName"`
	EmailAddresses []struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddresses"`
	CompanyName    string   `json:"companyName"`
	JobTitle       string   `json:"jobTitle"`
	BusinessPhones []string `json:"businessPhones"`
	MobilePhone    string   `json:"mobilePhone"`
}

// contactView is a contact in --json output.
type contactView struct {
	Name           string   `json:"name"`
	Emails         []string `json:"emails"`
	Company        string   `json:"company"`
	JobTitle       string   `json:"job_title"`
	BusinessPhones []string `json:"business_phones"`
	MobilePhone    string   `json:"mobile_phone"`
}

type graphPerson struct {
	DisplayName          string `json:"displayName"`
	ScoredEmailAddresses []struct {
		Address string `json:"address"`
	} `json:"scoredEmailAddresses"`
	CompanyName string `json:"companyName"`
	JobTitle    string `json:"jobTitle"`
}

// personView is a person in --json output.
type personView struct {
	Name     string   `json:"name"`
	Emails   []string `json:"emails"`
	Company  string   `json:"company"`
	JobTitle string   `json:"job_title"`
}

// openLookup applies the guardrails and opens the account's own mailbox.
func (a *app) openLookup(cmd *cobra.Command, name string) (*mailSession, error) {
	spec := lookupSpec(name)
	if err := a.checkRisk(cmd, spec.Command, spec.Class, spec.LeavesMailbox, a.currentAccount(cmd)); err != nil {
		return nil, err
	}
	s, _, err := a.openBox(cmd, "", refs.KindMessage)
	return s, err
}

// personLine is "Name · addr, addr · Company · Title" without empty parts.
func personLine(name string, emails []string, extra ...string) string {
	parts := []string{}
	if name != "" {
		parts = append(parts, name)
	}
	if len(emails) > 0 {
		parts = append(parts, strings.Join(emails, ", "))
	}
	for _, e := range extra {
		if strings.TrimSpace(e) != "" {
			parts = append(parts, e)
		}
	}
	return "  " + strings.Join(parts, " · ")
}

func (a *app) contactsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "contacts [words...]",
		Short: lookupSpec("contacts").Summary,
		Long: "Your Outlook contacts, sorted by name. Words narrow the list: Microsoft is asked for\n" +
			"contacts whose display name, given name or surname starts with the first word, and\n" +
			"every word must then appear in the name, an address or the company.",
		RunE: func(cmd *cobra.Command, args []string) error {
			top := flagInt(cmd, "top")
			if err := checkTop(a, top); err != nil {
				return err
			}
			var words []string
			for _, w := range args {
				words = append(words, strings.Fields(w)...)
			}
			s, err := a.openLookup(cmd, "contacts")
			if err != nil {
				return err
			}
			// Measured: contacts take the startswith filter together with
			// $orderby=displayName.
			q := url.Values{"$select": {contactSelect}, "$top": {strconv.Itoa(top)}, "$orderby": {"displayName"}}
			if len(words) > 0 {
				q.Set("$filter", contactFilter(words[0]))
			}
			resp, err := s.do("GET", "/contacts", q, nil)
			if err != nil {
				return err
			}
			var list struct {
				Value    []graphContact `json:"value"`
				NextLink string         `json:"@odata.nextLink"`
			}
			if err := s.decode(resp, "GET contacts", &list); err != nil {
				return err
			}
			views := []contactView{}
			for _, c := range list.Value {
				v := contactView{Name: c.DisplayName, Emails: []string{}, Company: c.CompanyName, JobTitle: c.JobTitle,
					BusinessPhones: append([]string{}, c.BusinessPhones...), MobilePhone: c.MobilePhone}
				for _, e := range c.EmailAddresses {
					if e.Address != "" {
						v.Emails = append(v.Emails, e.Address)
					}
				}
				if !matchesWords(words, append([]string{v.Name, v.Company}, v.Emails...)...) {
					continue
				}
				views = append(views, v)
			}
			sort.SliceStable(views, func(i, j int) bool { return strings.ToLower(views[i].Name) < strings.ToLower(views[j].Name) })
			more := list.NextLink != ""
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Contacts []contactView `json:"contacts"`
					More     bool          `json:"more"`
				}{views, more})
			}
			if len(views) == 0 {
				a.println("%s", a.t("contacts.none"))
			}
			for _, v := range views {
				phones := append(append([]string{}, v.BusinessPhones...), v.MobilePhone)
				a.println("%s", personLine(v.Name, v.Emails, v.Company, v.JobTitle, strings.Trim(strings.Join(phones, ", "), ", ")))
			}
			if more {
				a.println("  %s", a.t("contacts.more", top))
			}
			return nil
		},
	}
	cmd.Flags().Int("top", defaultTop, fmt.Sprintf("how many contacts (at most %d)", maxTop))
	return cmd
}

func (a *app) peopleCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "people <name...>",
		Short: lookupSpec("people").Summary,
		Long: "People you work with whose name matches, most relevant first, with their addresses:\n" +
			"the way to turn a name into an address for --to or --attendee.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			top := flagInt(cmd, "top")
			if err := checkTop(a, top); err != nil {
				return err
			}
			if strings.TrimSpace(strings.Join(args, "")) == "" {
				return api.New(api.KindUsage, a.t("mail.search_empty"))
			}
			s, err := a.openLookup(cmd, "people")
			if err != nil {
				return err
			}
			q := url.Values{"$select": {peopleSelect}, "$top": {strconv.Itoa(top)}, "$search": {searchQuery(args)}}
			resp, err := s.do("GET", "/people", q, nil)
			if err != nil {
				return err
			}
			var list struct {
				Value    []graphPerson `json:"value"`
				NextLink string        `json:"@odata.nextLink"`
			}
			if err := s.decode(resp, "GET people", &list); err != nil {
				return err
			}
			views := []personView{}
			for _, p := range list.Value {
				v := personView{Name: p.DisplayName, Emails: []string{}, Company: p.CompanyName, JobTitle: p.JobTitle}
				for _, e := range p.ScoredEmailAddresses {
					if e.Address != "" {
						v.Emails = append(v.Emails, e.Address)
					}
				}
				views = append(views, v)
			}
			more := list.NextLink != ""
			if wantJSON(cmd) {
				return a.printJSON(struct {
					People []personView `json:"people"`
					More   bool         `json:"more"`
				}{views, more})
			}
			if len(views) == 0 {
				a.println("%s", a.t("people.none"))
			}
			for _, v := range views {
				a.println("%s", personLine(v.Name, v.Emails, v.Company, v.JobTitle))
			}
			if more {
				a.println("  %s", a.t("contacts.more", top))
			}
			return nil
		},
	}
	cmd.Flags().Int("top", 10, fmt.Sprintf("how many people (at most %d)", maxTop))
	return cmd
}
