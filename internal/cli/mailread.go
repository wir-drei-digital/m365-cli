package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/clean"
	"github.com/wir-drei-digital/m365-cli/internal/dates"
)

// listSelect is the narrow $select of listings (measured: an inbox page of
// 5 shrinks from ~36 KB to ~3 KB).
const listSelect = "id,subject,from,toRecipients,ccRecipients,receivedDateTime,isRead,isDraft,flag,hasAttachments,conversationId"

const readSelect = "id,subject,from,toRecipients,ccRecipients,receivedDateTime,isRead,isDraft,flag,hasAttachments,conversationId,internetMessageId,body,uniqueBody"

type messageList struct {
	Value    []graphMessage `json:"value"`
	NextLink string         `json:"@odata.nextLink"`
}

// printMessages writes a listing: refs assigned, text or --json.
func (s *mailSession) printMessages(cmd *cobra.Command, label string, msgs []graphMessage, more bool, top int) error {
	ids := make([]string, len(msgs))
	for i, m := range msgs {
		ids[i] = m.ID
	}
	rs, err := s.assign(ids)
	if err != nil {
		return err
	}
	views := make([]messageView, len(msgs))
	for i, m := range msgs {
		views[i] = s.view(rs[i], m)
	}
	a := s.a
	if wantJSON(cmd) {
		return a.printJSON(struct {
			Account  string        `json:"account,omitempty"`
			Mailbox  string        `json:"mailbox,omitempty"`
			Folder   string        `json:"folder,omitempty"`
			Messages []messageView `json:"messages"`
			More     bool          `json:"more"`
		}{s.t.name, s.mb.alias, label, views, more})
	}
	head := s.ns.Name()
	if s.mb.address != "" {
		head += " · " + s.mb.address
	}
	if label != "" {
		head += " · " + label
	}
	a.println("%s", head)
	if len(views) == 0 {
		a.println("  %s", a.t("mail.none"))
	}
	sentLike := label == "sent" || label == "sentitems" || label == "drafts"
	for _, v := range views {
		parts := []string{v.Ref, a.shortDate(v.Received)}
		if !v.IsRead && !sentLike && !v.IsDraft {
			parts = append(parts, a.t("mail.unread"))
		}
		if v.Flagged {
			parts = append(parts, a.t("mail.flagged"))
		}
		if v.HasAttachments {
			parts = append(parts, a.t("mail.has_attachments"))
		}
		if sentLike || v.IsDraft || v.From == "" {
			parts = append(parts, a.t("mail.to_prefix", strings.Join(v.To, ", ")))
		} else {
			parts = append(parts, v.From)
		}
		subj := v.Subject
		if subj == "" {
			subj = a.t("mail.no_subject")
		}
		parts = append(parts, subj)
		a.println("  %s", strings.Join(parts, " · "))
	}
	if more {
		a.println("  %s", a.t("mail.more", top))
	}
	if len(views) > 0 {
		a.println("")
		a.println("%s", a.t("mail.list_hint"))
	}
	return nil
}

func (a *app) mailListCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "list",
		Short: lookupSpec("mail list").Summary,
		Long: "List messages, newest first. --folder takes inbox (default), sent, drafts, archive,\n" +
			"deleted, junk, or the display name of a top-level folder. --since takes the date\n" +
			"expressions of the calendar (today, monday, -7, 2026-11-01, 1.11.).",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail list")
			top := flagInt(cmd, "top")
			if err := checkTop(a, top); err != nil {
				return err
			}
			var since time.Time
			if v := flagString(cmd, "since"); v != "" {
				r, err := dates.Parse(v, a.clock(), a.location())
				if err != nil {
					return api.New(api.KindUsage, a.t("mail.bad_date", v))
				}
				since = r.Time
			}
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			label := flagString(cmd, "folder")
			if label == "" {
				label = "inbox"
			}
			folder, err := s.resolveFolder(label)
			if err != nil {
				return err
			}
			q := url.Values{
				"$select":  {listSelect},
				"$top":     {strconv.Itoa(top)},
				"$orderby": {"receivedDateTime desc"},
			}
			// Graph refuses $filter with $orderby unless the ordered
			// property comes first in the filter (InefficientFilter).
			var filter []string
			if !since.IsZero() || flagBool(cmd, "unread") {
				from := since
				if from.IsZero() {
					from = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
				}
				filter = append(filter, "receivedDateTime ge "+from.UTC().Format("2006-01-02T15:04:05Z"))
			}
			if flagBool(cmd, "unread") {
				filter = append(filter, "isRead eq false")
			}
			if len(filter) > 0 {
				q.Set("$filter", strings.Join(filter, " and "))
			}
			resp, err := s.do("GET", "/mailFolders/"+url.PathEscape(folder)+"/messages", q, nil)
			if err != nil {
				return err
			}
			var list messageList
			if err := s.decode(resp, "GET messages", &list); err != nil {
				return err
			}
			return s.printMessages(cmd, label, list.Value, list.NextLink != "", top)
		},
	}
	cmd.Flags().String("folder", "", "inbox (default), sent, drafts, archive, deleted, junk, or a folder name")
	cmd.Flags().Bool("unread", false, "only unread messages")
	cmd.Flags().String("since", "", "only messages received since this date")
	cmd.Flags().Int("top", defaultTop, fmt.Sprintf("how many messages (at most %d)", maxTop))
	return cmd
}

func (a *app) mailSearchCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "search <words...>",
		Short: lookupSpec("mail search").Summary,
		Long: "Search messages with Microsoft's search (subject, body, people), newest first.\n" +
			"The words never appear in error messages or logs.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail search")
			top := flagInt(cmd, "top")
			if err := checkTop(a, top); err != nil {
				return err
			}
			if strings.TrimSpace(strings.Join(args, "")) == "" {
				return api.New(api.KindUsage, a.t("mail.search_empty"))
			}
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			path := "/messages"
			label := ""
			if f := flagString(cmd, "folder"); f != "" {
				folder, err := s.resolveFolder(f)
				if err != nil {
					return err
				}
				path, label = "/mailFolders/"+url.PathEscape(folder)+"/messages", f
			}
			// $search cannot be combined with $orderby: sort here.
			q := url.Values{"$select": {listSelect}, "$top": {strconv.Itoa(top)}, "$search": {searchQuery(args)}}
			resp, err := s.do("GET", path, q, nil)
			if err != nil {
				return err
			}
			var list messageList
			if err := s.decode(resp, "GET messages", &list); err != nil {
				return err
			}
			if err := s.immutableIDs(list.Value); err != nil {
				return err
			}
			sort.SliceStable(list.Value, func(i, j int) bool {
				ti, _ := time.Parse(time.RFC3339, list.Value[i].Received)
				tj, _ := time.Parse(time.RFC3339, list.Value[j].Received)
				return ti.After(tj)
			})
			return s.printMessages(cmd, label, list.Value, list.NextLink != "", top)
		},
	}
	cmd.Flags().String("folder", "", "search only this folder")
	cmd.Flags().Int("top", defaultTop, fmt.Sprintf("how many messages (at most %d)", maxTop))
	return cmd
}

// Attachments.

type graphAttachment struct {
	Type        string `json:"@odata.type"`
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int    `json:"size"`
	IsInline    bool   `json:"isInline"`
	SourceURL   string `json:"sourceUrl"`
}

// attachmentView is an attachment in --json output. reported_size is what
// Graph reports; it is not the file size (measured).
type attachmentView struct {
	N            int    `json:"n"`
	ID           string `json:"id"`
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	ContentType  string `json:"content_type"`
	ReportedSize int    `json:"reported_size"`
	Inline       bool   `json:"inline"`
}

func attachmentKind(odataType string) string {
	switch strings.TrimPrefix(odataType, "#microsoft.graph.") {
	case "itemAttachment":
		return "item"
	case "referenceAttachment":
		return "reference"
	}
	return "file"
}

func (s *mailSession) attachments(id string) ([]attachmentView, error) {
	resp, err := s.do("GET", msgPath(id)+"/attachments",
		url.Values{"$select": {"id,name,contentType,size,isInline"}}, nil)
	if err != nil {
		return nil, err
	}
	var list struct {
		Value []graphAttachment `json:"value"`
	}
	if err := s.decode(resp, "GET attachments", &list); err != nil {
		return nil, err
	}
	out := []attachmentView{}
	for i, g := range list.Value {
		out = append(out, attachmentView{N: i + 1, ID: g.ID, Name: g.Name, Kind: attachmentKind(g.Type),
			ContentType: g.ContentType, ReportedSize: g.Size, Inline: g.IsInline})
	}
	return out, nil
}

// attachmentLine is one numbered attachment in text output.
func (a *app) attachmentLine(v attachmentView) string {
	name := v.Name
	if name == "" {
		name = a.t("mail.unnamed")
	}
	extra := []string{}
	switch v.Kind {
	case "item":
		extra = append(extra, a.t("mail.kind_item"))
	case "reference":
		extra = append(extra, a.t("mail.kind_reference"))
	}
	if v.ReportedSize > 0 && v.Kind != "reference" {
		extra = append(extra, fmt.Sprintf("~%d KB", max(1, v.ReportedSize/1024)))
	}
	if v.Inline {
		extra = append(extra, a.t("mail.inline"))
	}
	if len(extra) == 0 {
		return fmt.Sprintf("  %d. %s", v.N, name)
	}
	return fmt.Sprintf("  %d. %s (%s)", v.N, name, strings.Join(extra, ", "))
}

// readView is `mail read --json`.
type readView struct {
	messageView
	InternetMessageID string           `json:"internet_message_id"`
	TextSource        string           `json:"text_source"`
	Chars             int              `json:"chars"`
	Text              string           `json:"text"`
	Attachments       []attachmentView `json:"attachments"`
}

// chooseText picks what `mail read` shows: uniqueBody (Graph drops the
// quoted history), except for forwards, where uniqueBody keeps only the
// forwarder's comment (measured), and when it is empty; --full always
// shows the whole body.
func chooseText(m graphMessage, full bool) (text, source string) {
	body := ""
	if m.Body != nil {
		body = m.Body.Content
	}
	if !full && !isForward(m.Subject) && m.UniqueBody != nil && strings.TrimSpace(m.UniqueBody.Content) != "" {
		return m.UniqueBody.Content, "unique_body"
	}
	return body, "body"
}

// checkLength refuses the whole answer above the limit instead of cutting it.
func checkLength(a *app, text string, limit int) error {
	n := utf8.RuneCountInString(text)
	if n <= limit {
		return nil
	}
	if limit >= maxMaxChars {
		return api.New(api.KindRefused, a.t("mail.too_long_max", n, maxMaxChars))
	}
	return api.New(api.KindRefused, a.t("mail.too_long", n, limit, maxMaxChars))
}

func (a *app) mailReadCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "read <ref>",
		Short: lookupSpec("mail read").Summary,
		Long: "Show one message as clean text. Replies show only the new text (Microsoft drops the\n" +
			"quoted history); forwards show the forwarded message too. --full shows the whole body.\n" +
			"Reading never marks the message as read. Over the limit (3000 characters, --max-chars\n" +
			"up to 30000) the command refuses instead of cutting the text.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail read")
			limit := flagInt(cmd, "max-chars")
			if limit < 1 || limit > maxMaxChars {
				return api.New(api.KindUsage, a.t("mail.bad_max_chars", limit, maxMaxChars))
			}
			s, id, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, args[0])
			if err != nil {
				return err
			}
			resp, err := s.do("GET", msgPath(id), url.Values{"$select": {readSelect}}, nil,
				`outlook.body-content-type="text"`)
			if err != nil {
				return err
			}
			var m graphMessage
			if err := s.decode(resp, "GET message", &m); err != nil {
				return err
			}
			raw, source := chooseText(m, flagBool(cmd, "full"))
			text := clean.Text(raw)
			if err := checkLength(a, text, limit); err != nil {
				return err
			}
			atts := []attachmentView{}
			// Inline images leave a cid placeholder in the text body; only
			// then, or with hasAttachments, is the second request needed.
			if m.HasAttachments || (m.Body != nil && strings.Contains(m.Body.Content, "[cid:")) {
				if atts, err = s.attachments(id); err != nil {
					return err
				}
			}
			ref, err := s.ref(m.ID)
			if err != nil {
				return err
			}
			v := readView{messageView: s.view(ref, m), InternetMessageID: m.InternetMessageID,
				TextSource: source, Chars: utf8.RuneCountInString(text), Text: text, Attachments: atts}
			if wantJSON(cmd) {
				return a.printJSON(v)
			}
			a.println("%s", ref)
			a.println("%s: %s", a.t("mail.label_from"), v.From)
			if len(v.To) > 0 {
				a.println("%s: %s", a.t("mail.label_to"), strings.Join(v.To, ", "))
			}
			if len(v.Cc) > 0 {
				a.println("%s: %s", a.t("mail.label_cc"), strings.Join(v.Cc, ", "))
			}
			a.println("%s: %s", a.t("mail.label_date"), a.shortDate(v.Received))
			a.println("%s: %s", a.t("mail.label_subject"), v.Subject)
			if len(atts) > 0 {
				a.println("%s:", a.t("mail.label_attachments"))
				for _, at := range atts {
					a.println("%s", a.attachmentLine(at))
				}
			}
			a.println("")
			if text == "" {
				a.println("%s", a.t("mail.no_text"))
			} else {
				a.println("%s", text)
			}
			a.println("")
			if v.IsDraft {
				a.println("%s", a.t("mail.hint_send", ref))
			} else {
				a.println("%s", a.t("mail.hint_reply", ref))
			}
			return nil
		},
	}
	cmd.Flags().Bool("full", false, "show the whole body, including quoted history")
	cmd.Flags().Int("max-chars", defaultMaxChars, fmt.Sprintf("refuse above this many characters (at most %d)", maxMaxChars))
	return cmd
}

func (a *app) mailAttachmentCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "attachment <ref> [<n>]",
		Short: lookupSpec("mail attachment").Summary,
		Long: "Without <n>, list the attachments. With <n>, save that attachment: into the current\n" +
			"directory under its own (sanitized) name, or to --output (a file, or an existing\n" +
			"directory). An existing file is never overwritten without --overwrite. Attached\n" +
			"messages are saved as .eml; link attachments print their link.",
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail attachment")
			n := 0
			if len(args) == 2 {
				var err error
				if n, err = strconv.Atoi(args[1]); err != nil || n < 1 {
					return api.New(api.KindUsage, a.t("mail.bad_attachment_number", args[1]))
				}
			}
			s, id, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, args[0])
			if err != nil {
				return err
			}
			atts, err := s.attachments(id)
			if err != nil {
				return err
			}
			if n == 0 {
				if wantJSON(cmd) {
					return a.printJSON(struct {
						Attachments []attachmentView `json:"attachments"`
					}{atts})
				}
				if len(atts) == 0 {
					a.println("%s", a.t("mail.no_attachments"))
				}
				for _, at := range atts {
					a.println("%s", a.attachmentLine(at))
				}
				return nil
			}
			if n > len(atts) {
				return api.New(api.KindUsage, a.t("mail.no_such_attachment", n, len(atts)))
			}
			return s.saveAttachment(cmd, id, atts[n-1])
		},
	}
	cmd.Flags().String("output", "", "file or existing directory to save to (default: current directory)")
	cmd.Flags().Bool("overwrite", false, "replace an existing file")
	return cmd
}

// attachmentTarget decides where an attachment goes. A name from the mail
// is sanitized and must land directly in the target directory; a file path
// given with --output is the user's own choice.
func attachmentTarget(output, name string) (string, error) {
	dir := "."
	if output != "" {
		fi, err := os.Stat(output)
		switch {
		case err == nil && fi.IsDir():
			dir = output
		case strings.HasSuffix(output, "/") || strings.HasSuffix(output, string(os.PathSeparator)):
			return "", errNoDir
		case err == nil || errors.Is(err, fs.ErrNotExist):
			if pfi, perr := os.Stat(filepath.Dir(output)); perr != nil || !pfi.IsDir() {
				return "", errNoDir
			}
			return output, nil
		default:
			return "", err
		}
	}
	safe := sanitizeFilename(name)
	target := filepath.Join(dir, safe)
	if filepath.Dir(target) != filepath.Clean(dir) || filepath.Base(target) != safe {
		return "", errEscapes
	}
	return target, nil
}

var (
	errNoDir   = errors.New("no such directory")
	errEscapes = errors.New("name escapes the directory")
)

func (s *mailSession) saveAttachment(cmd *cobra.Command, id string, at attachmentView) error {
	a := s.a
	if at.Kind == "reference" {
		resp, err := s.do("GET", msgPath(id)+"/attachments/"+url.PathEscape(at.ID), nil, nil)
		if err != nil {
			return err
		}
		var g graphAttachment
		if err := s.decode(resp, "GET attachment", &g); err != nil {
			return err
		}
		if g.SourceURL == "" {
			return api.New(api.KindValidation, a.t("mail.reference_no_link"))
		}
		if wantJSON(cmd) {
			return a.printJSON(struct {
				Name string `json:"name"`
				Kind string `json:"kind"`
				URL  string `json:"url"`
			}{at.Name, at.Kind, g.SourceURL})
		}
		a.println("%s", g.SourceURL)
		return nil
	}
	name := at.Name
	if at.Kind == "item" && !strings.HasSuffix(strings.ToLower(name), ".eml") {
		name += ".eml"
	}
	target, err := attachmentTarget(flagString(cmd, "output"), name)
	if err != nil {
		return api.New(api.KindUsage, a.t("mail.bad_output", flagString(cmd, "output")))
	}
	overwrite := flagBool(cmd, "overwrite")
	if _, err := os.Lstat(target); err == nil && !overwrite {
		return a.fileExists(at.N, target)
	}
	n, err := s.download(msgPath(id)+"/attachments/"+url.PathEscape(at.ID)+"/$value", at.N, target, overwrite)
	if err != nil {
		return err
	}
	if wantJSON(cmd) {
		return a.printJSON(struct {
			Name  string `json:"name"`
			Kind  string `json:"kind"`
			Path  string `json:"path"`
			Bytes int64  `json:"bytes"`
		}{at.Name, at.Kind, target, n})
	}
	a.println("%s", a.t("mail.saved", target, n))
	return nil
}

// download streams a GET into a temp file next to target (so a broken or
// oversized download leaves nothing behind), then puts it in place: without
// overwrite only if target still does not exist, with overwrite by rename.
func (s *mailSession) download(path string, num int, target string, overwrite bool) (int64, error) {
	a := s.a
	tmp, err := os.CreateTemp(filepath.Dir(target), ".m365-download-*")
	if err != nil {
		return 0, a.writeFailed(num, target, err)
	}
	defer os.Remove(tmp.Name())
	resp, err := s.c.Do(s.ctx, api.Request{Method: "GET", Path: s.mb.prefix() + path, Sink: tmp, MaxBody: maxAttachTotal})
	if cerr := tmp.Close(); err == nil && cerr != nil {
		return 0, a.writeFailed(num, target, cerr)
	}
	if err != nil {
		return 0, err
	}
	if err := placeFile(tmp.Name(), target, overwrite); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return 0, a.fileExists(num, target)
		}
		return 0, a.writeFailed(num, target, err)
	}
	return resp.Written, nil
}

// fileExists and writeFailed name the target directory and the attachment
// number only: the file name comes from the mail and stays out of errors.
func (a *app) fileExists(num int, target string) error {
	return api.New(api.KindRefused, a.t("mail.file_exists", num, filepath.Dir(target)))
}

func (a *app) writeFailed(num int, target string, err error) error {
	// OS errors carry the path; keep only the reason.
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		err = pe.Err
	case errors.As(err, &le):
		err = le.Err
	}
	return api.New(api.KindUsage, a.t("mail.write_failed", num, filepath.Dir(target), err.Error()))
}

// placeFile moves the finished temp file to target. Without overwrite a
// hard link does it atomically and fails if target exists; where links are
// not available, an O_EXCL create and a copy take over.
func placeFile(tmp, target string, overwrite bool) error {
	if overwrite {
		return os.Rename(tmp, target)
	}
	err := os.Link(tmp, target)
	if err == nil || errors.Is(err, fs.ErrExist) {
		return err
	}
	if _, serr := os.Lstat(target); serr == nil {
		return fs.ErrExist
	}
	src, err := os.Open(tmp)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(target)
		return err
	}
	return dst.Close()
}
