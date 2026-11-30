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
