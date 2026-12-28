package course

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestStudentsIncludesInviteState(t *testing.T) {
	fixClock(t)
	s, f, _ := newService(t, false)
	f.repos(`[
		{"name":"cs281-bob","html_url":"u/bob","custom_properties":{"repo_type":"student","github_id":"Bob","student_name":"Bob B"}},
		{"name":"course-info"},
		{"name":"cs281-alice","html_url":"u/alice","custom_properties":{"repo_type":"student","github_id":"alice","student_name":"Alice A"}}
	]`).
		on("GET", repoPath("cs281-alice", "invitations"), `[]`).
		on("GET", repoPath("cs281-bob", "invitations"), `[{"id":9,"invitee":{"login":"Bob"},"created_at":"`+recent+`"}]`)
	rows, failed, err := s.Students()
	if err != nil || len(failed) != 0 {
		t.Fatalf("err = %v, failed = %v", err, failed)
	}
	if len(rows) != 2 || rows[0].Repo != "cs281-alice" || rows[1].Repo != "cs281-bob" {
		t.Fatalf("rows = %+v", rows)
	}
	if !rows[0].Accepted() || rows[0].Name != "Alice A" || rows[0].GitHubID != "alice" {
		t.Errorf("alice = %+v", rows[0])
	}
	if rows[1].Accepted() || rows[1].Invite.ID != "9" || rows[1].Invite.Expired {
		t.Errorf("bob = %+v invite=%+v", rows[1], rows[1].Invite)
	}
}

func TestStudentsReportsPerRepoFailures(t *testing.T) {
	s, f, _ := newService(t, false)
	f.repos(`[{"name":"cs281-alice","custom_properties":{"repo_type":"student","github_id":"alice"}}]`).
		fail("GET", repoPath("cs281-alice", "invitations"), errWithArgs("gh: Server Error (HTTP 500)"))
	rows, failed, err := s.Students()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || len(failed) != 1 || !strings.Contains(failed[0], "cs281-alice") {
		t.Errorf("rows = %+v, failed = %v", rows, failed)
	}
}

func TestStaffMergesOwnersGradersAndInvites(t *testing.T) {
	fixClock(t)
	s, f, _ := newService(t, false)
	f.team().
		on("GET", "orgs/"+org+"/members?role=admin", `[{"login":"prof"},{"login":"Drew"}]`).
		on("GET", "orgs/"+org+"/invitations", `[
			{"id":1,"login":"newprof","role":"admin","created_at":"`+recent+`"},
			{"id":2,"login":"ta2","role":"direct_member","created_at":"`+recent+`"}
		]`).
		on("GET", "orgs/"+org+"/teams/graders/members", `[{"login":"drew"},{"login":"ta1"}]`).
		on("GET", "orgs/"+org+"/teams/graders/invitations", `[{"id":2,"login":"ta2","created_at":"`+recent+`"}]`)
	rows, err := s.Staff()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	var order []string
	for _, r := range rows {
		state := r.Role()
		if r.Invite != nil {
			state += " (invited)"
		}
		got[strings.ToLower(r.Login)] = state
		order = append(order, strings.ToLower(r.Login))
	}
	want := map[string]string{
		"prof":    "owner",
		"drew":    "owner, grader",
		"newprof": "owner (invited)",
		"ta1":     "grader",
		"ta2":     "grader (invited)",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("staff = %v\nwant    %v", got, want)
	}
	if !reflect.DeepEqual(order, []string{"drew", "newprof", "prof", "ta1", "ta2"}) {
		t.Errorf("order = %v", order)
	}
}

func TestStaffWithoutGraderTeam(t *testing.T) {
	s, f, _ := newService(t, false)
	f.on("GET", "orgs/"+org+"/members?role=admin", `[{"login":"prof"}]`).
		on("GET", "orgs/"+org+"/invitations", `[]`).
		fail("GET", "orgs/"+org+"/teams/graders", errNotFound)
	rows, err := s.Staff()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Login != "prof" || !rows[0].Owner || rows[0].Grader {
		t.Errorf("rows = %+v", rows)
	}
}

func TestStudentDataReadsEachRepoOnce(t *testing.T) {
	fixClock(t)
	s, f, _ := newService(t, false)
	invite := func(login string) string {
		return `[{"id":9,"invitee":{"login":"` + login + `"},"created_at":"` + recent + `"}]`
	}
	f.repos(`[
		{"name":"cs281-bob","custom_properties":{"repo_type":"student","github_id":"bob","student_name":"Bob B"}},
		{"name":"cs281-alice","custom_properties":{"repo_type":"student","github_id":"alice","student_name":"Alice A"}},
		{"name":"cs281-broken","custom_properties":{"repo_type":"student","github_id":"broken"}},
		{"name":"cs281-untagged"},
		{"name":"course-info"},
		{"name":"starter","custom_properties":{"repo_type":"template"}}
	]`).
		on("GET", repoPath("cs281-alice", "invitations"), `[]`).
		on("GET", repoPath("cs281-bob", "invitations"), invite("bob")).
		on("GET", repoPath("cs281-untagged", "invitations"), invite("zed")).
		fail("GET", repoPath("cs281-broken", "invitations"), errWithArgs("gh: Server Error (HTTP 500)"))
	var reports []StudentData
	d, err := s.StudentData(func(p StudentData) { reports = append(reports, p) })
	if err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 5 { // one listing, four candidate repositories
		t.Errorf("made %d calls, want 5: %+v", len(f.calls), f.calls)
	}
	// Every student is listed at once, then the invitations fill in.
	if len(reports) != 5 {
		t.Fatalf("got %d progress reports, want 5", len(reports))
	}
	for i, p := range reports {
		unread := 0
		for _, r := range p.Students {
			if r.Unread {
				unread++
			}
		}
		if len(p.Students) != 3 || p.Checked != i || p.Total != 4 || (i == 0 && unread != 3) || (i == 4 && unread != 0) {
			t.Errorf("report %d = %+v", i, p)
		}
	}
	if d.Checked != 4 || d.Total != 4 {
		t.Errorf("finished with %d of %d checked", d.Checked, d.Total)
	}
	var repos []string
	for _, r := range d.Students {
		repos = append(repos, r.Repo)
	}
	if !reflect.DeepEqual(repos, []string{"cs281-alice", "cs281-bob", "cs281-broken"}) {
		t.Errorf("students = %v", repos)
	}
	if len(d.Invites) != 2 || d.Invites[0].Login != "bob" || d.Invites[1].Login != "zed" {
		t.Errorf("invites = %+v", d.Invites)
	}
	if len(d.Failed) != 1 || !strings.Contains(d.Students[2].InviteErr, "HTTP 500") {
		t.Errorf("failed = %v, broken = %+v", d.Failed, d.Students[2])
	}
}

func TestLastPushIgnoresSetup(t *testing.T) {
	repo := func(created, pushed string) map[string]any {
		return map[string]any{"name": "r", "created_at": created, "pushed_at": pushed}
	}
	const created = "2027-01-04T10:00:00Z"
	for _, c := range []struct {
		repo map[string]any
		want string
	}{
		{repo(created, "2027-01-04T10:00:05Z"), ""}, // mgc's README commit
		{repo(created, "2027-01-20T09:00:00Z"), "2027-01-20T09:00:00Z"},
		{map[string]any{"name": "r"}, ""},
		{map[string]any{"name": "r", "created_at": created, "pushed_at": nil}, ""},
	} {
		got := ""
		if p := newStudentRow(c.repo).LastPush; !p.IsZero() {
			got = p.Format(time.RFC3339)
		}
		if got != c.want {
			t.Errorf("%v: last push %q, want %q", c.repo, got, c.want)
		}
	}
}
