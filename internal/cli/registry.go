package cli

import (
	"net/http"
	"strings"

	"github.com/wir-drei-digital/m365-cli/internal/config"
)

// Risk classes. send means something leaves the mailbox: mail, invitations,
// cancellations, meeting responses.
const (
	ClassRead   = "read"
	ClassWrite  = "write"
	ClassSend   = "send"
	ClassDelete = "delete"
	// ClassNone marks administrative commands that do not call Graph.
	ClassNone = "none"
	// ClassByPath marks `api`, whose class follows the request.
	ClassByPath = "by_path"
)

// Spec is one command in the registry: its risk class, the scopes it needs
// and the Graph call it makes. `m365 commands --json` publishes this table
// and a golden file in the tests catches every change.
type Spec struct {
	Command string   `json:"command"`
	Class   string   `json:"class"`
	Method  string   `json:"method,omitempty"`
	Path    string   `json:"path,omitempty"`
	Scopes  []string `json:"scopes"`
	// LeavesMailbox marks writes that proxy mode refuses (moves, calendar
	// changes) on top of every send-class command.
	LeavesMailbox bool `json:"leaves_mailbox,omitempty"`
	// FlagClass names flags that raise the class of one call, e.g.
	// {"--send": "send"} on mail reply.
	FlagClass map[string]string `json:"flag_class,omitempty"`
	// FlagScopes names the extra scopes such a flag needs, e.g.
	// {"--send": ["Mail.Send"]}.
	FlagScopes map[string][]string `json:"flag_scopes,omitempty"`
	// EscalatesTo is the class a call can get at run time from the item it
	// touches, decided after reading it and before changing it: event
	// update and delete become send when other people are on the event.
	EscalatesTo string `json:"escalates_to,omitempty"`
	Summary     string `json:"summary"`
}

var (
	mailScopes     = []string{config.ScopeMailReadWrite}
	mailSendScopes = []string{config.ScopeMailReadWrite, config.ScopeMailSend}
	sendFlag       = map[string]string{"--send": ClassSend}
	sendFlagScopes = map[string][]string{"--send": {config.ScopeMailSend}}
	calScopes      = []string{config.ScopeCalendarsReadWrite}
	settingsScopes = []string{config.ScopeMailboxSettingsRW}
)

// registry lists every command, in catalog order.
var registry = []Spec{
	{Command: "accounts", Class: ClassNone, Scopes: []string{}, Summary: "List configured accounts"},
	{Command: "api", Class: ClassByPath, Scopes: []string{}, Summary: "Raw Graph request; known paths inherit their class, unknown mutations count as send"},
	{Command: "auth consent-url", Class: ClassNone, Scopes: []string{}, Summary: "Print the admin consent link for the configured scopes"},
	{Command: "auth login", Class: ClassNone, Scopes: []string{}, Summary: "Sign in (browser, or device code); needs a human"},
	{Command: "auth logout", Class: ClassNone, Scopes: []string{}, Summary: "Remove the account's tokens"},
	{Command: "auth status", Class: ClassNone, Scopes: []string{}, Summary: "Show mode, account, storage, scopes and what is missing (no network)"},
	{Command: "categories", Class: ClassRead, Method: http.MethodGet, Path: "/me/outlook/masterCategories", Scopes: settingsScopes, Summary: "List the categories of the own mailbox with their colours"},
	{Command: "categories create", Class: ClassWrite, Method: http.MethodPost, Path: "/me/outlook/masterCategories", Scopes: settingsScopes, Summary: "Add a category with a colour to the own mailbox"},
	{Command: "commands", Class: ClassNone, Scopes: []string{}, Summary: "List every command (--json for the catalog)"},
	{Command: "config path", Class: ClassNone, Scopes: []string{}, Summary: "Print the config file path"},
	{Command: "config set", Class: ClassNone, Scopes: []string{}, Summary: "Set a config value"},
	{Command: "config unset", Class: ClassNone, Scopes: []string{}, Summary: "Remove a config value"},
	{Command: "contacts", Class: ClassRead, Method: http.MethodGet, Path: "/me/contacts", Scopes: []string{config.ScopeContactsRead}, Summary: "List or find your Outlook contacts"},
	{Command: "event create", Class: ClassWrite, Method: http.MethodPost, Path: "/me/events", Scopes: calScopes, LeavesMailbox: true, FlagClass: map[string]string{"--attendee": ClassSend}, Summary: "Create an event (--attendee sends invitations)"},
	{Command: "event delete", Class: ClassDelete, Method: http.MethodDelete, Path: "/me/events/{id}", Scopes: calScopes, LeavesMailbox: true, EscalatesTo: ClassSend, Summary: "Delete an event; send class when that cancels a meeting or declines an invitation"},
	{Command: "event respond", Class: ClassSend, Method: http.MethodPost, Path: "/me/events/{id}/accept", Scopes: calScopes, LeavesMailbox: true, FlagClass: map[string]string{"--no-notify": ClassWrite}, Summary: "Accept, decline or tentatively accept an invitation (--no-notify sends nothing)"},
	{Command: "event update", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/events/{id}", Scopes: calScopes, LeavesMailbox: true, FlagClass: map[string]string{"--add-attendee": ClassSend, "--remove-attendee": ClassSend}, EscalatesTo: ClassSend, Summary: "Change an event (If-Match); send class when the event has attendees"},
	{Command: "events", Class: ClassRead, Method: http.MethodGet, Path: "/me/calendarView", Scopes: calScopes, Summary: "List events in a range of days, or find them by words"},
	{Command: "freebusy", Class: ClassRead, Method: http.MethodPost, Path: "/me/calendar/getSchedule", Scopes: calScopes, Summary: "Busy and free times of people"},
	{Command: "init", Class: ClassNone, Scopes: []string{}, Summary: "Interactive setup; needs a terminal"},
	{Command: "mail archive", Class: ClassWrite, Method: http.MethodPost, Path: "/me/messages/{id}/move", Scopes: mailScopes, LeavesMailbox: true, Summary: "Move messages to Archive (refs or a selector)"},
	{Command: "mail attachment", Class: ClassRead, Method: http.MethodGet, Path: "/me/messages/{id}/attachments", Scopes: mailScopes, Summary: "List a message's attachments, or save one"},
	{Command: "mail categorize", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/messages/{id}", Scopes: mailScopes, Summary: "Add or remove categories on messages (refs or a selector)"},
	{Command: "mail delete", Class: ClassDelete, Method: http.MethodPost, Path: "/me/messages/{id}/move", Scopes: mailScopes, LeavesMailbox: true, Summary: "Move messages to Deleted Items, never a permanent delete"},
	{Command: "mail draft", Class: ClassWrite, Method: http.MethodPost, Path: "/me/messages", Scopes: mailScopes, Summary: "Save a new message as a draft"},
	{Command: "mail draft edit", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/messages/{id}", Scopes: mailScopes, Summary: "Change a saved draft: recipients, subject, attachments; the text only on new drafts"},
	{Command: "mail folder create", Class: ClassWrite, Method: http.MethodPost, Path: "/me/mailFolders/{id}/childFolders", Scopes: mailScopes, Summary: "Create a folder by path (--parents for missing levels)"},
	{Command: "mail folder delete", Class: ClassDelete, Method: http.MethodPost, Path: "/me/mailFolders/{id}/move", Scopes: mailScopes, LeavesMailbox: true, Summary: "Move a folder with its contents to Deleted Items"},
	{Command: "mail folder move", Class: ClassWrite, Method: http.MethodPost, Path: "/me/mailFolders/{id}/move", Scopes: mailScopes, LeavesMailbox: true, EscalatesTo: ClassDelete, Summary: "Move a folder below another; into Deleted Items is class delete"},
	{Command: "mail folder rename", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/mailFolders/{id}", Scopes: mailScopes, Summary: "Rename a folder"},
	{Command: "mail folders", Class: ClassRead, Method: http.MethodGet, Path: "/me/mailFolders", Scopes: mailScopes, Summary: "List all folders as a tree with paths and counts"},
	{Command: "mail forward", Class: ClassWrite, Method: http.MethodPost, Path: "/me/messages/{id}/createForward", Scopes: mailScopes, FlagClass: sendFlag, FlagScopes: sendFlagScopes, Summary: "Save a forward as a draft (--send sends it)"},
	{Command: "mail list", Class: ClassRead, Method: http.MethodGet, Path: "/me/mailFolders/{folder}/messages", Scopes: mailScopes, Summary: "List messages in a folder, newest first"},
	{Command: "mail mark", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/messages/{id}", Scopes: mailScopes, Summary: "Mark messages read, unread, flagged or unflagged (refs or a selector)"},
	{Command: "mail move", Class: ClassWrite, Method: http.MethodPost, Path: "/me/messages/{id}/move", Scopes: mailScopes, LeavesMailbox: true, EscalatesTo: ClassDelete, Summary: "Move messages to a folder (refs or a selector); into Deleted Items is class delete"},
	{Command: "mail read", Class: ClassRead, Method: http.MethodGet, Path: "/me/messages/{id}", Scopes: mailScopes, Summary: "Show a message as clean text (does not mark it read)"},
	{Command: "mail reply", Class: ClassWrite, Method: http.MethodPost, Path: "/me/messages/{id}/createReply", Scopes: mailScopes, FlagClass: sendFlag, FlagScopes: sendFlagScopes, Summary: "Save a reply as a draft (--all for everyone, --send sends it)"},
	{Command: "mail search", Class: ClassRead, Method: http.MethodGet, Path: "/me/messages", Scopes: mailScopes, Summary: "Search messages, newest first"},
	{Command: "mail send", Class: ClassSend, Method: http.MethodPost, Path: "/me/messages/{id}/send", Scopes: mailSendScopes, LeavesMailbox: true, Summary: "Send a saved draft, or write and send a new message"},
	{Command: "mail senders", Class: ClassRead, Method: http.MethodGet, Path: "/me/mailFolders/{id}/messages", Scopes: mailScopes, Summary: "Count messages per sender and domain over a selection"},
	{Command: "me", Class: ClassRead, Method: http.MethodGet, Path: "/me", Scopes: []string{config.ScopeUserRead}, Summary: "Show the signed-in user"},
	{Command: "people", Class: ClassRead, Method: http.MethodGet, Path: "/me/people", Scopes: []string{config.ScopePeopleRead}, Summary: "Find people you work with by name, with their addresses"},
	{Command: "rules", Class: ClassRead, Method: http.MethodGet, Path: "/me/mailFolders/inbox/messageRules", Scopes: settingsScopes, Summary: "List the inbox rules in order; forwarding and deleting rules are marked"},
	{Command: "rules create", Class: ClassWrite, Method: http.MethodPost, Path: "/me/mailFolders/inbox/messageRules", Scopes: settingsScopes, LeavesMailbox: true, EscalatesTo: ClassSend, Summary: "Create an inbox rule from Graph JSON; forwarding is send, deleting is delete"},
	{Command: "rules delete", Class: ClassDelete, Method: http.MethodDelete, Path: "/me/mailFolders/inbox/messageRules/{id}", Scopes: settingsScopes, LeavesMailbox: true, Summary: "Delete an inbox rule"},
	{Command: "rules disable", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/mailFolders/inbox/messageRules/{id}", Scopes: settingsScopes, LeavesMailbox: true, Summary: "Switch an inbox rule off"},
	{Command: "rules enable", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/mailFolders/inbox/messageRules/{id}", Scopes: settingsScopes, LeavesMailbox: true, EscalatesTo: ClassSend, Summary: "Switch an inbox rule on; a forwarding rule is send"},
	{Command: "rules show", Class: ClassRead, Method: http.MethodGet, Path: "/me/mailFolders/inbox/messageRules/{id}", Scopes: settingsScopes, Summary: "Print one inbox rule as Graph JSON"},
	{Command: "rules update", Class: ClassWrite, Method: http.MethodPatch, Path: "/me/mailFolders/inbox/messageRules/{id}", Scopes: settingsScopes, LeavesMailbox: true, EscalatesTo: ClassSend, Summary: "Change an inbox rule from Graph JSON; classed by the actions it ends up with"},
	{Command: "today", Class: ClassRead, Method: http.MethodGet, Path: "/me/calendarView", Scopes: calScopes, Summary: "Events today and tomorrow"},
	{Command: "version", Class: ClassNone, Scopes: []string{}, Summary: "Print the version"},
	{Command: "week", Class: ClassRead, Method: http.MethodGet, Path: "/me/calendarView", Scopes: calScopes, Summary: "Events of the next seven days"},
}

func lookupSpec(command string) Spec {
	for _, s := range registry {
		if s.Command == command {
			return s
		}
	}
	panic("cli: command missing from registry: " + command)
}

// apiRule classifies a Graph request for `api`. Pattern segments match
// literally (case-insensitive) or "*" for any one segment. Paths under
// /users/<address>/ are matched as /me/.
type apiRule struct {
	Method, Pattern string
	Class           string
	LeavesMailbox   bool
}

// apiRules covers the Graph endpoints this CLI uses or will use. A GET is
// always read. Calendar mutations count as send because they may notify
// attendees, which a raw request cannot rule out.
var apiRules = []apiRule{
	{"POST", "/me/calendar/getSchedule", ClassRead, false},

	{"POST", "/$batch", ClassSend, true},
	{"POST", "/me/outlook/masterCategories", ClassWrite, false},
	{"PATCH", "/me/outlook/masterCategories/*", ClassDelete, false},
	{"DELETE", "/me/outlook/masterCategories/*", ClassDelete, false},

	{"POST", "/me/mailFolders/*/messageRules", ClassSend, true},
	{"PATCH", "/me/mailFolders/*/messageRules/*", ClassSend, true},
	{"DELETE", "/me/mailFolders/*/messageRules/*", ClassDelete, true},

	{"POST", "/me/translateExchangeIds", ClassRead, false},

	{"POST", "/me/mailFolders", ClassWrite, false},
	{"POST", "/me/mailFolders/*/childFolders", ClassWrite, false},
	{"PATCH", "/me/mailFolders/*", ClassWrite, false},
	{"POST", "/me/mailFolders/*/move", ClassDelete, true}, // may target Deleted Items
	{"POST", "/me/mailFolders/*/copy", ClassWrite, true},
	{"DELETE", "/me/mailFolders/*", ClassDelete, true},

	{"POST", "/me/messages", ClassWrite, false},
	{"POST", "/me/mailFolders/*/messages", ClassWrite, false},
	{"PATCH", "/me/messages/*", ClassWrite, false},
	{"DELETE", "/me/messages/*", ClassDelete, false},
	{"POST", "/me/messages/*/move", ClassDelete, true}, // may target Deleted Items
	{"POST", "/me/messages/*/copy", ClassWrite, true},
	{"POST", "/me/messages/*/createReply", ClassWrite, false},
	{"POST", "/me/messages/*/createReplyAll", ClassWrite, false},
	{"POST", "/me/messages/*/createForward", ClassWrite, false},
	{"POST", "/me/messages/*/attachments", ClassWrite, false},
	{"POST", "/me/messages/*/attachments/createUploadSession", ClassWrite, false},
	{"DELETE", "/me/messages/*/attachments/*", ClassDelete, false},

	{"POST", "/me/messages/*/send", ClassSend, true},
	{"POST", "/me/messages/*/reply", ClassSend, true},
	{"POST", "/me/messages/*/replyAll", ClassSend, true},
	{"POST", "/me/messages/*/forward", ClassSend, true},
	{"POST", "/me/sendMail", ClassSend, true},

	{"POST", "/me/events", ClassSend, true},
	{"POST", "/me/calendar/events", ClassSend, true},
	{"POST", "/me/calendars/*/events", ClassSend, true},
	{"PATCH", "/me/events/*", ClassSend, true},
	{"DELETE", "/me/events/*", ClassSend, true},
	{"POST", "/me/events/*/accept", ClassSend, true},
	{"POST", "/me/events/*/decline", ClassSend, true},
	{"POST", "/me/events/*/tentativelyAccept", ClassSend, true},
	{"POST", "/me/events/*/cancel", ClassSend, true},
	{"POST", "/me/events/*/forward", ClassSend, true},
}

// normalizeAPIPath strips the query, a /v1.0 or /beta prefix, trailing
// slashes, and maps /users/<x>/ to /me/.
func normalizeAPIPath(p string) []string {
	p, _, _ = strings.Cut(p, "?")
	p = strings.Trim(p, "/")
	segs := strings.Split(p, "/")
	if len(segs) > 0 && (strings.EqualFold(segs[0], "v1.0") || strings.EqualFold(segs[0], "beta")) {
		segs = segs[1:]
	}
	if len(segs) >= 2 && strings.EqualFold(segs[0], "users") {
		segs = append([]string{"me"}, segs[2:]...)
	}
	return segs
}

func matchPattern(pattern string, segs []string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	if len(ps) != len(segs) {
		return false
	}
	for i, p := range ps {
		if p != "*" && !strings.EqualFold(p, segs[i]) {
			return false
		}
	}
	return true
}

// classifyAPI returns the class of a raw request: a GET is read, a known
// path inherits its rule, any other mutation counts as send. DELETE is never
// weaker than delete.
func classifyAPI(method, path string) (class string, leaves bool, known bool) {
	if method == http.MethodGet {
		return ClassRead, false, true
	}
	segs := normalizeAPIPath(path)
	for _, r := range apiRules {
		if r.Method == method && matchPattern(r.Pattern, segs) {
			return r.Class, r.LeavesMailbox, true
		}
	}
	return ClassSend, true, false
}
