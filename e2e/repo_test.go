package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// This repository is public. No real tenant id, client id, address or token
// may land in it: every id is an all-zero placeholder and every address is
// at an example domain. gitleaks in CI catches generic secrets; this test
// catches what gitleaks does not know about.
func TestNoRealIdentifiersInRepo(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", "ls-files", "--cached", "--others", "--exclude-standard")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		t.Skip("git not available")
	}
	guid := regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	placeholder := regexp.MustCompile(`^0{8}-0{4}-0{4}-0{4}-0{8}[0-9a-f]{4}$`)
	email := regexp.MustCompile(`[A-Za-z0-9._%+\-]+@([A-Za-z0-9\-]+\.)+[A-Za-z]{2,}`)
	allowedDomain := regexp.MustCompile(`(?i)@(example\.(com|org|net)|users\.noreply\.github\.com)$`)
	jwt := regexp.MustCompile(`eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}`)

	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f == "" || f == "go.sum" || strings.HasPrefix(f, ".spikes/") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue // deleted in the working tree
		}
		s := string(raw)
		for _, m := range guid.FindAllString(s, -1) {
			if !placeholder.MatchString(m) {
				t.Errorf("%s: GUID %s is not a placeholder (use 00000000-0000-0000-0000-0000000000xx)", f, m)
			}
		}
		for _, m := range email.FindAllString(s, -1) {
			if !allowedDomain.MatchString(m) {
				t.Errorf("%s: address %s is not at an example domain", f, m)
			}
		}
		if jwt.MatchString(s) {
			t.Errorf("%s: contains something shaped like a JWT", f)
		}
	}
}
