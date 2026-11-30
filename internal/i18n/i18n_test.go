package i18n

import (
	"regexp"
	"strings"
	"testing"
)

var verbRe = regexp.MustCompile(`%(\[\d+\])?[-+# 0]*\d*(\.\d+)?[a-zA-Z%]`)

func verbs(s string) []string {
	var out []string
	for _, v := range verbRe.FindAllString(s, -1) {
		if v != "%%" {
			out = append(out, v)
		}
	}
	return out
}

// Every key exists in both languages with the same format verbs, German
// uses Swiss spelling, and no message carries an em dash.
func TestCatalogComplete(t *testing.T) {
	for _, k := range Keys() {
		en, okEN := Lookup(EN, k)
		de, okDE := Lookup(DE, k)
		if !okEN || !okDE || en == "" || de == "" {
			t.Errorf("%s: missing a language (en %v, de %v)", k, okEN, okDE)
			continue
		}
		if a, b := verbs(en), verbs(de); strings.Join(a, ",") != strings.Join(b, ",") {
			t.Errorf("%s: format verbs differ: en %v, de %v", k, a, b)
		}
		if strings.Contains(de, "ß") {
			t.Errorf("%s: German must use ss, not ß", k)
		}
		if strings.Contains(en, "—") || strings.Contains(de, "—") {
			t.Errorf("%s: no em dashes", k)
		}
		if len(catalog[k]) != 2 {
			t.Errorf("%s: unexpected languages %v", k, catalog[k])
		}
	}
}

func TestT(t *testing.T) {
	if got := T(DE, "config.saved", "lang"); got != "lang gespeichert" {
		t.Fatalf("de: %q", got)
	}
	if got := T("fr", "config.saved", "lang"); got != "lang saved" {
		t.Fatalf("fallback: %q", got)
	}
	if got := T(EN, "no.such.key"); got != "no.such.key" {
		t.Fatalf("unknown key: %q", got)
	}
}
