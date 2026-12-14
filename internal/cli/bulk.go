package cli

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/dates"
	"github.com/wir-drei-digital/m365-cli/internal/refs"
)

// Bulk commands take refs or a selector and work through Graph JSON
// batching. They never allocate refs: an id that already has one is shown
// with it.

const (
	defaultBulkLimit = 500
	maxBulkLimit     = 5000
	// maxCountBeyond is how far past the limit a selection is counted; past
	// it, remaining is reported as "more".
	maxCountBeyond = 5000
	// maxScanned bounds how many messages one selection pages through.
	maxScanned  = 50000
	bulkSelect  = "id,subject,from,receivedDateTime,parentFolderId,categories,isRead,flag,isDraft"
	bulkPage    = 500
	searchPage  = 250
	maxFolderUp = 12
)

// selector picks messages by folder, sender, subject, date, unread or
// Microsoft search.
type selector struct {
	In      string
	From    []string
	Subject string
	Search  string
	Before  time.Time
	Since   time.Time
	Unread  bool
	Limit   int
	// readState, set by mail mark, adds "isRead eq <readState>" (not with
	// --search, where the client-side skip does it).
	readState string
}

func (sel selector) empty() bool {
	return len(sel.From) == 0 && sel.Subject == "" && sel.Search == "" && sel.Before.IsZero() &&
		sel.Since.IsZero() && !sel.Unread
}

// addSelectorFlags registers the selector flags. mail mark has its own
// --unread (mark as unread), so it goes without the unread filter.
func addSelectorFlags(cmd *cobra.Command, unread bool, defaultLimit int) {
	f := cmd.Flags()
	// A flag the command registered itself under a selector name (mail mark
	// --unread) is not a selector flag.
	own := map[string]bool{}
	for _, n := range selectorFlags {
		own[n] = f.Lookup(n) != nil
	}
	f.String("in", "", "folder to select from (default inbox); a path like Kunden/Muster")
	f.StringArray("from", nil, "sender address or @domain (repeatable)")
	f.String("subject", "", "words the subject contains")
	f.String("search", "", "Microsoft search words (not with --since or --before)")
	f.String("before", "", "received before this date")
	f.String("since", "", "received on or after this date")
	if unread {
		f.Bool("unread", false, "only unread messages")
	}
	f.Int("limit", defaultLimit, fmt.Sprintf("most messages one call touches (at most %d)", maxBulkLimit))
	for _, n := range selectorFlags {
		if f.Lookup(n) != nil && !own[n] {
			_ = f.SetAnnotation(n, "selector", []string{"1"})
		}
	}
}

// selectorFlags are the flags addSelectorFlags may register.
var selectorFlags = []string{"in", "from", "subject", "search", "before", "since", "unread", "limit"}

// isSelectorFlag tells a selector flag from a command's own flag of the
// same name (mail mark --unread).
func isSelectorFlag(cmd *cobra.Command, name string) bool {
	f := cmd.Flags().Lookup(name)
	return f != nil && len(f.Annotations["selector"]) > 0
}

func addBulkFlags(cmd *cobra.Command, unread bool) {
	addSelectorFlags(cmd, unread, defaultBulkLimit)
	cmd.Flags().Bool("dry-run", false, "show what would be touched; sends no change")
}

// selectorUsed reports whether any selector flag was given.
func selectorUsed(cmd *cobra.Command) bool {
	for _, n := range selectorFlags {
		if isSelectorFlag(cmd, n) && cmd.Flags().Lookup(n).Changed {
			return true
		}
	}
	return false
}

// parseSelector reads and checks the selector flags (kind usage).
func (a *app) parseSelector(cmd *cobra.Command) (selector, error) {
	sel := selector{
		In:      strings.TrimSpace(flagString(cmd, "in")),
		Subject: strings.TrimSpace(flagString(cmd, "subject")),
		Search:  strings.TrimSpace(flagString(cmd, "search")),
		Limit:   flagInt(cmd, "limit"),
	}
	if isSelectorFlag(cmd, "unread") {
		sel.Unread = flagBool(cmd, "unread")
	}
	if sel.In == "" {
		sel.In = "inbox"
	}
	if sel.Limit < 1 || sel.Limit > maxBulkLimit {
		return sel, api.New(api.KindUsage, a.t("bulk.bad_limit", sel.Limit, maxBulkLimit))
	}
	from, _ := cmd.Flags().GetStringArray("from")
	for _, f := range from {
		f = strings.ToLower(strings.TrimSpace(f))
		at := strings.Index(f, "@")
		if at < 0 || at == len(f)-1 || strings.ContainsAny(f, " ,;") || strings.Count(f, "@") != 1 {
			return sel, api.New(api.KindUsage, a.t("bulk.bad_from", f))
		}
		sel.From = append(sel.From, f)
	}
	for _, d := range []struct {
		flag string
		to   *time.Time
	}{{"since", &sel.Since}, {"before", &sel.Before}} {
		v := flagString(cmd, d.flag)
		if v == "" {
			continue
		}
		r, err := dates.Parse(v, a.clock(), a.location())
		if err != nil {
			return sel, api.New(api.KindUsage, a.t("mail.bad_date", v))
		}
		*d.to = r.Time
	}
	if sel.Search != "" && (!sel.Since.IsZero() || !sel.Before.IsZero()) {
		return sel, api.New(api.KindUsage, a.t("bulk.search_dates"))
	}
	return sel, nil
}

// matches applies the parts of a selector Graph cannot filter.
func (sel selector) matches(m graphMessage) bool {
	if len(sel.From) > 0 {
		addr := ""
		if m.From != nil {
			addr = strings.ToLower(strings.TrimSpace(m.From.EmailAddress.Address))
		}
		ok := false
		for _, f := range sel.From {
			if (strings.HasPrefix(f, "@") && strings.HasSuffix(addr, f)) || addr == f {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	if sel.Subject != "" && !strings.Contains(strings.ToLower(m.Subject), strings.ToLower(sel.Subject)) {
		return false
	}
	if sel.Search != "" {
		t, err := time.Parse(time.RFC3339, m.Received)
		if err == nil && ((!sel.Since.IsZero() && t.Before(sel.Since)) || (!sel.Before.IsZero() && !t.Before(sel.Before))) {
			return false
		}
		if sel.Unread && m.IsRead {
			return false
		}
	}
	return true
}

// selectQuery builds the Graph query of a selector: newest first with
// $filter, or $search without either (Graph allows no combination).
func (sel selector) query() url.Values {
	q := url.Values{"$select": {bulkSelect}}
	if sel.Search != "" {
		q.Set("$search", `"`+strings.ReplaceAll(sel.Search, `"`, "")+`"`)
		q.Set("$top", strconv.Itoa(searchPage))
		return q
	}
	q.Set("$top", strconv.Itoa(bulkPage))
	q.Set("$orderby", "receivedDateTime desc")
	from := sel.Since
	if from.IsZero() {
		from = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	// The ordered property comes first, or Graph answers InefficientFilter.
	filter := []string{"receivedDateTime ge " + from.UTC().Format("2006-01-02T15:04:05Z")}
	if !sel.Before.IsZero() {
		filter = append(filter, "receivedDateTime lt "+sel.Before.UTC().Format("2006-01-02T15:04:05Z"))
	}
	if sel.Unread {
		filter = append(filter, "isRead eq false")
	}
	if sel.readState != "" {
		filter = append(filter, "isRead eq "+sel.readState)
	}
	exact := len(sel.From) > 0
	for _, f := range sel.From {
		if strings.HasPrefix(f, "@") {
			exact = false
		}
	}
	if exact {
		var ors []string
		for _, f := range sel.From {
			ors = append(ors, "from/emailAddress/address eq "+odataString(f))
		}
		filter = append(filter, "("+strings.Join(ors, " or ")+")")
	}
	q.Set("$filter", strings.Join(filter, " and "))
	return q
}

// remainingCount is how many more messages match than one call touched;
// More is set when counting stopped before the end.
type remainingCount struct {
	N    int
	More bool
	// Before is set when the scan stopped at maxScanned: a re-run with
	// --before Before goes on with the older messages.
	Before string
}

func (r remainingCount) MarshalJSON() ([]byte, error) {
	if r.More {
		return []byte(`"more"`), nil
	}
	return []byte(strconv.Itoa(r.N)), nil
}

func (r remainingCount) any() bool { return r.More || r.N > 0 }

// selectMessages pages through the selection newest first (Graph's order
// with --search), drops what skip says is already done, keeps the first
// sel.Limit and counts the rest.
func (s *mailSession) selectMessages(sel selector, folderID string, skip func(graphMessage) bool) ([]graphMessage, remainingCount, error) {
	path := "/mailFolders/" + url.PathEscape(folderID) + "/messages"
	q := sel.query()
	var out []graphMessage
	var rem remainingCount
	scanned := 0
	for {
		resp, err := s.do("GET", path, q, nil)
		if err != nil {
			return nil, rem, err
		}
		var list messageList
		if err := s.decode(resp, "GET messages", &list); err != nil {
			return nil, rem, err
		}
		if sel.Search != "" {
			if err := s.immutableIDs(list.Value); err != nil {
				return nil, rem, err
			}
		}
		for _, m := range list.Value {
			scanned++
			if !validID(m.ID) || !sel.matches(m) || (skip != nil && skip(m)) {
				continue
			}
			if len(out) < sel.Limit {
				out = append(out, m)
				continue
			}
			rem.N++
			if rem.N >= maxCountBeyond {
				rem.More = true
				return out, rem, nil
			}
		}
		if list.NextLink == "" {
			return out, rem, nil
		}
		if scanned >= maxScanned {
			rem.More = true
			if sel.Search == "" && len(list.Value) > 0 {
				// One second later, so messages sharing that second are not lost.
				if t, err := time.Parse(time.RFC3339, list.Value[len(list.Value)-1].Received); err == nil {
					rem.Before = t.Add(time.Second).UTC().Format(time.RFC3339)
				}
			}
			return out, rem, nil
		}
		if q, err = nextQueryErr(s.a, list.NextLink); err != nil {
			return nil, rem, err
		}
	}
}

// bulkEntry is one message in the result of a bulk command.
type bulkEntry struct {
	Ref        string `json:"ref,omitempty"`
	ID         string `json:"id"`
	FromFolder string `json:"from_folder,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Error      string `json:"error,omitempty"`
}

// bulkSet is what a bulk command works on: the messages, refs the agent
// gave that failed to load, and what the selection left.
type bulkSet struct {
	msgs      []graphMessage
	refs      map[string]string // id -> ref the agent gave
	failed    []bulkEntry
	remaining remainingCount
	selected  bool
}

// bulkTargets reads the messages of the refs in args, or of the selector;
// never both.
func (a *app) bulkTargets(cmd *cobra.Command, s *mailSession, args []string, sel selector, skip func(graphMessage) bool) (*bulkSet, error) {
	if len(args) == 0 {
		folder, err := s.resolveFolder(sel.In)
		if err != nil {
			return nil, err
		}
		msgs, rem, err := s.selectMessages(sel, folder, skip)
		if err != nil {
			return nil, err
		}
		return &bulkSet{msgs: msgs, remaining: rem, selected: true}, nil
	}
	set := &bulkSet{refs: map[string]string{}}
	ids := make([]string, 0, len(args))
	for _, r := range args {
		ns, id, err := s.idx.Resolve(r, s.ns.Account)
		switch {
		case ns.Account != "" && ns.Kind != refs.KindMessage:
			return nil, api.New(api.KindUsage, a.t("mail.event_ref", r))
		case errors.Is(err, refs.ErrUnknownRef):
			return nil, api.New(api.KindUsage, a.t("mail.unknown_ref", r))
		case err != nil:
			return nil, api.New(api.KindUsage, a.t("mail.refs_unreadable", err.Error()))
		case ns.Account != "" && ns.Mailbox != s.ns.Mailbox:
			return nil, api.New(api.KindUsage, a.t("bulk.mixed_mailboxes", r))
		case !validID(id):
			return nil, api.New(api.KindUsage, a.t("mail.bad_id"))
		}
		if _, dup := set.refs[id]; dup {
			continue
		}
		if ns.Account != "" {
			set.refs[id] = r
		} else {
			set.refs[id] = ""
		}
		ids = append(ids, id)
	}
	items := make([]api.BatchItem, len(ids))
	for i, id := range ids {
		items[i] = api.BatchItem{ID: strconv.Itoa(i), Method: http.MethodGet,
			URL: s.mb.prefix() + msgPath(id) + "?$select=" + bulkSelect}
	}
	res, err := s.c.Batch(s.ctx, items)
	if err != nil {
		return nil, err
	}
	for i, r := range res {
		if r.Err != nil {
			set.failed = append(set.failed, bulkEntry{Ref: set.refs[ids[i]], ID: ids[i], Kind: r.Err.Kind, Error: r.Err.Message})
			continue
		}
		var m graphMessage
		if err := s.decodeBytes(r.Body, &m); err != nil || !validID(m.ID) {
			set.failed = append(set.failed, bulkEntry{Ref: set.refs[ids[i]], ID: ids[i], Kind: api.KindServer, Error: a.t("mail.bad_id")})
			continue
		}
		if m.ID != ids[i] {
			// Immutable ids do not change; keep the ref under the id Graph
			// returned as well.
			set.refs[m.ID] = set.refs[ids[i]]
		}
		set.msgs = append(set.msgs, m)
	}
	return set, nil
}

// decodeBytes parses a batch item body.
func (s *mailSession) decodeBytes(b []byte, v any) error {
	return s.decode(&api.Response{Body: b}, "batch item", v)
}

// knownRefs adds the refs ids already have (never new ones).
func (s *mailSession) knownRefs(set *bulkSet) map[string]string {
	ids := make([]string, len(set.msgs))
	for i, m := range set.msgs {
		ids[i] = m.ID
	}
	out, err := s.idx.Lookup(s.ns, ids)
	if err != nil || out == nil {
		out = map[string]string{}
	}
	for id, r := range set.refs {
		if r != "" {
			out[id] = r
		}
	}
	return out
}

// underDeleted reports whether a folder id lies in Deleted Items, walking up
// the parents; cache keeps the answers per id.
func (s *mailSession) underDeleted(folderID string, cache map[string]bool) (bool, error) {
	if v, ok := cache[folderID]; ok {
		return v, nil
	}
	del, err := s.deletedID()
	if err != nil {
		return false, err
	}
	id := folderID
	seen := []string{}
	for i := 0; i < maxFolderUp && id != ""; i++ {
		if v, ok := cache[id]; ok {
			for _, x := range seen {
				cache[x] = v
			}
			return v, nil
		}
		seen = append(seen, id)
		if id == del {
			for _, x := range seen {
				cache[x] = true
			}
			return true, nil
		}
		f, err := s.getFolder(id)
		if err != nil {
			var e *api.Error
			if errors.As(err, &e) && (e.Kind == api.KindNotFound || e.Kind == api.KindValidation) {
				break // above the top of the folder tree
			}
			return false, err
		}
		if f.Parent == id {
			break
		}
		id = f.Parent
	}
	for _, x := range seen {
		cache[x] = false
	}
	return false, nil
}

// refuseInDeleted refuses a delete-class operation on messages that already
// lie in Deleted Items: the next step there is permanent.
func (s *mailSession) refuseInDeleted(set *bulkSet) error {
	cache := map[string]bool{}
	for _, m := range set.msgs {
		in, err := s.underDeleted(m.ParentFolderID, cache)
		if err != nil {
			return err
		}
		if in {
			return api.New(api.KindRefused, s.a.t("bulk.in_deleted"))
		}
	}
	return nil
}

// dryRunView is one message a dry run would touch.
type dryRunView struct {
	Ref        string `json:"ref,omitempty"`
	ID         string `json:"id"`
	Received   string `json:"received"`
	From       string `json:"from,omitempty"`
	Subject    string `json:"subject"`
	FromFolder string `json:"from_folder,omitempty"`
}

// printDryRun lists what a bulk command would touch; nothing is sent.
func (s *mailSession) printDryRun(cmd *cobra.Command, would string, set *bulkSet) error {
	known := s.knownRefs(set)
	views := make([]dryRunView, len(set.msgs))
	for i, m := range set.msgs {
		from := ""
		if m.From != nil {
			from = formatAddress(*m.From)
		}
		views[i] = dryRunView{Ref: known[m.ID], ID: m.ID, Received: m.Received, From: from, Subject: m.Subject, FromFolder: m.ParentFolderID}
	}
	a := s.a
	if wantJSON(cmd) {
		return a.printJSON(struct {
			DryRun         bool           `json:"dry_run"`
			Messages       []dryRunView   `json:"messages"`
			Failed         []bulkEntry    `json:"failed"`
			Remaining      remainingCount `json:"remaining"`
			ContinueBefore string         `json:"continue_before,omitempty"`
		}{true, views, nonNil(set.failed), set.remaining, set.remaining.Before})
	}
	a.println("%s", would)
	for _, v := range views {
		ref := v.Ref
		if ref == "" {
			ref = v.ID
		}
		subj := v.Subject
		if subj == "" {
			subj = a.t("mail.no_subject")
		}
		a.println("  %s · %s · %s · %s", ref, a.shortDate(v.Received), v.From, oneLine(subj))
	}
	s.printFailedAndRemaining(set.failed, set.remaining)
	return nil
}

func nonNil(e []bulkEntry) []bulkEntry {
	if e == nil {
		return []bulkEntry{}
	}
	return e
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func (s *mailSession) printFailedAndRemaining(failed []bulkEntry, rem remainingCount) {
	a := s.a
	for _, f := range failed {
		ref := f.Ref
		if ref == "" {
			ref = f.ID
		}
		a.println("  %s", a.t("bulk.failed_line", ref, f.Kind, f.Error))
	}
	switch {
	case rem.Before != "":
		a.println("%s", a.t("bulk.scan_cap", maxScanned, rem.Before))
	case rem.More:
		a.println("%s", a.t("bulk.remaining_more"))
	case rem.N > 0:
		a.println("%s", a.t("bulk.remaining", rem.N))
	}
}

// runBulk sends one batch item per message and reports. summary formats the
// text line from done and total. Any failure ends in kind partial.
func (s *mailSession) runBulk(cmd *cobra.Command, set *bulkSet, warnings []string,
	summary func(done, total int) string, item func(graphMessage) api.BatchItem) error {
	items := make([]api.BatchItem, len(set.msgs))
	for i, m := range set.msgs {
		it := item(m)
		it.ID = strconv.Itoa(i)
		items[i] = it
	}
	res, err := s.c.Batch(s.ctx, items)
	if err != nil {
		return err
	}
	known := s.knownRefs(set)
	done := []bulkEntry{}
	failed := append([]bulkEntry{}, set.failed...)
	for i, r := range res {
		m := set.msgs[i]
		e := bulkEntry{Ref: known[m.ID], ID: m.ID, FromFolder: m.ParentFolderID}
		if r.Err != nil {
			e.Kind, e.Error = r.Err.Kind, r.Err.Message
			failed = append(failed, e)
			continue
		}
		done = append(done, e)
	}
	total := len(done) + len(failed)
	a := s.a
	if wantJSON(cmd) {
		out := struct {
			Done           []bulkEntry    `json:"done"`
			Failed         []bulkEntry    `json:"failed"`
			Remaining      remainingCount `json:"remaining"`
			ContinueBefore string         `json:"continue_before,omitempty"`
			Warnings       []string       `json:"warnings,omitempty"`
		}{done, failed, set.remaining, set.remaining.Before, warnings}
		if err := a.printJSON(out); err != nil {
			return err
		}
	} else {
		a.println("%s", summary(len(done), total))
		for _, w := range warnings {
			a.println("%s", a.t("bulk.warning", w))
		}
		s.printFailedAndRemaining(failed, set.remaining)
	}
	if len(failed) > 0 {
		return api.New(api.KindPartial, a.t("bulk.partial", len(done), total, len(failed)))
	}
	return nil
}

// Commands.

// bulkMove is shared by move, archive and delete.
type bulkMove struct {
	spec   string
	dest   string // folder argument; "" means --folder
	delete bool   // class delete from the start
}

func (a *app) bulkMoveRun(cmd *cobra.Command, args []string, bm bulkMove) error {
	spec := lookupSpec(bm.spec)
	dest := bm.dest
	if dest == "" {
		dest = strings.TrimSpace(flagString(cmd, "folder"))
		if dest == "" {
			return api.New(api.KindUsage, a.t("mail.need_folder"))
		}
	}
	sel, err := a.prepareBulk(cmd, args)
	if err != nil {
		return err
	}
	dry := flagBool(cmd, "dry-run")
	class := spec.Class
	if wk, ok := wellKnownFolders[strings.ToLower(dest)]; bm.delete || (ok && wk == "deleteditems") {
		class = ClassDelete
	}
	// A dry run is class read: no --force, allowed in read-only mode.
	checkClass, leaves := class, spec.LeavesMailbox
	if dry {
		checkClass, leaves = ClassRead, false
	}
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	s, _, err := a.openMail(cmd, spec.Command, checkClass, leaves, first)
	if err != nil {
		return err
	}
	destNode, err := s.resolvePath(dest)
	if err != nil {
		return err
	}
	if class != ClassDelete {
		del, err := s.isUnderDeleted(destNode)
		if err != nil {
			return err
		}
		if del {
			class = ClassDelete
			if !dry {
				if err := a.checkRisk(cmd, spec.Command, ClassDelete, leaves, a.currentAccount(cmd)); err != nil {
					return err
				}
			}
		}
	}
	if class == ClassDelete && len(args) == 0 {
		src, err := s.resolvePath(sel.In)
		if err != nil {
			return err
		}
		if in, err := s.isUnderDeleted(src); err != nil {
			return err
		} else if in {
			return api.New(api.KindRefused, a.t("bulk.in_deleted"))
		}
	}
	// In a selection, what already lies in the destination is done.
	skip := func(m graphMessage) bool { return m.ParentFolderID == destNode.ID }
	set, err := a.bulkTargets(cmd, s, args, sel, skip)
	if err != nil {
		return err
	}
	if class == ClassDelete {
		if err := s.refuseInDeleted(set); err != nil {
			return err
		}
	}
	label := destNode.Path
	if dry {
		if class == ClassDelete {
			return s.printDryRun(cmd, a.t("bulk.would_delete", len(set.msgs)), set)
		}
		return s.printDryRun(cmd, a.t("bulk.would_move", len(set.msgs), label), set)
	}
	summary := func(done, total int) string { return a.t("bulk.moved", done, total, label) }
	switch {
	case class == ClassDelete:
		summary = func(done, total int) string { return a.t("bulk.deleted", done, total) }
	case bm.spec == "mail archive":
		summary = func(done, total int) string { return a.t("bulk.archived", done, total) }
	}
	return s.runBulk(cmd, set, nil, summary, func(m graphMessage) api.BatchItem {
		return api.BatchItem{Method: http.MethodPost, URL: s.mb.prefix() + msgPath(m.ID) + "/move",
			Body: map[string]string{"destinationId": destNode.ID}}
	})
}

// prepareBulk checks refs against the selector and returns the selector.
func (a *app) prepareBulk(cmd *cobra.Command, args []string) (selector, error) {
	sel, err := a.parseSelector(cmd)
	if err != nil {
		return sel, err
	}
	switch {
	case len(args) > 0 && (selectorUsed(cmd) && !onlyLimit(cmd)):
		return sel, api.New(api.KindUsage, a.t("bulk.refs_and_selector"))
	case len(args) == 0 && sel.empty():
		return sel, api.New(api.KindUsage, a.t("bulk.need_target"))
	case len(args) > maxBulkLimit:
		return sel, api.New(api.KindUsage, a.t("bulk.too_many_refs", len(args), maxBulkLimit))
	}
	return sel, nil
}

func onlyLimit(cmd *cobra.Command) bool {
	for _, n := range selectorFlags {
		if n != "limit" && isSelectorFlag(cmd, n) && cmd.Flags().Lookup(n).Changed {
			return false
		}
	}
	return true
}

func (a *app) mailArchiveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "archive [refs...]",
		Short: lookupSpec("mail archive").Summary,
		Long: "Move messages to Archive: refs, or a selector (--from, --subject, --since, ...).\n" +
			"One call touches at most --limit messages (default 500); run it again for the rest.\n" +
			"Refused in proxy mode.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.bulkMoveRun(cmd, args, bulkMove{spec: "mail archive", dest: "archive"})
		},
	}
	addBulkFlags(cmd, true)
	return cmd
}

func (a *app) mailDeleteCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete [refs...]",
		Short: lookupSpec("mail delete").Summary,
		Long: "Move messages to Deleted Items (never a permanent delete). Needs --force; --dry-run\n" +
			"shows what would be deleted. Messages already in Deleted Items are refused.",
		RunE: func(cmd *cobra.Command, args []string) error {
			return a.bulkMoveRun(cmd, args, bulkMove{spec: "mail delete", dest: "deleted", delete: true})
		},
	}
	addBulkFlags(cmd, true)
	return cmd
}

// colorNames maps Outlook's preset colours to their names.
var colorNames = []string{"red", "orange", "brown", "yellow", "green", "teal", "olive", "blue", "purple",
	"cranberry", "steel", "darksteel", "gray", "darkgray", "black", "darkred", "darkorange", "darkbrown",
	"darkyellow", "darkgreen", "darkteal", "darkolive", "darkblue", "darkpurple", "darkcranberry"}

func presetOf(name string) (string, bool) {
	n := strings.ToLower(strings.NewReplacer(" ", "", "-", "", "grey", "gray").Replace(strings.TrimSpace(name)))
	for i, c := range colorNames {
		if c == n {
			return "preset" + strconv.Itoa(i), true
		}
	}
	return "", false
}

func colorOf(preset string) string {
	if n, err := strconv.Atoi(strings.TrimPrefix(preset, "preset")); err == nil && strings.HasPrefix(preset, "preset") && n >= 0 && n < len(colorNames) {
		return colorNames[n]
	}
	return "none"
}

func sameNames(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (a *app) mailCategorizeCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "categorize [refs...] (--add <name> | --remove <name> | --clear)",
		Short: lookupSpec("mail categorize").Summary,
		Long: "Add or remove categories on messages: refs, or a selector. A name missing from the\n" +
			"category list is still set (Outlook shows it without colour) and reported as a warning.\n" +
			"Messages that already carry the result are skipped, so a re-run continues.",
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail categorize")
			add, _ := cmd.Flags().GetStringArray("add")
			remove, _ := cmd.Flags().GetStringArray("remove")
			clear := flagBool(cmd, "clear")
			add, remove = trimNames(add), trimNames(remove)
			if len(add) == 0 && len(remove) == 0 && !clear {
				return api.New(api.KindUsage, a.t("bulk.categorize_what"))
			}
			sel, err := a.prepareBulk(cmd, args)
			if err != nil {
				return err
			}
			dry := flagBool(cmd, "dry-run")
			class := spec.Class
			if dry {
				class = ClassRead
			}
			first := ""
			if len(args) > 0 {
				first = args[0]
			}
			s, _, err := a.openMail(cmd, spec.Command, class, spec.LeavesMailbox, first)
			if err != nil {
				return err
			}
			result := func(m graphMessage) []string {
				var out []string
				if !clear {
					for _, c := range m.Categories {
						if !containsFold(remove, c) {
							out = append(out, c)
						}
					}
				}
				for _, c := range add {
					if !containsFold(out, c) {
						out = append(out, c)
					}
				}
				if out == nil {
					out = []string{}
				}
				return out
			}
			skip := func(m graphMessage) bool { return sameNames(result(m), m.Categories) }
			set, err := a.bulkTargets(cmd, s, args, sel, skip)
			if err != nil {
				return err
			}
			if dry {
				return s.printDryRun(cmd, a.t("bulk.would_categorize", len(set.msgs)), set)
			}
			warnings := s.categoryWarnings(add)
			return s.runBulk(cmd, set, warnings,
				func(done, total int) string { return a.t("bulk.categorized", done, total) },
				func(m graphMessage) api.BatchItem {
					return api.BatchItem{Method: http.MethodPatch, URL: s.mb.prefix() + msgPath(m.ID),
						Body: map[string][]string{"categories": result(m)}}
				})
		},
	}
	cmd.Flags().StringArray("add", nil, "category to add (repeatable)")
	cmd.Flags().StringArray("remove", nil, "category to remove (repeatable)")
	cmd.Flags().Bool("clear", false, "remove all categories first")
	addBulkFlags(cmd, true)
	return cmd
}

func trimNames(in []string) []string {
	var out []string
	for _, n := range in {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// categoryWarnings names added categories missing from the master list. In
// a shared mailbox the list cannot be read (no delegated scope); then
// nothing is checked.
func (s *mailSession) categoryWarnings(add []string) []string {
	if len(add) == 0 || s.mb.address != "" {
		return nil
	}
	have, err := s.masterCategories()
	if err != nil {
		return []string{s.a.t("bulk.categories_unchecked")}
	}
	var out []string
	for _, n := range add {
		found := false
		for _, c := range have {
			if strings.EqualFold(c.Name, n) {
				found = true
			}
		}
		if !found {
			out = append(out, s.a.t("bulk.category_missing", n))
		}
	}
	return out
}

// mailMarkBulk is the bulk form of mail mark.
func (a *app) mailMarkBulk(cmd *cobra.Command, args []string, label string, patch map[string]any) error {
	spec := lookupSpec("mail mark")
	sel, err := a.prepareBulk(cmd, args)
	if err != nil {
		return err
	}
	dry := flagBool(cmd, "dry-run")
	class := spec.Class
	if dry {
		class = ClassRead
	}
	first := ""
	if len(args) > 0 {
		first = args[0]
	}
	s, _, err := a.openMail(cmd, spec.Command, class, spec.LeavesMailbox, first)
	if err != nil {
		return err
	}
	// Read state filters on the server too, so a sparse selection does not
	// scan what is already done.
	sel.readState = map[string]string{"read": "false", "unread": "true"}[label]
	skip := map[string]func(graphMessage) bool{
		"read":   func(m graphMessage) bool { return m.IsRead },
		"unread": func(m graphMessage) bool { return !m.IsRead },
		"flag":   func(m graphMessage) bool { return m.Flag.FlagStatus == "flagged" },
		"unflag": func(m graphMessage) bool { return m.Flag.FlagStatus != "flagged" },
	}[label]
	set, err := a.bulkTargets(cmd, s, args, sel, skip)
	if err != nil {
		return err
	}
	what := a.t("bulk.mark_" + label)
	if dry {
		return s.printDryRun(cmd, a.t("bulk.would_mark", len(set.msgs), what), set)
	}
	return s.runBulk(cmd, set, nil,
		func(done, total int) string { return a.t("bulk.marked", done, total, what) },
		func(m graphMessage) api.BatchItem {
			return api.BatchItem{Method: http.MethodPatch, URL: s.mb.prefix() + msgPath(m.ID), Body: patch}
		})
}

// Senders.

type senderCount struct {
	Address string `json:"address"`
	Name    string `json:"name,omitempty"`
	Count   int    `json:"count"`
	Latest  string `json:"latest"`
}

type domainCount struct {
	Domain string `json:"domain"`
	Count  int    `json:"count"`
}

func (a *app) mailSendersCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "senders",
		Short: lookupSpec("mail senders").Summary,
		Long: "Count messages per sender address and per domain, most first, over a selection\n" +
			"(default: the newest 1000 messages in the inbox). Use it to plan folders and rules.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail senders")
			sel, err := a.parseSelector(cmd)
			if err != nil {
				return err
			}
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			folder, err := s.resolveFolder(sel.In)
			if err != nil {
				return err
			}
			msgs, rem, err := s.selectMessages(sel, folder, nil)
			if err != nil {
				return err
			}
			by := map[string]*senderCount{}
			doms := map[string]int{}
			for _, m := range msgs {
				addr, name := "", ""
				if m.From != nil {
					addr = strings.ToLower(strings.TrimSpace(m.From.EmailAddress.Address))
					name = strings.TrimSpace(m.From.EmailAddress.Name)
				}
				c := by[addr]
				if c == nil {
					c = &senderCount{Address: addr, Name: name, Latest: m.Received}
					by[addr] = c
				}
				c.Count++
				if m.Received > c.Latest {
					c.Latest = m.Received
				}
				if i := strings.LastIndex(addr, "@"); i >= 0 {
					doms[addr[i+1:]]++
				}
			}
			senders := make([]senderCount, 0, len(by))
			for _, c := range by {
				senders = append(senders, *c)
			}
			sort.Slice(senders, func(i, j int) bool {
				if senders[i].Count != senders[j].Count {
					return senders[i].Count > senders[j].Count
				}
				return senders[i].Address < senders[j].Address
			})
			domains := make([]domainCount, 0, len(doms))
			for d, n := range doms {
				domains = append(domains, domainCount{d, n})
			}
			sort.Slice(domains, func(i, j int) bool {
				if domains[i].Count != domains[j].Count {
					return domains[i].Count > domains[j].Count
				}
				return domains[i].Domain < domains[j].Domain
			})
			complete := !rem.any()
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Folder   string        `json:"folder"`
					Scanned  int           `json:"scanned"`
					Complete bool          `json:"complete"`
					Senders  []senderCount `json:"senders"`
					Domains  []domainCount `json:"domains"`
				}{sel.In, len(msgs), complete, senders, domains})
			}
			a.println("%s", a.t("senders.head", len(msgs), sel.In))
			for _, c := range senders {
				a.println("  %s · %d", c.Address, c.Count)
			}
			a.println("%s", a.t("senders.domains"))
			for _, d := range domains {
				a.println("  %s · %d", d.Domain, d.Count)
			}
			if !complete {
				a.println("%s", a.t("senders.more"))
			}
			return nil
		},
	}
	addSelectorFlags(cmd, true, 1000)
	return cmd
}

// maxTranslate is how many ids one translateExchangeIds call takes.
const maxTranslate = 1000

// immutableIDs replaces the ids of messages found by $search, which Graph
// answers with REST ids even when immutable ids are asked for (measured);
// REST ids change when a message moves. translateExchangeIds gives the
// immutable id a listing returns.
func (s *mailSession) immutableIDs(msgs []graphMessage) error {
	for start := 0; start < len(msgs); start += maxTranslate {
		chunk := msgs[start:min(start+maxTranslate, len(msgs))]
		ids := make([]string, len(chunk))
		for i, m := range chunk {
			ids[i] = m.ID
		}
		resp, err := s.do(http.MethodPost, "/translateExchangeIds", nil, map[string]any{
			"inputIds": ids, "sourceIdType": "restId", "targetIdType": "restImmutableEntryId"})
		if err != nil {
			return err
		}
		var out struct {
			Value []struct {
				SourceID string `json:"sourceId"`
				TargetID string `json:"targetId"`
			} `json:"value"`
		}
		if err := s.decode(resp, "POST translateExchangeIds", &out); err != nil {
			return err
		}
		to := map[string]string{}
		for _, v := range out.Value {
			if validID(v.TargetID) {
				to[v.SourceID] = v.TargetID
			}
		}
		for i := range chunk {
			if t, ok := to[chunk[i].ID]; ok {
				chunk[i].ID = t
			}
		}
	}
	return nil
}
