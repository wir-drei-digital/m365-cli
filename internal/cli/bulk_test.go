package cli

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestColorMap(t *testing.T) {
	for name, want := range map[string]string{"red": "preset0", "Orange": "preset1", "blue": "preset7",
		"dark cranberry": "preset24", "grey": "preset12", "darkgrey": "preset13"} {
		if got, ok := presetOf(name); !ok || got != want {
			t.Fatalf("%s: %s %v", name, got, ok)
		}
	}
	if _, ok := presetOf("mauve"); ok {
		t.Fatal("mauve")
	}
	if colorOf("preset9") != "cranberry" || colorOf("none") != "none" || colorOf("preset25") != "none" {
		t.Fatal(colorOf("preset9"))
	}
}

func TestSelectorQuery(t *testing.T) {
	q := selector{From: []string{"a@example.com", "o'neil@example.com"}, Unread: true,
		Before: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}.query()
	f := q.Get("$filter")
	if !strings.HasPrefix(f, "receivedDateTime ge 1900-01-01T00:00:00Z and receivedDateTime lt 2026-12-01T00:00:00Z and isRead eq false and (") ||
		!strings.Contains(f, "from/emailAddress/address eq 'o''neil@example.com'") || q.Get("$orderby") != "receivedDateTime desc" {
		t.Fatal(f)
	}
	// A domain is matched on the client: Graph has no endswith for messages.
	q = selector{From: []string{"a@example.com", "@example.org"}}.query()
	if strings.Contains(q.Get("$filter"), "from/") {
		t.Fatal(q.Get("$filter"))
	}
	q = selector{Search: `offer "x"`}.query()
	if q.Get("$filter") != "" || q.Get("$orderby") != "" || q.Get("$search") != `"offer x"` {
		t.Fatal(q)
	}
	sel := selector{From: []string{"@example.org"}, Subject: "Rechnung"}
	msg := func(addr, subj string) graphMessage {
		return graphMessage{From: &graphAddress{EmailAddress: struct {
			Name    string `json:"name"`
			Address string `json:"address"`
		}{"", addr}}, Subject: subj}
	}
	if !sel.matches(msg("Billing@Example.org", "Ihre RECHNUNG")) || sel.matches(msg("x@example.org"+".evil", "Rechnung")) ||
		sel.matches(msg("x@sub-"+"example.org", "Rechnung")) {
		t.Fatal("matches")
	}
}

func TestRemainingJSON(t *testing.T) {
	for _, c := range []struct {
		r    remainingCount
		want string
	}{{remainingCount{N: 7}, "7"}, {remainingCount{N: 5000, More: true}, `"more"`}} {
		raw, _ := json.Marshal(c.r)
		if string(raw) != c.want {
			t.Fatal(string(raw))
		}
	}
}
