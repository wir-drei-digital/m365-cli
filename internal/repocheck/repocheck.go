// Package repocheck finds what must never land in this public repository:
// real tenant or client ids (any GUID that is not an all-zero placeholder),
// addresses outside the example domains, and JWT-shaped strings. gitleaks
// covers generic secrets; it does not know these.
package repocheck

import "regexp"

var (
	guid          = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	placeholder   = regexp.MustCompile(`^0{8}-0{4}-0{4}-0{4}-0{8}[0-9a-f]{4}$`)
	email         = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@([A-Za-z0-9\-]+\.)+[A-Za-z]{2,}`)
	allowedDomain = regexp.MustCompile(`(?i)@(example\.(com|org|net)|users\.noreply\.github\.com)$|^noreply@anthropic\.com$`)
	jwt           = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)
)

// Scan returns one message per finding in s.
func Scan(s string) []string {
	var out []string
	for _, m := range guid.FindAllString(s, -1) {
		if !placeholder.MatchString(m) {
			out = append(out, "GUID "+m+" is not a placeholder (use 00000000-0000-0000-0000-0000000000xx)")
		}
	}
	for _, m := range email.FindAllString(s, -1) {
		if !allowedDomain.MatchString(m) {
			out = append(out, "address "+m+" is not at an example domain")
		}
	}
	if jwt.MatchString(s) {
		out = append(out, "something shaped like a JWT")
	}
	return out
}
