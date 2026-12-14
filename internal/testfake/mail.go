package testfake

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// This file is the mail part of the fake Graph: an in-memory store per
// mailbox ("me", or a shared mailbox's address) answering the routes the
// mail commands use. Every message, address and attachment in tests is
// invented. All state is guarded by Graph.mu.

// Folder is a mail folder of the fake. Parent is the parent's id, empty
// for a top-level folder.
type Folder struct {
	ID, Name, WellKnown, Parent string
}

// Attachment is an attachment of a fake message. Kind is "file", "item" or
// "reference".
type Attachment struct {
	ID, Name, ContentType, Kind string
	Content                     []byte
	Inline                      bool
	// Size is what Graph reports, which is not the file size.
	Size      int
	SourceURL string
}

// Message is a fake message.
type Message struct {
	ID, Folder, Subject string
	FromName, From      string
	To, Cc, Bcc         []string
	Received            time.Time
	IsRead, Flagged     bool
	// Body and UniqueBody are text; BodyType is "text" or "html".
	Body, UniqueBody, BodyType string
	ConversationID             string
	IsDraft                    bool
	Categories                 []string
	// Comment is what createReply/createForward received.
	Comment     string
	Attachments []*Attachment
}

// Upload is one attachment upload session and the chunks it received.
type Upload struct {
	MessageID, Name string
	Size            int
	Chunks          []Chunk
	Done            bool
}

// Chunk is one PUT to an upload URL.
type Chunk struct {
	Length        int
	ContentRange  string
	Authorization string
}

type mailbox struct {
	folders    []Folder
	messages   []*Message
	categories []Category
	rules      []map[string]any
}

// Category is a master category: a name and a preset colour.
type Category struct {
	Name, Color string
}

// DefaultFolders are the well-known folders every fake mailbox has.
func DefaultFolders() []Folder {
	return []Folder{
		{"folder-inbox", "Inbox", "inbox", ""},
		{"folder-sent", "Sent Items", "sentitems", ""},
		{"folder-drafts", "Drafts", "drafts", ""},
		{"folder-archive", "Archive", "archive", ""},
		{"folder-deleted", "Deleted Items", "deleteditems", ""},
		{"folder-junk", "Junk Email", "junkemail", ""},
	}
}

// SeedMail creates (or replaces) the mailbox key ("me" or an address) with
// the default folders plus extra, holding copies of msgs.
func (g *Graph) SeedMail(key string, extra []Folder, msgs []Message) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.mail == nil {
		g.mail = map[string]*mailbox{}
	}
	mb := &mailbox{folders: append(DefaultFolders(), extra...)}
	for i := range msgs {
		m := msgs[i]
		if m.Folder == "" {
			m.Folder = "folder-inbox"
		}
		mb.messages = append(mb.messages, &m)
	}
	g.mail[strings.ToLower(key)] = mb
}

// SetGroupAddress makes /users/<addr>/ answer like a Microsoft 365 group.
func (g *Graph) SetGroupAddress(addr string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.groups == nil {
		g.groups = map[string]bool{}
	}
	g.groups[strings.ToLower(addr)] = true
}

// Message returns a copy of a message in mailbox key.
func (g *Graph) Message(key, id string) (Message, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mb := g.mail[strings.ToLower(key)]; mb != nil {
		if m := mb.find(id); m != nil {
			return copyMessage(m), true
		}
	}
	return Message{}, false
}

// Messages returns copies of every message in mailbox key.
func (g *Graph) Messages(key string) []Message {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Message
	if mb := g.mail[strings.ToLower(key)]; mb != nil {
		for _, m := range mb.messages {
			out = append(out, copyMessage(m))
		}
	}
	return out
}

// Uploads returns copies of every upload session so far.
func (g *Graph) Uploads() []Upload {
	g.mu.Lock()
	defer g.mu.Unlock()
	var out []Upload
	for _, id := range g.uploadOrder {
		u := *g.uploads[id]
		u.Chunks = append([]Chunk(nil), u.Chunks...)
		out = append(out, u)
	}
	return out
}

func copyMessage(m *Message) Message {
	c := *m
	c.Attachments = nil
	for _, a := range m.Attachments {
		ac := *a
		ac.Content = append([]byte(nil), a.Content...)
		c.Attachments = append(c.Attachments, &ac)
	}
	c.To = append([]string(nil), m.To...)
	c.Cc = append([]string(nil), m.Cc...)
	c.Bcc = append([]string(nil), m.Bcc...)
	return c
}

// RestIDPrefix marks the ids $search answers with: real Graph ignores
// Prefer IdType="ImmutableId" there and returns REST ids (measured), which
// change when a message moves. The fake accepts both forms everywhere.
const RestIDPrefix = "AAMk-"

func (mb *mailbox) find(id string) *Message {
	id = strings.TrimPrefix(id, RestIDPrefix)
	for _, m := range mb.messages {
		if m.ID == id {
			return m
		}
	}
	return nil
}

func (mb *mailbox) folder(ref string) (Folder, bool) {
	if i := mb.folderIndex(ref); i >= 0 {
		return mb.folders[i], true
	}
	return Folder{}, false
}

func (mb *mailbox) folderIndex(ref string) int {
	for i, f := range mb.folders {
		if f.ID == ref || (f.WellKnown != "" && strings.EqualFold(f.WellKnown, ref)) {
			return i
		}
	}
	return -1
}

// folderJSON is a mailFolder with its counts.
func (mb *mailbox) folderJSON(f Folder) map[string]any {
	children, total, unread := 0, 0, 0
	for _, c := range mb.folders {
		if c.Parent == f.ID {
			children++
		}
	}
	for _, m := range mb.messages {
		if m.Folder == f.ID {
			total++
			if !m.IsRead {
				unread++
			}
		}
	}
	return map[string]any{"id": f.ID, "displayName": f.Name, "parentFolderId": f.Parent,
		"childFolderCount": children, "totalItemCount": total, "unreadItemCount": unread}
}

// children lists the folders below parent ("" for the top level).
func (mb *mailbox) children(parent string) []map[string]any {
	vals := []map[string]any{}
	for _, f := range mb.folders {
		if f.Parent == parent {
			vals = append(vals, mb.folderJSON(f))
		}
	}
	return vals
}

// serveFolder answers the folder routes below /mailFolders.
func (g *Graph) serveFolder(w http.ResponseWriter, r *http.Request, mb *mailbox, segs []string, body []byte) bool {
	create := func(parent string) {
		var in struct {
			DisplayName string `json:"displayName"`
		}
		if json.Unmarshal(body, &in) != nil || in.DisplayName == "" {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		for _, f := range mb.folders {
			if f.Parent == parent && strings.EqualFold(f.Name, in.DisplayName) {
				graphError(w, 409, "ErrorFolderExists")
				return
			}
		}
		f := Folder{ID: g.nextID("folder"), Name: in.DisplayName, Parent: parent}
		mb.folders = append(mb.folders, f)
		writeJSON(w, 201, mb.folderJSON(f))
	}
	switch {
	case len(segs) == 0 && r.Method == "GET":
		writeJSON(w, 200, map[string]any{"value": mb.children("")})
	case len(segs) == 0 && r.Method == "POST":
		create("")
	case len(segs) >= 1:
		i := mb.folderIndex(segs[0])
		if i < 0 {
			graphError(w, 404, "ErrorItemNotFound")
			return true
		}
		f := mb.folders[i]
		if len(segs) >= 2 && segs[1] == "messageRules" {
			if f.WellKnown != "inbox" {
				graphError(w, 400, "ErrorInvalidRequest")
				return true
			}
			g.serveRules(w, r, mb, segs[2:], body)
			return true
		}
		switch {
		case len(segs) == 1 && r.Method == "GET":
			writeJSON(w, 200, mb.folderJSON(f))
		case len(segs) == 1 && r.Method == "PATCH":
			var in struct {
				DisplayName string `json:"displayName"`
			}
			if json.Unmarshal(body, &in) != nil || in.DisplayName == "" {
				graphError(w, 400, "ErrorInvalidRequest")
				return true
			}
			mb.folders[i].Name = in.DisplayName
			writeJSON(w, 200, mb.folderJSON(mb.folders[i]))
		case len(segs) == 1 && r.Method == "DELETE":
			mb.folders = append(mb.folders[:i], mb.folders[i+1:]...)
			w.WriteHeader(204)
		case len(segs) == 2 && segs[1] == "childFolders" && r.Method == "GET":
			writeJSON(w, 200, map[string]any{"value": mb.children(f.ID)})
		case len(segs) == 2 && segs[1] == "childFolders" && r.Method == "POST":
			create(f.ID)
		case len(segs) == 2 && segs[1] == "move" && r.Method == "POST":
			var in struct {
				DestinationID string `json:"destinationId"`
			}
			if json.Unmarshal(body, &in) != nil {
				graphError(w, 400, "ErrorInvalidRequest")
				return true
			}
			d, ok := mb.folder(in.DestinationID)
			if !ok {
				graphError(w, 400, "ErrorInvalidIdMalformed")
				return true
			}
			for _, c := range mb.folders {
				if c.Parent == d.ID && strings.EqualFold(c.Name, f.Name) {
					graphError(w, 409, "ErrorFolderExists")
					return true
				}
			}
			mb.folders[i].Parent = d.ID
			writeJSON(w, 201, mb.folderJSON(mb.folders[i]))
		default:
			return false
		}
	default:
		return false
	}
	return true
}

var convFilterRe = regexp.MustCompile(`conversationId eq '((?:[^']|'')*)'`)

var fromFilterRe = regexp.MustCompile(`from/emailAddress/address eq '((?:[^']|'')*)'`)

// AddMessages adds messages to mailbox key (folder inbox when unset).
func (g *Graph) AddMessages(key string, msgs ...Message) {
	g.mu.Lock()
	defer g.mu.Unlock()
	mb := g.mail[strings.ToLower(key)]
	for i := range msgs {
		m := msgs[i]
		if m.Folder == "" {
			m.Folder = "folder-inbox"
		}
		mb.messages = append(mb.messages, &m)
	}
}

// RemoveMessage drops a message, as if it was deleted elsewhere.
func (g *Graph) RemoveMessage(key, id string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	mb := g.mail[strings.ToLower(key)]
	for i, m := range mb.messages {
		if m.ID == id {
			mb.messages = append(mb.messages[:i], mb.messages[i+1:]...)
			return
		}
	}
}

// SetCategories sets the master categories of mailbox key.
func (g *Graph) SetCategories(key string, cs ...Category) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.mail[strings.ToLower(key)].categories = cs
}

// Categories returns the master categories of mailbox key.
func (g *Graph) Categories(key string) []Category {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Category(nil), g.mail[strings.ToLower(key)].categories...)
}

// Folders returns copies of the folders of mailbox key.
func (g *Graph) Folders(key string) []Folder {
	g.mu.Lock()
	defer g.mu.Unlock()
	if mb := g.mail[strings.ToLower(key)]; mb != nil {
		return append([]Folder(nil), mb.folders...)
	}
	return nil
}

// AddFolders adds folders to mailbox key.
func (g *Graph) AddFolders(key string, fs ...Folder) {
	g.mu.Lock()
	defer g.mu.Unlock()
	mb := g.mail[strings.ToLower(key)]
	mb.folders = append(mb.folders, fs...)
}

func graphError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": "invented error"}})
}

func recipients(addrs []string) []map[string]any {
	out := []map[string]any{}
	for _, a := range addrs {
		name, addr := splitAddr(a)
		out = append(out, map[string]any{"emailAddress": map[string]string{"name": name, "address": addr}})
	}
	return out
}

// splitAddr reads "Name <addr>" or "addr".
func splitAddr(s string) (name, addr string) {
	if i := strings.LastIndex(s, "<"); i >= 0 && strings.HasSuffix(s, ">") {
		return strings.TrimSpace(s[:i]), s[i+1 : len(s)-1]
	}
	return s, s
}

func hasRealAttachments(m *Message) bool {
	for _, a := range m.Attachments {
		if !a.Inline {
			return true
		}
	}
	return false
}

func messageJSON(m *Message, withBody bool) map[string]any {
	flag := "notFlagged"
	if m.Flagged {
		flag = "flagged"
	}
	v := map[string]any{
		"id": m.ID, "subject": m.Subject,
		"toRecipients": recipients(m.To), "ccRecipients": recipients(m.Cc),
		"receivedDateTime": m.Received.UTC().Format(time.RFC3339),
		"isRead":           m.IsRead, "flag": map[string]string{"flagStatus": flag},
		"hasAttachments": hasRealAttachments(m), "conversationId": m.ConversationID,
		"internetMessageId": "<" + m.ID + "@example.com>",
		"isDraft":           m.IsDraft,
		"parentFolderId":    m.Folder,
		"categories":        append([]string{}, m.Categories...),
	}
	if m.From != "" {
		v["from"] = map[string]any{"emailAddress": map[string]string{"name": m.FromName, "address": m.From}}
	}
	if withBody {
		bt := m.BodyType
		if bt == "" {
			bt = "text"
		}
		v["body"] = map[string]string{"contentType": bt, "content": m.Body}
		v["uniqueBody"] = map[string]string{"contentType": bt, "content": m.UniqueBody}
	}
	return v
}

func attachmentJSON(a *Attachment) map[string]any {
	kind := map[string]string{"file": "fileAttachment", "item": "itemAttachment", "reference": "referenceAttachment"}[a.Kind]
	v := map[string]any{
		"@odata.type": "#microsoft.graph." + kind,
		"id":          a.ID, "name": a.Name, "contentType": a.ContentType, "size": a.Size, "isInline": a.Inline,
	}
	if a.Kind == "reference" {
		v["sourceUrl"] = a.SourceURL
	}
	return v
}

func (g *Graph) nextID(prefix string) string {
	g.seq++
	return fmt.Sprintf("%s-%04d", prefix, g.seq)
}

// serveMail answers the mail routes. It reports false when the request is
// not a mail route of a seeded mailbox, so the default routes answer. The
// caller holds g.mu.
func (g *Graph) serveMail(w http.ResponseWriter, r *http.Request, body []byte) bool {
	path := r.URL.Path
	if strings.HasPrefix(path, "/upload/") {
		g.serveUpload(w, r, strings.TrimPrefix(path, "/upload/"), body)
		return true
	}
	rest, ok := strings.CutPrefix(path, "/v1.0/")
	if !ok {
		return false
	}
	segs := strings.Split(rest, "/")
	var key string
	switch {
	case segs[0] == "me":
		key, segs = "me", segs[1:]
	case segs[0] == "users" && len(segs) >= 2:
		key, segs = strings.ToLower(segs[1]), segs[2:]
		if g.groups[key] {
			graphError(w, 403, "ErrorGroupIsUsedInNonGroupURI")
			return true
		}
	default:
		return false
	}
	mb := g.mail[key]
	if mb == nil || len(segs) == 0 {
		return false
	}
	q := r.URL.Query()
	switch {
	case len(segs) == 3 && segs[0] == "mailFolders" && segs[2] == "messages" && r.Method == "GET":
		f, ok := mb.folder(segs[1])
		if !ok {
			graphError(w, 404, "ErrorInvalidIdMalformed")
			return true
		}
		g.listMessages(w, mb, f.ID, q)
	case segs[0] == "mailFolders" && !(len(segs) == 3 && segs[2] == "messages"):
		return g.serveFolder(w, r, mb, segs[1:], body)
	case len(segs) == 1 && segs[0] == "translateExchangeIds" && r.Method == "POST":
		var in struct {
			InputIDs     []string `json:"inputIds"`
			SourceIDType string   `json:"sourceIdType"`
			TargetIDType string   `json:"targetIdType"`
		}
		if json.Unmarshal(body, &in) != nil || in.SourceIDType != "restId" || in.TargetIDType != "restImmutableEntryId" || len(in.InputIDs) > 1000 {
			graphError(w, 400, "ErrorInvalidRequest")
			return true
		}
		vals := []map[string]any{}
		for _, id := range in.InputIDs {
			vals = append(vals, map[string]any{"sourceId": id, "targetId": strings.TrimPrefix(id, RestIDPrefix)})
		}
		writeJSON(w, 200, map[string]any{"value": vals})
	case len(segs) == 2 && segs[0] == "outlook" && segs[1] == "masterCategories" && r.Method == "GET":
		vals := []map[string]any{}
		for _, c := range mb.categories {
			vals = append(vals, map[string]any{"id": "cat-" + c.Name, "displayName": c.Name, "color": c.Color})
		}
		writeJSON(w, 200, map[string]any{"value": vals})
	case len(segs) == 2 && segs[0] == "outlook" && segs[1] == "masterCategories" && r.Method == "POST":
		var in struct {
			DisplayName string `json:"displayName"`
			Color       string `json:"color"`
		}
		if json.Unmarshal(body, &in) != nil || in.DisplayName == "" {
			graphError(w, 400, "ErrorInvalidRequest")
			return true
		}
		for _, c := range mb.categories {
			if strings.EqualFold(c.Name, in.DisplayName) {
				graphError(w, 409, "ErrorDuplicateCategory")
				return true
			}
		}
		if in.Color == "" {
			in.Color = "none"
		}
		mb.categories = append(mb.categories, Category{in.DisplayName, in.Color})
		writeJSON(w, 201, map[string]any{"id": "cat-" + in.DisplayName, "displayName": in.DisplayName, "color": in.Color})
	case len(segs) == 1 && segs[0] == "messages" && r.Method == "GET":
		g.listMessages(w, mb, "", q)
	case len(segs) == 1 && segs[0] == "messages" && r.Method == "POST":
		m := &Message{ID: g.nextID("draft"), Folder: "folder-drafts", IsDraft: true, IsRead: true,
			Received: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}
		m.ConversationID = "conv-" + m.ID
		if !applyDraft(m, body) {
			graphError(w, 400, "ErrorInvalidRequest")
			return true
		}
		mb.messages = append(mb.messages, m)
		writeJSON(w, 201, messageJSON(m, true))
	case len(segs) >= 2 && segs[0] == "messages":
		m := mb.find(segs[1])
		if m == nil {
			graphError(w, 404, "ErrorItemNotFound")
			return true
		}
		g.serveMessage(w, r, mb, m, segs[2:], body)
	default:
		return false
	}
	return true
}

type recipientJSON struct {
	EmailAddress struct {
		Name    string `json:"name"`
		Address string `json:"address"`
	} `json:"emailAddress"`
}

func fromRecipients(rs []recipientJSON) []string {
	var out []string
	for _, r := range rs {
		if r.EmailAddress.Name != "" && r.EmailAddress.Name != r.EmailAddress.Address {
			out = append(out, r.EmailAddress.Name+" <"+r.EmailAddress.Address+">")
		} else {
			out = append(out, r.EmailAddress.Address)
		}
	}
	return out
}

func applyDraft(m *Message, body []byte) bool {
	var in struct {
		Subject *string `json:"subject"`
		Body    *struct {
			ContentType string `json:"contentType"`
			Content     string `json:"content"`
		} `json:"body"`
		To  []recipientJSON `json:"toRecipients"`
		Cc  []recipientJSON `json:"ccRecipients"`
		Bcc []recipientJSON `json:"bccRecipients"`
	}
	if json.Unmarshal(body, &in) != nil {
		return false
	}
	if in.Subject != nil {
		m.Subject = *in.Subject
	}
	if in.Body != nil {
		m.Body, m.UniqueBody, m.BodyType = in.Body.Content, in.Body.Content, strings.ToLower(in.Body.ContentType)
	}
	if in.To != nil {
		m.To = fromRecipients(in.To)
	}
	if in.Cc != nil {
		m.Cc = fromRecipients(in.Cc)
	}
	if in.Bcc != nil {
		m.Bcc = fromRecipients(in.Bcc)
	}
	return true
}

func (g *Graph) listMessages(w http.ResponseWriter, mb *mailbox, folderID string, q url.Values) {
	search := q.Get("$search")
	filter := q.Get("$filter")
	orderby := q.Get("$orderby")
	if search != "" && (orderby != "" || filter != "") {
		graphError(w, 400, "ErrorInvalidUrlQuery")
		return
	}
	// Real Graph refuses a $filter whose first property is not the
	// $orderby property ("InefficientFilter").
	if filter != "" && orderby != "" && !strings.HasPrefix(filter, strings.Fields(orderby)[0]) {
		graphError(w, 400, "InefficientFilter")
		return
	}
	var since time.Time
	if i := strings.Index(filter, "receivedDateTime ge "); i >= 0 {
		f := strings.Fields(filter[i+len("receivedDateTime ge "):])
		t, err := time.Parse(time.RFC3339, f[0])
		if err != nil {
			graphError(w, 400, "ErrorInvalidUrlQuery")
			return
		}
		since = t
	}
	// Like real Graph for messages, the fake has no endswith, contains or
	// lambda operators in $filter.
	for _, fn := range []string{"endswith(", "contains(", "startswith(", "/any(", "not("} {
		if strings.Contains(filter, fn) {
			graphError(w, 400, "ErrorInvalidUrlQueryFilter")
			return
		}
	}
	var before time.Time
	if i := strings.Index(filter, "receivedDateTime lt "); i >= 0 {
		f := strings.Fields(filter[i+len("receivedDateTime lt "):])
		t, err := time.Parse(time.RFC3339, f[0])
		if err != nil {
			graphError(w, 400, "ErrorInvalidUrlQuery")
			return
		}
		before = t
	}
	conv, convSet := "", false
	if m := convFilterRe.FindStringSubmatch(filter); m != nil {
		conv, convSet = strings.ReplaceAll(m[1], "''", "'"), true
	}
	froms := map[string]bool{}
	for _, m := range fromFilterRe.FindAllStringSubmatch(filter, -1) {
		froms[strings.ToLower(strings.ReplaceAll(m[1], "''", "'"))] = true
	}
	unread := strings.Contains(filter, "isRead eq false")
	readOnly := strings.Contains(filter, "isRead eq true")
	words := strings.ToLower(strings.Trim(search, `"`))
	var hits []*Message
	for _, m := range mb.messages {
		if folderID != "" && m.Folder != folderID {
			continue
		}
		if unread && m.IsRead {
			continue
		}
		if readOnly && !m.IsRead {
			continue
		}
		if !since.IsZero() && m.Received.Before(since) {
			continue
		}
		if !before.IsZero() && !m.Received.Before(before) {
			continue
		}
		if len(froms) > 0 && !froms[strings.ToLower(m.From)] {
			continue
		}
		if convSet && m.ConversationID != conv {
			continue
		}
		if words != "" && !strings.Contains(strings.ToLower(m.Subject+" "+m.Body), words) {
			continue
		}
		hits = append(hits, m)
	}
	// Search answers by relevance; the fake answers oldest first, so the
	// CLI has to sort.
	sort.SliceStable(hits, func(i, j int) bool {
		if search != "" {
			return hits[i].Received.Before(hits[j].Received)
		}
		return hits[i].Received.After(hits[j].Received)
	})
	top := 10
	if v := q.Get("$top"); v != "" {
		top, _ = strconv.Atoi(v)
	}
	skip, _ := strconv.Atoi(q.Get("$skip"))
	if skip > len(hits) {
		skip = len(hits)
	}
	hits = hits[skip:]
	out := map[string]any{}
	if len(hits) > top {
		hits = hits[:top]
		next := url.Values{}
		for k, v := range q {
			next[k] = v
		}
		next.Set("$skip", strconv.Itoa(skip+top))
		out["@odata.nextLink"] = "https://graph.example.com/next?" + next.Encode()
	}
	vals := []map[string]any{}
	for _, m := range hits {
		v := messageJSON(m, false)
		if search != "" {
			v["id"] = RestIDPrefix + m.ID
		}
		vals = append(vals, v)
	}
	out["value"] = vals
	writeJSON(w, 200, out)
}

func (g *Graph) serveMessage(w http.ResponseWriter, r *http.Request, mb *mailbox, m *Message, segs []string, body []byte) {
	switch {
	case len(segs) == 0 && r.Method == "GET":
		writeJSON(w, 200, messageJSON(m, strings.Contains(r.URL.Query().Get("$select"), "body")))
	case len(segs) == 0 && r.Method == "PATCH":
		var in struct {
			IsRead *bool `json:"isRead"`
			Flag   *struct {
				FlagStatus string `json:"flagStatus"`
			} `json:"flag"`
			Categories *[]string `json:"categories"`
		}
		if json.Unmarshal(body, &in) != nil {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		if in.Categories != nil {
			m.Categories = append([]string{}, (*in.Categories)...)
		}
		if in.IsRead != nil {
			m.IsRead = *in.IsRead
		}
		if in.Flag != nil {
			m.Flagged = in.Flag.FlagStatus == "flagged"
		}
		applyDraft(m, body)
		writeJSON(w, 200, messageJSON(m, false))
	case len(segs) == 1 && segs[0] != "attachments" && r.Method == "POST":
		g.messageAction(w, mb, m, segs[0], body)
	case len(segs) == 1 && segs[0] == "attachments" && r.Method == "GET":
		vals := []map[string]any{}
		for _, a := range m.Attachments {
			vals = append(vals, attachmentJSON(a))
		}
		writeJSON(w, 200, map[string]any{"value": vals})
	case len(segs) == 1 && segs[0] == "attachments" && r.Method == "POST":
		var in struct {
			Type         string `json:"@odata.type"`
			Name         string `json:"name"`
			ContentType  string `json:"contentType"`
			ContentBytes string `json:"contentBytes"`
		}
		if json.Unmarshal(body, &in) != nil || in.Type != "#microsoft.graph.fileAttachment" {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		raw, err := base64.StdEncoding.DecodeString(in.ContentBytes)
		if err != nil {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		a := &Attachment{ID: g.nextID("att"), Name: in.Name, ContentType: in.ContentType, Kind: "file", Content: raw, Size: len(raw) + 200}
		m.Attachments = append(m.Attachments, a)
		writeJSON(w, 201, attachmentJSON(a))
	case len(segs) == 2 && segs[0] == "attachments" && segs[1] == "createUploadSession" && r.Method == "POST":
		var in struct {
			Item struct {
				AttachmentType string `json:"attachmentType"`
				Name           string `json:"name"`
				Size           int    `json:"size"`
			} `json:"AttachmentItem"`
		}
		if json.Unmarshal(body, &in) != nil || in.Item.AttachmentType != "file" || in.Item.Size <= 0 {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		sid := g.nextID("session")
		if g.uploads == nil {
			g.uploads, g.uploadBox = map[string]*Upload{}, map[string]*mailbox{}
		}
		g.uploads[sid] = &Upload{MessageID: m.ID, Name: in.Item.Name, Size: in.Item.Size}
		g.uploadOrder = append(g.uploadOrder, sid)
		g.uploadBox[sid] = mb
		writeJSON(w, 201, map[string]any{
			"uploadUrl":          g.Server.URL + "/upload/" + sid + "?authtoken=invented",
			"expirationDateTime": "2026-12-01T00:00:00Z",
			"nextExpectedRanges": []string{"0-"},
		})
	case len(segs) >= 2 && segs[0] == "attachments" && r.Method == "GET":
		var a *Attachment
		for _, x := range m.Attachments {
			if x.ID == segs[1] {
				a = x
			}
		}
		if a == nil {
			graphError(w, 404, "ErrorItemNotFound")
			return
		}
		if len(segs) == 3 && segs[2] == "$value" {
			if a.Kind == "reference" {
				graphError(w, 400, "ErrorInvalidRequest")
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			w.WriteHeader(200)
			w.Write(a.Content)
			return
		}
		writeJSON(w, 200, attachmentJSON(a))
	case len(segs) == 2 && segs[0] == "attachments" && r.Method == "DELETE":
		for i, x := range m.Attachments {
			if x.ID == segs[1] {
				m.Attachments = append(m.Attachments[:i], m.Attachments[i+1:]...)
				w.WriteHeader(204)
				return
			}
		}
		graphError(w, 404, "ErrorItemNotFound")
	default:
		graphError(w, 400, "ErrorInvalidRequest")
	}
}

func (g *Graph) messageAction(w http.ResponseWriter, mb *mailbox, m *Message, action string, body []byte) {
	switch action {
	case "createReply", "createReplyAll", "createForward":
		var in struct {
			Comment string          `json:"comment"`
			To      []recipientJSON `json:"toRecipients"`
		}
		if len(body) > 0 && json.Unmarshal(body, &in) != nil {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		d := &Message{ID: g.nextID("draft"), Folder: "folder-drafts", IsDraft: true, IsRead: true,
			ConversationID: m.ConversationID, Comment: in.Comment, Received: m.Received}
		quoted := "\n\nFrom: " + m.From + "\nSubject: " + m.Subject + "\n\n" + m.Body
		d.Body, d.UniqueBody = in.Comment+quoted, in.Comment
		switch action {
		case "createReply":
			d.Subject, d.To = "RE: "+m.Subject, []string{m.From}
		case "createReplyAll":
			d.Subject, d.To, d.Cc = "RE: "+m.Subject, append([]string{m.From}, m.To...), m.Cc
		default:
			d.Subject, d.To = "FW: "+m.Subject, fromRecipients(in.To)
			for _, a := range m.Attachments {
				ac := *a
				d.Attachments = append(d.Attachments, &ac)
			}
		}
		mb.messages = append(mb.messages, d)
		writeJSON(w, 201, messageJSON(d, true))
	case "send":
		if !m.IsDraft {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		m.IsDraft, m.Folder = false, "folder-sent"
		w.WriteHeader(202)
	case "move":
		var in struct {
			DestinationID string `json:"destinationId"`
		}
		if json.Unmarshal(body, &in) != nil {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		f, ok := mb.folder(in.DestinationID)
		if !ok {
			graphError(w, 400, "ErrorInvalidIdMalformed")
			return
		}
		m.Folder = f.ID
		writeJSON(w, 201, messageJSON(m, false))
	default:
		graphError(w, 400, "ErrorInvalidRequest")
	}
}

func (g *Graph) serveUpload(w http.ResponseWriter, r *http.Request, rest string, body []byte) {
	sid, _, _ := strings.Cut(rest, "?")
	u := g.uploads[sid]
	if u == nil || r.Method != "PUT" || r.URL.Query().Get("authtoken") != "invented" {
		graphError(w, 404, "ErrorItemNotFound")
		return
	}
	u.Chunks = append(u.Chunks, Chunk{Length: len(body), ContentRange: r.Header.Get("Content-Range"),
		Authorization: r.Header.Get("Authorization")})
	if g.uploadBuf == nil {
		g.uploadBuf = map[string][]byte{}
	}
	g.uploadBuf[sid] = append(g.uploadBuf[sid], body...)
	got := len(g.uploadBuf[sid])
	if got < u.Size {
		writeJSON(w, 200, map[string]any{"nextExpectedRanges": []string{strconv.Itoa(got) + "-"}})
		return
	}
	u.Done = true
	if m := g.uploadBox[sid].find(u.MessageID); m != nil {
		m.Attachments = append(m.Attachments, &Attachment{ID: g.nextID("att"), Name: u.Name, Kind: "file",
			ContentType: "application/octet-stream", Content: g.uploadBuf[sid], Size: got})
	}
	w.WriteHeader(201)
}

// Sample message ids of SeedSample.
const (
	MsgReply   = "msg-reply"
	MsgForward = "msg-forward"
	MsgLong    = "msg-long"
	MsgSent    = "msg-sent"
	MsgProject = "msg-project"
	MsgOffice  = "msg-office"
)

// SeedSample fills "me" with a small invented inbox: a reply, a forward with
// every kind of attachment (one with a hostile name), a long newsletter, a
// sent message and a message in a custom folder; two folders share the name
// "Clients". The shared mailbox office@example.com holds one message.
func (g *Graph) SeedSample() {
	day := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, time.UTC) }
	long := strings.Repeat("Newsletter text line with some words.\n", 140) // ~5,300 characters
	g.SeedMail("me", []Folder{
		{"folder-projects", "Projects", "", ""}, {"folder-c1", "Clients", "", ""}, {"folder-c2", "clients", "", ""},
	}, []Message{
		{ID: MsgReply, Subject: "RE: Offer", FromName: "Anna Example", From: "anna@example.com",
			To: []string{"someone@example.com"}, Received: day(30, 9), ConversationID: "conv-1",
			Body:       "Thanks, works for me.\n\nFrom: Someone <someone@example.com>\nSubject: Offer\n\nOld quoted text.",
			UniqueBody: "Thanks, works for me."},
		{ID: MsgForward, Subject: "[EXTERNAL] WG: Offerte", FromName: "Ben Example", From: "ben@example.com",
			To: []string{"someone@example.com"}, Received: day(29, 15), IsRead: true, ConversationID: "conv-2",
			Body: "See below.\n\n---------- Forwarded message ---------\nFrom: Carla <carla@example.com>\n\nThe offer is CHF 1'250.\u200b\n" +
				"Details<https://eur01.safelinks.protection.outlook.com/?url=https%3A%2F%2Fexample.com%2Foffer%3Futm_source%3Dmail%26id%3D7&data=1>\n[cid:image001.png@01DA0000.00000000]",
			UniqueBody: "See below.",
			Attachments: []*Attachment{
				{ID: "att-file", Name: "offer.pdf", ContentType: "application/pdf", Kind: "file", Content: []byte("%PDF-invented"), Size: 9000},
				{ID: "att-item", Name: "note", ContentType: "message/rfc822", Kind: "item", Content: []byte("MIME-Version: 1.0\r\nSubject: note\r\n\r\ninvented\r\n"), Size: 2000},
				{ID: "att-ref", Name: "plan.docx", Kind: "reference", SourceURL: "https://example.com/plan.docx", Size: 100},
				{ID: "att-evil", Name: "../../evil.txt", ContentType: "text/plain", Kind: "file", Content: []byte("evil"), Size: 300},
				{ID: "att-inline", Name: "image001.png", ContentType: "image/png", Kind: "file", Content: []byte("png"), Inline: true, Size: 400},
			}},
		{ID: MsgLong, Subject: "Newsletter", From: "news@example.com", To: []string{"someone@example.com"},
			Received: day(28, 8), ConversationID: "conv-3", Body: long, UniqueBody: long},
		{ID: MsgSent, Folder: "folder-sent", Subject: "Offer", From: "someone@example.com",
			To: []string{"Anna Example <anna@example.com>"}, Received: day(27, 10), IsRead: true, ConversationID: "conv-1",
			Body: "Here is the offer.", UniqueBody: "Here is the offer."},
		{ID: MsgProject, Folder: "folder-projects", Subject: "Project plan", From: "carla@example.com",
			To: []string{"someone@example.com"}, Received: day(26, 10), ConversationID: "conv-4", Body: "Plan.", UniqueBody: "Plan."},
	})
	g.SeedMail("office@example.com", nil, []Message{
		{ID: MsgOffice, Subject: "Office question", From: "dora@example.com", To: []string{"office@example.com"},
			Received: day(30, 11), ConversationID: "conv-5", Body: "Is the office open?", UniqueBody: "Is the office open?"},
	})
}

// serveRules answers /mailFolders/inbox/messageRules[/{id}].
func (g *Graph) serveRules(w http.ResponseWriter, r *http.Request, mb *mailbox, segs []string, body []byte) {
	find := func(id string) int {
		for i, x := range mb.rules {
			if x["id"] == id {
				return i
			}
		}
		return -1
	}
	check := func(rule map[string]any) bool {
		acts, _ := rule["actions"].(map[string]any)
		for _, k := range []string{"moveToFolder", "copyToFolder"} {
			if v, ok := acts[k].(string); ok {
				if _, found := mb.folder(v); !found {
					graphError(w, 400, "ErrorInvalidParameter")
					return false
				}
			}
		}
		return true
	}
	switch {
	case len(segs) == 0 && r.Method == "GET":
		vals := []map[string]any{}
		vals = append(vals, mb.rules...)
		writeJSON(w, 200, map[string]any{"value": vals})
	case len(segs) == 0 && r.Method == "POST":
		var rule map[string]any
		if json.Unmarshal(body, &rule) != nil {
			graphError(w, 400, "ErrorInvalidRequest")
			return
		}
		if acts, ok := rule["actions"].(map[string]any); !ok || len(acts) == 0 {
			graphError(w, 400, "ErrorInvalidParameter")
			return
		}
		if !check(rule) {
			return
		}
		rule["id"] = g.nextID("rule")
		if _, ok := rule["sequence"]; !ok {
			rule["sequence"] = float64(len(mb.rules) + 1)
		}
		if _, ok := rule["isEnabled"]; !ok {
			rule["isEnabled"] = true
		}
		rule["isReadOnly"], rule["hasError"] = false, false
		mb.rules = append(mb.rules, rule)
		writeJSON(w, 201, rule)
	case len(segs) == 1:
		i := find(segs[0])
		if i < 0 {
			graphError(w, 404, "ErrorItemNotFound")
			return
		}
		switch r.Method {
		case "GET":
			writeJSON(w, 200, mb.rules[i])
		case "PATCH":
			var patch map[string]any
			if json.Unmarshal(body, &patch) != nil {
				graphError(w, 400, "ErrorInvalidRequest")
				return
			}
			next := map[string]any{}
			for k, v := range mb.rules[i] {
				next[k] = v
			}
			for k, v := range patch {
				next[k] = v
			}
			if !check(next) {
				return
			}
			mb.rules[i] = next
			writeJSON(w, 200, next)
		case "DELETE":
			mb.rules = append(mb.rules[:i], mb.rules[i+1:]...)
			w.WriteHeader(204)
		default:
			graphError(w, 405, "ErrorInvalidRequest")
		}
	default:
		graphError(w, 400, "ErrorInvalidRequest")
	}
}

// Rules returns copies of the inbox rules of mailbox key.
func (g *Graph) Rules(key string) []map[string]any {
	g.mu.Lock()
	defer g.mu.Unlock()
	raw, _ := json.Marshal(g.mail[strings.ToLower(key)].rules)
	var out []map[string]any
	json.Unmarshal(raw, &out)
	return out
}
