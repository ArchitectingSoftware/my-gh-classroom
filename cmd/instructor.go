package cmd

import (
	"fmt"
	"strings"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/spf13/cobra"
)

var instructorName string

func instructorCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "instructor",
		Short: "Manage instructors (organization owners)",
		Long: `Manage the classroom's instructors. On GitHub an instructor is an owner
of the course organization, which gives full access to every repository
and lets them run mgc against the organization themselves. Instructors
are also put on the grader team so they appear alongside the TAs.

With --name, the instructor's display name is also added to (or removed
from) the classroom's "instructors" list in config.json, which signs the
messages mgc writes with --message.`,
	}

	add := &cobra.Command{
		Use:   "add USERNAME",
		Short: "Invite someone as an owner of the organization and add them to the grader team",
		Long: `Invite a GitHub user as an owner of the course organization.

GitHub emails them an invitation, which they accept at
https://github.com/orgs/<org>/invitation while signed in. Re-run the
same command after they accept to add them to the grader team (GitHub
does not attach a team to a pending owner invitation). Re-running is
always safe: existing owners are skipped, an existing member is promoted,
and an expired or member-only invitation is replaced.

Dry run unless --apply.`,
		Example: `  mgc -c cs283 instructor add drewparkinson --name "Prof. Drew Parkinson"
  mgc -c cs283 --apply instructor add drewparkinson --name "Prof. Drew Parkinson"
  mgc -c cs283 --apply instructor add drewparkinson     # again, after they accept`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, a []string) error {
			if err := svc.InstructorAdd(a[0], activeConfig.GraderTeam); err != nil {
				return err
			}
			return updateInstructorNames(instructorName, true)
		},
	}
	add.Flags().StringVar(&instructorName, "name", "", `Also add this display name to the classroom's "instructors" in config.json, e.g. "Prof. Drew Parkinson"`)

	remove := &cobra.Command{
		Use:   "remove USERNAME",
		Short: "Make an owner a regular member again, or cancel their pending invitation",
		Long: `Demote an organization owner to a regular member, or cancel a pending
invitation. Their team memberships are left alone; remove them from the
grader team with 'mgc --apply team remove USERNAME' if needed. mgc will
not demote you or the organization's last owner.

Dry run unless --apply.`,
		Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, a []string) error {
			if err := svc.InstructorRemove(a[0]); err != nil {
				return err
			}
			return updateInstructorNames(instructorName, false)
		},
	}
	remove.Flags().StringVar(&instructorName, "name", "", `Also remove this display name from the classroom's "instructors" in config.json`)

	list := &cobra.Command{
		Use:   "list",
		Short: "List organization owners, pending owner invitations, and configured instructor names",
		Args:  cobra.NoArgs,
		RunE: func(c *cobra.Command, _ []string) error {
			msgs, err := svc.InstructorList(activeConfig.Instructors)
			if want, _ := c.Flags().GetBool("message"); want && err == nil {
				err = emitMessages(msgs, "no pending owner invitations that can still be accepted")
			}
			return err
		},
	}
	list.Flags().Bool("message", false, "Also write a ready-to-paste note for each pending owner invitation (saved to "+messagesFile+")")

	cmd.AddCommand(add, remove, list)
	return cmd
}

// updateInstructorNames adds (or removes) a display name in the active
// classroom's "instructors" list and saves the config. Matching is
// case-insensitive; an empty name does nothing. Dry run unless --apply.
func updateInstructorNames(name string, add bool) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil
	}
	cl := cfg.Classrooms[activeClassroom]
	idx := -1
	for i, n := range cl.Instructors {
		if strings.EqualFold(strings.TrimSpace(n), name) {
			idx = i
			break
		}
	}
	switch {
	case add && idx >= 0:
		fmt.Printf("SKIP      '%s' is already in the instructors for '%s'\n", name, activeClassroom)
		return nil
	case !add && idx < 0:
		fmt.Printf("SKIP      '%s' is not in the instructors for '%s'\n", name, activeClassroom)
		return nil
	}
	verb, prep := "add", "to"
	if !add {
		verb, prep = "remove", "from"
	}
	if !apply {
		fmt.Printf("DRY RUN   would %s '%s' %s the instructors for '%s' in %s\n", verb, name, prep, activeClassroom, configPath)
		return nil
	}
	names := append([]string{}, cl.Instructors...)
	if add {
		names = append(names, name)
	} else {
		names = append(names[:idx], names[idx+1:]...)
	}
	cl.Instructors = names
	cfg.Classrooms[activeClassroom] = cl
	if err := config.Save(configPath, cfg); err != nil {
		return err
	}
	fmt.Printf("UPDATED   instructors for '%s': %s\n", activeClassroom, strings.Join(names, ", "))
	return nil
}
