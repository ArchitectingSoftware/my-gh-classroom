package course

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

func fixClock(t *testing.T) {
	t.Helper()
	old := now
	now = func() time.Time { return time.Date(2027, 1, 2, 12, 0, 0, 0, time.UTC) }
	t.Cleanup(func() { now = old })
}

const (
	recent = "2027-01-01T12:00:00Z" // a day before fixClock: usable
	stale  = "2026-12-01T12:00:00Z" // a month before: expired
)

func membershipPath(login string) string { return "orgs/" + org + "/memberships/" + login }

func TestInstructorAddInvitesNewOwnerDryRun(t *testing.T) {
	s, f, out := newService(t, false)
	f.user("drew").fail("GET", membershipPath("drew"), errNotFound)
	if err := s.InstructorAdd("drew", "graders"); err != nil {
		t.Fatal(err)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("dry run made changes: %v", m)
	}
	if !strings.Contains(out.String(), "DRY RUN   would invite drew as an owner of "+org) {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstructorAddInvitesNewOwner(t *testing.T) {
	s, f, out := newService(t, true)
	f.user("drew").fail("GET", membershipPath("drew"), errNotFound).
		on("PUT", membershipPath("drew"), `{"state":"pending","role":"admin"}`)
	if err := s.InstructorAdd("drew", "graders"); err != nil {
		t.Fatal(err)
	}
	if got, want := f.mutations(), []string{"PUT " + membershipPath("drew")}; !reflect.DeepEqual(got, want) {
		t.Errorf("mutations = %v, want %v (no team change while pending)", got, want)
	}
	c, _ := f.find("PUT", membershipPath("drew"))
	if !reflect.DeepEqual(c.Fields, []string{"role=admin"}) {
		t.Errorf("fields = %v", c.Fields)
	}
	for _, want := range []string{"INVITED   drew as an owner", "accept at: https://github.com/orgs/" + org + "/invitation", "re-run this command"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

func TestInstructorAddSkipsUsableOwnerInvite(t *testing.T) {
	fixClock(t)
	s, f, out := newService(t, true)
	f.user("drew").on("GET", membershipPath("drew"), `{"state":"pending","role":"admin"}`).
		on("GET", "orgs/"+org+"/invitations", `[{"id":5,"login":"drew","role":"admin","created_at":"`+recent+`"}]`)
	if err := s.InstructorAdd("drew", "graders"); err != nil {
		t.Fatal(err)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("mutations = %v", m)
	}
	if !strings.Contains(out.String(), "SKIP      drew has already been invited as an owner") {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstructorAddReplacesMemberOrExpiredInvite(t *testing.T) {
	for _, tc := range []struct{ name, role, created, why string }{
		{"member invite", "direct_member", recent, "invited as a member"},
		{"expired owner invite", "admin", stale, "expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixClock(t)
			s, f, out := newService(t, true)
			f.user("drew").on("GET", membershipPath("drew"), `{"state":"pending","role":"member"}`).
				on("GET", "orgs/"+org+"/invitations", `[{"id":5,"login":"drew","role":"`+tc.role+`","created_at":"`+tc.created+`"}]`).
				on("DELETE", "orgs/"+org+"/invitations/5", "").
				on("PUT", membershipPath("drew"), `{"state":"pending"}`)
			if err := s.InstructorAdd("drew", "graders"); err != nil {
				t.Fatal(err)
			}
			want := []string{"DELETE orgs/" + org + "/invitations/5", "PUT " + membershipPath("drew")}
			if got := f.mutations(); !reflect.DeepEqual(got, want) {
				t.Errorf("mutations = %v, want %v", got, want)
			}
			if !strings.Contains(out.String(), "REINVITED drew") || !strings.Contains(out.String(), tc.why) {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}

func TestInstructorAddPromotesMemberAndAddsToTeam(t *testing.T) {
	s, f, out := newService(t, true)
	f.user("drew").team().
		on("GET", membershipPath("drew"), `{"state":"active","role":"member"}`).
		on("PUT", membershipPath("drew"), `{"state":"active","role":"admin"}`).
		on("GET", "orgs/"+org+"/teams/graders/members", `[]`).
		on("GET", "orgs/"+org+"/teams/graders/invitations", `[]`).
		on("PUT", "orgs/"+org+"/teams/graders/memberships/drew", `{"state":"active"}`)
	if err := s.InstructorAdd("drew", "graders"); err != nil {
		t.Fatal(err)
	}
	want := []string{"PUT " + membershipPath("drew"), "PUT orgs/" + org + "/teams/graders/memberships/drew"}
	if got := f.mutations(); !reflect.DeepEqual(got, want) {
		t.Errorf("mutations = %v, want %v", got, want)
	}
	for _, w := range []string{"PROMOTED  drew to owner", "ADDED     drew to 'graders'"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output missing %q:\n%s", w, out)
		}
	}
}

func TestInstructorAddExistingOwnerOnlyNeedsTeam(t *testing.T) {
	s, f, out := newService(t, true)
	f.user("drew").team().
		on("GET", membershipPath("drew"), `{"state":"active","role":"admin"}`).
		on("GET", "orgs/"+org+"/teams/graders/members", `[{"login":"drew"}]`)
	if err := s.InstructorAdd("drew", "graders"); err != nil {
		t.Fatal(err)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("mutations = %v", m)
	}
	for _, w := range []string{"SKIP      drew is already an owner", "SKIP      drew is already a member of 'graders'"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output missing %q:\n%s", w, out)
		}
	}
}

func TestInstructorAddWithoutTeamIsANote(t *testing.T) {
	s, f, out := newService(t, true)
	f.user("drew").on("GET", membershipPath("drew"), `{"state":"active","role":"admin"}`).
		fail("GET", "orgs/"+org+"/teams/graders", errNotFound)
	if err := s.InstructorAdd("drew", "graders"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "NOTE      team 'graders' does not exist") {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstructorRemoveGuards(t *testing.T) {
	s, f, _ := newService(t, true)
	f.on("GET", "user", `{"login":"prof"}`)
	if err := s.InstructorRemove("PROF"); err == nil || !strings.Contains(err.Error(), "refusing to remove yourself") {
		t.Errorf("self: err = %v", err)
	}

	s, f, _ = newService(t, true)
	f.on("GET", "user", `{"login":"prof"}`).
		on("GET", membershipPath("drew"), `{"state":"active","role":"admin"}`).
		on("GET", "orgs/"+org+"/members?role=admin", `[{"login":"drew"}]`)
	if err := s.InstructorRemove("drew"); err == nil || !strings.Contains(err.Error(), "only owner") {
		t.Errorf("last owner: err = %v", err)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("mutations = %v", m)
	}
}

func TestInstructorRemoveDemotesOwner(t *testing.T) {
	s, f, out := newService(t, true)
	f.on("GET", "user", `{"login":"prof"}`).
		on("GET", membershipPath("drew"), `{"state":"active","role":"admin"}`).
		on("GET", "orgs/"+org+"/members?role=admin", `[{"login":"drew"},{"login":"prof"}]`).
		on("PUT", membershipPath("drew"), `{"role":"member"}`)
	if err := s.InstructorRemove("drew"); err != nil {
		t.Fatal(err)
	}
	c, ok := f.find("PUT", membershipPath("drew"))
	if !ok || !reflect.DeepEqual(c.Fields, []string{"role=member"}) {
		t.Errorf("demote call = %+v", c)
	}
	if !strings.Contains(out.String(), "DEMOTED   drew") {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstructorRemoveCancelsPendingInvite(t *testing.T) {
	fixClock(t)
	s, f, out := newService(t, true)
	f.on("GET", "user", `{"login":"prof"}`).
		on("GET", membershipPath("drew"), `{"state":"pending","role":"admin"}`).
		on("GET", "orgs/"+org+"/invitations", `[{"id":5,"login":"drew","role":"admin","created_at":"`+recent+`"}]`).
		on("DELETE", "orgs/"+org+"/invitations/5", "")
	if err := s.InstructorRemove("drew"); err != nil {
		t.Fatal(err)
	}
	if got, want := f.mutations(), []string{"DELETE orgs/" + org + "/invitations/5"}; !reflect.DeepEqual(got, want) {
		t.Errorf("mutations = %v", got)
	}
	if !strings.Contains(out.String(), "CANCELLED invitation for drew") {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstructorListAndMessage(t *testing.T) {
	fixClock(t)
	s, f, out := newService(t, false)
	s.C.CourseTitle = "Systems Programming"
	s.C.Instructors = []string{"Dr. Brian Mitchell", "Prof. Drew Parkinson"}
	f.on("GET", "orgs/"+org+"/members?role=admin", `[{"login":"prof"}]`).
		on("GET", "orgs/"+org+"/invitations", `[
			{"id":5,"login":"drew","role":"admin","created_at":"`+recent+`"},
			{"id":6,"login":"ta","role":"direct_member","created_at":"`+recent+`"}
		]`)
	msgs, err := s.InstructorList(s.C.Instructors)
	if err != nil {
		t.Fatal(err)
	}
	got := out.String()
	for _, want := range []string{"Owners of " + org + " (1 active, 1 invited)", "  prof\n", "drew", "signed by (config \"instructors\"): Dr. Brian Mitchell, Prof. Drew Parkinson"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "  ta ") {
		t.Errorf("member invitations must not be listed as owners:\n%s", got)
	}
	if len(msgs) != 1 {
		t.Fatalf("messages = %d, want 1", len(msgs))
	}
	for _, want := range []string{"instructor for CS281: Systems Programming", "sign in to GitHub as drew", "Dr. Brian Mitchell and Prof. Drew Parkinson"} {
		if !strings.Contains(msgs[0].Body, want) {
			t.Errorf("message missing %q:\n%s", want, msgs[0].Body)
		}
	}
}
