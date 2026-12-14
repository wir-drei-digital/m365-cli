package cli

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/api"
	"github.com/wir-drei-digital/m365-cli/internal/i18n"
)

func enT(key string, a ...any) string { return i18n.T(i18n.EN, key, a...) }

func TestRuleClassTable(t *testing.T) {
	toDeleted := func(f string) bool { return f == "deleted" }
	fwd := []any{map[string]any{"emailAddress": map[string]any{"address": "x@example.com", "name": "X"}}}
	for _, c := range []struct {
		name     string
		actions  map[string]any
		class    string
		forwards []string
		kind     string
	}{
		{"move", map[string]any{"moveToFolder": "Kunden"}, ClassWrite, nil, ""},
		{"others", map[string]any{"assignCategories": []any{"A"}, "markAsRead": true, "markImportance": "high",
			"stopProcessingRules": true, "copyToFolder": "deleted"}, ClassWrite, nil, ""},
		{"delete", map[string]any{"delete": true}, ClassDelete, nil, ""},
		{"delete false", map[string]any{"delete": false, "markAsRead": true}, ClassWrite, nil, ""},
		{"move to deleted", map[string]any{"moveToFolder": "deleted"}, ClassDelete, nil, ""},
		{"forward", map[string]any{"forwardTo": fwd}, ClassSend, []string{"x@example.com"}, ""},
		{"redirect", map[string]any{"redirectTo": fwd, "delete": true}, ClassSend, []string{"x@example.com"}, ""},
		{"as attachment", map[string]any{"forwardAsAttachmentTo": fwd}, ClassSend, []string{"x@example.com"}, ""},
		{"empty forward list", map[string]any{"forwardTo": []any{}, "markAsRead": true}, ClassWrite, nil, ""},
		{"permanent", map[string]any{"permanentDelete": true}, "", nil, api.KindRefused},
		{"empty", map[string]any{}, "", nil, api.KindValidation},
		{"unknown", map[string]any{"teleport": true}, "", nil, api.KindValidation},
		// A forward key with anything in it forwards; the guard never depends
		// on whether an address parses.
		{"odd address key", map[string]any{"forwardTo": []any{map[string]any{"emailAddress": map[string]any{"Address": "x@example.net"}}}}, "", nil, api.KindValidation},
		{"name only", map[string]any{"redirectTo": []any{map[string]any{"emailAddress": map[string]any{"name": "Chef"}}}}, "", nil, api.KindValidation},
		{"forward not a list", map[string]any{"forwardTo": "x@example.com"}, "", nil, api.KindValidation},
		{"forward null", map[string]any{"forwardTo": nil, "markAsRead": true}, ClassWrite, nil, ""},
		// Booleans are booleans.
		{"permanent as string", map[string]any{"permanentDelete": "true"}, "", nil, api.KindValidation},
		{"delete as number", map[string]any{"delete": float64(1)}, "", nil, api.KindValidation},
		{"permanent false", map[string]any{"permanentDelete": false, "markAsRead": true}, ClassWrite, nil, ""},
	} {
		check, err := classifyRule(c.actions, toDeleted, enT)
		if c.kind != "" {
			var e *api.Error
			if !errors.As(err, &e) || e.Kind != c.kind {
				t.Fatalf("%s: %v", c.name, err)
			}
			continue
		}
		if err != nil || check.Class != c.class || !reflect.DeepEqual(check.Forwards, c.forwards) {
			t.Fatalf("%s: %+v %v", c.name, check, err)
		}
		if len(c.forwards) > 0 && (len(check.Warnings) != 1 || !strings.Contains(check.Warnings[0], "x@example.com")) {
			t.Fatalf("%s: %v", c.name, check.Warnings)
		}
	}
}

// An update without actions keeps the old ones: their class counts.
// Enabling a forwarding rule is send.
func TestRuleUpdateClass(t *testing.T) {
	fwd := map[string]any{"forwardTo": []any{map[string]any{"emailAddress": map[string]any{"address": "x@example.com"}}}}
	move := map[string]any{"moveToFolder": "Kunden"}
	none := func(string) bool { return false }
	for _, c := range []struct {
		old, next map[string]any
		want      string
	}{
		{fwd, nil, ClassSend},  // only conditions change: still forwards
		{fwd, fwd, ClassSend},  // keeps forwarding
		{fwd, move, ClassSend}, // Graph may merge actions: the forward may stay
		{fwd, map[string]any{"forwardTo": []any{}, "moveToFolder": "Kunden"}, ClassWrite}, // clears it
		{move, fwd, ClassSend}, // starts forwarding
		{move, nil, ClassWrite},
	} {
		got, err := ruleUpdateClass(c.old, c.next, none, enT)
		if err != nil || got.Class != c.want {
			t.Fatalf("%v -> %v: %+v %v", c.old, c.next, got, err)
		}
	}
	if got, _ := classifyRule(fwd, none, enT); got.Class != ClassSend {
		t.Fatal("enable of a forwarding rule")
	}
	// An old rule the CLI cannot classify fails closed.
	odd := map[string]any{"teleport": true}
	if got, err := ruleUpdateClass(odd, nil, none, enT); err != nil || got.Class != ClassSend {
		t.Fatalf("unknown old action: %+v %v", got, err)
	}
}

// The list shows forwarding even when the rule would be refused or is odd.
func TestRuleFacts(t *testing.T) {
	none := func(string) bool { return false }
	evil := map[string]any{"forwardTo": []any{map[string]any{"emailAddress": map[string]any{"address": "x@example.net"}}}, "permanentDelete": true}
	f := ruleFacts(evil, none)
	if !f.forwards || !reflect.DeepEqual(f.to, []string{"x@example.net"}) || !f.deletes {
		t.Fatalf("%+v", f)
	}
	odd := map[string]any{"redirectTo": []any{map[string]any{"emailAddress": map[string]any{"name": "Chef"}}}}
	if f := ruleFacts(odd, none); !f.forwards || len(f.to) != 0 {
		t.Fatalf("%+v", f)
	}
	if f := ruleFacts(map[string]any{"moveToFolder": "deleted-id"}, func(s string) bool { return s == "deleted-id" }); !f.deletes || f.forwards {
		t.Fatalf("%+v", f)
	}
}

func TestReplyLikeSubject(t *testing.T) {
	for s, want := range map[string]bool{"RE: Offer": true, "Aw: x": true, "FW: x": true, "Fwd: x": true, "WG: x": true,
		" re : x": true, "Report": false, "Rechnung": false, "": false, "SV: x": true} {
		if replyLikeSubject(s) != want {
			t.Fatalf("%q", s)
		}
	}
}
