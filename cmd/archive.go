package cmd

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
	"github.com/spf13/cobra"
)

// migrateResultsFile receives a copy of every applied migrate run's
// output, appended, as a record of what moved where (custom property
// values do not survive a transfer).
var migrateResultsFile = "migrate-results.txt"

var (
	archiveMigrateRepo    string
	archiveMigrateConfirm string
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
student repositories to the archive organization, renamed
<repo>-<offering> and archived read-only, so the course organization is
empty and ready for the next offering. Students lose access.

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

For each student repository (custom property repo_type=student) it:
  1. removes every collaborator, pending invitation, and team
     (students lose access; GitHub refuses the transfer otherwise)
  2. transfers it to the archive organization as <repo>-<offering>
  3. writes its custom properties plus course, offering, archived_on,
     and source_org (property values do not survive a transfer)
  4. archives it (read-only)

Repositories are handled one at a time; a failure is reported and the
run continues. The course-info repository and untagged repositories are
left alone.

Dry run unless --apply. --apply also requires --confirm with the course
organization's name, and appends the run's output to ` + migrateResultsFile + `.
Try one repository first with --repo NAME.`,
		Args: cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			org, err := cfg.ArchiveOrganization()
			if err != nil {
				return err
			}
			if activeConfig.Offering == "" {
				return fmt.Errorf(`classroom '%s' has no "offering"; set it (e.g. "wi26") before migrating`, activeClassroom)
			}
			example, err := config.ArchiveRepoName(config.NormalizeRepoPrefix(activeConfig.RepoPrefix)+"<github-id>", activeConfig.Offering)
			if err != nil {
				return err
			}
			if apply && !strings.EqualFold(archiveMigrateConfirm, activeConfig.Organization) {
				return fmt.Errorf("migrate removes students and moves repositories out of %s; add --confirm %s to proceed", activeConfig.Organization, activeConfig.Organization)
			}
			fmt.Printf("Archive organization: %s\nOffering:             %s\nArchived names:       %s\n\n", org, activeConfig.Offering, example)

			a := course.NewArchiver(org, apply)
			if apply {
				f, err := os.OpenFile(migrateResultsFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
				if err != nil {
					return fmt.Errorf("could not open %s: %w", migrateResultsFile, err)
				}
				defer f.Close()
				fmt.Fprintf(f, "\n=== %s  mgc archive migrate  classroom=%s  %s -> %s  offering=%s\n", time.Now().Format(time.RFC3339), activeClassroom, activeConfig.Organization, org, activeConfig.Offering)
				a.Out = io.MultiWriter(os.Stdout, f)
			}
			sum, err := a.Migrate(svc, course.MigrateOptions{Offering: activeConfig.Offering, Repo: archiveMigrateRepo})
			if apply {
				fmt.Printf("Results appended to %s\n", migrateResultsFile)
			}
			if err != nil {
				return err
			}
			if sum.Errors > 0 {
				return fmt.Errorf("%d of %d repositories had errors", sum.Errors, sum.Processed)
			}
			return nil
		},
	}
	migrate.Flags().StringVar(&archiveMigrateRepo, "repo", "", "Only migrate this student repository (e.g. cs472-jsmith42)")
	migrate.Flags().StringVar(&archiveMigrateConfirm, "confirm", "", "Course organization name, required with --apply")

	list := &cobra.Command{
		Use:   "list",
		Short: "List repositories in the archive organization",
		Args:  cobra.NoArgs,
		RunE: func(_ *cobra.Command, _ []string) error {
			org, err := cfg.ArchiveOrganization()
			if err != nil {
				return err
			}
			return course.NewArchiver(org, false).List(archiveListCourse, archiveListOffering)
		},
	}
	list.Flags().StringVar(&archiveListCourse, "course", "", "Only repositories from this course (e.g. CS472)")
	list.Flags().StringVar(&archiveListOffering, "offering", "", "Only repositories from this offering (e.g. wi26)")
	_ = list.RegisterFlagCompletionFunc("course", completeConfigValues(func(c config.Classroom) string { return c.CourseName }))
	_ = list.RegisterFlagCompletionFunc("offering", completeConfigValues(func(c config.Classroom) string { return c.Offering }))

	purge := &cobra.Command{
		Use: "purge",
		// Hidden until it is implemented; it validates its flags and stops.
		Hidden: true,
		Short:  "Delete archived repositories older than the retention period",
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
