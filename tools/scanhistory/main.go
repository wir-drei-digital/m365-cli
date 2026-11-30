// Command scanhistory runs the repository scan over the whole git history
// (every patch and commit message), so an id or address that was committed
// and later removed is still caught. Author and committer lines are not
// scanned: --format=%B prints only the message.
//
//	go run ./tools/scanhistory
package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/wir-drei-digital/m365-cli/internal/repocheck"
)

func main() {
	out, err := exec.Command("git", "log", "-p", "--format=commit-message:%n%B", "--no-color").Output()
	if err != nil {
		fmt.Fprintln(os.Stderr, "scanhistory: git log:", err)
		os.Exit(2)
	}
	findings := 0
	file := ""
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		line := sc.Text()
		if f, ok := strings.CutPrefix(line, "diff --git a/"); ok {
			file, _, _ = strings.Cut(f, " ")
			continue
		}
		if line == "commit-message:" {
			file = "(commit message)"
			continue
		}
		if file == "go.sum" {
			continue
		}
		for _, f := range repocheck.Scan(line) {
			findings++
			fmt.Printf("%s: %s\n", file, f)
		}
	}
	if err := sc.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "scanhistory: reading git log:", err)
		os.Exit(2)
	}
	if findings > 0 {
		fmt.Fprintf(os.Stderr, "scanhistory: %d finding(s) in the git history\n", findings)
		os.Exit(1)
	}
	fmt.Println("scanhistory: history is clean")
}
