package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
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

	// Calendar: the week comes back with event refs and RFC 3339 times,
	// and free/busy works for the signed-in user. Only counts are logged.
	week, code := run("week", "--json")
	if code != 0 && week["kind"] != "incomplete" {
		t.Fatalf("week: exit %d, kind %v", code, week["kind"])
	}
	if code == 0 {
		evs, _ := week["events"].([]any)
		t.Logf("week: %d events", len(evs))
		for _, raw := range evs {
			ev, _ := raw.(map[string]any)
			ref, _ := ev["ref"].(string)
			start, _ := ev["start"].(string)
			if !strings.Contains(ref, "/e") || ev["id"] == "" {
				t.Fatal("week: an event without ref or id")
			}
			if _, err := time.Parse(time.RFC3339, start); err != nil {
				t.Fatal("week: start is not RFC 3339")
			}
		}
	}
	if addr, _ := me["mail"].(string); addr != "" {
		fb, code := run("freebusy", "--user", addr, "--from", "today", "--to", "+1", "--json")
		if code != 0 {
			t.Fatalf("freebusy: exit %d, kind %v", code, fb["kind"])
		}
		scheds, _ := fb["schedules"].([]any)
		if len(scheds) != 1 {
			t.Fatalf("freebusy: %d schedules", len(scheds))
		}
		s, _ := scheds[0].(map[string]any)
		busy, _ := s["busy"].([]any)
		_, failed := s["error"]
		t.Logf("freebusy: %d busy blocks, error reported: %v", len(busy), failed)
	}

	// Mail: refs come back, and the newest message reads as text. Only
	// counts and lengths are logged, never content.
	list, code := run("mail", "list", "--top", "3", "--json")
	if code != 0 {
		t.Fatalf("mail list: exit %d, kind %v", code, list["kind"])
	}
	msgs, _ := list["messages"].([]any)
	t.Logf("mail list: %d messages", len(msgs))
	if len(msgs) == 0 {
		return
	}
	first, _ := msgs[0].(map[string]any)
	ref, _ := first["ref"].(string)
	if ref == "" || first["id"] == "" {
		t.Fatal("mail list: missing ref or id")
	}
	read, code := run("mail", "read", ref, "--json", "--max-chars", "30000")
	if code != 0 && read["kind"] == "refused" {
		t.Log("mail read: longer than 30,000 characters, refused as designed")
		return
	}
	if code != 0 {
		t.Fatalf("mail read: exit %d, kind %v", code, read["kind"])
	}
	text, _ := read["text"].(string)
	t.Logf("mail read: %d characters from %v", len([]rune(text)), read["text_source"])
}
