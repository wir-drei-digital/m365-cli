package e2e

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

// writes counts the requests after n that change something.
func writes(g *testfake.Graph, n int) int {
	c := 0
	for _, r := range since(g, n) {
		// A $batch POST is an envelope; its items are recorded one by one.
		if r.Method != "GET" && !strings.HasSuffix(r.Path, "/$batch") {
			c++
		}
	}
	return c
}

func folderPaths(t *testing.T, e *env) map[string]map[string]any {
	t.Helper()
	out := jsonOut(t, e.run("mail", "folders", "--counts", "--json"))
	paths := map[string]map[string]any{}
	var walk func(list any)
	walk = func(list any) {
		for _, x := range list.([]any) {
			f := x.(map[string]any)
			paths[f["path"].(string)] = f
			if c, ok := f["children"]; ok && c != nil {
				walk(c)
			}
		}
	}
	walk(out["folders"])
	return paths
}

func TestFolderCommands(t *testing.T) {
	e, g, _ := mailEnv(t)
	g.AddFolders("me",
		testfake.Folder{ID: "folder-news", Name: "Newsletter", Parent: "folder-inbox"},
		testfake.Folder{ID: "folder-p1", Name: "Projekte", Parent: "folder-projects"},
		testfake.Folder{ID: "folder-slash", Name: "A/B", Parent: ""},
		testfake.Folder{ID: "folder-trash-sub", Name: "Old", Parent: "folder-deleted"},
	)

	paths := folderPaths(t, e)
	for _, p := range []string{"Inbox", "Inbox/Newsletter", "Projects/Projekte", `A\/B`, "Deleted Items/Old"} {
		if _, ok := paths[p]; !ok {
			t.Fatalf("missing %q in %v", p, paths)
		}
	}
	if paths["Projects"]["total"] != float64(1) {
		t.Fatalf("%v", paths["Projects"])
	}

	// create, with and without --parents
	expectErr(t, e.run("mail", "folder", "create", "Kunden/Muster"), 2, "usage")
	expectOK(t, e.run("mail", "folder", "create", "Kunden/Muster", "--parents"))
	expectOK(t, e.run("mail", "folder", "create", "inbox/Newsletter/2026"))
	paths = folderPaths(t, e)
	for _, p := range []string{"Kunden", "Kunden/Muster", "Inbox/Newsletter/2026"} {
		if _, ok := paths[p]; !ok {
			t.Fatalf("missing %q", p)
		}
	}
	expectErr(t, e.run("mail", "folder", "create", "Kunden"), 1, "conflict")

	// rename and move
	expectOK(t, e.run("mail", "folder", "rename", "Kunden/Muster", "Muster AG"))
	expectOK(t, e.run("mail", "folder", "move", "Kunden/Muster AG", "--to", "archive"))
	paths = folderPaths(t, e)
	if _, ok := paths["Archive/Muster AG"]; !ok {
		t.Fatalf("%v", paths)
	}
	expectErr(t, e.run("mail", "folder", "move", "Nowhere", "--to", "archive"), 2, "usage")
	expectErr(t, e.run("mail", "folder", "move", "Clients", "--to", "archive"), 2, "usage") // ambiguous

	// into Deleted Items needs --force; no write without it
	n := len(g.Requests())
	expectErr(t, e.run("mail", "folder", "move", "Kunden", "--to", "deleted"), 2, "refused")
	expectErr(t, e.run("mail", "folder", "delete", "Kunden"), 2, "refused")
	if writes(g, n) != 0 {
		t.Fatal("refusal wrote")
	}
	n = len(g.Requests())
	expectOK(t, e.run("mail", "folder", "delete", "Kunden", "--force"))
	for _, r := range since(g, n) {
		if r.Method == "DELETE" {
			t.Fatal("folder delete sent DELETE")
		}
	}
	if req := lastReq(t, g); !strings.HasSuffix(req.Path, "/move") || !strings.Contains(req.Body, "deleteditems") {
		t.Fatalf("%+v", req)
	}
	// nothing inside Deleted Items, no well-known folder
	expectErr(t, e.run("mail", "folder", "delete", "deleted/Old", "--force"), 2, "refused")
	expectErr(t, e.run("mail", "folder", "delete", "Deleted Items/Kunden", "--force"), 2, "refused")
	expectErr(t, e.run("mail", "folder", "delete", "inbox", "--force"), 2, "refused")
	expectErr(t, e.run("mail", "folder", "rename", "Inbox", "Post"), 2, "refused")
}

func TestFolderProxyMode(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	g.SeedSample()
	e := proxyEnv(t, g)
	expectOK(t, e.run("mail", "folder", "create", "Neu"))
	expectOK(t, e.run("mail", "folder", "rename", "Neu", "Neuer"))
	expectErr(t, e.run("mail", "folder", "move", "Neuer", "--to", "archive"), 2, "refused")
	expectErr(t, e.run("mail", "folder", "delete", "Neuer", "--force"), 2, "refused")
}

func TestMoveToDeletedNeedsForce(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))
	n := len(g.Requests())
	expectErr(t, e.run("mail", "move", "work/1", "--folder", "deleted"), 2, "refused")
	expectErr(t, e.run("mail", "move", "work/1", "--folder", "Deleted Items"), 2, "refused")
	if writes(g, n) != 0 {
		t.Fatal("refusal wrote")
	}
	expectOK(t, e.run("mail", "move", "work/1", "--folder", "deleted", "--force"))
	if m, _ := g.Message("me", testfake.MsgReply); m.Folder != "folder-deleted" {
		t.Fatalf("%+v", m)
	}
}

// newsletters adds n inbox messages from news@example.org, newest first by
// index, with ids news-<i>.
func newsletters(g *testfake.Graph, n int, from string) {
	base := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	msgs := make([]testfake.Message, n)
	for i := range msgs {
		msgs[i] = testfake.Message{ID: fmt.Sprintf("news-%s-%d", from, i), Subject: fmt.Sprintf("Issue %d", i), From: from,
			To: []string{"someone@example.com"}, Received: base.Add(-time.Duration(i) * time.Minute), Body: "x", UniqueBody: "x"}
	}
	g.AddMessages("me", msgs...)
}

func bulkOut(t *testing.T, r result) (done, failed []any, remaining any) {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &m); err != nil {
		t.Fatalf("%v: %q (stderr %q)", err, r.stdout, r.stderr)
	}
	if m["schema_version"] != float64(1) {
		t.Fatalf("%v", m)
	}
	d, _ := m["done"].([]any)
	f, _ := m["failed"].([]any)
	return d, f, m["remaining"]
}

func TestBulkLimitAndRerun(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 1200, "news@example.org")
	for i, want := range []struct {
		done      int
		remaining float64
	}{{500, 700}, {500, 200}, {200, 0}} {
		r := e.run("mail", "archive", "--from", "@example.org", "--json")
		expectOK(t, r)
		done, _, rem := bulkOut(t, r)
		if len(done) != want.done || rem != want.remaining {
			t.Fatalf("run %d: done %d remaining %v", i, len(done), rem)
		}
	}
	n := 0
	for _, m := range g.Messages("me") {
		if m.From == "news@example.org" && m.Folder == "folder-archive" {
			n++
		}
	}
	if n != 1200 {
		t.Fatalf("%d archived", n)
	}
	// The sample mail from other senders stays.
	if m, _ := g.Message("me", testfake.MsgReply); m.Folder != "folder-inbox" {
		t.Fatalf("%+v", m)
	}

	for i, want := range []int{500, 500, 200, 0} {
		r := e.run("mail", "categorize", "--in", "archive", "--from", "news@example.org", "--add", "News", "--limit", "500", "--json")
		expectOK(t, r)
		done, _, _ := bulkOut(t, r)
		if len(done) != want {
			t.Fatalf("categorize run %d: %d", i, len(done))
		}
	}
	for _, m := range g.Messages("me") {
		if m.From == "news@example.org" && (len(m.Categories) != 1 || m.Categories[0] != "News") {
			t.Fatalf("%+v", m.Categories)
		}
	}
	// Text output: one summary line.
	newsletters(g, 3, "late@example.org")
	r := e.run("mail", "mark", "--from", "late@example.org", "--read")
	expectOK(t, r)
	if !strings.HasPrefix(r.stdout, "marked 3 of 3 as read") {
		t.Fatalf("%q", r.stdout)
	}
}

func TestBulkPartial(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 30, "news@example.org")
	r := e.run("mail", "list", "--top", "40", "--json")
	expectOK(t, r)
	var refs []string
	for _, x := range jsonOut(t, r)["messages"].([]any) {
		m := x.(map[string]any)
		if strings.HasPrefix(m["id"].(string), "news-") {
			refs = append(refs, m["ref"].(string))
		}
	}
	if len(refs) != 30 {
		t.Fatalf("%d refs", len(refs))
	}
	g.RemoveMessage("me", "news-news@example.org-3")
	g.RemoveMessage("me", "news-news@example.org-17")
	r = e.run(append([]string{"mail", "move", "--folder", "Projects", "--json"}, refs...)...)
	// Like incomplete, partial keeps the result on stdout.
	if r.code != 1 {
		t.Fatalf("exit %d: %q", r.code, r.stderr)
	}
	if m := errLine(t, r); m["kind"] != "partial" || !strings.Contains(m["error"].(string), "28 of 30") {
		t.Fatalf("%v", m)
	}
	done, failed, _ := bulkOut(t, r)
	if len(done) != 28 || len(failed) != 2 {
		t.Fatalf("%d %d", len(done), len(failed))
	}
	for _, x := range failed {
		if f := x.(map[string]any); f["kind"] != "not_found" || f["ref"] == "" {
			t.Fatalf("%v", f)
		}
	}
	for _, x := range done {
		if d := x.(map[string]any); d["from_folder"] != "folder-inbox" || d["ref"] == nil {
			t.Fatalf("%v", d)
		}
	}
}

func TestBulkDryRun(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 4, "x@example.org")
	n := len(g.Requests())
	r := e.run("mail", "delete", "--from", "x@example.org", "--dry-run", "--json")
	expectOK(t, r)
	for _, q := range since(g, n) {
		if q.Method != "GET" {
			t.Fatalf("dry run sent %s %s", q.Method, q.Path)
		}
	}
	var m map[string]any
	json.Unmarshal([]byte(r.stdout), &m)
	if m["dry_run"] != true || len(m["messages"].([]any)) != 4 {
		t.Fatalf("%v", m)
	}
	ro := *e
	ro.vars = append(append([]string(nil), e.vars...), "M365_READ_ONLY=1")
	r = ro.run("mail", "delete", "--from", "x@example.org", "--dry-run")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "would delete 4") || !strings.Contains(r.stdout, "Issue 0") {
		t.Fatalf("%q", r.stdout)
	}
}

func TestBulkGuards(t *testing.T) {
	e, g, _ := mailEnv(t, "account.work.mailboxes.office", "office@example.com")
	expectOK(t, e.run("mail", "list"))
	n := len(g.Requests())
	expectErr(t, e.run("mail", "delete", "work/1"), 2, "refused")
	expectErr(t, e.run("mail", "delete", "--from", "anna@example.com"), 2, "refused")
	expectErr(t, e.run("mail", "move", "work/1", "work/2", "--folder", "deleted"), 2, "refused")
	if len(since(g, n)) != 0 {
		t.Fatalf("refusals sent %d requests", len(since(g, n)))
	}
	expectErr(t, e.run("mail", "archive", "work/1", "--from", "anna@example.com"), 2, "usage")
	expectErr(t, e.run("mail", "archive", "--from", "anna@example.com", "--limit", "5001"), 2, "usage")
	expectErr(t, e.run("mail", "archive", "--search", "offer", "--since", "-7"), 2, "usage")
	expectErr(t, e.run("mail", "archive"), 2, "usage")

	expectOK(t, e.run("mail", "delete", "work/1", "--force"))
	if m, _ := g.Message("me", testfake.MsgReply); m.Folder != "folder-deleted" {
		t.Fatalf("%+v", m)
	}
	n = len(g.Requests())
	expectErr(t, e.run("mail", "delete", "work/1", "--force"), 2, "refused")
	expectErr(t, e.run("mail", "delete", "--in", "deleted", "--from", "anna@example.com", "--force"), 2, "refused")
	if writes(g, n) != 0 {
		t.Fatal("refusal wrote")
	}

	p := testfake.NewGraph()
	defer p.Close()
	p.SeedSample()
	px := proxyEnv(t, p)
	expectOK(t, px.run("mail", "list"))
	expectErr(t, px.run("mail", "archive", "me/1"), 2, "refused")
	expectErr(t, px.run("mail", "delete", "me/1", "--force"), 2, "refused")
	expectOK(t, px.run("mail", "categorize", "me/1", "me/2", "--add", "Kunde"))
	expectOK(t, px.run("mail", "mark", "me/1", "me/2", "--read"))
	if m, _ := p.Message("me", testfake.MsgReply); len(m.Categories) != 1 || !m.IsRead {
		t.Fatalf("%+v", m)
	}
}

func TestBulkNoNewRefs(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 20, "n@example.org")
	r := e.run("mail", "list", "--top", "3")
	expectOK(t, r)
	if strings.Count(r.stdout, "Issue") != 3 {
		t.Fatalf("%q", r.stdout)
	}
	r = e.run("mail", "move", "--from", "n@example.org", "--folder", "Projects", "--json")
	expectOK(t, r)
	done, _, _ := bulkOut(t, r)
	withRef := 0
	for _, x := range done {
		if _, ok := x.(map[string]any)["ref"]; ok {
			withRef++
		}
	}
	if len(done) != 20 || withRef != 3 {
		t.Fatalf("%d done, %d with ref", len(done), withRef)
	}
	expectOK(t, e.run("mail", "read", "work/1"))
	expectErr(t, e.run("mail", "read", "work/4"), 2, "usage")
}

func TestSenders(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 5, "a@example.org")
	newsletters(g, 3, "b@example.org")
	newsletters(g, 4, "c@example.net")
	r := e.run("mail", "senders", "--json")
	expectOK(t, r)
	m := jsonOut(t, r)
	senders := m["senders"].([]any)
	first := senders[0].(map[string]any)
	if first["address"] != "a@example.org" || first["count"] != float64(5) {
		t.Fatalf("%v", senders)
	}
	domains := m["domains"].([]any)
	if d := domains[0].(map[string]any); d["domain"] != "example.org" || d["count"] != float64(8) {
		t.Fatalf("%v", domains)
	}
	r = e.run("mail", "senders", "--limit", "4", "--json")
	expectOK(t, r)
	m = jsonOut(t, r)
	if m["scanned"] != float64(4) || m["complete"] != false {
		t.Fatalf("%v", m)
	}
	r = e.run("mail", "senders")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "a@example.org · 5") {
		t.Fatalf("%q", r.stdout)
	}
}

func TestCategories(t *testing.T) {
	e, g, _ := mailEnv(t, "account.work.mailboxes.office", "office@example.com")
	g.SetCategories("me", testfake.Category{Name: "Kunde", Color: "preset7"})
	m := jsonOut(t, e.run("categories", "--json"))
	c := m["categories"].([]any)[0].(map[string]any)
	if c["name"] != "Kunde" || c["color"] != "blue" {
		t.Fatalf("%v", c)
	}
	expectOK(t, e.run("categories", "create", "Offerte", "--color", "orange"))
	if req := lastReq(t, g); req.Method != "POST" || !strings.Contains(req.Body, `"color":"preset1"`) {
		t.Fatalf("%+v", req)
	}
	expectErr(t, e.run("categories", "create", "X", "--color", "mauve"), 2, "usage")
	expectOK(t, e.run("mail", "list"))
	r := e.run("mail", "categorize", "work/1", "--add", "Neu", "--json")
	expectOK(t, r)
	if !strings.Contains(r.stdout, "warnings") || !strings.Contains(r.stdout, "categories create") {
		t.Fatalf("%q", r.stdout)
	}
	expectOK(t, e.run("mail", "categorize", "work/1", "--add", "Kunde", "--remove", "Neu"))
	if msg, _ := g.Message("me", testfake.MsgReply); strings.Join(msg.Categories, ",") != "Kunde" {
		t.Fatalf("%v", msg.Categories)
	}
	expectOK(t, e.run("mail", "categorize", "work/1", "--clear"))
	if msg, _ := g.Message("me", testfake.MsgReply); len(msg.Categories) != 0 {
		t.Fatalf("%v", msg.Categories)
	}
	expectErr(t, e.run("mail", "categorize", "work/1"), 2, "usage")
	expectErr(t, e.run("categories", "--mailbox", "office"), 2, "refused")
	expectErr(t, e.run("categories", "create", "Y", "--mailbox", "office"), 2, "refused")
	expectOK(t, e.run("mail", "list", "--mailbox", "office"))
	expectOK(t, e.run("mail", "categorize", "office/1", "--add", "Kunde"))
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRulesLifecycle(t *testing.T) {
	e, g, _ := mailEnv(t, "account.work.mailboxes.office", "office@example.com")
	g.AddFolders("me", testfake.Folder{ID: "folder-k", Name: "Kunden"},
		testfake.Folder{ID: "folder-km", Name: "Muster", Parent: "folder-k"})
	move := writeFile(t, "move.json", `{"displayName":"Muster","sequence":1,"conditions":{"senderContains":["muster.example.com"]},"actions":{"moveToFolder":"Kunden/Muster","stopProcessingRules":true}}`)
	fwd := writeFile(t, "fwd.json", `{"displayName":"Weiter","sequence":2,"conditions":{"subjectContains":["Rechnung"]},"actions":{"forwardTo":[{"emailAddress":{"address":"buchhaltung@example.com"}}]}}`)
	perm := writeFile(t, "perm.json", `{"displayName":"Weg","actions":{"permanentDelete":true}}`)
	missing := writeFile(t, "missing.json", `{"displayName":"Neu","actions":{"moveToFolder":"Projekte/Neu"}}`)
	bad := writeFile(t, "bad.json", `{"displayName":"x","actions":{"markAsRead":true},"colour":"red"}`)

	expectOK(t, e.run("rules", "create", "--file", move))
	if req := lastReq(t, g); req.Method != "POST" || !strings.Contains(req.Body, `"moveToFolder":"folder-km"`) {
		t.Fatalf("%+v", req)
	}
	m := jsonOut(t, e.run("rules", "--json"))
	r0 := m["rules"].([]any)[0].(map[string]any)
	if r0["forwards"] != false || r0["n"] != float64(1) || r0["name"] != "Muster" {
		t.Fatalf("%v", r0)
	}

	n := len(g.Requests())
	m = expectErr(t, e.run("rules", "create", "--file", fwd), 2, "refused")
	if msg := m["error"].(string); !strings.Contains(msg, "buchhaltung@example.com") || !strings.Contains(msg, "confirm with the person") {
		t.Fatalf("%v", msg)
	}
	m = expectErr(t, e.run("rules", "create", "--file", fwd, "--force"), 2, "refused")
	if !strings.Contains(m["error"].(string), "policy.send") {
		t.Fatalf("%v", m["error"])
	}
	if len(since(g, n)) != 0 {
		t.Fatalf("refusals sent %d requests", len(since(g, n)))
	}
	// A dry run is class read: shown without --force.
	r := e.run("rules", "create", "--file", fwd, "--dry-run", "--json")
	expectOK(t, r)
	if d := jsonOut(t, r); d["class"] != "send" || d["rule"] == nil || len(d["warnings"].([]any)) != 1 {
		t.Fatalf("%v", d)
	}
	if writes(g, n) != 0 {
		t.Fatal("dry run wrote")
	}
	expectOK(t, e.run("config", "set", "account.work.policy.send", "true"))
	expectOK(t, e.run("auth", "login", "--device-code")) // Mail.Send is new
	r = e.run("rules", "create", "--file", fwd, "--force", "--json")
	expectOK(t, r)
	if d := jsonOut(t, r); len(d["warnings"].([]any)) != 1 {
		t.Fatalf("%v", d)
	}
	m = jsonOut(t, e.run("rules", "--json"))
	if r1 := m["rules"].([]any)[1].(map[string]any); r1["forwards"] != true || r1["forward_to"].([]any)[0] != "buchhaltung@example.com" {
		t.Fatalf("%v", r1)
	}
	if out := e.run("rules"); !strings.Contains(out.stdout, "buchhaltung@example.com") {
		t.Fatalf("%q", out.stdout)
	}

	expectErr(t, e.run("rules", "create", "--file", perm, "--force"), 2, "refused")
	expectErr(t, e.run("rules", "create", "--file", bad), 1, "validation")
	expectErr(t, e.run("rules", "create", "--file", missing), 1, "validation")
	expectOK(t, e.run("rules", "create", "--file", missing, "--create-folders"))
	found := false
	for _, f := range g.Folders("me") {
		if f.Name == "Neu" {
			found = true
		}
	}
	if !found {
		t.Fatal("folder not created")
	}

	// show prints Graph's shape; it can be written back with update.
	show := e.run("rules", "show", "1", "--json")
	expectOK(t, show)
	back := writeFile(t, "back.json", strings.Replace(show.stdout, `"Muster"`, `"Muster AG"`, 1))
	expectOK(t, e.run("rules", "update", "1", "--file", back))
	if g.Rules("me")[0]["displayName"] != "Muster AG" {
		t.Fatalf("%v", g.Rules("me")[0])
	}
	// Changing only the conditions of the forwarding rule keeps it send.
	cond := writeFile(t, "cond.json", `{"conditions":{"subjectContains":["Faktura"]}}`)
	expectOK(t, e.run("config", "set", "account.work.policy.send", "false"))
	expectErr(t, e.run("rules", "update", "2", "--file", cond, "--force"), 2, "refused")
	expectErr(t, e.run("rules", "enable", "2", "--force"), 2, "refused")
	expectOK(t, e.run("rules", "disable", "2"))
	if g.Rules("me")[1]["isEnabled"] != false {
		t.Fatalf("%v", g.Rules("me")[1])
	}
	expectErr(t, e.run("rules", "delete", "1"), 2, "refused")
	expectOK(t, e.run("rules", "delete", "1", "--force"))
	if len(g.Rules("me")) != 2 {
		t.Fatalf("%d rules", len(g.Rules("me")))
	}
	expectErr(t, e.run("rules", "show", "9"), 2, "usage")

	n = len(g.Requests())
	for _, args := range [][]string{{"rules"}, {"rules", "show", "1"}, {"rules", "create", "--file", move},
		{"rules", "disable", "1"}, {"rules", "delete", "1", "--force"}} {
		expectErr(t, e.run(append(args, "--mailbox", "office")...), 2, "refused")
	}
	if len(since(g, n)) != 0 {
		t.Fatal("mailbox refusals sent requests")
	}

	p := testfake.NewGraph()
	defer p.Close()
	p.SeedSample()
	px := proxyEnv(t, p)
	expectErr(t, px.run("rules", "create", "--file", move), 2, "refused")
}

func TestDraftEdit(t *testing.T) {
	e, g, _ := mailEnv(t)
	out := jsonOut(t, e.run("mail", "draft", "--to", "a@example.com", "--subject", "Hallo", "--body", "Text", "--json"))
	ref, id := out["ref"].(string), out["id"].(string)
	small := writeFile(t, "small.txt", "klein")
	big := filepath.Join(t.TempDir(), "big.bin")
	if err := os.WriteFile(big, make([]byte, 4<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	r := e.run("mail", "draft", "edit", ref, "--subject", "Neu", "--to", "b@example.com", "--body", "Neuer Text",
		"--attach", small, "--attach", big, "--json")
	expectOK(t, r)
	d, _ := g.Message("me", id)
	if d.Subject != "Neu" || d.Body != "Neuer Text" || strings.Join(d.To, ",") != "b@example.com" || len(d.Attachments) != 2 {
		t.Fatalf("%+v", d)
	}
	if ups := g.Uploads(); len(ups) != 1 || !ups[0].Done {
		t.Fatalf("%+v", ups)
	}
	expectOK(t, e.run("mail", "draft", "edit", ref, "--remove-attachment", "1"))
	if d, _ = g.Message("me", id); len(d.Attachments) != 1 || d.Attachments[0].Name != "big.bin" {
		t.Fatalf("%+v", d.Attachments)
	}
	expectErr(t, e.run("mail", "draft", "edit", ref, "--remove-attachment", "5"), 2, "usage")
	expectErr(t, e.run("mail", "draft", "edit", ref), 2, "usage")
	// Omitted recipient flags leave the list alone.
	expectOK(t, e.run("mail", "draft", "edit", ref, "--cc", "c@example.com"))
	if d, _ = g.Message("me", id); strings.Join(d.To, ",") != "b@example.com" || strings.Join(d.Cc, ",") != "c@example.com" {
		t.Fatalf("%+v", d)
	}
	inbox := jsonOut(t, e.run("mail", "list", "--json"))["messages"].([]any)[0].(map[string]any)["ref"].(string)
	m := expectErr(t, e.run("mail", "draft", "edit", inbox, "--subject", "x"), 2, "refused")
	if !strings.Contains(m["error"].(string), "not a draft") {
		t.Fatalf("%v", m["error"])
	}
	ro := *e
	ro.vars = append(append([]string(nil), e.vars...), "M365_READ_ONLY=1")
	expectErr(t, ro.run("mail", "draft", "edit", ref, "--subject", "x"), 2, "refused")
}

func TestDraftEditBodyOnForwardRefused(t *testing.T) {
	e, g, _ := mailEnv(t)
	expectOK(t, e.run("mail", "list"))
	out := jsonOut(t, e.run("mail", "forward", "work/2", "--to", "x@example.com", "--body", "FYI", "--json"))
	ref, id := out["ref"].(string), out["id"].(string)
	before, _ := g.Message("me", id)
	n := len(g.Requests())
	m := expectErr(t, e.run("mail", "draft", "edit", ref, "--body", "replaced"), 2, "refused")
	if !strings.Contains(m["error"].(string), "mail forward") {
		t.Fatalf("%v", m["error"])
	}
	if writes(g, n) != 0 {
		t.Fatal("refusal wrote")
	}
	if after, _ := g.Message("me", id); after.Body != before.Body {
		t.Fatal("body changed")
	}
	small := writeFile(t, "small.txt", "klein")
	expectOK(t, e.run("mail", "draft", "edit", ref, "--attach", small, "--subject", "FW: anders"))
	if after, _ := g.Message("me", id); len(after.Attachments) != len(before.Attachments)+1 || after.Subject != "FW: anders" {
		t.Fatalf("%+v", after)
	}
	// A reply draft too.
	out = jsonOut(t, e.run("mail", "reply", "work/1", "--body", "Danke", "--json"))
	expectErr(t, e.run("mail", "draft", "edit", out["ref"].(string), "--body", "x"), 2, "refused")
}

// A rule moving into a folder under Deleted Items is saved with the folder
// id; enabling it or changing its conditions is still class delete.
func TestRuleToDeletedByID(t *testing.T) {
	e, g, _ := mailEnv(t)
	g.AddFolders("me", testfake.Folder{ID: "folder-alt", Name: "Alt", Parent: "folder-deleted"})
	f := writeFile(t, "r.json", `{"displayName":"Weg","isEnabled":false,"actions":{"moveToFolder":"Deleted Items/Alt"}}`)
	expectErr(t, e.run("rules", "create", "--file", f), 2, "refused")
	expectOK(t, e.run("rules", "create", "--file", f, "--force"))
	if g.Rules("me")[0]["actions"].(map[string]any)["moveToFolder"] != "folder-alt" {
		t.Fatalf("%v", g.Rules("me")[0])
	}
	if r := jsonOut(t, e.run("rules", "--json"))["rules"].([]any)[0].(map[string]any); r["deletes"] != true {
		t.Fatalf("%v", r)
	}
	n := len(g.Requests())
	expectErr(t, e.run("rules", "enable", "1"), 2, "refused")
	cond := writeFile(t, "c.json", `{"conditions":{"subjectContains":["x"]}}`)
	expectErr(t, e.run("rules", "update", "1", "--file", cond), 2, "refused")
	if writes(g, n) != 0 {
		t.Fatal("refusal wrote")
	}
	expectOK(t, e.run("rules", "enable", "1", "--force"))
}

// A sparse selector that hits the scan cap says where to go on, so a re-run
// with --before reaches the older matches instead of looping.
func TestBulkScanCapContinues(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 50100, "news@example.org")
	old := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		g.AddMessages("me", testfake.Message{ID: fmt.Sprintf("rare-%d", i), Subject: "x", From: "rare@example.net",
			To: []string{"someone@example.com"}, Received: old.Add(-time.Duration(i) * time.Hour), Body: "x", UniqueBody: "x"})
	}
	r := e.run("mail", "archive", "--from", "@example.net", "--json")
	expectOK(t, r)
	m := jsonOut(t, r)
	cont, _ := m["continue_before"].(string)
	if m["remaining"] != "more" || cont == "" || len(m["done"].([]any)) != 0 {
		t.Fatalf("%v", m)
	}
	r = e.run("mail", "archive", "--from", "@example.net", "--before", cont, "--json")
	expectOK(t, r)
	if m = jsonOut(t, r); len(m["done"].([]any)) != 5 || m["remaining"] != float64(0) {
		t.Fatalf("%v", m)
	}
	if out := e.run("mail", "archive", "--from", "@example.net", "--dry-run"); !strings.Contains(out.stdout, "--before") {
		t.Fatalf("%q", out.stdout)
	}
}

// Raw moves can reach Deleted Items, so they need --force.
func TestAPIMoveNeedsForce(t *testing.T) {
	e, g, _ := mailEnv(t)
	n := len(g.Requests())
	expectErr(t, e.run("api", "POST", "/me/messages/"+testfake.MsgReply+"/move", "--data", `{"destinationId":"deleteditems"}`), 2, "refused")
	expectErr(t, e.run("api", "POST", "/me/mailFolders/folder-inbox/move", "--data", `{"destinationId":"deleteditems"}`), 2, "refused")
	if len(since(g, n)) != 0 {
		t.Fatal("refusal sent requests")
	}
}

// mail mark filters by read state on the server, so already-marked mail is
// not scanned again.
func TestMarkFiltersReadState(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 30, "news@example.org")
	for _, c := range []struct{ flag, want string }{{"--read", "isRead eq false"}, {"--unread", "isRead eq true"}} {
		n := len(g.Requests())
		expectOK(t, e.run("mail", "mark", "--from", "news@example.org", c.flag))
		found := false
		for _, r := range since(g, n) {
			if r.Method == "GET" && strings.Contains(r.Path, "/messages") {
				q, _ := url.ParseQuery(r.RawQuery)
				found = found || strings.Contains(q.Get("$filter"), c.want)
			}
		}
		if !found {
			t.Fatalf("%s: no %q in the query", c.flag, c.want)
		}
	}
}

// mail mark --unread is the command's own flag, not the selector's unread
// filter: marking read mail unread by a selector works.
func TestMarkUnreadBySelector(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 5, "news@example.org")
	expectOK(t, e.run("mail", "mark", "--from", "news@example.org", "--read"))
	r := e.run("mail", "mark", "--from", "news@example.org", "--unread", "--json")
	expectOK(t, r)
	if done, _, _ := bulkOut(t, r); len(done) != 5 {
		t.Fatalf("%s", r.stdout)
	}
	for _, m := range g.Messages("me") {
		if m.From == "news@example.org" && m.IsRead {
			t.Fatalf("%+v", m)
		}
	}
}

// $search answers with REST ids; the CLI turns them into immutable ids, so a
// message keeps one ref whether found by listing or by search.
func TestSearchKeepsImmutableIDs(t *testing.T) {
	e, g, _ := mailEnv(t)
	newsletters(g, 3, "news@example.org")
	list := jsonOut(t, e.run("mail", "list", "--json"))["messages"].([]any)
	refs := map[string]string{}
	for _, m := range list {
		mm := m.(map[string]any)
		refs[mm["id"].(string)] = mm["ref"].(string)
	}
	found := jsonOut(t, e.run("mail", "search", "Issue", "--json"))["messages"].([]any)
	if len(found) != 3 {
		t.Fatalf("%d found", len(found))
	}
	for _, m := range found {
		mm := m.(map[string]any)
		id := mm["id"].(string)
		if strings.HasPrefix(id, testfake.RestIDPrefix) || refs[id] != mm["ref"] {
			t.Fatalf("search %v vs list %v", mm, refs[id])
		}
	}
	r := e.run("mail", "archive", "--search", "Issue", "--json")
	expectOK(t, r)
	done, _, _ := bulkOut(t, r)
	for _, d := range done {
		if id := d.(map[string]any)["id"].(string); strings.HasPrefix(id, testfake.RestIDPrefix) {
			t.Fatalf("bulk kept a REST id: %s", id)
		}
	}
	if len(done) != 3 {
		t.Fatalf("%d done", len(done))
	}
}
