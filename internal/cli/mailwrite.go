package cli

import (
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

// Body, recipients and attachments: everything a writing command reads
// from flags and files, validated before any request is sent.

func addBodyFlags(cmd *cobra.Command) {
	cmd.Flags().String("body", "", "the text")
	cmd.Flags().String("body-file", "", "read the text from a file, or - for stdin")
	cmd.Flags().Bool("html", false, "the body is HTML (default: plain text)")
}

func addAttachFlag(cmd *cobra.Command) {
	cmd.Flags().StringArray("attach", nil, "attach a file (repeatable; at most 150 MB in total)")
}

func addSendFlags(cmd *cobra.Command) {
	cmd.Flags().Bool("send", false, "send right away (send class: needs --force and policy.send)")
	cmd.Flags().Bool("no-signoff", false, "do not append policy.signoff when sending")
}

// readBody returns the body from --body, --body-file or stdin. set is false
// when neither flag was given.
func (a *app) readBody(cmd *cobra.Command) (text string, set bool, err error) {
	body, file := flagString(cmd, "body"), flagString(cmd, "body-file")
	bodySet := cmd.Flags().Changed("body")
	if bodySet && file != "" {
		return "", false, api.New(api.KindUsage, a.t("mail.body_twice"))
	}
	switch {
	case bodySet:
		return body, true, nil
	case file == "":
		return "", false, nil
	}
	var raw []byte
	if file == "-" {
		raw, err = io.ReadAll(io.LimitReader(a.stdin, maxAttachTotal))
	} else {
		raw, err = os.ReadFile(file)
	}
	if err != nil {
		return "", false, api.New(api.KindUsage, a.t("mail.body_unreadable", file))
	}
	if !utf8.Valid(raw) {
		return "", false, api.New(api.KindUsage, a.t("mail.body_not_utf8", file))
	}
	return string(raw), true, nil
}

func (a *app) recipients(cmd *cobra.Command, flag string) ([]graphAddress, error) {
	list, err := parseRecipients(flagStrings(cmd, flag))
	if err != nil {
		return nil, api.New(api.KindUsage, a.t("mail.bad_recipient", "--"+flag))
	}
	return toGraphAddresses(list), nil
}

func toGraphAddresses(list []*mail.Address) []graphAddress {
	out := []graphAddress{}
	for _, m := range list {
		var g graphAddress
		g.EmailAddress.Name, g.EmailAddress.Address = m.Name, m.Address
		out = append(out, g)
	}
	return out
}

type attachFile struct {
	path, name, contentType string
	size                    int64
}

// prepareAttachments checks every --attach file before anything is sent:
// a readable regular file, 150 MB in total.
func (a *app) prepareAttachments(cmd *cobra.Command) ([]attachFile, error) {
	var out []attachFile
	var total int64
	for _, p := range flagStrings(cmd, "attach") {
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() {
			return nil, api.New(api.KindUsage, a.t("mail.attach_unreadable", p))
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, api.New(api.KindUsage, a.t("mail.attach_unreadable", p))
		}
		f.Close()
		total += fi.Size()
		ct := mime.TypeByExtension(strings.ToLower(filepath.Ext(p)))
		if ct == "" {
			ct = "application/octet-stream"
		}
		out = append(out, attachFile{path: p, name: filepath.Base(p), contentType: ct, size: fi.Size()})
	}
	if total > maxAttachTotal {
		return nil, api.New(api.KindUsage, a.t("mail.attach_too_big", total>>20, maxAttachTotal>>20))
	}
	return out, nil
}

// attach adds files to a draft: small ones inline as contentBytes, from
// 3 MB on through an upload session whose pre-authenticated URL gets the
// chunks without Authorization.
func (s *mailSession) attach(draftID, draftRef string, files []attachFile) error {
	for _, f := range files {
		if err := s.attachOne(draftID, f); err != nil {
			var apiErr *api.Error
			if errors.As(err, &apiErr) {
				return &api.Error{Kind: apiErr.Kind, Status: apiErr.Status, Details: apiErr.Details,
					Message: s.a.t("mail.attach_failed", draftRef, f.name, apiErr.Message)}
			}
			return err
		}
	}
	return nil
}

func (s *mailSession) attachOne(draftID string, f attachFile) error {
	if f.size < smallAttachMax {
		raw, err := os.ReadFile(f.path)
		if err != nil {
			return api.New(api.KindUsage, s.a.t("mail.attach_unreadable", f.path))
		}
		_, err = s.do("POST", msgPath(draftID)+"/attachments", nil, map[string]any{
			"@odata.type":  "#microsoft.graph.fileAttachment",
			"name":         f.name,
			"contentType":  f.contentType,
			"contentBytes": base64.StdEncoding.EncodeToString(raw),
		})
		return err
	}
	resp, err := s.do("POST", msgPath(draftID)+"/attachments/createUploadSession", nil, map[string]any{
		"AttachmentItem": map[string]any{
			"attachmentType": "file", "name": f.name, "size": f.size, "contentType": f.contentType,
		},
	})
	if err != nil {
		return err
	}
	var session struct {
		UploadURL string `json:"uploadUrl"`
	}
	if err := s.decode(resp, "POST createUploadSession", &session); err != nil {
		return err
	}
	if err := api.CheckUploadURL(s.a.lang, session.UploadURL, s.a.res.AllowCustomBase); err != nil {
		return err
	}
	file, err := os.Open(f.path)
	if err != nil {
		return api.New(api.KindUsage, s.a.t("mail.attach_unreadable", f.path))
	}
	defer file.Close()
	buf := make([]byte, uploadChunk)
	for _, r := range chunkRanges(f.size) {
		chunk := buf[:r[1]-r[0]]
		if _, err := file.ReadAt(chunk, r[0]); err != nil {
			return api.New(api.KindUsage, s.a.t("mail.attach_unreadable", f.path))
		}
		if _, err := s.c.PutChunk(s.ctx, session.UploadURL, chunk, r[0], f.size); err != nil {
			return err
		}
	}
	return nil
}

// compose is the parsed input of a writing command.
type compose struct {
	body          string
	bodySet, html bool
	to, cc, bcc   []graphAddress
	files         []attachFile
	send          bool
	subject       string
	subjectWasSet bool
}

func (c *compose) bodyJSON() map[string]string {
	ct := "text"
	if c.html {
		ct = "html"
	}
	return map[string]string{"contentType": ct, "content": c.body}
}

// readCompose reads body, recipients and attachments as the command defines
// them, and applies the sign-off when this call sends.
func (a *app) readCompose(cmd *cobra.Command, send bool, t target) (*compose, error) {
	c := &compose{html: flagBool(cmd, "html"), send: send}
	var err error
	if c.body, c.bodySet, err = a.readBody(cmd); err != nil {
		return nil, err
	}
	for _, f := range []struct {
		name string
		dst  *[]graphAddress
	}{{"to", &c.to}, {"cc", &c.cc}, {"bcc", &c.bcc}} {
		if cmd.Flags().Lookup(f.name) == nil {
			continue
		}
		if *f.dst, err = a.recipients(cmd, f.name); err != nil {
			return nil, err
		}
	}
	if cmd.Flags().Lookup("subject") != nil {
		c.subject, c.subjectWasSet = flagString(cmd, "subject"), cmd.Flags().Changed("subject")
	}
	if cmd.Flags().Lookup("attach") != nil {
		if c.files, err = a.prepareAttachments(cmd); err != nil {
			return nil, err
		}
	}
	if send && !flagBool(cmd, "no-signoff") && t.acct != nil {
		c.body = withSignoff(c.body, t.acct.Policy.Signoff, c.html)
	}
	return c, nil
}

// sendDraft sends a saved draft. A transport failure after the request left
// is outcome_unknown: the message may be out; look in Sent Items before
// trying again. Nothing is retried.
func (s *mailSession) sendDraft(id string) error {
	_, err := s.do("POST", msgPath(id)+"/send", nil, nil)
	var apiErr *api.Error
	if errors.As(err, &apiErr) && apiErr.Kind == api.KindOutcomeUnknown {
		return &api.Error{Kind: apiErr.Kind, Status: apiErr.Status, Details: apiErr.Details,
			Message: s.a.t("mail.send_outcome_unknown")}
	}
	return err
}

// writeResult is the output of draft, reply, forward and send.
type writeResult struct {
	Ref         string   `json:"ref,omitempty"`
	ID          string   `json:"id"`
	Subject     string   `json:"subject"`
	To          []string `json:"to"`
	Cc          []string `json:"cc"`
	Attachments int      `json:"attachments"`
	Sent        bool     `json:"sent"`
}

func (s *mailSession) report(cmd *cobra.Command, r writeResult) error {
	a := s.a
	if wantJSON(cmd) {
		return a.printJSON(r)
	}
	to := strings.Join(r.To, ", ")
	if r.Sent {
		a.println("%s", a.t("mail.sent", to, r.Subject))
		return nil
	}
	a.println("%s", a.t("mail.draft_saved", r.Ref, to, r.Subject))
	a.println("%s", a.t("mail.hint_send", r.Ref))
	return nil
}

func (a *app) mailDraftCommand() *cobra.Command {
	cmd := &cobra.Command{
		Annotations: map[string]string{annotationRunnable: "true"},
		Use:         "draft",
		Short:       lookupSpec("mail draft").Summary,
		Long: "Save a new message as a draft. Recipients are repeatable and comma-separated, each\n" +
			"\"Name <addr>\" or \"addr\". Nothing is sent; `m365 mail send <ref> --force` sends it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail draft")
			return a.createAndMaybeSend(cmd, spec.Command, spec.Class, false)
		},
	}
	addComposeFlags(cmd)
	cmd.AddCommand(a.mailDraftEditCommand())
	return cmd
}

func addComposeFlags(cmd *cobra.Command) {
	cmd.Flags().StringArray("to", nil, "recipient (repeatable, comma-separated)")
	cmd.Flags().StringArray("cc", nil, "copy recipient (repeatable, comma-separated)")
	cmd.Flags().StringArray("bcc", nil, "blind copy recipient (repeatable, comma-separated)")
	cmd.Flags().String("subject", "", "the subject")
	addBodyFlags(cmd)
	addAttachFlag(cmd)
}

// createAndMaybeSend is `mail draft` and `mail send --to`: a new draft,
// its attachments, and with send the send call.
func (a *app) createAndMaybeSend(cmd *cobra.Command, what, class string, send bool) error {
	s, _, err := a.openMail(cmd, what, class, class == ClassSend, "")
	if err != nil {
		return err
	}
	c, err := a.readCompose(cmd, send, s.t)
	if err != nil {
		return err
	}
	if len(c.to)+len(c.cc)+len(c.bcc) == 0 {
		return api.New(api.KindUsage, a.t("mail.need_recipient"))
	}
	if !c.subjectWasSet {
		return api.New(api.KindUsage, a.t("mail.need_subject"))
	}
	if !c.bodySet {
		return api.New(api.KindUsage, a.t("mail.need_body"))
	}
	msg := map[string]any{"subject": c.subject, "body": c.bodyJSON(), "toRecipients": c.to}
	if len(c.cc) > 0 {
		msg["ccRecipients"] = c.cc
	}
	if len(c.bcc) > 0 {
		msg["bccRecipients"] = c.bcc
	}
	resp, err := s.do("POST", "/messages", nil, msg)
	if err != nil {
		return err
	}
	return s.finish(cmd, resp, c)
}

// finish handles a freshly created draft: ref, attachments, maybe send,
// report.
func (s *mailSession) finish(cmd *cobra.Command, resp *api.Response, c *compose) error {
	var d graphMessage
	if err := s.decode(resp, "POST message", &d); err != nil {
		return err
	}
	if !validID(d.ID) {
		return api.New(api.KindServer, s.a.t("mail.bad_id"))
	}
	ref, err := s.ref(d.ID)
	if err != nil {
		return err
	}
	if err := s.attach(d.ID, ref, c.files); err != nil {
		return err
	}
	r := writeResult{Ref: ref, ID: d.ID, Subject: d.Subject, To: formatAddresses(d.To), Cc: formatAddresses(d.Cc),
		Attachments: len(c.files)}
	if c.send {
		if err := s.sendDraft(d.ID); err != nil {
			return err
		}
		r.Sent, r.Ref = true, ""
	}
	return s.report(cmd, r)
}

// replyLike is reply, reply --all and forward.
func (a *app) replyLike(cmd *cobra.Command, name, ref string) error {
	spec := lookupSpec(name)
	send := flagBool(cmd, "send")
	what, class, leaves := spec.Command, spec.Class, spec.LeavesMailbox
	if send {
		what, class, leaves = spec.Command+" --send", ClassSend, true
	}
	s, id, err := a.openMail(cmd, what, class, leaves, ref)
	if err != nil {
		return err
	}
	c, err := a.readCompose(cmd, send, s.t)
	if err != nil {
		return err
	}
	action := "/createReply"
	body := map[string]any{}
	switch {
	case name == "mail forward":
		action = "/createForward"
		if len(c.to) == 0 {
			return api.New(api.KindUsage, a.t("mail.need_recipient"))
		}
		body["toRecipients"] = c.to
	case !c.bodySet:
		return api.New(api.KindUsage, a.t("mail.need_body"))
	case flagBool(cmd, "all"):
		action = "/createReplyAll"
	}
	// The comment goes above the quoted original; PATCHing the body
	// afterwards would replace the quote (measured), and In-Reply-To cannot
	// be set by hand, so createReply/createForward are the only way.
	// Graph inserts the comment as HTML: plain text is converted (after the
	// sign-off was added), --html passes through.
	body["comment"] = c.body
	if !c.html {
		body["comment"] = textToHTML(c.body)
	}
	resp, err := s.do(http.MethodPost, msgPath(id)+action, nil, body)
	if err != nil {
		return err
	}
	return s.finish(cmd, resp, c)
}

func (a *app) mailReplyCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "reply <ref>",
		Short: lookupSpec("mail reply").Summary,
		Long: "Save a reply as a draft in the same conversation, the original quoted below your\n" +
			"text. --all replies to everyone. --send sends it right away (send class: needs\n" +
			"--force and policy.send; policy.signoff is appended unless --no-signoff).",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.replyLike(cmd, "mail reply", args[0])
		},
	}
	cmd.Flags().Bool("all", false, "reply to all recipients")
	addBodyFlags(cmd)
	addAttachFlag(cmd)
	addSendFlags(cmd)
	return cmd
}

func (a *app) mailForwardCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "forward <ref>",
		Short: lookupSpec("mail forward").Summary,
		Long: "Save a forward as a draft, with your text above the forwarded message and its\n" +
			"attachments. --send sends it right away (send class: needs --force and policy.send).\n" +
			"Recipients go in --to only for now; --cc and --bcc are not supported on forwards.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.replyLike(cmd, "mail forward", args[0])
		},
	}
	cmd.Flags().StringArray("to", nil, "recipient (repeatable, comma-separated)")
	addBodyFlags(cmd)
	addAttachFlag(cmd)
	addSendFlags(cmd)
	return cmd
}

func (a *app) mailSendCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "send [<ref>]",
		Short: lookupSpec("mail send").Summary,
		Long: "Send a saved draft as it is (`m365 mail send <ref> --force`), or write and send a new\n" +
			"message (`--to … --subject … --body …`). Send class: needs --force and policy.send.\n" +
			"policy.signoff is appended to new messages unless --no-signoff; a saved draft is\n" +
			"never changed. If the result is outcome_unknown, look in Sent Items before retrying.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail send")
			if len(args) == 0 {
				return a.createAndMaybeSend(cmd, spec.Command, spec.Class, true)
			}
			for _, f := range []string{"to", "cc", "bcc", "subject", "body", "body-file", "attach", "html", "no-signoff"} {
				if cmd.Flags().Changed(f) {
					return api.New(api.KindUsage, a.t("mail.send_ref_no_compose", "--"+f))
				}
			}
			s, id, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, args[0])
			if err != nil {
				return err
			}
			if err := s.sendDraft(id); err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(writeResult{ID: id, To: []string{}, Cc: []string{}, Sent: true})
			}
			a.println("%s", a.t("mail.sent_ref", args[0]))
			return nil
		},
	}
	addComposeFlags(cmd)
	cmd.Flags().Bool("no-signoff", false, "do not append policy.signoff")
	return cmd
}

func (a *app) mailMarkCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mark [refs...] (--read | --unread | --flag | --unflag)",
		Short: lookupSpec("mail mark").Summary,
		Long: "Mark messages read or unread, or set or clear the flag: refs, or a selector\n" +
			"(--from, --subject, --since, ...). Messages already marked are skipped.",
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail mark")
			var patch map[string]any
			var label string
			n := 0
			for _, f := range []string{"read", "unread", "flag", "unflag"} {
				if !flagBool(cmd, f) {
					continue
				}
				n++
				label = f
				switch f {
				case "read", "unread":
					patch = map[string]any{"isRead": f == "read"}
				case "flag":
					patch = map[string]any{"flag": map[string]string{"flagStatus": "flagged"}}
				case "unflag":
					patch = map[string]any{"flag": map[string]string{"flagStatus": "notFlagged"}}
				}
			}
			if n != 1 {
				return api.New(api.KindUsage, a.t("mail.mark_one"))
			}
			if len(args) != 1 || selectorUsed(cmd) || flagBool(cmd, "dry-run") {
				return a.mailMarkBulk(cmd, args, label, patch)
			}
			s, id, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, args[0])
			if err != nil {
				return err
			}
			if _, err := s.do(http.MethodPatch, msgPath(id), nil, patch); err != nil {
				return err
			}
			ref, err := s.ref(id)
			if err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Ref  string `json:"ref"`
					ID   string `json:"id"`
					Mark string `json:"mark"`
				}{ref, id, label})
			}
			a.println("%s", a.t("mail.marked_"+label, ref))
			return nil
		},
	}
	cmd.Flags().Bool("read", false, "mark as read")
	cmd.Flags().Bool("unread", false, "mark as unread")
	cmd.Flags().Bool("flag", false, "flag for follow-up")
	cmd.Flags().Bool("unflag", false, "remove the flag")
	addBulkFlags(cmd, false)
	return cmd
}

func (a *app) mailMoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "move [refs...] --folder <folder>",
		Short: lookupSpec("mail move").Summary,
		Long: "Move messages to inbox, archive, deleted, junk, drafts, sent, or a folder by path\n" +
			"(Kunden/Muster): refs, or a selector (--from, --subject, --since, ...). Refs keep\n" +
			"pointing at the messages. Moving into Deleted Items is class delete and needs\n" +
			"--force. Refused in proxy mode.",
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail move")
			folder := flagString(cmd, "folder")
			if strings.TrimSpace(folder) == "" {
				return api.New(api.KindUsage, a.t("mail.need_folder"))
			}
			if len(args) != 1 || selectorUsed(cmd) || flagBool(cmd, "dry-run") {
				return a.bulkMoveRun(cmd, args, bulkMove{spec: "mail move"})
			}
			class := spec.Class
			if wk, ok := wellKnownFolders[strings.ToLower(strings.TrimSpace(folder))]; ok && wk == "deleteditems" {
				class = ClassDelete
			}
			s, id, err := a.openMail(cmd, spec.Command, class, spec.LeavesMailbox, args[0])
			if err != nil {
				return err
			}
			dest, err := s.resolveFolder(folder)
			if err != nil {
				return err
			}
			if class != ClassDelete {
				del, err := s.destIsDeleted(folder)
				if err != nil {
					return err
				}
				if del {
					if err := a.checkRisk(cmd, spec.Command, ClassDelete, spec.LeavesMailbox, a.currentAccount(cmd)); err != nil {
						return err
					}
					class = ClassDelete
				}
			}
			if class == ClassDelete {
				// Nothing already in Deleted Items is deleted again.
				resp, err := s.do("GET", msgPath(id), url.Values{"$select": {"id,parentFolderId"}}, nil)
				if err != nil {
					return err
				}
				var m graphMessage
				if err := s.decode(resp, "GET message", &m); err != nil {
					return err
				}
				if err := s.refuseInDeleted(&bulkSet{msgs: []graphMessage{m}}); err != nil {
					return err
				}
			}
			resp, err := s.do(http.MethodPost, msgPath(id)+"/move", nil, map[string]string{"destinationId": dest})
			if err != nil {
				return err
			}
			var m graphMessage
			if err := s.decode(resp, "POST move", &m); err != nil {
				return err
			}
			newID := id
			if validID(m.ID) {
				newID = m.ID
			}
			ref, err := s.ref(newID)
			if err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Ref    string `json:"ref"`
					ID     string `json:"id"`
					Folder string `json:"folder"`
				}{ref, newID, folder})
			}
			a.println("%s", a.t("mail.moved", ref, folder))
			return nil
		},
	}
	cmd.Flags().String("folder", "", "destination folder")
	addBulkFlags(cmd, true)
	return cmd
}
