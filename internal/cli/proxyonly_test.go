//go:build proxyonly

package cli

import (
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/testfake"
)

func defaultTestLocal(*testing.T, *app) {}

// The proxyonly build is always in proxy mode, whatever M365_MODE says, and
// refuses everything that would sign in or hold a token.
func TestProxyOnlyBuild(t *testing.T) {
	g := testfake.NewGraph()
	defer g.Close()
	ta := newTestApp(t, "M365_MODE=local", "M365_URL="+g.URL())
	m := ta.run("auth", "status").json(t)
	if m["mode"] != "proxy" || m["build"] != "proxyonly" {
		t.Fatalf("status %v", m)
	}
	ta.run("auth", "login").wantErr(t, 2, "refused")
	ta.run("auth", "logout").wantErr(t, 2, "refused")
	if m := ta.run("me", "--json").json(t); m["display_name"] != "Test User" {
		t.Fatalf("me %v", m)
	}
	for _, r := range g.Requests() {
		if r.Authorization != "" {
			t.Fatal("no Authorization header")
		}
	}
	ta.env["M365_URL"] = ""
	ta.run("me").wantErr(t, 1, "auth")
}
