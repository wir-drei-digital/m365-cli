package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/config"
)

func TestStateWithoutConfigLocation(t *testing.T) {
	a := &app{res: &config.Resolved{Path: ""}}
	if a.throttle().Path != "" || a.refsIndex().Dir != "" {
		t.Fatal("no location: throttle memory off, refs in memory")
	}
	a.res.Path = filepath.Join(t.TempDir(), "config.json")
	if a.throttle().Path == "" || !strings.HasSuffix(a.refsIndex().Dir, filepath.Join("state", "refs")) {
		t.Fatal("state lives next to the config")
	}
}
