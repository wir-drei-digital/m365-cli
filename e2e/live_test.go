package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestLiveReadOnly runs against a real Microsoft 365 account and is skipped
// unless M365_LIVE=1. It uses the developer's own configuration (M365_CONFIG,
// M365_ACCOUNT and friends come from the environment, never from the repo),
// forces M365_READ_ONLY=1, and prints no personal data: on failure it shows
// the error kind only.
//
// Run manually after `m365 auth login`:
//
//	M365_LIVE=1 M365_ACCOUNT=<name> go test ./e2e -run TestLive -v
func TestLiveReadOnly(t *testing.T) {
	if os.Getenv("M365_LIVE") != "1" {
		t.Skip("set M365_LIVE=1 to run against a real account")
	}
	run := func(args ...string) (map[string]any, int) {
		cmd := exec.Command(binDefault, args...)
		cmd.Env = append(os.Environ(), "M365_READ_ONLY=1")
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		err := cmd.Run()
		code := 0
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
		var m map[string]any
		src := stdout.String()
		if code != 0 {
			src = stderr.String()
		}
		if json.Unmarshal([]byte(src), &m) != nil {
			t.Fatalf("%v: output is not JSON", args)
		}
		return m, code
	}

	st, code := run("auth", "status")
	if code != 0 || st["signed_in"] != true {
		t.Fatalf("auth status: exit %d, signed_in %v, missing %v", code, st["signed_in"], st["missing"])
	}
	me, code := run("me", "--json")
	if code != 0 {
		t.Fatalf("me: exit %d, kind %v", code, me["kind"])
	}
	if me["id"] == "" || me["user_principal_name"] == "" {
		t.Fatal("me: empty fields")
	}
}
