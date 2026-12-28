package course

import (
	"reflect"
	"strings"
	"testing"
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
