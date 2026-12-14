package repocheck

import "testing"

func TestScan(t *testing.T) {
	clean := []string{
		"tenant 00000000-0000-0000-0000-000000000001",
		"someone@example.com, office@example.org",
		"no secrets here",
	}
	for _, s := range clean {
		if f := Scan(s); len(f) != 0 {
			t.Errorf("%q: %v", s, f)
		}
	}
	// Split so this file does not trip the repository scan itself.
	dirty := []string{
		"client 1234abcd-1111-2222-3333-" + "444455556666",
		"mail someone@" + "invented-company.test",
		"token eyJhbGciOiJSUzI1NiJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIn0.c2lnbmF0dXJlLXZhbHVl",
	}
	for _, s := range dirty {
		if f := Scan(s); len(f) != 1 {
			t.Errorf("%q: %v", s, f)
		}
	}
}

// The commit attribution line of the coding agent uses a fixed no-reply
// address; any other address at that domain is still a finding.
func TestScanAllowsAttributionNoReply(t *testing.T) {
	if got := Scan("Co-Authored-By: Claude <noreply@anthropic.com>"); len(got) != 0 {
		t.Fatal(got)
	}
	if got := Scan("someone" + "@anthropic.com"); len(got) != 1 {
		t.Fatal(got)
	}
}
