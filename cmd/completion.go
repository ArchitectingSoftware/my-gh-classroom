package cmd

import (
	"sort"
	"strings"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/spf13/cobra"
)

// Shell completion. Cobra provides 'mgc completion bash|zsh|fish|powershell';
// these functions add mgc-specific suggestions drawn from the local config
// only, never from GitHub, so pressing Tab stays instant.

// skipsConfig reports whether cmd runs without loading config.json:
// version and init work anywhere, and completion must never fail or print
// anything besides its suggestions.
func skipsConfig(cmd *cobra.Command) bool {
	for c := cmd; c != nil; c = c.Parent() {
		switch c.Name() {
		case "version", "init", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
			return true
		}
	}
	return false
}

// completionConfig loads the config for a completion request. Flags are
// parsed by then, so --config is honored. Any error means no suggestions.
func completionConfig() (config.Config, bool) {
	c, err := config.Load(config.ResolvePath(configPath))
	return c, err == nil
}

// completeClassrooms suggests classroom aliases, described by their
// organization and course.
func completeClassrooms(_ *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	c, ok := completionConfig()
	if !ok {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	var out []string
	for _, alias := range c.ClassroomAliases() {
		if !strings.HasPrefix(alias, toComplete) {
			continue
		}
		cl := c.Classrooms[alias]
		desc := cl.Organization
		if cl.CourseName != "" {
			desc = cl.CourseName + " · " + desc
		}
		out = append(out, alias+"\t"+desc)
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// completeConfigValues suggests the distinct values of one classroom field
// (e.g. every configured offering), for archive filters.
func completeConfigValues(field func(config.Classroom) string) cobra.CompletionFunc {
	return func(_ *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		c, ok := completionConfig()
		if !ok {
			return nil, cobra.ShellCompDirectiveNoFileComp
		}
		seen := map[string]bool{}
		var out []string
		for _, cl := range c.Classrooms {
			v := strings.TrimSpace(field(cl))
			if v != "" && !seen[v] && strings.HasPrefix(strings.ToLower(v), strings.ToLower(toComplete)) {
				seen[v] = true
				out = append(out, v)
			}
		}
		sort.Strings(out)
		return out, cobra.ShellCompDirectiveNoFileComp
	}
}

// completeCSV limits file completion to .csv files (roster import).
func completeCSV(_ *cobra.Command, args []string, _ string) ([]string, cobra.ShellCompDirective) {
	if len(args) > 0 {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	return []string{"csv"}, cobra.ShellCompDirectiveFilterFileExt
}
