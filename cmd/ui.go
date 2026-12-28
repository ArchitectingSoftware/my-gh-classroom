package cmd

import (
	"fmt"
	"os"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/gh"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/ui"
	"github.com/spf13/cobra"
)

// Replaced in tests, which have no terminal.
var (
	runUI      = ui.Run
	isTerminal = func() bool {
		for _, f := range []*os.File{os.Stdin, os.Stdout} {
			if st, err := f.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
				return false
			}
		}
		return true
	}
)

func uiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "ui",
		Short: "Browse every classroom in a read-only dashboard",
		Long: `Browse students, staff, pending invitations, and archived repositories
for every classroom in your config, in a full-screen terminal dashboard.

The dashboard never changes anything. When something needs doing, such as
an expired invitation, it shows the mgc command to run yourself.

It opens on the classroom given with -c, or the default classroom.
Switching classes in the dashboard does not change the default.

Keys:
  ←→     move between the class list and the tabs
  ↑↓     move within a list
  enter  open a class, or show a row's details and commands
  /      filter the table (esc clears)
  p      show only people who have not accepted (Students and Staff)
  c      copy the selected row's command
  o      open the selected row on GitHub in your browser
  r      refresh what is on screen
  q      quit

Data is loaded the first time you look at it and kept until you press r.
Students are listed right away, and their invitation status fills in as
GitHub answers (one request per student).`,
		Example: `  mgc ui            # start on the default classroom
  mgc -c cs283 ui   # start on cs283`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if apply {
				return fmt.Errorf("mgc ui is read-only and does not take --apply")
			}
			if len(cfg.Classrooms) == 0 {
				return fmt.Errorf("no classrooms are configured in %s; add one with 'mgc classroom create'", configPath)
			}
			start := classroomAlias
			if start == "" {
				start = cfg.DefaultClassroom // "" opens "All classes"
			} else if _, err := cfg.Classroom(start); err != nil {
				return err
			}
			if !isTerminal() {
				return fmt.Errorf("mgc ui needs an interactive terminal; use commands such as 'mgc student list' in scripts")
			}
			src, err := ui.NewGitHubSource(cfg, gh.New())
			if err != nil {
				return err
			}
			command := []string{"mgc"}
			if f := rootCmd.PersistentFlags().Lookup("config"); f != nil && f.Changed {
				command = append(command, "--config", configPath)
			}
			return runUI(src, ui.Options{Start: start, Command: command})
		},
	}
}
