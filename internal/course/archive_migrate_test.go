package course

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// migrateSetup returns a course Service and an Archiver sharing one fake.
// The course org (org) has two student repositories, the course-info
// repository, and an untagged repository.
func migrateSetup(t *testing.T, apply bool) (*Service, *Archiver, *fakeGH, *bytes.Buffer) {
	t.Helper()
	s, f, _ := newService(t, apply)
	var out bytes.Buffer
	a := &Archiver{GH: f, Org: archiveOrg, Apply: apply, Out: &out,
		Sleep: func(time.Duration) {},
		Now:   func() time.Time { return time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC) },
	}
	f.on("GET", "user", `{"login":"prof"}`).repos(`[
		{"name":"cs281-bob","custom_properties":{"repo_type":"student","github_id":"Bob","student_name":"Bob B"}},
		{"name":"course-info","custom_properties":{}},
		{"name":"cs281-alice","custom_properties":{"repo_type":"student","github_id":"alice","student_name":"Alice A"}},
		{"name":"scratch"}
	]`)
	return s, a, f, &out
}

// access routes the access checks for repo: one invitation, the student
// and the instructor as direct collaborators, and the grader team.
func (f *fakeGH) access(repo, student string) *fakeGH {
	return f.on("GET", repoPath(repo, "invitations"), `[{"id":77,"invitee":{"login":"late"}}]`).
		on("GET", repoPath(repo, "collaborators?affiliation=direct"), `[{"login":"prof"},{"login":"`+student+`"}]`).
		on("GET", repoPath(repo, "teams"), `[{"slug":"graders"}]`)
}

func archivePath(repo, rest string) string {
	p := "repos/" + archiveOrg + "/" + repo
	if rest != "" {
		p += "/" + rest
	}
	return p
}

func TestMigrateDryRun(t *testing.T) {
	s, a, f, out := migrateSetup(t, false)
	f.access("cs281-alice", "alice").access("cs281-bob", "Bob").
		fail("GET", archivePath("cs281-alice-wi26", ""), errNotFound).
		fail("GET", archivePath("cs281-bob-wi26", ""), errNotFound)
	sum, err := a.Migrate(s, MigrateOptions{Offering: "wi26"})
	if err != nil {
		t.Fatal(err)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("dry run made changes: %v", m)
	}
	if sum != (MigrateSummary{Processed: 2, Planned: 2}) {
		t.Errorf("summary = %+v", sum)
	}
	got := out.String()
	for _, want := range []string{
		"DRY RUN   would archive cs281-alice as test-archive/cs281-alice-wi26 (remove 1 collaborator(s), 1 invitation(s), 1 team(s)) [alice, Alice A]",
		"DRY RUN   would archive cs281-bob as test-archive/cs281-bob-wi26",
		"would archive 2 of 2",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "course-info") || strings.Contains(got, "scratch") {
		t.Errorf("non-student repositories must be left alone:\n%s", got)
	}
	if strings.Index(got, "cs281-alice") > strings.Index(got, "cs281-bob") {
		t.Errorf("repositories should be processed in name order:\n%s", got)
	}
}

func TestMigrateApplyOneRepo(t *testing.T) {
	s, a, f, out := migrateSetup(t, true)
	dest := archivePath("cs281-alice-wi26", "")
	f.seq("GET", repoPath("cs281-alice", "invitations"), reply{body: `[{"id":77}]`}, reply{body: `[]`}).
		seq("GET", repoPath("cs281-alice", "collaborators?affiliation=direct"),
			reply{body: `[{"login":"prof"},{"login":"alice"}]`}, reply{body: `[{"login":"prof"}]`}).
		on("GET", repoPath("cs281-alice", "teams"), `[{"slug":"graders"}]`).
		on("DELETE", repoPath("cs281-alice", "invitations/77"), "").
		on("DELETE", repoPath("cs281-alice", "collaborators/alice"), "").
		on("DELETE", teamRepoPath("cs281-alice"), "").
		on("POST", repoPath("cs281-alice", "transfer"), `{"full_name":"`+org+`/cs281-alice"}`).
		seq("GET", dest, reply{err: errNotFound}, reply{err: errNotFound}, reply{body: `{"owner":{"login":"test-archive"}}`}).
		on("PATCH", archivePath("cs281-alice-wi26", "properties/values"), "").
		on("PATCH", dest, `{"archived":true}`)

	sum, err := a.Migrate(s, MigrateOptions{Offering: "wi26", Repo: "CS281-Alice"})
	if err != nil {
		t.Fatal(err)
	}
	if sum != (MigrateSummary{Processed: 1, Archived: 1}) {
		t.Fatalf("summary = %+v\n%s", sum, out)
	}
	want := []string{
		"DELETE " + repoPath("cs281-alice", "invitations/77"),
		"DELETE " + repoPath("cs281-alice", "collaborators/alice"),
		"DELETE " + teamRepoPath("cs281-alice"),
		"POST " + repoPath("cs281-alice", "transfer"),
		"PATCH " + archivePath("cs281-alice-wi26", "properties/values"),
		"PATCH " + dest,
	}
	if got := f.mutations(); !reflect.DeepEqual(got, want) {
		t.Errorf("mutations:\n got %v\nwant %v", got, want)
	}
	tr, _ := f.find("POST", repoPath("cs281-alice", "transfer"))
	if !reflect.DeepEqual(tr.Fields, []string{"new_owner=test-archive", "new_name=cs281-alice-wi26"}) {
		t.Errorf("transfer fields = %v", tr.Fields)
	}
	pc, _ := f.find("PATCH", archivePath("cs281-alice-wi26", "properties/values"))
	var body struct {
		Properties []struct{ Property_name, Value string }
	}
	if err := json.Unmarshal(pc.Input, &body); err != nil {
		t.Fatal(err)
	}
	gotProps := map[string]string{}
	for _, p := range body.Properties {
		gotProps[p.Property_name] = p.Value
	}
	wantProps := map[string]string{
		"repo_type": "student", "github_id": "alice", "student_name": "Alice A",
		"course": "CS281", "offering": "wi26", "archived_on": "2026-12-14", "source_org": org,
	}
	if !reflect.DeepEqual(gotProps, wantProps) {
		t.Errorf("properties = %v, want %v", gotProps, wantProps)
	}
	if !strings.Contains(out.String(), "ARCHIVED  cs281-alice -> test-archive/cs281-alice-wi26 [alice, Alice A]") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMigrateSkipsExistingDestination(t *testing.T) {
	s, a, f, out := migrateSetup(t, true)
	f.on("GET", archivePath("cs281-alice-wi26", ""), `{"name":"cs281-alice-wi26"}`)
	sum, err := a.Migrate(s, MigrateOptions{Offering: "wi26", Repo: "cs281-alice"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 1 || len(f.mutations()) != 0 {
		t.Errorf("summary = %+v, mutations = %v", sum, f.mutations())
	}
	if !strings.Contains(out.String(), "already exists; not moved") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMigrateDoesNotTransferWhileAccessRemains(t *testing.T) {
	s, a, f, out := migrateSetup(t, true)
	f.fail("GET", archivePath("cs281-alice-wi26", ""), errNotFound).
		on("GET", repoPath("cs281-alice", "invitations"), `[]`).
		on("GET", repoPath("cs281-alice", "collaborators?affiliation=direct"), `[{"login":"alice"}]`).
		on("GET", repoPath("cs281-alice", "teams"), `[]`).
		on("DELETE", repoPath("cs281-alice", "collaborators/alice"), "")
	sum, err := a.Migrate(s, MigrateOptions{Offering: "wi26", Repo: "cs281-alice"})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Errors != 1 {
		t.Errorf("summary = %+v", sum)
	}
	if _, ok := f.find("POST", repoPath("cs281-alice", "transfer")); ok {
		t.Error("transferred while a collaborator remained")
	}
	if !strings.Contains(out.String(), "access remains after removal") {
		t.Errorf("output:\n%s", out)
	}
}

func TestMigrateReportsTransferThatNeverLands(t *testing.T) {
	s, a, f, out := migrateSetup(t, true)
	f.fail("GET", archivePath("cs281-alice-wi26", ""), errNotFound).
		on("GET", repoPath("cs281-alice", "invitations"), `[]`).
		on("GET", repoPath("cs281-alice", "collaborators?affiliation=direct"), `[]`).
		on("GET", repoPath("cs281-alice", "teams"), `[]`).
		on("POST", repoPath("cs281-alice", "transfer"), `{}`)
	sum, _ := a.Migrate(s, MigrateOptions{Offering: "wi26", Repo: "cs281-alice"})
	if sum.Errors != 1 {
		t.Errorf("summary = %+v", sum)
	}
	if !strings.Contains(out.String(), "did not appear") || !strings.Contains(out.String(), "[alice, Alice A]") {
		t.Errorf("output should explain and keep the student's details:\n%s", out)
	}
}

func TestMigrateUnknownRepo(t *testing.T) {
	s, a, _, _ := migrateSetup(t, true)
	_, err := a.Migrate(s, MigrateOptions{Offering: "wi26", Repo: "course-info"})
	if err == nil || !strings.Contains(err.Error(), "no student repository named 'course-info'") {
		t.Errorf("err = %v", err)
	}
}

func TestListArchivedFiltersAndFlagsUnarchived(t *testing.T) {
	a, f, out := newArchiver(t, false)
	f.on("GET", "orgs/"+archiveOrg+"/repos?per_page=100&page=1&type=all&sort=full_name&direction=asc", `[
		{"name":"cs281-alice-wi26","archived":true,"custom_properties":{"course":"CS281","offering":"wi26","github_id":"alice","student_name":"Alice A","archived_on":"2026-12-14"}},
		{"name":"cs281-bob-wi26","archived":false,"custom_properties":{"course":"CS281","offering":"wi26","github_id":"Bob"}},
		{"name":"cs472-carol-fa26","archived":true,"custom_properties":{"course":"CS472","offering":"fa26"}}
	]`)
	if err := a.List("cs281", ""); err != nil {
		t.Fatal(err)
	}
	got := out.String()
	if strings.Contains(got, "cs472-carol") {
		t.Errorf("course filter ignored:\n%s", got)
	}
	for _, want := range []string{"cs281-alice-wi26", "cs281-bob-wi26 *", "2 repositories", "1 not archived"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
}
