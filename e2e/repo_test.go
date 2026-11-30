package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/repocheck"
)

// This repository is public. No real tenant id, client id, address or token
// may land in it: every id is an all-zero placeholder and every address is
// at an example domain. This covers the working tree; tools/scanhistory
// covers the git history (CI and make check run both).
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
	for _, f := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if f == "" || f == "go.sum" || strings.HasPrefix(f, ".spikes/") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			continue // deleted in the working tree
		}
		for _, finding := range repocheck.Scan(string(raw)) {
			t.Errorf("%s: %s", f, finding)
		}
	}
}
