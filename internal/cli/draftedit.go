package cli

import (
	"net/http"
	"net/url"
	"regexp"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

// replyPrefix matches the subject prefixes of replies and forwards in the
// languages Outlook users here meet most.
var replyPrefix = regexp.MustCompile(`(?i)^\s*(re|aw|sv|vs|antw|fw|fwd|wg|tr|rv|enc|fs)\s*:`)

func replyLikeSubject(s string) bool { return replyPrefix.MatchString(s) }

// replyOrForward reports whether a draft may be a reply or forward: its
// subject says so, or its conversation holds another message. When that
// cannot be checked it counts as one.
func (s *mailSession) replyOrForward(d graphMessage) bool {
	if replyLikeSubject(d.Subject) {
		return true
	}
	if d.ConversationID == "" {
		return true
	}
	q := url.Values{"$filter": {"conversationId eq " + odataString(d.ConversationID)}, "$select": {"id"}, "$top": {"2"}}
	resp, err := s.do("GET", "/messages", q, nil)
	if err != nil {
		return true
	}
	var list messageList
	if s.decode(resp, "GET messages", &list) != nil {
		return true
	}
	for _, m := range list.Value {
		if m.ID != d.ID {
			return true
		}
	}
	return false
}

func (a *app) mailDraftEditCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "edit <ref>",
		Short: lookupSpec("mail draft edit").Summary,
		Long: "Change a saved draft. Given recipient flags replace that list; omitted ones stay.\n" +
			"--body replaces the text, only on new drafts: on a reply or forward the body holds\n" +
			"the quoted original. --attach adds files, --remove-attachment <n> removes by the\n" +
			"number `m365 mail attachment <ref>` shows. Nothing is sent.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail draft edit")
			remove, err := cmd.Flags().GetIntSlice("remove-attachment")
			if err != nil {
				return api.New(api.KindUsage, err.Error())
			}
			s, id, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, args[0])
			if err != nil {
				return err
			}
			c, err := a.readCompose(cmd, false, s.t)
			if err != nil {
				return err
			}
			patch := map[string]any{}
			if c.subjectWasSet {
				patch["subject"] = c.subject
			}
			for _, f := range []struct {
				flag, field string
				list        []graphAddress
			}{{"to", "toRecipients", c.to}, {"cc", "ccRecipients", c.cc}, {"bcc", "bccRecipients", c.bcc}} {
				if cmd.Flags().Changed(f.flag) {
					patch[f.field] = f.list
				}
			}
			if c.bodySet {
				patch["body"] = c.bodyJSON()
			}
			if len(patch) == 0 && len(c.files) == 0 && len(remove) == 0 {
				return api.New(api.KindUsage, a.t("draft_edit.nothing"))
			}
			resp, err := s.do("GET", msgPath(id), url.Values{"$select": {"id,subject,isDraft,conversationId"}}, nil)
			if err != nil {
				return err
			}
			var d graphMessage
			if err := s.decode(resp, "GET message", &d); err != nil {
				return err
			}
			if !d.IsDraft {
				return api.New(api.KindRefused, a.t("draft_edit.not_draft", args[0]))
			}
			if c.bodySet && s.replyOrForward(d) {
				return api.New(api.KindRefused, a.t("draft_edit.body_on_reply", args[0]))
			}
			var atts []attachmentView
			var drop []string
			if len(remove) > 0 || len(c.files) > 0 {
				if atts, err = s.attachments(id); err != nil {
					return err
				}
				seen := map[int]bool{}
				for _, n := range remove {
					if n < 1 || n > len(atts) {
						return api.New(api.KindUsage, a.t("mail.no_such_attachment", n, len(atts)))
					}
					if !seen[n] {
						seen[n] = true
						drop = append(drop, atts[n-1].ID)
					}
				}
				var total int64
				for i, v := range atts {
					if !seen[i+1] {
						total += int64(v.ReportedSize)
					}
				}
				for _, f := range c.files {
					total += f.size
				}
				if total > maxAttachTotal {
					return api.New(api.KindUsage, a.t("mail.attach_too_big", total>>20, maxAttachTotal>>20))
				}
			}
			ref, err := s.ref(id)
			if err != nil {
				return err
			}
			if len(patch) > 0 {
				if _, err := s.do(http.MethodPatch, msgPath(id), nil, patch); err != nil {
					return err
				}
			}
			for _, aid := range drop {
				if _, err := s.do(http.MethodDelete, msgPath(id)+"/attachments/"+url.PathEscape(aid), nil, nil); err != nil {
					return err
				}
			}
			if err := s.attach(id, ref, c.files); err != nil {
				return err
			}
			resp, err = s.do("GET", msgPath(id), url.Values{"$select": {"id,subject,toRecipients,ccRecipients"}}, nil)
			if err != nil {
				return err
			}
			if err := s.decode(resp, "GET message", &d); err != nil {
				return err
			}
			if atts, err = s.attachments(id); err != nil {
				return err
			}
			r := writeResult{Ref: ref, ID: id, Subject: d.Subject, To: formatAddresses(d.To), Cc: formatAddresses(d.Cc), Attachments: len(atts)}
			return s.report(cmd, r)
		},
	}
	addComposeFlags(cmd)
	cmd.Flags().IntSlice("remove-attachment", nil, "remove the attachment with this number (repeatable)")
	return cmd
}
