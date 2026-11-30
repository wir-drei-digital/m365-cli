package cli

import (
	"fmt"
	"strings"

	"github.com/spf13/cobra"
)

// Version is the released version, set via -ldflags at build time.
var Version = "dev"

func (a *app) versionCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: lookupSpec("version").Summary,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Version string `json:"version"`
					Build   string `json:"build"`
				}{Version, buildName()})
			}
			a.println("m365 %s", Version)
			return nil
		},
	}
}

func buildName() string {
	if proxyOnlyBuild {
		return "proxyonly"
	}
	return "default"
}

func (a *app) commandsCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "commands",
		Short: lookupSpec("commands").Summary,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Commands []Spec `json:"commands"`
				}{registry})
			}
			width := 0
			for _, s := range registry {
				if s.Method != "" {
					width = max(width, len(s.Method)+1+len(s.Path))
				}
			}
			for _, s := range registry {
				graph := ""
				if s.Method != "" {
					graph = s.Method + " " + s.Path
				}
				line := fmt.Sprintf("%-18s %-8s %-*s %s", s.Command, s.Class, width, graph, strings.Join(s.Scopes, " "))
				fmt.Fprintln(a.stdout, strings.TrimRight(line, " "))
			}
			return nil
		},
	}
}
