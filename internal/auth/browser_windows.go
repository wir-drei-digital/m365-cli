//go:build windows && !proxyonly

package auth

import (
	"golang.org/x/sys/windows"
)

// openBrowser opens u in the default browser through ShellExecute, the
// documented way to open a URL. It does not start rundll32 or cmd: a console
// program that hands a URL to rundll32 is a pattern malware uses, and
// Defender's machine-learning detection weighs it.
func openBrowser(u string) error {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(u)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}
