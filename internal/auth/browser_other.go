//go:build !windows && !proxyonly

package auth

import (
	"os/exec"
	"runtime"
)

// openBrowser opens u in the system browser. Its output is discarded so
// nothing reaches stdout.
func openBrowser(u string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.Command(name, u).Run()
}
