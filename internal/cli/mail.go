package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/refs"
)

// mailCommand is the `mail` group. --mailbox applies to every subcommand.
func (a *app) mailCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mail",
		Short: "Read, search and draft mail; send under the guardrails",
		Long: "Mail in your own mailbox, or in a shared mailbox with --mailbox <alias|address>.\n\n" +
			"Messages are shown as refs such as work/12 (office/3 in a shared mailbox); every\n" +
			"command that takes a ref also takes a full message id. Draft first: reply, forward\n" +
			"and draft save drafts; sending needs --force and policy.send.",
		RunE: a.groupRunE,
	}
	cmd.PersistentFlags().String("mailbox", "", "shared mailbox: an alias from account.<name>.mailboxes, or its address")
	cmd.AddCommand(
		a.mailListCommand(),
		a.mailSearchCommand(),
		a.mailReadCommand(),
		a.mailAttachmentCommand(),
		a.mailDraftCommand(),
		a.mailReplyCommand(),
		a.mailForwardCommand(),
		a.mailSendCommand(),
		a.mailMarkCommand(),
		a.mailMoveCommand(),
	)
	return cmd
}

// mailbox is the user's own mailbox (zero value) or a shared one.
type mailbox struct {
	alias, address string
}

// prefix is the Graph path the mailbox's resources live under.
func (m mailbox) prefix() string {
	if m.address == "" {
		return "/me"
	}
	return "/users/" + url.PathEscape(m.address)
}

// mailSession is what every mail and calendar command works with once the
// guardrails have passed: the account, the mailbox (whose calendar the
// calendar commands use), its ref namespace and a client.
type mailSession struct {
	a   *app
	ctx context.Context
	t   target
	mb  mailbox
	ns  refs.Namespace
	c   *api.Client
	idx *refs.Index
	// calendar sends the configured timezone preference with every request.
	calendar bool
}

// refAccount is the namespace refs of the account's own mailbox use. Proxy
// mode can run without any account; its refs then read me/<n>.
func refAccount(name string) string {
	if name == "" {
		return "me"
	}
	return name
}

// resolveMailbox reads --mailbox: an alias of the account, or one of the
// configured addresses. Anything else is a usage error naming the config
// key that adds it.
func (a *app) resolveMailbox(t target, v string) (mailbox, error) {
	if v == "" {
		return mailbox{}, nil
	}
	if t.acct != nil {
		if addr, ok := t.acct.Mailboxes[v]; ok {
			return mailbox{alias: v, address: addr}, nil
		}
		for alias, addr := range t.acct.Mailboxes {
			if strings.EqualFold(addr, v) {
				return mailbox{alias: alias, address: addr}, nil
			}
		}
	}
	name := t.name
	if name == "" {
		name = "<name>"
	}
	return mailbox{}, api.New(api.KindUsage, a.t("mail.unknown_mailbox", v, name))
}

// openMail applies the guardrails for one mail operation (before any network
// I/O), then resolves account, mailbox and, if given, a message ref.
func (a *app) openMail(cmd *cobra.Command, what, class string, leaves bool, ref string) (*mailSession, string, error) {
	if err := a.checkRisk(cmd, what, class, leaves, a.currentAccount(cmd)); err != nil {
		return nil, "", err
	}
	return a.openBox(cmd, ref, refs.KindMessage)
}

// refMessages are the message keys a ref error uses, per kind of ref.
var refMessages = map[string]struct{ unknown, wrongKind string }{
	refs.KindMessage: {"mail.unknown_ref", "mail.event_ref"},
	refs.KindEvent:   {"event.unknown_ref", "event.message_ref"},
}

// openBox resolves account, mailbox and, if given, a ref of the given kind,
// and builds the client. It applies no guardrail: callers check the risk
// first. A ref carries its mailbox (office/3 is in the shared mailbox
// office); --mailbox may name the same one but not another.
func (a *app) openBox(cmd *cobra.Command, ref, kind string) (*mailSession, string, error) {
	t, err := a.resolveTarget(cmd)
	if err != nil {
		return nil, "", err
	}
	mb, err := a.resolveMailbox(t, flagString(cmd, "mailbox"))
	if err != nil {
		return nil, "", err
	}
	s := &mailSession{a: a, ctx: cmd.Context(), t: t, idx: a.refsIndex()}
	acctNS := refAccount(t.name)
	msgs := refMessages[kind]
	var id string
	if ref != "" {
		ns, rid, err := s.idx.Resolve(ref, acctNS)
		switch {
		case ns.Account != "" && ns.Kind != kind:
			return nil, "", api.New(api.KindUsage, a.t(msgs.wrongKind, ref))
		case errors.Is(err, refs.ErrUnknownRef):
			return nil, "", api.New(api.KindUsage, a.t(msgs.unknown, ref))
		case err != nil:
			return nil, "", api.New(api.KindUsage, a.t("mail.refs_unreadable", err.Error()))
		}
		if !validID(rid) {
			return nil, "", api.New(api.KindUsage, a.t("mail.bad_id"))
		}
		id = rid
		if ns.Mailbox != "" {
			addr := ""
			if t.acct != nil {
				addr = t.acct.Mailboxes[ns.Mailbox]
			}
			if addr == "" {
				return nil, "", api.New(api.KindUsage, a.t(msgs.unknown, ref))
			}
			if mb.alias != "" && mb.alias != ns.Mailbox {
				return nil, "", api.New(api.KindUsage, a.t("mail.ref_other_mailbox", ref, mb.alias))
			}
			mb = mailbox{alias: ns.Mailbox, address: addr}
		} else if ns.Account != "" && mb.alias != "" {
			return nil, "", api.New(api.KindUsage, a.t("mail.ref_other_mailbox", ref, mb.alias))
		}
	}
	s.mb = mb
	s.ns = refs.Namespace{Account: acctNS, Mailbox: mb.alias, Kind: kind}
	c, err := a.graphClient(cmd, t)
	if err != nil {
		return nil, "", err
	}
	s.c = c
	return s, id, nil
}

// do sends a request below the mailbox prefix.
func (s *mailSession) do(method, path string, q url.Values, body any, prefer ...string) (*api.Response, error) {
	return s.doHeaders(method, path, q, body, nil, prefer...)
}

// doHeaders is do with extra headers (If-Match). Calendar sessions add the
// timezone preference to every request.
func (s *mailSession) doHeaders(method, path string, q url.Values, body any, h http.Header, prefer ...string) (*api.Response, error) {
	req := api.Request{Method: method, Path: s.mb.prefix() + path, Query: q, Prefer: prefer, Headers: h, Calendar: s.calendar}
	if body != nil {
		raw, err := marshal(body)
		if err != nil {
			return nil, err
		}
		req.Body, req.ContentType = raw, "application/json"
	}
	return s.c.Do(s.ctx, req)
}

// decode parses a Graph answer; a malformed one is kind server.
func (s *mailSession) decode(resp *api.Response, what string, v any) error {
	if err := json.Unmarshal(resp.Body, v); err != nil {
		return api.New(api.KindServer, s.a.t("api.bad_json", what))
	}
	return nil
}

// assign gives refs to ids in this mailbox's namespace.
func (s *mailSession) assign(ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	out, err := s.idx.Assign(s.ctx, s.ns, ids)
	if err != nil {
		return nil, api.New(api.KindUsage, s.a.t("mail.refs_unreadable", err.Error()))
	}
	return out, nil
}

func (s *mailSession) ref(id string) (string, error) {
	r, err := s.assign([]string{id})
	if err != nil {
		return "", err
	}
	return r[0], nil
}

func msgPath(id string) string { return "/messages/" + url.PathEscape(id) }

// resolveFolder turns a folder argument into something Graph accepts in a
// path or as destinationId: a well-known name as is, else the id of the
// top-level folder with that display name.
func (s *mailSession) resolveFolder(name string) (string, error) {
	if wk, ok := wellKnownFolders[strings.ToLower(strings.TrimSpace(name))]; ok {
		return wk, nil
	}
	resp, err := s.do("GET", "/mailFolders", url.Values{"$select": {"id,displayName"}, "$top": {"100"}}, nil)
	if err != nil {
		return "", err
	}
	var list struct {
		Value []folderEntry `json:"value"`
	}
	if err := s.decode(resp, "GET /mailFolders", &list); err != nil {
		return "", err
	}
	hits := matchFolder(name, list.Value)
	switch len(hits) {
	case 1:
		if !validID(hits[0].ID) {
			return "", api.New(api.KindServer, s.a.t("mail.bad_id"))
		}
		return hits[0].ID, nil
	case 0:
		// Folder names come from the mailbox and stay out of the error.
		return "", api.New(api.KindUsage, s.a.t("mail.no_folder", name))
	}
	return "", api.New(api.KindUsage, s.a.t("mail.ambiguous_folder", name, len(hits)))
}

// Graph shapes.

type graphAddress struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

type graphBody struct {
	ContentType string `json:"contentType"`
	Content     string `json:"content"`
}

type graphMessage struct {
	ID       string         `json:"id"`
	Subject  string         `json:"subject"`
	From     *graphAddress  `json:"from"`
	To       []graphAddress `json:"toRecipients"`
	Cc       []graphAddress `json:"ccRecipients"`
	Received string         `json:"receivedDateTime"`
	IsRead   bool           `json:"isRead"`
	IsDraft  bool           `json:"isDraft"`
	Flag     struct {
		FlagStatus string `json:"flagStatus"`
	} `json:"flag"`
	HasAttachments    bool       `json:"hasAttachments"`
	ConversationID    string     `json:"conversationId"`
	InternetMessageID string     `json:"internetMessageId"`
	Body              *graphBody `json:"body"`
	UniqueBody        *graphBody `json:"uniqueBody"`
}

func formatAddress(g graphAddress) string {
	name, addr := strings.TrimSpace(g.EmailAddress.Name), strings.TrimSpace(g.EmailAddress.Address)
	switch {
	case addr == "":
		return name
	case name == "" || strings.EqualFold(name, addr):
		return addr
	}
	return name + " <" + addr + ">"
}

func formatAddresses(list []graphAddress) []string {
	out := []string{}
	for _, g := range list {
		if s := formatAddress(g); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// messageView is a message in --json output (schema_version 1).
type messageView struct {
	Ref            string   `json:"ref"`
	ID             string   `json:"id"`
	Account        string   `json:"account,omitempty"`
	Mailbox        string   `json:"mailbox,omitempty"`
	Received       string   `json:"received"`
	From           string   `json:"from"`
	To             []string `json:"to"`
	Cc             []string `json:"cc"`
	Subject        string   `json:"subject"`
	IsRead         bool     `json:"is_read"`
	Flagged        bool     `json:"flagged"`
	HasAttachments bool     `json:"has_attachments"`
	IsDraft        bool     `json:"is_draft"`
	ConversationID string   `json:"conversation_id"`
}

func (s *mailSession) view(ref string, m graphMessage) messageView {
	v := messageView{
		Ref: ref, ID: m.ID, Account: s.t.name, Mailbox: s.mb.alias,
		Received: s.a.localTime(m.Received), To: formatAddresses(m.To), Cc: formatAddresses(m.Cc),
		Subject: m.Subject, IsRead: m.IsRead, Flagged: m.Flag.FlagStatus == "flagged",
		HasAttachments: m.HasAttachments, IsDraft: m.IsDraft, ConversationID: m.ConversationID,
	}
	if m.From != nil {
		v.From = formatAddress(*m.From)
	}
	return v
}

// Time display.

// clock is the time the date expressions count from.
func (a *app) clock() time.Time {
	if !a.testNow.IsZero() {
		return a.testNow
	}
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

func (a *app) location() *time.Location {
	if loc, err := time.LoadLocation(a.res.Timezone); err == nil {
		return loc
	}
	return time.UTC
}

// localTime renders a Graph timestamp in the configured timezone (RFC 3339
// with offset); unparsable input is passed through.
func (a *app) localTime(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return t.In(a.location()).Format(time.RFC3339)
}

var weekdayNames = map[string][7]string{
	"en": {"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
	"de": {"So", "Mo", "Di", "Mi", "Do", "Fr", "Sa"},
}

// shortDate is "Mon 30.11. 14:05", with the year when it is not this year.
func (a *app) shortDate(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return "?"
	}
	loc := a.location()
	t = t.In(loc)
	names, ok := weekdayNames[a.lang]
	if !ok {
		names = weekdayNames["en"]
	}
	year := ""
	if t.Year() != a.clock().In(loc).Year() {
		year = fmt.Sprint(t.Year())
	}
	return fmt.Sprintf("%s %s%s %s", names[t.Weekday()], t.Format("02.01."), year, t.Format("15:04"))
}

// Shared flag helpers.

func flagStrings(cmd *cobra.Command, name string) []string {
	v, _ := cmd.Flags().GetStringArray(name)
	return v
}

func flagInt(cmd *cobra.Command, name string) int {
	v, _ := cmd.Flags().GetInt(name)
	return v
}

// checkTop enforces 1 <= --top <= 50.
func checkTop(a *app, top int) error {
	if top < 1 || top > maxTop {
		return api.New(api.KindUsage, a.t("mail.bad_top", top, maxTop))
	}
	return nil
}
