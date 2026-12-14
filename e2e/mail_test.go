package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

// mailEnv is a signed-in local account "work" against a fake Graph holding
// the sample mailbox. cfg are `config set` pairs applied before the sign-in,
// so the granted scopes match the configuration.
func mailEnv(t *testing.T, cfg ...string) (*env, *testfake.Graph, *testfake.IdP) {
	t.Helper()
	idp := testfake.NewIdP(3600)
	t.Cleanup(idp.Close)
	g := testfake.NewGraph()
	t.Cleanup(g.Close)
	g.SeedSample()
	e := loginEnv(t, idp, g)
	for i := 0; i+1 < len(cfg); i += 2 {
		expectOK(t, e.run("config", "set", cfg[i], cfg[i+1]))
	}
	expectOK(t, e.run("auth", "login", "--device-code"))
	return e, g, idp
}

// since returns the requests after the first n.
func since(g *testfake.Graph, n int) []testfake.Request { return g.Requests()[n:] }

func lastReq(t *testing.T, g *testfake.Graph) testfake.Request {
	t.Helper()
	reqs := g.Requests()
	if len(reqs) == 0 {
		t.Fatal("no requests")
	}
	return reqs[len(reqs)-1]
}

func query(t *testing.T, r testfake.Request) url.Values {
	t.Helper()
	q, err := url.ParseQuery(r.RawQuery)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestMailTriage(t *testing.T) {
	e, g, _ := mailEnv(t)

	r := e.run("mail", "list")
	expectOK(t, r)
	lines := strings.Split(r.stdout, "\n")
	if lines[0] != "work · inbox" {
		t.Fatalf("header %q", lines[0])
	}
	if !strings.Contains(lines[1], "work/1 · Mon 30.11.") || !strings.Contains(lines[1], " 10:00 · unread · Anna Example <anna@example.com> · RE: Offer") {
		t.Fatalf("line 1 %q", lines[1])
	}
	if !strings.Contains(lines[2], "work/2 · Sun 29.11.") || strings.Contains(lines[2], "unread") || !strings.Contains(lines[2], "attachments") {
		t.Fatalf("line 2 %q", lines[2])
	}
	if !strings.Contains(r.stdout, "m365 mail read <ref>") {
		t.Fatalf("hint missing: %q", r.stdout)
	}
	req := lastReq(t, g)
	q := query(t, req)
	if req.Path != "/v1.0/me/mailFolders/inbox/messages" || q.Get("$top") != "20" || q.Get("$orderby") != "receivedDateTime desc" ||
		!strings.HasPrefix(q.Get("$select"), "id,subject,from,toRecipients") || strings.Contains(q.Get("$select"), "body") || q.Has("$filter") {
		t.Fatalf("request %s ? %s", req.Path, req.RawQuery)
	}
	if !strings.HasPrefix(req.Authorization, "Bearer ") {
		t.Fatal("local mode sends the token")
	}

	// --json: stable fields, same refs as before.
	out := jsonOut(t, e.run("mail", "list", "--json"))
	msgs := out["messages"].([]any)
	if len(msgs) != 3 || out["folder"] != "inbox" || out["more"] != false {
		t.Fatalf("%v", out)
	}
	m := msgs[0].(map[string]any)
	for k, want := range map[string]any{
		"ref": "work/1", "id": testfake.MsgReply, "from": "Anna Example <anna@example.com>", "subject": "RE: Offer",
		"is_read": false, "flagged": false, "has_attachments": false, "conversation_id": "conv-1",
		"received": "2026-11-30T10:00:00+01:00", "account": "work",
	} {
		if m[k] != want {
			t.Errorf("%s = %v, want %v", k, m[k], want)
		}
	}
	if to := m["to"].([]any); len(to) != 1 || to[0] != "someone@example.com" {
		t.Errorf("to %v", m["to"])
	}
	if msgs[1].(map[string]any)["ref"] != "work/2" || msgs[1].(map[string]any)["has_attachments"] != true {
		t.Fatalf("%v", msgs[1])
	}

	// --unread: the ordered property comes first in the filter.
	out = jsonOut(t, e.run("mail", "list", "--unread", "--json"))
	if n := len(out["messages"].([]any)); n != 2 {
		t.Fatalf("unread: %d", n)
	}
	if f := query(t, lastReq(t, g)).Get("$filter"); f != "receivedDateTime ge 1900-01-01T00:00:00Z and isRead eq false" {
		t.Fatalf("filter %q", f)
	}
	// --since in the configured timezone (Europe/Zurich).
	out = jsonOut(t, e.run("mail", "list", "--since", "2026-11-29", "--json"))
	if n := len(out["messages"].([]any)); n != 2 {
		t.Fatalf("since: %d", n)
	}
	if f := query(t, lastReq(t, g)).Get("$filter"); f != "receivedDateTime ge 2026-11-28T23:00:00Z" {
		t.Fatalf("filter %q", f)
	}
	expectErr(t, e.run("mail", "list", "--since", "someday"), 2, "usage")

	// Sent shows recipients instead of the sender.
	r = e.run("mail", "list", "--folder", "sent")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "work/4") || !strings.Contains(r.stdout, "to Anna Example <anna@example.com> · Offer") {
		t.Fatalf("sent %q", r.stdout)
	}
	if lastReq(t, g).Path != "/v1.0/me/mailFolders/sentitems/messages" {
		t.Fatal(lastReq(t, g).Path)
	}
	// A display name is looked up among the top-level folders.
	r = e.run("mail", "list", "--folder", "projects")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Project plan") || lastReq(t, g).Path != "/v1.0/me/mailFolders/folder-projects/messages" {
		t.Fatalf("%q %s", r.stdout, lastReq(t, g).Path)
	}
	m = expectErr(t, e.run("mail", "list", "--folder", "Clients"), 2, "usage")
	if !strings.Contains(m["error"].(string), "2 folders") {
		t.Fatalf("%v", m["error"])
	}
	m = expectErr(t, e.run("mail", "list", "--folder", "Nowhere"), 2, "usage")
	// Folder names come from the mailbox: they stay out of error messages.
	if msg := m["error"].(string); strings.Contains(msg, "Projects") || !strings.Contains(msg, "inbox") {
		t.Fatalf("%v", msg)
	}

	// Refs are reused by read.
	r = e.run("mail", "read", "work/1")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Thanks, works for me.") || strings.Contains(r.stdout, "Old quoted text") {
		t.Fatalf("read %q", r.stdout)
	}
	if lastReq(t, g).Path != "/v1.0/me/messages/"+testfake.MsgReply {
		t.Fatal(lastReq(t, g).Path)
	}

	before := len(g.Requests())
	m = expectErr(t, e.run("mail", "list", "--top", "51"), 2, "usage")
	if !strings.Contains(m["error"].(string), "50") {
		t.Fatalf("%v", m["error"])
	}
	expectErr(t, e.run("mail", "read", "work/99"), 2, "usage")
	expectErr(t, e.run("mail", "read", "other/1"), 2, "usage")
	expectErr(t, e.run("mail"), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("usage errors must not send requests")
	}
	// Full ids work too.
	expectOK(t, e.run("mail", "read", testfake.MsgLong, "--max-chars", "10000"))
}

func TestMailSearch(t *testing.T) {
	e, g, _ := mailEnv(t)
	out := jsonOut(t, e.run("mail", "search", "offer", "--json"))
	msgs := out["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("%v", msgs)
	}
	// The fake answers oldest first; the CLI sorts newest first.
	if msgs[0].(map[string]any)["id"] != testfake.MsgReply || msgs[2].(map[string]any)["id"] != testfake.MsgSent {
		t.Fatalf("order %v", msgs)
	}
	// The last request translates the REST ids of the search; the one before
	// is the search.
	reqs := g.Requests()
	if last := reqs[len(reqs)-1]; last.Method != "POST" || last.Path != "/v1.0/me/translateExchangeIds" {
		t.Fatalf("%+v", last)
	}
	req := reqs[len(reqs)-2]
	q := query(t, req)
	if req.Path != "/v1.0/me/messages" || q.Get("$search") != `"offer"` || q.Has("$orderby") {
		t.Fatalf("%s ? %s", req.Path, req.RawQuery)
	}

	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Query().Has("$search") {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"code":"BadRequest","message":"invented"}}`))
			return true
		}
		return false
	})
	r := e.run("mail", "search", "secretword", "--verbose")
	if r.code != 1 || strings.Contains(r.stderr, "secretword") {
		t.Fatalf("the search words must not leak: %q", r.stderr)
	}
}

func TestMailRead(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))

	// A forward shows the full body, cleaned.
	r := e.run("mail", "read", "work/2")
	expectOK(t, r)
	for _, want := range []string{"See below.", "The offer is CHF 1'250.", "Details<https://example.com/offer?id=7>",
		"From: Ben Example <ben@example.com>", "Subject: [EXTERNAL] WG: Offerte", "1. offer.pdf", "2. note (attached message", "3. plan.docx (link)", "5. image001.png (", "inline"} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q in %q", want, r.stdout)
		}
	}
	for _, bad := range []string{"safelinks", "utm_", "\u200b", "[cid:"} {
		if strings.Contains(r.stdout, bad) {
			t.Errorf("not cleaned: %q", bad)
		}
	}
	reqs := g.Requests()
	read := reqs[len(reqs)-2]
	if !strings.Contains(read.Prefer, `outlook.body-content-type="text"`) || !strings.Contains(query(t, read).Get("$select"), "uniqueBody") {
		t.Fatalf("read request %+v", read)
	}
	if att := reqs[len(reqs)-1]; att.Path != "/v1.0/me/messages/"+testfake.MsgForward+"/attachments" {
		t.Fatalf("attachments request %s", att.Path)
	}

	out := jsonOut(t, e.run("mail", "read", "work/2", "--json"))
	if out["text_source"] != "body" || out["ref"] != "work/2" || len(out["attachments"].([]any)) != 5 || out["chars"].(float64) < 50 {
		t.Fatalf("%v", out)
	}
	out = jsonOut(t, e.run("mail", "read", "work/1", "--json"))
	if out["text_source"] != "unique_body" || out["text"] != "Thanks, works for me." || len(out["attachments"].([]any)) != 0 {
		t.Fatalf("%v", out)
	}
	out = jsonOut(t, e.run("mail", "read", "work/1", "--full", "--json"))
	if !strings.Contains(out["text"].(string), "Old quoted text") {
		t.Fatalf("%v", out)
	}

	// Over the limit: refused as a whole, nothing on stdout.
	m := expectErr(t, e.run("mail", "read", "work/3"), 2, "refused")
	if !strings.Contains(m["error"].(string), "--max-chars") || !strings.Contains(m["error"].(string), "5319") {
		t.Fatalf("%v", m["error"])
	}
	r = e.run("mail", "read", "work/3", "--max-chars", "6000")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Newsletter text line") {
		t.Fatal(r.stdout)
	}
	expectErr(t, e.run("mail", "read", "work/3", "--max-chars", "30001"), 2, "usage")

	for _, req := range g.Requests() {
		if req.Method != "GET" && !strings.Contains(req.Path, "oauth2") {
			t.Fatalf("reading must not change anything: %s %s", req.Method, req.Path)
		}
	}
	if msg, _ := g.Message("me", testfake.MsgReply); msg.IsRead {
		t.Fatal("read must not mark as read")
	}
}

func TestMailAttachments(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))
	r := e.run("mail", "attachment", "work/2")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "1. offer.pdf") || !strings.Contains(r.stdout, "4. ../../evil.txt") {
		t.Fatalf("%q", r.stdout)
	}
	dir := t.TempDir()
	out := jsonOut(t, e.run("mail", "attachment", "work/2", "1", "--output", dir, "--json"))
	path := filepath.Join(dir, "offer.pdf")
	if out["path"] != path || out["bytes"] != float64(len("%PDF-invented")) {
		t.Fatalf("%v", out)
	}
	if raw, _ := os.ReadFile(path); string(raw) != "%PDF-invented" {
		t.Fatalf("content %q", raw)
	}
	m := expectErr(t, e.run("mail", "attachment", "work/2", "1", "--output", dir), 2, "refused")
	// The attachment's name comes from the mail: the message names only
	// the directory and the attachment number.
	if msg := m["error"].(string); !strings.Contains(msg, "--overwrite") || strings.Contains(msg, "offer") ||
		!strings.Contains(msg, "attachment 1") || !strings.Contains(msg, dir) {
		t.Fatalf("%v", m["error"])
	}
	os.WriteFile(path, []byte("old"), 0o600)
	r = e.run("mail", "attachment", "work/2", "1", "--output", dir, "--overwrite")
	expectOK(t, r)
	if raw, _ := os.ReadFile(path); string(raw) != "%PDF-invented" || !strings.Contains(r.stdout, "13 bytes") {
		t.Fatalf("overwrite: %q %q", raw, r.stdout)
	}

	// A hostile name stays inside the directory.
	out = jsonOut(t, e.run("mail", "attachment", "work/2", "4", "--output", dir, "--json"))
	if out["path"] != filepath.Join(dir, "evil.txt") {
		t.Fatalf("%v", out)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(dir)), "evil.txt")); err == nil {
		t.Fatal("escaped the directory")
	}
	// An attached message becomes .eml; a link attachment prints the link.
	out = jsonOut(t, e.run("mail", "attachment", "work/2", "2", "--output", dir, "--json"))
	if out["path"] != filepath.Join(dir, "note.eml") {
		t.Fatalf("%v", out)
	}
	r = e.run("mail", "attachment", "work/2", "3")
	expectOK(t, r)
	if r.stdout != "https://example.com/plan.docx\n" {
		t.Fatalf("%q", r.stdout)
	}
	// An explicit file path is the user's choice.
	file := filepath.Join(dir, "chosen.pdf")
	expectOK(t, e.run("mail", "attachment", "work/2", "1", "--output", file))
	if raw, _ := os.ReadFile(file); string(raw) != "%PDF-invented" {
		t.Fatal("explicit file")
	}
	expectErr(t, e.run("mail", "attachment", "work/2", "9"), 2, "usage")
	expectErr(t, e.run("mail", "attachment", "work/2", "0"), 2, "usage")
	expectErr(t, e.run("mail", "attachment", "work/2", "1", "--output", filepath.Join(dir, "no", "such", "x")), 2, "usage")

	// A download that breaks off leaves nothing behind and is not retried.
	fresh := t.TempDir()
	var cuts atomic.Int32
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/$value") {
			return false
		}
		cuts.Add(1)
		w.Header().Set("Content-Length", "1000")
		w.WriteHeader(200)
		w.Write([]byte("partial"))
		w.(http.Flusher).Flush()
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
		return true
	})
	expectErr(t, e.run("mail", "attachment", "work/2", "1", "--output", fresh), 1, "transport")
	if entries, _ := os.ReadDir(fresh); len(entries) != 0 || cuts.Load() != 1 {
		t.Fatalf("left %d files after %d attempts", len(entries), cuts.Load())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 4 {
		t.Fatalf("no temp files: %d entries", len(entries))
	}
}

func TestMailDraftWithAttachments(t *testing.T) {
	e, g, _ := mailEnv(t)
	dir := t.TempDir()
	small := filepath.Join(dir, "small.txt")
	os.WriteFile(small, []byte("small file"), 0o600)
	large := filepath.Join(dir, "large.bin")
	big := bytes.Repeat([]byte("0123456789abcdef"), (8<<20)/16+7) // 8 MiB + 112 bytes: three chunks
	os.WriteFile(large, big, 0o600)
	body := filepath.Join(dir, "body.txt")
	os.WriteFile(body, []byte("Grüezi Anna,\n\nanbei die Unterlagen."), 0o600)

	out := jsonOut(t, e.run("mail", "draft", "--to", "Anna Example <anna@example.com>, ben@example.com", "--cc", "carla@example.com",
		"--subject", "Unterlagen", "--body-file", body, "--attach", small, "--attach", large, "--json"))
	if out["ref"] == "" || out["sent"] != false || out["attachments"] != float64(2) || out["subject"] != "Unterlagen" {
		t.Fatalf("%v", out)
	}
	id := out["id"].(string)
	msg, ok := g.Message("me", id)
	if !ok || !msg.IsDraft || msg.Body != "Grüezi Anna,\n\nanbei die Unterlagen." || msg.BodyType != "text" ||
		len(msg.To) != 2 || msg.To[0] != "Anna Example <anna@example.com>" || len(msg.Cc) != 1 {
		t.Fatalf("draft %+v", msg)
	}
	if len(msg.Attachments) != 2 || string(msg.Attachments[0].Content) != "small file" || !bytes.Equal(msg.Attachments[1].Content, big) {
		t.Fatalf("attachments %d", len(msg.Attachments))
	}
	var sawSmall bool
	for _, r := range g.Requests() {
		if r.Method == "POST" && strings.HasSuffix(r.Path, "/attachments") {
			var a map[string]any
			json.Unmarshal([]byte(r.Body), &a)
			if a["contentBytes"] != base64.StdEncoding.EncodeToString([]byte("small file")) || a["name"] != "small.txt" {
				t.Fatalf("small attachment %v", a)
			}
			sawSmall = true
		}
	}
	if !sawSmall {
		t.Fatal("small attachment not posted inline")
	}
	ups := g.Uploads()
	if len(ups) != 1 || !ups[0].Done || ups[0].Size != len(big) || len(ups[0].Chunks) != 3 {
		t.Fatalf("uploads %+v", ups)
	}
	const chunk = 12 * 320 << 10
	for i, c := range ups[0].Chunks {
		if c.Authorization != "" {
			t.Fatal("upload chunks must not carry Authorization")
		}
		if i < 2 && c.Length != chunk {
			t.Fatalf("chunk %d has %d bytes", i, c.Length)
		}
	}
	if ups[0].Chunks[2].ContentRange != "bytes 7864320-8388719/8388720" {
		t.Fatalf("last range %q", ups[0].Chunks[2].ContentRange)
	}
	// The draft can be read back through its ref.
	r := e.run("mail", "read", out["ref"].(string))
	expectOK(t, r)
	if !strings.Contains(r.stdout, "anbei die Unterlagen") || !strings.Contains(r.stdout, "m365 mail send "+out["ref"].(string)+" --force") {
		t.Fatalf("%q", r.stdout)
	}

	// Input errors are found before anything is sent.
	before := len(g.Requests())
	expectErr(t, e.run("mail", "draft", "--to", "not-an-address", "--subject", "x", "--body", "y"), 2, "usage")
	expectErr(t, e.run("mail", "draft", "--to", "a@example.com", "--subject", "x"), 2, "usage")
	expectErr(t, e.run("mail", "draft", "--to", "a@example.com", "--body", "y"), 2, "usage")
	expectErr(t, e.run("mail", "draft", "--subject", "x", "--body", "y"), 2, "usage")
	expectErr(t, e.run("mail", "draft", "--to", "a@example.com", "--subject", "x", "--body", "y", "--body-file", body), 2, "usage")
	expectErr(t, e.run("mail", "draft", "--to", "a@example.com", "--subject", "x", "--body", "y", "--attach", filepath.Join(dir, "missing")), 2, "usage")
	if len(g.Requests()) != before {
		t.Fatal("input errors sent requests")
	}
	// Body from stdin, as HTML.
	r = e.runStdin("<p>Hallo</p>", "mail", "draft", "--to", "a@example.com", "--subject", "H", "--body-file", "-", "--html", "--json")
	out = jsonOut(t, r)
	if msg, _ := g.Message("me", out["id"].(string)); msg.Body != "<p>Hallo</p>" || msg.BodyType != "html" {
		t.Fatalf("%+v", msg)
	}
}

func TestMailReplyForwardSend(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))

	r := e.run("mail", "reply", "work/1", "--body", "Danke, passt.")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Draft saved: work/") || !strings.Contains(r.stdout, "RE: RE: Offer") || !strings.Contains(r.stdout, "--force") {
		t.Fatalf("%q", r.stdout)
	}
	req := findLast(t, g, "POST", "/createReply")
	// A plain-text comment goes in as HTML: Graph inserts the comment into
	// the HTML body, where bare line breaks would be lost (measured).
	if req.Body != `{"comment":"<p>Danke, passt.</p>"}` || strings.Contains(req.Body, "internetMessageHeaders") {
		t.Fatalf("createReply body %q", req.Body)
	}
	out := jsonOut(t, e.run("mail", "reply", "work/1", "--body", "line one\nline two\n\nparagraph <two> & more", "--json"))
	if d, _ := g.Message("me", out["id"].(string)); d.Comment != "<p>line one<br>line two</p><p>paragraph &lt;two&gt; &amp; more</p>" {
		t.Fatalf("text comment %q", d.Comment)
	}
	out = jsonOut(t, e.run("mail", "reply", "work/1", "--html", "--body", "<p>Already <b>HTML</b></p>", "--json"))
	if d, _ := g.Message("me", out["id"].(string)); d.Comment != "<p>Already <b>HTML</b></p>" {
		t.Fatalf("html comment %q", d.Comment)
	}
	expectOK(t, e.run("mail", "reply", "work/1", "--all", "--body", "An alle."))
	findLast(t, g, "POST", "/createReplyAll")
	expectErr(t, e.run("mail", "reply", "work/1"), 2, "usage")

	out = jsonOut(t, e.run("mail", "forward", "work/2", "--to", "dora@example.com", "--body", "FYI", "--json"))
	req = findLast(t, g, "POST", "/createForward")
	var fw map[string]any
	json.Unmarshal([]byte(req.Body), &fw)
	if fw["comment"] != "<p>FYI</p>" || !strings.Contains(req.Body, "dora@example.com") || out["subject"] != "FW: [EXTERNAL] WG: Offerte" {
		t.Fatalf("forward %q %v", req.Body, out)
	}
	expectErr(t, e.run("mail", "forward", "work/2", "--body", "FYI"), 2, "usage")

	// Sending is gated: no --force, then policy.send false. Zero requests.
	before := len(g.Requests())
	m := expectErr(t, e.run("mail", "reply", "work/1", "--body", "x", "--send"), 2, "refused")
	if !strings.Contains(m["error"].(string), "policy.send") {
		t.Fatalf("%v", m["error"])
	}
	m = expectErr(t, e.run("mail", "reply", "work/1", "--body", "x", "--send", "--force"), 2, "refused")
	if !strings.Contains(m["error"].(string), "policy.send") {
		t.Fatalf("%v", m["error"])
	}
	expectErr(t, e.run("mail", "send", "work/5", "--force"), 2, "refused")
	expectErr(t, e.run("mail", "send", "--to", "a@example.com", "--subject", "s", "--body", "b", "--force"), 2, "refused")
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}
}

func findLast(t *testing.T, g *testfake.Graph, method, suffix string) testfake.Request {
	t.Helper()
	reqs := g.Requests()
	for i := len(reqs) - 1; i >= 0; i-- {
		if reqs[i].Method == method && strings.HasSuffix(reqs[i].Path, suffix) {
			return reqs[i]
		}
	}
	t.Fatalf("no %s *%s", method, suffix)
	return testfake.Request{}
}

func TestMailSendAllowed(t *testing.T) {
	e, g, _ := mailEnv(t, "account.work.policy.send", "true", "account.work.policy.signoff", "Gruss\nAnna")
	expectOK(t, e.run("mail", "list"))

	// --send needs --force even with policy.send.
	before := len(g.Requests())
	m := expectErr(t, e.run("mail", "reply", "work/1", "--body", "Danke.", "--send"), 2, "refused")
	if !strings.Contains(m["error"].(string), "--force") || len(g.Requests()) != before {
		t.Fatalf("%v", m["error"])
	}
	r := e.run("mail", "reply", "work/1", "--body", "Danke.", "--send", "--force")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "Sent to anna@example.com · RE: RE: Offer") {
		t.Fatalf("%q", r.stdout)
	}
	req := findLast(t, g, "POST", "/createReply")
	if req.Body != `{"comment":"<p>Danke.</p><p>Gruss<br>Anna</p>"}` {
		t.Fatalf("signoff: %q", req.Body)
	}
	send := findLast(t, g, "POST", "/send")
	var sentID string
	for _, msg := range g.Messages("me") {
		if msg.Folder == "folder-sent" && msg.Subject == "RE: RE: Offer" {
			sentID = msg.ID
		}
	}
	if sentID == "" || send.Path != "/v1.0/me/messages/"+sentID+"/send" {
		t.Fatalf("send %s", send.Path)
	}
	// --no-signoff skips it.
	expectOK(t, e.run("mail", "reply", "work/1", "--body", "Ohne.", "--send", "--force", "--no-signoff"))
	if req := findLast(t, g, "POST", "/createReply"); req.Body != `{"comment":"<p>Ohne.</p>"}` {
		t.Fatalf("%q", req.Body)
	}

	// A saved draft is sent as it is.
	out := jsonOut(t, e.run("mail", "draft", "--to", "a@example.com", "--subject", "Draft", "--body", "Text", "--json"))
	ref := out["ref"].(string)
	expectErr(t, e.run("mail", "send", ref, "--force", "--body", "changed"), 2, "usage")
	expectErr(t, e.run("mail", "send", ref, "--force", "--no-signoff"), 2, "usage")
	r = e.run("mail", "send", ref, "--force")
	expectOK(t, r)
	if msg, _ := g.Message("me", out["id"].(string)); msg.IsDraft || msg.Body != "Text" {
		t.Fatalf("%+v", msg)
	}

	// A new message: draft, then send, with the sign-off.
	out = jsonOut(t, e.run("mail", "send", "--to", "b@example.com", "--subject", "Neu", "--body", "Hallo", "--force", "--json"))
	if out["sent"] != true {
		t.Fatalf("%v", out)
	}
	if msg, _ := g.Message("me", out["id"].(string)); msg.IsDraft || msg.Body != "Hallo\n\nGruss\nAnna" {
		t.Fatalf("%+v", msg)
	}

	// The connection breaks after the send left: outcome unknown, no retry.
	g.SetHandler(func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/send") {
			hj, _ := w.(http.Hijacker)
			conn, _, _ := hj.Hijack()
			conn.Close()
			return true
		}
		return false
	})
	before = len(g.Requests())
	m = expectErr(t, e.run("mail", "send", "--to", "b@example.com", "--subject", "Cut", "--body", "x", "--force"), 1, "outcome_unknown")
	if !strings.Contains(m["error"].(string), "Sent Items") {
		t.Fatalf("%v", m["error"])
	}
	sends := 0
	for _, r := range since(g, before) {
		if strings.HasSuffix(r.Path, "/send") {
			sends++
		}
	}
	if sends != 1 {
		t.Fatalf("send must not be retried: %d", sends)
	}
}

func TestMailMarkMove(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))

	r := e.run("mail", "mark", "work/1", "--read")
	expectOK(t, r)
	if req := lastReq(t, g); req.Method != "PATCH" || req.Body != `{"isRead":true}` {
		t.Fatalf("%+v", req)
	}
	expectOK(t, e.run("mail", "mark", "work/1", "--flag"))
	if req := lastReq(t, g); req.Body != `{"flag":{"flagStatus":"flagged"}}` {
		t.Fatalf("%q", req.Body)
	}
	if msg, _ := g.Message("me", testfake.MsgReply); !msg.IsRead || !msg.Flagged {
		t.Fatalf("%+v", msg)
	}
	expectErr(t, e.run("mail", "mark", "work/1"), 2, "usage")
	expectErr(t, e.run("mail", "mark", "work/1", "--read", "--flag"), 2, "usage")

	r = e.run("mail", "move", "work/1", "--folder", "archive")
	expectOK(t, r)
	if req := lastReq(t, g); req.Path != "/v1.0/me/messages/"+testfake.MsgReply+"/move" || req.Body != `{"destinationId":"archive"}` {
		t.Fatalf("%+v", req)
	}
	if r.stdout != "work/1 moved to archive\n" {
		t.Fatalf("%q", r.stdout)
	}
	if msg, _ := g.Message("me", testfake.MsgReply); msg.Folder != "folder-archive" {
		t.Fatalf("%+v", msg)
	}
	// The ref still works after the move (immutable ids).
	expectOK(t, e.run("mail", "read", "work/1"))
	expectOK(t, e.run("mail", "move", "work/1", "--folder", "Projects"))
	if req := lastReq(t, g); req.Body != `{"destinationId":"folder-projects"}` {
		t.Fatalf("%q", req.Body)
	}
	expectErr(t, e.run("mail", "move", "work/1"), 2, "usage")
}

func TestMailSharedMailbox(t *testing.T) {
	e, g, _ := mailEnv(t,
		"account.work.mailboxes.office", "office@example.com",
		"account.work.mailboxes.team", "team@example.com",
		"account.work.mailboxes.fresh", "fresh@example.com")
	g.SetGroupAddress("team@example.com")

	r := e.run("mail", "list", "--mailbox", "office")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "office · office@example.com · inbox\n  office/1 ·") {
		t.Fatalf("%q", r.stdout)
	}
	if p := lastReq(t, g).Path; p != "/v1.0/users/office@example.com/mailFolders/inbox/messages" {
		t.Fatal(p)
	}
	// The address works as well as the alias; the ref carries the mailbox.
	expectOK(t, e.run("mail", "list", "--mailbox", "Office@Example.com"))
	r = e.run("mail", "read", "office/1")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "Is the office open?") || lastReq(t, g).Path != "/v1.0/users/office@example.com/messages/"+testfake.MsgOffice {
		t.Fatalf("%q", r.stdout)
	}
	out := jsonOut(t, e.run("mail", "reply", "office/1", "--body", "Ja.", "--json"))
	if !strings.HasPrefix(out["ref"].(string), "office/") || findLast(t, g, "POST", "/createReply").Path != "/v1.0/users/office@example.com/messages/"+testfake.MsgOffice+"/createReply" {
		t.Fatalf("%v", out)
	}
	// The own mailbox keeps its own numbering.
	out = jsonOut(t, e.run("mail", "list", "--json"))
	if out["messages"].([]any)[0].(map[string]any)["ref"] != "work/1" {
		t.Fatalf("%v", out)
	}
	expectErr(t, e.run("mail", "read", "office/1", "--mailbox", "team"), 2, "usage")

	before := len(g.Requests())
	m := expectErr(t, e.run("mail", "list", "--mailbox", "nobody@example.com"), 2, "usage")
	if !strings.Contains(m["error"].(string), "config set account.work.mailboxes.") || len(g.Requests()) != before {
		t.Fatalf("%v", m["error"])
	}
	// The folder hint is the same for every mailbox and works in any shell.
	m = expectErr(t, e.run("mail", "list", "--mailbox", "office", "--folder", "Nowhere"), 2, "usage")
	if msg := m["error"].(string); strings.Contains(msg, "office@example.com") || strings.Contains(msg, "'") ||
		!strings.Contains(msg, "m365 mail folders") || !strings.Contains(msg, "--mailbox") {
		t.Fatalf("%v", msg)
	}
	m = expectErr(t, e.run("mail", "list", "--mailbox", "team"), 1, "forbidden")
	if !strings.Contains(m["error"].(string), "group") {
		t.Fatalf("%v", m["error"])
	}
	m = expectErr(t, e.run("mail", "list", "--mailbox", "fresh"), 1, "not_found")
	if !strings.Contains(m["error"].(string), "propagating") {
		t.Fatalf("%v", m["error"])
	}
}

func TestMailProxyMode(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	g.SeedSample()
	e := proxyEnv(t, g)
	r := e.run("mail", "list")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "me/1 ·") {
		t.Fatalf("%q", r.stdout)
	}
	expectOK(t, e.run("mail", "read", "me/1"))
	out := jsonOut(t, e.run("mail", "draft", "--to", "a@example.com", "--subject", "s", "--body", "b", "--json"))
	if out["ref"] == "" {
		t.Fatalf("%v", out)
	}
	expectOK(t, e.run("mail", "reply", "me/1", "--body", "Draft only."))
	for _, req := range g.Requests() {
		if req.Authorization != "" {
			t.Fatal("proxy mode sent Authorization")
		}
	}
	before := len(g.Requests())
	expectErr(t, e.run("mail", "reply", "me/1", "--body", "x", "--send", "--force"), 2, "refused")
	expectErr(t, e.run("mail", "send", "me/1", "--force"), 2, "refused")
	m := expectErr(t, e.run("mail", "move", "me/1", "--folder", "archive"), 2, "refused")
	if !strings.Contains(m["error"].(string), "proxy") {
		t.Fatalf("%v", m["error"])
	}
	if len(g.Requests()) != before {
		t.Fatal("refusals sent requests")
	}
}

func TestMailReadOnlyAndGerman(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))
	before := len(g.Requests())
	ro := *e
	ro.vars = append(append([]string(nil), e.vars...), "M365_READ_ONLY=1")
	expectOK(t, ro.run("mail", "read", "work/1"))
	expectErr(t, ro.run("mail", "draft", "--to", "a@example.com", "--subject", "s", "--body", "b"), 2, "refused")
	expectErr(t, ro.run("mail", "mark", "work/1", "--read"), 2, "refused")

	de := *e
	de.vars = append(append([]string(nil), e.vars...), "M365_LANG=de")
	m := expectErr(t, de.run("mail", "reply", "work/1", "--body", "x", "--send", "--force"), 2, "refused")
	if !strings.Contains(m["error"].(string), "nichts wurde gesendet") {
		t.Fatalf("%v", m["error"])
	}
	m = expectErr(t, de.run("mail", "read", "work/3"), 2, "refused")
	if !strings.Contains(m["error"].(string), "Zeichen") || !strings.Contains(m["error"].(string), "--max-chars") {
		t.Fatalf("%v", m["error"])
	}
	m = expectErr(t, de.run("mail", "list", "--top", "99"), 2, "usage")
	if !strings.Contains(m["error"].(string), "muss zwischen") {
		t.Fatalf("%v", m["error"])
	}
	r := de.run("mail", "list")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "work/1 · Mo 30.11.") || !strings.Contains(r.stdout, "ungelesen") {
		t.Fatalf("%q", r.stdout)
	}
	if reads := len(g.Requests()) - before; reads < 3 {
		t.Fatalf("%d", reads)
	}
}
