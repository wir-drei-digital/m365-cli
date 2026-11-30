//go:build !proxyonly

package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

func bodyCmd(args ...string) *cobra.Command {
	cmd := &cobra.Command{}
	addBodyFlags(cmd)
	cmd.Flags().Parse(args)
	return cmd
}

func TestReadBodySources(t *testing.T) {
	a := &app{lang: "en", stdin: strings.NewReader("from stdin\n")}
	if s, set, err := a.readBody(bodyCmd("--body", "literal")); s != "literal" || !set || err != nil {
		t.Fatal(s, set, err)
	}
	if _, set, err := a.readBody(bodyCmd("--body", "")); !set || err != nil {
		t.Fatal("an empty --body is still given")
	}
	if _, set, err := a.readBody(bodyCmd()); set || err != nil {
		t.Fatal("no body")
	}
	f := filepath.Join(t.TempDir(), "b.txt")
	os.WriteFile(f, []byte("Grüezi"), 0o600)
	if s, _, err := a.readBody(bodyCmd("--body-file", f)); s != "Grüezi" || err != nil {
		t.Fatal(s, err)
	}
	if s, _, err := a.readBody(bodyCmd("--body-file", "-")); s != "from stdin\n" || err != nil {
		t.Fatal(s, err)
	}
	if _, _, err := a.readBody(bodyCmd("--body", "x", "--body-file", f)); err == nil {
		t.Fatal("both sources")
	}
	if _, _, err := a.readBody(bodyCmd("--body-file", filepath.Join(t.TempDir(), "missing"))); err == nil {
		t.Fatal("missing file")
	}
	bad := filepath.Join(t.TempDir(), "latin1.txt")
	os.WriteFile(bad, []byte{'G', 0xfc, 'e'}, 0o600)
	if _, _, err := a.readBody(bodyCmd("--body-file", bad)); err == nil {
		t.Fatal("not UTF-8")
	}
}

func TestResolveMailbox(t *testing.T) {
	a := &app{lang: "en"}
	tg := target{name: "work", acct: &config.Account{Mailboxes: map[string]string{"office": "office@example.com"}}}
	for _, v := range []string{"office", "OFFICE@example.com"} {
		mb, err := a.resolveMailbox(tg, v)
		if err != nil || mb.alias != "office" || mb.address != "office@example.com" || mb.prefix() != "/users/office@example.com" {
			t.Fatalf("%s: %+v %v", v, mb, err)
		}
	}
	if mb, err := a.resolveMailbox(tg, ""); err != nil || mb.prefix() != "/me" {
		t.Fatal(mb, err)
	}
	_, err := a.resolveMailbox(tg, "other@example.com")
	if err == nil || !strings.Contains(err.Error(), "account.work.mailboxes.<alias>") {
		t.Fatal(err)
	}
	if _, err := a.resolveMailbox(target{}, "office"); err == nil {
		t.Fatal("no account, no mailboxes")
	}
}

// Folder resolution against the fake: well-known names need no request,
// display names are looked up once, ambiguity and absence are usage errors.
func TestFolderResolution(t *testing.T) {
	ta, g := riskApp(t, `{"send":false}`)
	g.SeedSample()
	ta.run("mail", "list", "--folder", "deleted").ok(t)
	ta.run("mail", "list", "--folder", "Projects").ok(t)
	e := ta.run("mail", "list", "--folder", "clients").wantErr(t, 2, "usage")
	if !strings.Contains(e["error"].(string), "2 folders") {
		t.Fatal(e)
	}
	ta.run("mail", "list", "--folder", "nope").wantErr(t, 2, "usage")
	var paths []string
	for _, r := range g.Requests() {
		paths = append(paths, r.Path)
	}
	want := []string{
		"/v1.0/me/mailFolders/deleteditems/messages",
		"/v1.0/me/mailFolders", "/v1.0/me/mailFolders/folder-projects/messages",
		"/v1.0/me/mailFolders", "/v1.0/me/mailFolders",
	}
	if strings.Join(paths, ",") != strings.Join(want, ",") {
		t.Fatalf("%v", paths)
	}
}

func TestMailLimitsInProcess(t *testing.T) {
	ta, g := riskApp(t, `{"send":false}`)
	g.SeedSample()
	ta.run("mail", "read", testfake.MsgLong).wantErr(t, 2, "refused")
	if o := ta.run("mail", "read", testfake.MsgLong, "--max-chars", "5319").ok(t); !strings.Contains(o.stdout, "Newsletter") {
		t.Fatal(o.stdout)
	}
	ta.run("mail", "read", testfake.MsgLong, "--max-chars", "0").wantErr(t, 2, "usage")
	ta.run("mail", "list", "--top", "0").wantErr(t, 2, "usage")
	ta.run("mail", "search", "x", "--top", "51").wantErr(t, 2, "usage")
}

func TestReadOnlyRefusesMailWrites(t *testing.T) {
	ta, g := riskApp(t, `{"send":false,"read_only":true}`)
	g.SeedSample()
	for _, args := range [][]string{
		{"mail", "draft", "--to", "a@example.com", "--subject", "s", "--body", "b"},
		{"mail", "reply", testfake.MsgReply, "--body", "b"},
		{"mail", "mark", testfake.MsgReply, "--read"},
		{"mail", "send", testfake.MsgReply, "--force"},
	} {
		e := ta.run(args...).wantErr(t, 2, "refused")
		if !strings.Contains(e["error"].(string), "policy.read_only") {
			t.Fatal(e)
		}
	}
	if len(g.Requests()) != 0 {
		t.Fatal("refusals sent requests")
	}
}

// --send raises both the class and the scopes of reply and forward.
func TestSendFlagInCatalog(t *testing.T) {
	m := newTestApp(t).run("commands", "--json").json(t)
	found := 0
	for _, c := range m["commands"].([]any) {
		e := c.(map[string]any)
		if e["command"] != "mail reply" && e["command"] != "mail forward" {
			continue
		}
		found++
		fc, _ := e["flag_class"].(map[string]any)
		fs, _ := e["flag_scopes"].(map[string]any)
		send, _ := fs["--send"].([]any)
		if fc["--send"] != "send" || len(send) != 1 || send[0] != config.ScopeMailSend {
			t.Fatalf("%v", e)
		}
	}
	if found != 2 {
		t.Fatal(found)
	}
}

// Errors around saving name the directory and the attachment number, never
// the attachment's name from the mail, also when the OS error carries it.
func TestSaveErrorsWithoutMailNames(t *testing.T) {
	a := &app{lang: "en"}
	dir := t.TempDir()
	target := filepath.Join(dir, "secret-name.pdf")
	for _, err := range []error{
		a.fileExists(3, target),
		a.writeFailed(3, target, &os.PathError{Op: "open", Path: target, Err: os.ErrPermission}),
	} {
		msg := err.Error()
		if strings.Contains(msg, "secret-name") || !strings.Contains(msg, "attachment 3") || !strings.Contains(msg, dir) {
			t.Fatalf("%q", msg)
		}
	}
}
