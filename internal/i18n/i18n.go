// Package i18n holds every user-facing message in English and German. The
// wording is not part of the public API; error kinds are.
package i18n

import "fmt"

// Languages.
const (
	EN = "en"
	DE = "de"
)

// T returns the message for key in lang, formatted with args. Unknown
// languages fall back to English; an unknown key returns the key itself so a
// missing entry is visible rather than empty.
func T(lang, key string, args ...any) string {
	m, ok := catalog[key]
	if !ok {
		if len(args) > 0 {
			return key + fmt.Sprint(args...)
		}
		return key
	}
	s, ok := m[lang]
	if !ok {
		s = m[EN]
	}
	if len(args) == 0 {
		return s
	}
	return fmt.Sprintf(s, args...)
}

// Keys returns every message key (for tests).
func Keys() []string {
	keys := make([]string, 0, len(catalog))
	for k := range catalog {
		keys = append(keys, k)
	}
	return keys
}

// Lookup returns the raw template for key in lang (for tests).
func Lookup(lang, key string) (string, bool) {
	s, ok := catalog[key][lang]
	return s, ok
}
