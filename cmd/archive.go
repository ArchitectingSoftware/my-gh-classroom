package cmd

import (
	"fmt"
	"strings"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
	"github.com/spf13/cobra"
)

// Student access choices for archive migrate. "read" maps to GitHub's
// "pull" permission.
const (
	studentAccessRead = "read"
	studentAccessNone = "none"
)

var (
	archiveStudentAccess  string
	archiveSkipCourseInfo bool
	archiveListCourse     string
	archiveListOffering   string
	archivePurgeYears     int
	archivePurgeConfirm   string
)

// notImplemented marks the archive subcommands that are designed but not
// built yet. They still validate their inputs, so the config and flags
// can be exercised now.
func notImplemented(name string) error {
	return fmt.Errorf("mgc %s is not implemented yet", name)
}

func archiveCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "archive",
		Short: "Move finished offerings to the archive organization and manage retention",
		Long: `Archive finished course offerings into one shared archive organization.

At the end of an offering, 'archive migrate' moves the active classroom's
student repositories (and a snapshot of its course-info repo) to the
archive organization, renamed <repo>-<offering> and archived read-only, so
the course organization is empty and ready for the next offering.

'archive purge' deletes archived repositories once they are older than
the configured retention period.

Configure the archive in config.json:

  "archive": {"organization": "drexel-systems-archive", "retention_years": 3}

and set "offering" (e.g. "wi26") on each classroom.`,
	}

	setup := &cobra.Command{
		Use:   "setup",
		Short: "Create mgc's custom repository properties in the archive organization",
		Long: `Create the custom repository properties mgc records on archived
repositories (repo_type, student_name, github_id, course, offering,
archived_on, source_org) in the archive organization. Existing
properties are left alone, so it is safe to re-run. Dry run unless
--apply.`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			org, err := cfg.ArchiveOrganization()
			if err != nil {
				return err
			}
			fmt.Printf("Archive organization: %s\n\n", org)
			return course.NewArchiver(org, apply).Setup()
		},
	}

	verify := &cobra.Command{
		Use:   "verify",
		Short: "Check that the archive organization is reachable and set up",
		Long: `Check that the archive organization exists, that you own it, and
that mgc's custom properties are defined. Also warns if the
organization's base permission lets every member see archived
repositories. Read-only.`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			org, err := cfg.ArchiveOrganization()
			if err != nil {
				return err
			}
			return course.NewArchiver(org, apply).Verify(cfg.Archive.Retention())
		},
	}

	migrate := &cobra.Command{
		Use:   "migrate",
		Short: "Move the active classroom's offering to the archive organization",
		Long: `Move the active classroom's student repositories to the archive
organization and leave the course organization ready for a new offering.

For each student repository (custom property repo_type=student) it will:
  1. cancel pending invitations
  2. set the student's access to --student-access (read or none)
  3. transfer the repository to the archive organization as <repo>-<offering>
  4. record course, offering, and archive date as custom properties
  5. archive it (read-only)

A copy of the course-info repository is archived as
<course-info>-<offering> unless --skip-course-info is given; the live
course-info repository stays in the course organization.

Dry run unless --apply.`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			org, err := cfg.ArchiveOrganization()
			if err != nil {
				return err
			}
			if err := validateStudentAccess(archiveStudentAccess); err != nil {
				return err
			}
			if activeConfig.Offering == "" {
				return fmt.Errorf(`classroom '%s' has no "offering"; set it (e.g. "wi26") before migrating`, activeClassroom)
			}
			example, err := config.ArchiveRepoName(config.NormalizeRepoPrefix(activeConfig.RepoPrefix)+"<github-id>", activeConfig.Offering)
			if err != nil {
				return err
			}
			fmt.Printf("Archive organization: %s\nOffering:             %s\nArchived names:       %s\nStudent access:       %s\n\n", org, activeConfig.Offering, example, archiveStudentAccess)
			return notImplemented("archive migrate")
		},
	}
	migrate.Flags().StringVar(&archiveStudentAccess, "student-access", studentAccessRead, "Student access after archiving: read or none")
	migrate.Flags().BoolVar(&archiveSkipCourseInfo, "skip-course-info", false, "Do not archive a snapshot of the course-info repository")

	list := &cobra.Command{
		Use:   "list",
		Short: "List repositories in the archive organization",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			if _, err := cfg.ArchiveOrganization(); err != nil {
				return err
			}
			return notImplemented("archive list")
		},
	}
	list.Flags().StringVar(&archiveListCourse, "course", "", "Only repositories from this course (e.g. CS472)")
	list.Flags().StringVar(&archiveListOffering, "offering", "", "Only repositories from this offering (e.g. wi26)")

	purge := &cobra.Command{
		Use:   "purge",
		Short: "Delete archived repositories older than the retention period",
		Long: `Delete repositories from the archive organization that were archived
more than --older-than years ago (default: the configured retention).

Only repositories that are archived and carry mgc's archive properties
are considered. Dry run unless --apply, and --apply also requires
--confirm with the archive organization's name. Deleting needs the
delete_repo scope: gh auth refresh -s delete_repo`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			org, err := cfg.ArchiveOrganization()
			if err != nil {
				return err
			}
			years := archivePurgeYears
			if years == 0 {
				years = cfg.Archive.Retention()
			}
			if years < 1 {
				return fmt.Errorf("--older-than must be at least 1 year")
			}
			if apply && !strings.EqualFold(archivePurgeConfirm, org) {
				return fmt.Errorf("purge permanently deletes repositories; add --confirm %s to proceed", org)
			}
			fmt.Printf("Archive organization: %s\nOlder than:           %d years\n\n", org, years)
			return notImplemented("archive purge")
		},
	}
	purge.Flags().IntVar(&archivePurgeYears, "older-than", 0, "Age in years (default: archive retention_years)")
	purge.Flags().StringVar(&archivePurgeConfirm, "confirm", "", "Archive organization name, required with --apply")

	cmd.AddCommand(setup, verify, migrate, list, purge)
	return cmd
}

func validateStudentAccess(v string) error {
	switch v {
	case studentAccessRead, studentAccessNone:
		return nil
	}
	return fmt.Errorf("invalid --student-access '%s'; use read or none", v)
}
