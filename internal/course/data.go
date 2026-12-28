package course

import (
	"fmt"
	"sort"
	"strings"
)

// Data functions: what the CLI prints and the TUI displays, without the
// printing. Each makes only read (GET) calls.

// StudentRow is one student repository.
type StudentRow struct {
	Repo, Name, GitHubID, URL string
	// Invite is the student's pending repository invitation, or nil once
	// they have accepted (or if none was sent).
	Invite *Invite
}

// Accepted reports whether the student has no pending invitation.
func (r StudentRow) Accepted() bool { return r.Invite == nil }

// studentRepos returns the organization's student repositories sorted by
// name, and how many other repositories there are.
func (s *Service) studentRepos() (students []map[string]any, others int, err error) {
	repos, err := s.ListRepos()
	if err != nil {
		return nil, 0, err
	}
	for _, r := range repos {
		if isStudentRepo(r) {
			students = append(students, r)
		}
	}
	sort.Slice(students, func(i, j int) bool { return str(students[i]["name"]) < str(students[j]["name"]) })
	return students, len(repos) - len(students), nil
}

// Students returns every student repository with its invitation state.
// It reads each repository's invitations, so it makes one call per
// student; failures are returned per repository rather than stopping.
func (s *Service) Students() (rows []StudentRow, failed []string, err error) {
	repos, _, err := s.studentRepos()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range repos {
		name, id, url := studentRow(r)
		row := StudentRow{Repo: str(r["name"]), Name: name, GitHubID: id, URL: url}
		invs, err := s.repoInvites(r)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %s", row.Repo, concise(err)))
		} else if len(invs) > 0 {
			inv := invs[0]
			row.Invite = &inv
		}
		rows = append(rows, row)
	}
	return rows, failed, nil
}

// StudentInvites returns pending invitations on student (and untagged)
// repositories, sorted by student name.
func (s *Service) StudentInvites() (invites []Invite, failed []string, err error) {
	repos, err := s.ListRepos()
	if err != nil {
		return nil, nil, err
	}
	for _, r := range s.candidateRepos(repos) {
		invs, err := s.repoInvites(r)
		if err != nil {
			failed = append(failed, fmt.Sprintf("%s: %s", str(r["name"]), concise(err)))
			continue
		}
		invites = append(invites, invs...)
	}
	sort.Slice(invites, func(i, j int) bool {
		if a, b := strings.ToLower(invites[i].Name), strings.ToLower(invites[j].Name); a != b {
			return a < b
		}
		return invites[i].Login < invites[j].Login
	})
	return invites, failed, nil
}

// StaffRow is one instructor or grader.
type StaffRow struct {
	Login  string
	Owner  bool // organization owner (instructor)
	Grader bool // on the grader team
	// Invite is a pending invitation (as owner or to the grader team), or
	// nil once accepted.
	Invite *Invite
}

// Role describes the row for display, e.g. "owner, grader".
func (r StaffRow) Role() string {
	var parts []string
	if r.Owner {
		parts = append(parts, "owner")
	}
	if r.Grader {
		parts = append(parts, "grader")
	}
	return strings.Join(parts, ", ")
}

// Staff returns organization owners and grader team members, including
// pending invitations, sorted by login. A missing grader team is not an
// error: the rows then list owners only.
func (s *Service) Staff() ([]StaffRow, error) {
	byLogin := map[string]*StaffRow{}
	get := func(login string) *StaffRow {
		key := strings.ToLower(login)
		if r, ok := byLogin[key]; ok {
			return r
		}
		r := &StaffRow{Login: login}
		byLogin[key] = r
		return r
	}

	owners, err := s.owners()
	if err != nil {
		return nil, err
	}
	for _, o := range owners {
		get(o).Owner = true
	}
	orgInvs, err := s.orgInvites()
	if err != nil {
		return nil, err
	}
	for _, i := range orgInvs {
		if i.Role == "admin" && i.Login != "" {
			r := get(i.Login)
			r.Owner = true
			inv := i.Invite
			r.Invite = &inv
		}
	}

	if _, ok, err := s.TeamGet(s.C.GraderTeam); err != nil {
		return nil, err
	} else if ok {
		members, err := s.TeamMembers(s.C.GraderTeam)
		if err != nil {
			return nil, err
		}
		for _, m := range members {
			get(str(m["login"])).Grader = true
		}
		teamInvs, err := s.TeamInvites(s.C.GraderTeam)
		if err != nil {
			return nil, err
		}
		for _, i := range teamInvs {
			who := i.Login
			if who == "" {
				who = i.Email
			}
			r := get(who)
			r.Grader = true
			if r.Invite == nil {
				inv := i
				r.Invite = &inv
			}
		}
	}

	rows := make([]StaffRow, 0, len(byLogin))
	for _, r := range byLogin {
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool { return strings.ToLower(rows[i].Login) < strings.ToLower(rows[j].Login) })
	return rows, nil
}
