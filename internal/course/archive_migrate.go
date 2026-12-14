package course

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/gh"
)

// Transfers are asynchronous: GitHub accepts the request and moves the
// repository in the background. Migrate polls for the new location.
const (
	transferPollAttempts = 10
	transferPollInterval = 3 * time.Second
)

// MigrateOptions selects what Migrate moves.
type MigrateOptions struct {
	// Offering is appended to each repository name, e.g. "wi26".
	Offering string
	// Repo limits the run to one student repository (case-insensitive).
	// Empty means every student repository in the course organization.
	Repo string
}

// MigrateSummary tallies a Migrate run.
type MigrateSummary struct {
	Processed, Archived, Planned, Errors int
}

func (a *Archiver) sleep(d time.Duration) {
	if a.Sleep != nil {
		a.Sleep(d)
		return
	}
	time.Sleep(d)
}

func (a *Archiver) today() string {
	if a.Now != nil {
		return a.Now().Format("2006-01-02")
	}
	return time.Now().Format("2006-01-02")
}

// Migrate moves the course organization's student repositories (custom
// property repo_type=student) into the archive organization. For each
// repository it removes every collaborator, pending invitation, and team
// (GitHub refuses the transfer otherwise), transfers it as
// <repo>-<offering>, rewrites its custom properties (values do not survive
// a transfer) plus course, offering, archived_on and source_org, and
// archives it. Repositories are handled independently: a failure is
// reported and the run continues. Dry run unless Apply.
func (a *Archiver) Migrate(src *Service, opt MigrateOptions) (MigrateSummary, error) {
	var sum MigrateSummary
	if strings.EqualFold(src.C.Organization, a.Org) {
		return sum, fmt.Errorf("course organization and archive organization are both '%s'", a.Org)
	}
	var me map[string]any
	if err := a.json(&me, "api", "user"); err != nil {
		return sum, err
	}
	self := str(me["login"])

	repos, err := src.ListRepos()
	if err != nil {
		return sum, err
	}
	var targets []map[string]any
	for _, r := range repos {
		if !isStudentRepo(r) {
			continue
		}
		if opt.Repo != "" && !strings.EqualFold(str(r["name"]), opt.Repo) {
			continue
		}
		targets = append(targets, r)
	}
	if opt.Repo != "" && len(targets) == 0 {
		return sum, fmt.Errorf("no student repository named '%s' in %s", opt.Repo, src.C.Organization)
	}
	if len(targets) == 0 {
		a.printf("No student repositories in %s.\n", src.C.Organization)
		return sum, nil
	}
	sort.Slice(targets, func(i, j int) bool {
		return strings.ToLower(str(targets[i]["name"])) < strings.ToLower(str(targets[j]["name"]))
	})

	course := courseLabel(src.C)
	today := a.today()
	for _, r := range targets {
		sum.Processed++
		switch a.migrateOne(src, r, self, course, opt.Offering, today) {
		case ResultDryRun:
			sum.Planned++
		case "archived":
			sum.Archived++
		default:
			sum.Errors++
		}
	}
	if a.Apply {
		a.printf("\nArchived %d of %d student repositories to %s (%d errors).\n", sum.Archived, sum.Processed, a.Org, sum.Errors)
	} else {
		a.printf("\nDRY RUN: would archive %d of %d student repositories to %s (%d errors). Re-run with --apply to move them.\n", sum.Planned, sum.Processed, a.Org, sum.Errors)
	}
	return sum, nil
}

// migrateOne handles one repository and returns ResultDryRun, "archived",
// or "error". It prints exactly one status line.
func (a *Archiver) migrateOne(src *Service, r map[string]any, self, course, offering, today string) string {
	name := str(r["name"])
	props := repoProps(r)
	who := props["github_id"]
	if n := props["student_name"]; n != "" {
		who = fmt.Sprintf("%s, %s", who, n)
	}
	fail := func(format string, v ...any) string {
		a.printf("ERROR     %s: %s\n", name, fmt.Sprintf(format, v...))
		return "error"
	}

	dest, err := config.ArchiveRepoName(name, offering)
	if err != nil {
		return fail("%s", err)
	}
	switch err := a.json(&map[string]any{}, "api", fmt.Sprintf("repos/%s/%s", a.Org, dest)); {
	case err == nil:
		return fail("%s/%s already exists; not moved", a.Org, dest)
	case !gh.IsNotFound(err):
		return fail("could not check %s/%s: %s", a.Org, dest, concise(err))
	}

	invites, collabs, teams, err := a.repoAccess(src, name, self)
	if err != nil {
		return fail("could not read access: %s", concise(err))
	}
	access := fmt.Sprintf("remove %d collaborator(s), %d invitation(s), %d team(s)", len(collabs), len(invites), len(teams))
	if !a.Apply {
		a.printf("DRY RUN   would archive %s as %s/%s (%s) [%s]\n", name, a.Org, dest, access, who)
		return ResultDryRun
	}

	// 1. Remove access. GitHub refuses org-to-org transfers while any
	// collaborator or pending invitation remains.
	for _, id := range invites {
		if err := src.cancelRepoInvite(name, id); err != nil {
			return fail("could not cancel invitation %s: %s", id, concise(err))
		}
	}
	for _, login := range collabs {
		if _, err := src.GH.Run("api", "--method", "DELETE", fmt.Sprintf("repos/%s/%s/collaborators/%s", src.C.Organization, name, login)); err != nil && !gh.IsNotFound(err) {
			return fail("could not remove collaborator %s: %s", login, concise(err))
		}
	}
	for _, slug := range teams {
		if _, err := src.GH.Run("api", "--method", "DELETE", fmt.Sprintf("orgs/%s/teams/%s/repos/%s/%s", src.C.Organization, slug, src.C.Organization, name)); err != nil && !gh.IsNotFound(err) {
			return fail("could not remove team %s: %s", slug, concise(err))
		}
	}
	invites, collabs, _, err = a.repoAccess(src, name, self)
	if err != nil {
		return fail("could not re-check access: %s", concise(err))
	}
	if len(invites)+len(collabs) > 0 {
		return fail("access remains after removal (%d collaborator(s), %d invitation(s)); not moved", len(collabs), len(invites))
	}

	// 2. Transfer and wait for it to land.
	if _, err := src.GH.Run("api", "--method", "POST", fmt.Sprintf("repos/%s/%s/transfer", src.C.Organization, name), "-f", "new_owner="+a.Org, "-f", "new_name="+dest); err != nil {
		return fail("transfer refused (students already removed): %s", concise(err))
	}
	if !a.waitForRepo(dest) {
		return fail("transfer requested but %s/%s did not appear after %s; check it on GitHub, then set its properties and archive it [%s]", a.Org, dest, transferPollInterval*transferPollAttempts, who)
	}

	// 3. Record where it came from. Property values do not survive the
	// transfer, so the originals are written back with the archive ones.
	values := map[string]string{
		"repo_type":    props["repo_type"],
		"student_name": props["student_name"],
		"github_id":    props["github_id"],
		"course":       course,
		"offering":     offering,
		"archived_on":  today,
		"source_org":   src.C.Organization,
	}
	if err := a.setProperties(dest, values); err != nil {
		return fail("moved to %s/%s but could not set properties: %s [%s]", a.Org, dest, concise(err), who)
	}

	// 4. Archive (read-only).
	if _, err := a.GH.Run("api", "--method", "PATCH", fmt.Sprintf("repos/%s/%s", a.Org, dest), "-F", "archived=true"); err != nil {
		return fail("moved to %s/%s but could not archive it: %s", a.Org, dest, concise(err))
	}
	a.printf("ARCHIVED  %s -> %s/%s [%s]\n", name, a.Org, dest, who)
	return "archived"
}

// repoAccess returns the pending invitation IDs, direct collaborators
// (other than self), and team slugs of a course repository.
func (a *Archiver) repoAccess(src *Service, name, self string) (invites, collabs, teams []string, err error) {
	inv, err := src.PendingInvitations(name)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, i := range inv {
		invites = append(invites, idString(i["id"]))
	}
	var users []map[string]any
	if err := src.json(&users, "api", "--paginate", fmt.Sprintf("repos/%s/%s/collaborators?affiliation=direct", src.C.Organization, name)); err != nil {
		return nil, nil, nil, err
	}
	for _, u := range users {
		if login := str(u["login"]); !strings.EqualFold(login, self) {
			collabs = append(collabs, login)
		}
	}
	var ts []map[string]any
	if err := src.json(&ts, "api", "--paginate", fmt.Sprintf("repos/%s/%s/teams", src.C.Organization, name)); err != nil {
		return nil, nil, nil, err
	}
	for _, t := range ts {
		teams = append(teams, str(t["slug"]))
	}
	return invites, collabs, teams, nil
}

// waitForRepo polls until repo exists in the archive organization.
func (a *Archiver) waitForRepo(repo string) bool {
	for i := 0; i < transferPollAttempts; i++ {
		var v map[string]any
		err := a.json(&v, "api", fmt.Sprintf("repos/%s/%s", a.Org, repo))
		if err == nil {
			if owner, _ := v["owner"].(map[string]any); strings.EqualFold(str(owner["login"]), a.Org) {
				return true
			}
		}
		a.sleep(transferPollInterval)
	}
	return false
}

// setProperties writes custom property values to an archive repository,
// skipping empty ones, in a stable order.
func (a *Archiver) setProperties(repo string, values map[string]string) error {
	keys := make([]string, 0, len(values))
	for k, v := range values {
		if v != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	props := make([]map[string]string, 0, len(keys))
	for _, k := range keys {
		props = append(props, map[string]string{"property_name": k, "value": values[k]})
	}
	body, err := json.Marshal(map[string]any{"properties": props})
	if err != nil {
		return err
	}
	_, err = a.GH.RunInput(body, "api", "--method", "PATCH", fmt.Sprintf("repos/%s/%s/properties/values", a.Org, repo), "--input", "-")
	return err
}

// ArchivedRepo is one repository in the archive organization.
type ArchivedRepo struct {
	Name, Course, Offering, GitHubID, StudentName, ArchivedOn string
	Archived                                                  bool
}

// ListArchived returns the archive organization's repositories, filtered
// by course and offering (case-insensitive; empty matches all).
func (a *Archiver) ListArchived(course, offering string) ([]ArchivedRepo, error) {
	var out []ArchivedRepo
	for page := 1; ; page++ {
		var data []map[string]any
		if err := a.json(&data, "api", fmt.Sprintf("orgs/%s/repos?per_page=100&page=%d&type=all&sort=full_name&direction=asc", a.Org, page)); err != nil {
			return nil, err
		}
		for _, r := range data {
			p := repoProps(r)
			if course != "" && !strings.EqualFold(p["course"], course) {
				continue
			}
			if offering != "" && !strings.EqualFold(p["offering"], offering) {
				continue
			}
			archived, _ := r["archived"].(bool)
			out = append(out, ArchivedRepo{
				Name: str(r["name"]), Course: p["course"], Offering: p["offering"],
				GitHubID: p["github_id"], StudentName: p["student_name"], ArchivedOn: p["archived_on"],
				Archived: archived,
			})
		}
		if len(data) < 100 {
			break
		}
	}
	return out, nil
}

// List prints the archive organization's repositories.
func (a *Archiver) List(course, offering string) error {
	repos, err := a.ListArchived(course, offering)
	if err != nil {
		return err
	}
	if len(repos) == 0 {
		a.printf("No matching repositories in %s.\n", a.Org)
		return nil
	}
	a.printf("%-36s %-8s %-10s %-11s %-20s %s\n", "REPOSITORY", "COURSE", "OFFERING", "ARCHIVED ON", "GITHUB ID", "STUDENT")
	unarchived := 0
	for _, r := range repos {
		name := r.Name
		if !r.Archived {
			name += " *"
			unarchived++
		}
		a.printf("%-36s %-8s %-10s %-11s %-20s %s\n", name, dash(r.Course), dash(r.Offering), dash(r.ArchivedOn), dash(r.GitHubID), r.StudentName)
	}
	a.printf("\n%d repositories in %s.\n", len(repos), a.Org)
	if unarchived > 0 {
		a.printf("* %d not archived (read-write): check them, e.g. a migrate that stopped partway or an open grant.\n", unarchived)
	}
	return nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
