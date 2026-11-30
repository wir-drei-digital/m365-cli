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

// The CLDR time zone table is under the Unicode License v3: its text ships
// in the repository and in every release archive, and the generated file
// points to it.
func TestThirdPartyLicenses(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	read := func(f string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if lic := read("LICENSES/Unicode-3.0.txt"); !strings.Contains(lic, "UNICODE LICENSE V3") || !strings.Contains(lic, "SPDX-License-Identifier: Unicode-3.0") {
		t.Fatal("LICENSES/Unicode-3.0.txt is not the Unicode License v3")
	}
	if n := read("THIRD_PARTY_NOTICES.md"); !strings.Contains(n, "windowsZones.xml") || !strings.Contains(n, "release-47") ||
		!strings.Contains(n, "LICENSES/Unicode-3.0.txt") {
		t.Fatal("THIRD_PARTY_NOTICES.md must name CLDR release-47, windowsZones.xml and the license file")
	}
	if g := read("internal/tz/windowszones.go"); !strings.Contains(g, "LICENSES/Unicode-3.0.txt") || !strings.Contains(g, "THIRD_PARTY_NOTICES.md") {
		t.Fatal("the generated table must point to its license")
	}
	gr := read(".goreleaser.yaml")
	for _, f := range []string{"LICENSE", "THIRD_PARTY_NOTICES.md", "LICENSES/Unicode-3.0.txt"} {
		if strings.Count(gr, "- "+f+"\n") != 2 {
			t.Errorf(".goreleaser.yaml: both archives must include %s", f)
		}
	}
}
