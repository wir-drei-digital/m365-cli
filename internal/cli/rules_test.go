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
		{fwd, nil, ClassSend},   // only conditions change: still forwards
		{fwd, fwd, ClassSend},   // keeps forwarding
		{fwd, move, ClassWrite}, // stops forwarding
		{move, fwd, ClassSend},  // starts forwarding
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
}

func TestReplyLikeSubject(t *testing.T) {
	for s, want := range map[string]bool{"RE: Offer": true, "Aw: x": true, "FW: x": true, "Fwd: x": true, "WG: x": true,
		" re : x": true, "Report": false, "Rechnung": false, "": false, "SV: x": true} {
		if replyLikeSubject(s) != want {
			t.Fatalf("%q", s)
		}
	}
}
