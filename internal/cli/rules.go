package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

// Inbox rules are Graph's messageRule resource, unchanged. Before saving,
// the CLI resolves folder paths and derives the risk class from the
// actions: forwarding is send, deleting is delete, permanentDelete is never
// allowed.

const rulesPath = "/mailFolders/inbox/messageRules"

// maxRuleFile bounds a rule file.
const maxRuleFile = 256 << 10

var (
	ruleFields   = map[string]bool{"displayName": true, "sequence": true, "isEnabled": true, "conditions": true, "exceptions": true, "actions": true}
	ruleReadOnly = map[string]bool{"id": true, "isReadOnly": true, "hasError": true, "schema_version": true,
		"@odata.context": true, "@odata.etag": true, "@odata.type": true}
	forwardActions = []string{"forwardTo", "forwardAsAttachmentTo", "redirectTo"}
	writeActions   = map[string]bool{"moveToFolder": true, "copyToFolder": true, "assignCategories": true,
		"markAsRead": true, "markImportance": true, "stopProcessingRules": true}
)

// ruleCheck is what a rule's actions mean for the guardrails.
type ruleCheck struct {
	Class    string
	Forwards []string
	Deletes  bool
	Warnings []string
}

func classRank(c string) int {
	switch c {
	case ClassWrite:
		return 1
	case ClassDelete:
		return 2
	case ClassSend:
		return 3
	}
	return 0
}

func truthy(v any) bool { b, ok := v.(bool); return ok && b }

// set reports whether an action holds anything: every value but null,
// false and an empty list counts, so the guard never depends on its shape.
func set(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case []any:
		return len(x) > 0
	}
	return true
}

// recipientsOf reads the addresses of a forwarding action; ok is false when
// an entry has no plain address.
func recipientsOf(v any) (out []string, ok bool) {
	if v == nil {
		return nil, true
	}
	list, isList := v.([]any)
	if !isList {
		return nil, false
	}
	ok = true
	for _, x := range list {
		m, _ := x.(map[string]any)
		ea, _ := m["emailAddress"].(map[string]any)
		addr, _ := ea["address"].(string)
		if strings.TrimSpace(addr) == "" {
			ok = false
			continue
		}
		out = append(out, strings.TrimSpace(addr))
	}
	return out, ok
}

// ruleFactsT is what a rule does, read without failing: for listing rules
// and for old rules the CLI cannot classify.
type ruleFactsT struct {
	forwards bool
	to       []string
	deletes  bool
}

func ruleFacts(actions map[string]any, toDeleted func(string) bool) ruleFactsT {
	var f ruleFactsT
	for _, k := range forwardActions {
		if v, ok := actions[k]; ok && set(v) {
			f.forwards = true
			addrs, _ := recipientsOf(v)
			f.to = append(f.to, addrs...)
		}
	}
	if set(actions["delete"]) || set(actions["permanentDelete"]) {
		f.deletes = true
	}
	if m, _ := actions["moveToFolder"].(string); m != "" && toDeleted(m) {
		f.deletes = true
	}
	return f
}

// boolActions must hold a JSON boolean when present.
var boolActions = map[string]bool{"delete": true, "permanentDelete": true, "markAsRead": true, "stopProcessingRules": true}

// classifyRule derives the class from a rule's actions. toDeleted tells
// whether a moveToFolder value lies in Deleted Items.
func classifyRule(actions map[string]any, toDeleted func(folder string) bool, t translator) (ruleCheck, error) {
	if len(actions) == 0 {
		return ruleCheck{}, api.New(api.KindValidation, t("rules.no_actions"))
	}
	check := ruleCheck{Class: ClassWrite}
	keys := make([]string, 0, len(actions))
	for k := range actions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		v := actions[k]
		if _, isBool := v.(bool); boolActions[k] && v != nil && !isBool {
			return ruleCheck{}, api.New(api.KindValidation, t("rules.not_boolean", k))
		}
		switch {
		case k == "permanentDelete":
			if truthy(v) {
				return ruleCheck{}, api.New(api.KindRefused, t("rules.permanent_delete"))
			}
		case k == "delete":
			if truthy(v) {
				check.Deletes = true
			}
		case k == "moveToFolder":
			if f, _ := v.(string); f != "" && toDeleted(f) {
				check.Deletes = true
			}
		case containsString(forwardActions, k):
			addrs, ok := recipientsOf(v)
			if !ok {
				return ruleCheck{}, api.New(api.KindValidation, t("rules.bad_recipient", k))
			}
			check.Forwards = append(check.Forwards, addrs...)
		case writeActions[k]:
		default:
			return ruleCheck{}, api.New(api.KindValidation, t("rules.unknown_action", k))
		}
	}
	switch {
	case len(check.Forwards) > 0:
		check.Class = ClassSend
		check.Warnings = []string{t("rules.forward_notice", strings.Join(check.Forwards, ", "))}
	case check.Deletes:
		check.Class = ClassDelete
	}
	return check, nil
}

// ruleUpdateClass is the class of an update: the new actions, or with none
// given the old ones, which the rule keeps.
//
// Whether Graph replaces or merges the actions on PATCH is not measured, so
// an update of a forwarding rule stays send unless the file clears every
// forward the rule had. An old rule the CLI cannot read fails closed to send.
func ruleUpdateClass(old, next map[string]any, toDeleted func(string) bool, t translator) (ruleCheck, error) {
	if next == nil {
		c, err := classifyRule(old, toDeleted, t)
		if err == nil {
			return c, nil
		}
		var e *api.Error
		if errors.As(err, &e) && e.Kind == api.KindRefused {
			return c, err
		}
		return failClosed(ruleFacts(old, toDeleted), t), nil
	}
	c, err := classifyRule(next, toDeleted, t)
	if err != nil {
		return c, err
	}
	of := ruleFacts(old, toDeleted)
	if !of.forwards || c.Class == ClassSend {
		return c, nil
	}
	for _, k := range forwardActions {
		if v, had := old[k]; had && set(v) {
			if nv, given := next[k]; !given || set(nv) {
				fc := failClosed(of, t)
				fc.Deletes = c.Deletes
				return fc, nil
			}
		}
	}
	return c, nil
}

// failClosed is class send, naming the recipients it knows.
func failClosed(f ruleFactsT, t translator) ruleCheck {
	to := f.to
	names := strings.Join(to, ", ")
	if names == "" {
		names = t("rules.unknown_recipients")
	}
	return ruleCheck{Class: ClassSend, Forwards: append([]string{}, to...), Deletes: f.deletes,
		Warnings: []string{t("rules.forward_notice", names)}}
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// translator formats a message in the user's language.
type translator func(key string, a ...any) string

// wellKnownDeleted answers toDeleted without a request: only the names of
// Deleted Items.
func wellKnownDeleted(f string) bool {
	return wellKnownFolders[strings.ToLower(strings.TrimSpace(f))] == "deleteditems"
}

// readRuleFile reads --file (or - for stdin) and checks the top level.
func (a *app) readRuleFile(cmd *cobra.Command) (map[string]any, error) {
	p := flagString(cmd, "file")
	if p == "" {
		return nil, api.New(api.KindUsage, a.t("rules.need_file"))
	}
	var raw []byte
	var err error
	if p == "-" {
		raw, err = io.ReadAll(io.LimitReader(a.stdin, maxRuleFile+1))
	} else {
		raw, err = os.ReadFile(p)
	}
	if err != nil {
		return nil, api.New(api.KindUsage, a.t("rules.file_unreadable", p))
	}
	if len(raw) > maxRuleFile {
		return nil, api.New(api.KindUsage, a.t("rules.file_too_big", maxRuleFile>>10))
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var body map[string]any
	if err := dec.Decode(&body); err != nil || body == nil {
		return nil, api.New(api.KindValidation, a.t("rules.not_object"))
	}
	for k := range body {
		switch {
		case ruleReadOnly[k]:
			delete(body, k)
		case !ruleFields[k]:
			return nil, api.New(api.KindValidation, a.t("rules.unknown_field", k))
		}
	}
	if v, ok := body["actions"]; ok {
		if _, isObj := v.(map[string]any); !isObj {
			return nil, api.New(api.KindValidation, a.t("rules.actions_object"))
		}
	}
	return body, nil
}

func actionsOf(body map[string]any) map[string]any {
	m, _ := body["actions"].(map[string]any)
	return m
}

// prepareRule resolves the folder paths in the actions to ids and derives
// the final class. With createFolders, missing folders are created, except
// in a dry run, which lists them instead.
func (s *mailSession) prepareRule(body map[string]any, createFolders, dry bool) (ruleCheck, []string, error) {
	acts := actionsOf(body)
	if acts == nil {
		// An update without actions: the caller classifies the old ones.
		return ruleCheck{Class: ClassWrite}, nil, nil
	}
	var toCreate []string
	cache := map[string]bool{} // folder id -> in Deleted Items
	for _, k := range []string{"moveToFolder", "copyToFolder"} {
		v, ok := acts[k].(string)
		if !ok || strings.TrimSpace(v) == "" {
			continue
		}
		id, missing, err := s.ruleFolder(v)
		if err != nil {
			return ruleCheck{}, nil, err
		}
		if missing {
			switch {
			case !createFolders:
				return ruleCheck{}, nil, api.New(api.KindValidation, s.a.t("rules.no_folder", v))
			case dry:
				toCreate = append(toCreate, v)
				if segs, err := splitFolderPath(v); err == nil && wellKnownDeleted(segs[0]) {
					cache[v] = true
				}
				continue
			}
			n, err := s.ensurePath(v)
			if err != nil {
				return ruleCheck{}, nil, err
			}
			id = n.ID
		}
		if _, err := s.underDeleted(id, cache); err != nil {
			return ruleCheck{}, nil, err
		}
		acts[k] = id
	}
	check, err := classifyRule(acts, func(f string) bool { return cache[f] || wellKnownDeleted(f) }, s.a.t)
	return check, toCreate, err
}

// ruleFolder resolves a folder of a rule action: a path, a well-known name
// or a folder id. missing is true when no such folder exists.
func (s *mailSession) ruleFolder(v string) (id string, missing bool, err error) {
	n, err := s.resolvePath(v)
	if err == nil {
		return n.ID, false, nil
	}
	if !errors.Is(err, errMissingLevel) {
		return "", false, err
	}
	// Not a path: maybe an id, as `rules show` prints them.
	if validID(v) {
		f, gerr := s.getFolder(v)
		if gerr == nil {
			return f.ID, false, nil
		}
		var e *api.Error
		if !errors.As(gerr, &e) || (e.Kind != api.KindNotFound && e.Kind != api.KindValidation) {
			return "", false, gerr
		}
	}
	return "", true, nil
}

// ensurePath creates the missing levels of a folder path.
func (s *mailSession) ensurePath(p string) (*folderNode, error) {
	segs, err := s.splitPath(p)
	if err != nil {
		return nil, err
	}
	cur, found, err := s.walk(segs, p)
	if err != nil && !errors.Is(err, errMissingLevel) {
		return nil, err
	}
	return s.createLevels(cur, segs[found:])
}

// Listing and numbering.

type graphRule struct {
	ID          string         `json:"id"`
	DisplayName string         `json:"displayName"`
	Sequence    float64        `json:"sequence"`
	IsEnabled   bool           `json:"isEnabled"`
	HasError    bool           `json:"hasError"`
	IsReadOnly  bool           `json:"isReadOnly"`
	Actions     map[string]any `json:"actions"`
}

func (s *mailSession) listRules() ([]graphRule, []map[string]any, error) {
	resp, err := s.do("GET", rulesPath, nil, nil)
	if err != nil {
		return nil, nil, err
	}
	var typed struct {
		Value []graphRule `json:"value"`
	}
	var raw struct {
		Value []map[string]any `json:"value"`
	}
	if err := s.decode(resp, "GET messageRules", &typed); err != nil {
		return nil, nil, err
	}
	if err := s.decode(resp, "GET messageRules", &raw); err != nil || len(raw.Value) != len(typed.Value) {
		return nil, nil, api.New(api.KindServer, s.a.t("api.bad_json", "GET messageRules"))
	}
	idx := make([]int, len(typed.Value))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(i, j int) bool { return typed.Value[idx[i]].Sequence < typed.Value[idx[j]].Sequence })
	rules := make([]graphRule, len(idx))
	raws := make([]map[string]any, len(idx))
	for i, k := range idx {
		rules[i], raws[i] = typed.Value[k], raw.Value[k]
	}
	return rules, raws, nil
}

// findRule resolves a rule number (position in sequence order) or id.
func (s *mailSession) findRule(arg string) (graphRule, map[string]any, error) {
	arg = strings.TrimSpace(arg)
	if n, err := strconv.Atoi(arg); err == nil && len(arg) <= 4 {
		rules, raws, err := s.listRules()
		if err != nil {
			return graphRule{}, nil, err
		}
		if n < 1 || n > len(rules) {
			return graphRule{}, nil, api.New(api.KindUsage, s.a.t("rules.no_number", n, len(rules)))
		}
		return rules[n-1], raws[n-1], nil
	}
	if !validID(arg) {
		return graphRule{}, nil, api.New(api.KindUsage, s.a.t("rules.bad_ref", arg))
	}
	resp, err := s.do("GET", rulesPath+"/"+url.PathEscape(arg), nil, nil)
	if err != nil {
		return graphRule{}, nil, err
	}
	var r graphRule
	var raw map[string]any
	if err := s.decode(resp, "GET messageRule", &r); err != nil {
		return graphRule{}, nil, err
	}
	if err := s.decode(resp, "GET messageRule", &raw); err != nil {
		return graphRule{}, nil, err
	}
	return r, raw, nil
}

type ruleView struct {
	N         int      `json:"n"`
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	Sequence  float64  `json:"sequence"`
	Enabled   bool     `json:"enabled"`
	Forwards  bool     `json:"forwards"`
	ForwardTo []string `json:"forward_to"`
	Deletes   bool     `json:"deletes"`
	HasError  bool     `json:"has_error"`
	ReadOnly  bool     `json:"read_only"`
}

// Commands.

// openRules opens the own mailbox for a rules command after the mailbox
// check; class and leaves go to the guardrails.
func (a *app) openRules(cmd *cobra.Command, what, class string, leaves bool) (*mailSession, error) {
	if strings.TrimSpace(flagString(cmd, "mailbox")) != "" {
		return nil, api.New(api.KindRefused, a.t("settings.own_mailbox_only", what))
	}
	s, _, err := a.openMail(cmd, what, class, leaves, "")
	return s, err
}

// ruleRisk applies the guardrails for a rule's class; a refusal of a
// forwarding rule names the recipients and asks to confirm with the person.
func (a *app) ruleRisk(cmd *cobra.Command, what string, check ruleCheck, leaves bool) error {
	err := a.checkRisk(cmd, what, check.Class, leaves, a.currentAccount(cmd))
	var e *api.Error
	if err != nil && check.Class == ClassSend && len(check.Warnings) > 0 && errors.As(err, &e) {
		return api.New(e.Kind, e.Message+"; "+check.Warnings[0])
	}
	return err
}

// deletedLookup answers toDeleted for the moveToFolder ids of the given
// actions, as Graph returns them, by walking up to Deleted Items.
func (s *mailSession) deletedLookup(actions ...map[string]any) (func(string) bool, error) {
	cache := map[string]bool{}
	for _, acts := range actions {
		m, _ := acts["moveToFolder"].(string)
		if m == "" || wellKnownDeleted(m) || !validID(m) {
			continue
		}
		if _, err := s.underDeleted(m, cache); err != nil {
			return nil, err
		}
	}
	return func(f string) bool { return cache[f] || wellKnownDeleted(f) }, nil
}

func (a *app) rulesCommand() *cobra.Command {
	cmd := &cobra.Command{
		Annotations: map[string]string{annotationRunnable: "true"},
		Use:         "rules",
		Short:       lookupSpec("rules").Summary,
		Long: "List the inbox rules in the order they run, numbered. Forwarding and deleting\n" +
			"rules are marked. Only in the own mailbox.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("rules")
			s, err := a.openRules(cmd, spec.Command, spec.Class, spec.LeavesMailbox)
			if err != nil {
				return err
			}
			rules, _, err := s.listRules()
			if err != nil {
				return err
			}
			all := make([]map[string]any, len(rules))
			for i, r := range rules {
				all[i] = r.Actions
			}
			toDeleted, err := s.deletedLookup(all...)
			if err != nil {
				return err
			}
			views := make([]ruleView, len(rules))
			for i, r := range rules {
				f := ruleFacts(r.Actions, toDeleted)
				fwd := f.to
				if fwd == nil {
					fwd = []string{}
				}
				views[i] = ruleView{N: i + 1, ID: r.ID, Name: r.DisplayName, Sequence: r.Sequence, Enabled: r.IsEnabled,
					Forwards: f.forwards, ForwardTo: fwd, Deletes: f.deletes, HasError: r.HasError, ReadOnly: r.IsReadOnly}
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Rules []ruleView `json:"rules"`
				}{views})
			}
			if len(views) == 0 {
				a.println("%s", a.t("rules.none"))
			}
			for _, v := range views {
				parts := []string{strconv.Itoa(v.N) + ". " + v.Name}
				if v.Enabled {
					parts = append(parts, a.t("rules.on"))
				} else {
					parts = append(parts, a.t("rules.off"))
				}
				if v.Forwards {
					parts = append(parts, a.t("rules.forwards_to", strings.Join(v.ForwardTo, ", ")))
				}
				if v.Deletes {
					parts = append(parts, a.t("rules.deletes"))
				}
				if v.HasError {
					parts = append(parts, a.t("rules.has_error"))
				}
				a.println("%s", strings.Join(parts, " · "))
			}
			return nil
		},
	}
	cmd.PersistentFlags().String("mailbox", "", "not supported: rules exist only in the own mailbox")
	cmd.AddCommand(a.rulesShowCommand(), a.rulesSaveCommand(false), a.rulesSaveCommand(true),
		a.rulesEnableCommand(true), a.rulesEnableCommand(false), a.rulesDeleteCommand())
	return cmd
}

func (a *app) rulesShowCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "show <n|id>",
		Short: lookupSpec("rules show").Summary,
		Long:  "Print one rule as Graph's messageRule JSON, ready to edit and pass to `rules update --file`.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("rules show")
			s, err := a.openRules(cmd, spec.Command, spec.Class, spec.LeavesMailbox)
			if err != nil {
				return err
			}
			_, raw, err := s.findRule(args[0])
			if err != nil {
				return err
			}
			for k := range raw {
				if strings.HasPrefix(k, "@odata.") {
					delete(raw, k)
				}
			}
			return a.printJSON(raw)
		},
	}
}

// rulesSaveCommand is rules create and rules update.
func (a *app) rulesSaveCommand(update bool) *cobra.Command {
	name, use := "rules create", "create --file <rule.json|->"
	if update {
		name, use = "rules update", "update <n|id> --file <rule.json|->"
	}
	cmd := &cobra.Command{
		Use:   use,
		Short: lookupSpec(name).Summary,
		Long: "The file is Graph's messageRule JSON (displayName, sequence, isEnabled, conditions,\n" +
			"exceptions, actions). moveToFolder and copyToFolder take a folder path. Forwarding\n" +
			"rules are class send: confirm with the person first. permanentDelete is never\n" +
			"allowed. --dry-run prints the resolved rule and its class and changes nothing.",
		Args: func(cmd *cobra.Command, args []string) error {
			if update {
				return cobra.ExactArgs(1)(cmd, args)
			}
			return cobra.NoArgs(cmd, args)
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec(name)
			if strings.TrimSpace(flagString(cmd, "mailbox")) != "" {
				return api.New(api.KindRefused, a.t("settings.own_mailbox_only", spec.Command))
			}
			body, err := a.readRuleFile(cmd)
			if err != nil {
				return err
			}
			newActs := actionsOf(body)
			if !update && newActs == nil {
				return api.New(api.KindValidation, a.t("rules.no_actions"))
			}
			dry := flagBool(cmd, "dry-run")
			leaves := spec.LeavesMailbox
			// Before any request: the class the file alone implies.
			pre := ruleCheck{Class: ClassWrite}
			if newActs != nil {
				if pre, err = classifyRule(newActs, wellKnownDeleted, a.t); err != nil {
					return err
				}
			}
			openClass := pre.Class
			if dry {
				openClass, leaves = ClassRead, false
			}
			if !dry {
				if err := a.ruleRisk(cmd, spec.Command, pre, leaves); err != nil {
					return err
				}
			}
			s, err := a.openRules(cmd, spec.Command, openClass, leaves)
			if err != nil {
				return err
			}
			var old graphRule
			if update {
				if old, _, err = s.findRule(args[0]); err != nil {
					return err
				}
				if old.IsReadOnly {
					return api.New(api.KindRefused, a.t("rules.read_only", old.DisplayName))
				}
			}
			check, toCreate, err := s.prepareRule(body, flagBool(cmd, "create-folders"), dry)
			if err != nil {
				return err
			}
			if update {
				toDeleted, err := s.deletedLookup(old.Actions, actionsOf(body))
				if err != nil {
					return err
				}
				uc, err := ruleUpdateClass(old.Actions, actionsOf(body), toDeleted, a.t)
				if err != nil {
					return err
				}
				if newActs == nil || classRank(uc.Class) > classRank(check.Class) {
					check = uc
				}
			}
			if !dry && classRank(check.Class) > classRank(pre.Class) {
				if err := a.ruleRisk(cmd, spec.Command, check, leaves); err != nil {
					return err
				}
			}
			warnings := append([]string{}, check.Warnings...)
			if dry {
				if wantJSON(cmd) {
					return a.printJSON(struct {
						DryRun        bool           `json:"dry_run"`
						Class         string         `json:"class"`
						Rule          map[string]any `json:"rule"`
						CreateFolders []string       `json:"create_folders,omitempty"`
						Warnings      []string       `json:"warnings"`
					}{true, check.Class, body, toCreate, warnings})
				}
				raw, _ := json.MarshalIndent(body, "", "  ")
				a.println("%s", a.t("rules.would_save", check.Class))
				a.println("%s", raw)
				for _, f := range toCreate {
					a.println("%s", a.t("rules.would_create_folder", f))
				}
				for _, w := range warnings {
					a.println("%s", a.t("bulk.warning", w))
				}
				return nil
			}
			method, path := http.MethodPost, rulesPath
			if update {
				method, path = http.MethodPatch, rulesPath+"/"+url.PathEscape(old.ID)
			}
			resp, err := s.do(method, path, nil, body)
			if err != nil {
				return err
			}
			var saved graphRule
			if err := s.decode(resp, method+" messageRule", &saved); err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					ID       string   `json:"id"`
					Name     string   `json:"name"`
					Class    string   `json:"class"`
					Warnings []string `json:"warnings"`
				}{saved.ID, saved.DisplayName, check.Class, warnings})
			}
			key := "rules.created"
			if update {
				key = "rules.updated"
			}
			a.println("%s", a.t(key, saved.DisplayName))
			for _, w := range warnings {
				a.println("%s", a.t("bulk.warning", w))
			}
			return nil
		},
	}
	cmd.Flags().String("file", "", "the rule as JSON, or - for stdin")
	cmd.Flags().Bool("dry-run", false, "print the resolved rule and its class; change nothing")
	cmd.Flags().Bool("create-folders", false, "create folders the actions name that do not exist yet")
	return cmd
}

func (a *app) rulesEnableCommand(enable bool) *cobra.Command {
	name, use := "rules disable", "disable <n|id>"
	if enable {
		name, use = "rules enable", "enable <n|id>"
	}
	return &cobra.Command{
		Use:   use,
		Short: lookupSpec(name).Summary,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec(name)
			s, err := a.openRules(cmd, spec.Command, spec.Class, spec.LeavesMailbox)
			if err != nil {
				return err
			}
			r, _, err := s.findRule(args[0])
			if err != nil {
				return err
			}
			var warnings []string
			if enable {
				toDeleted, err := s.deletedLookup(r.Actions)
				if err != nil {
					return err
				}
				check, err := ruleUpdateClass(r.Actions, nil, toDeleted, a.t)
				if err != nil {
					return err
				}
				if err := a.ruleRisk(cmd, spec.Command, check, spec.LeavesMailbox); err != nil {
					return err
				}
				warnings = check.Warnings
			}
			if _, err := s.do(http.MethodPatch, rulesPath+"/"+url.PathEscape(r.ID), nil, map[string]bool{"isEnabled": enable}); err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					ID       string   `json:"id"`
					Name     string   `json:"name"`
					Enabled  bool     `json:"enabled"`
					Warnings []string `json:"warnings,omitempty"`
				}{r.ID, r.DisplayName, enable, warnings})
			}
			key := "rules.disabled"
			if enable {
				key = "rules.enabled"
			}
			a.println("%s", a.t(key, r.DisplayName))
			for _, w := range warnings {
				a.println("%s", a.t("bulk.warning", w))
			}
			return nil
		},
	}
}

func (a *app) rulesDeleteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <n|id>",
		Short: lookupSpec("rules delete").Summary,
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("rules delete")
			s, err := a.openRules(cmd, spec.Command, spec.Class, spec.LeavesMailbox)
			if err != nil {
				return err
			}
			r, _, err := s.findRule(args[0])
			if err != nil {
				return err
			}
			if _, err := s.do(http.MethodDelete, rulesPath+"/"+url.PathEscape(r.ID), nil, nil); err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				}{r.ID, r.DisplayName})
			}
			a.println("%s", a.t("rules.deleted", r.DisplayName))
			return nil
		},
	}
}
