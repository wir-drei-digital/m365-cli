package e2e

import (
	"strings"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

// writes counts the requests after n that change something.
func writes(g *testfake.Graph, n int) int {
	c := 0
	for _, r := range since(g, n) {
		if r.Method != "GET" {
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
