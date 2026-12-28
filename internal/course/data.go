package course

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Data functions: what the CLI prints and the TUI displays, without the
// printing. Each makes only read (GET) calls.

// StudentRow is one student repository.
type StudentRow struct {
	Repo, Name, GitHubID, URL string
	// Invite is the student's pending repository invitation, or nil once
	// they have accepted (or if none was sent).
	Invite *Invite
	// InviteErr says why the invitation state could not be read; Invite is
	// then nil but means nothing.
	InviteErr string
	// Unread means the invitation state has not been read yet. It is set
	// only in StudentData progress reports.
	Unread bool
	// LastPush is when anyone last pushed to the repository. It is zero
	// when nobody has since mgc set the repository up, or if unknown.
	LastPush time.Time
}

// Accepted reports whether the student has no pending invitation.
func (r StudentRow) Accepted() bool { return r.Invite == nil }

// setupWindow is how long after creation a push still counts as mgc's own
// setup (creating the repository and writing its README).
const setupWindow = 2 * time.Minute

func newStudentRow(r map[string]any) StudentRow {
	name, id, url := studentRow(r)
	row := StudentRow{Repo: str(r["name"]), Name: name, GitHubID: id, URL: url}
	created, err1 := time.Parse(time.RFC3339, str(r["created_at"]))
	pushed, err2 := time.Parse(time.RFC3339, str(r["pushed_at"]))
	if err1 == nil && err2 == nil && pushed.Sub(created) > setupWindow {
		row.LastPush = pushed
	}
	return row
}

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
		row := newStudentRow(r)
		invs, err := s.repoInvites(r)
		if err != nil {
			row.InviteErr = concise(err)
			failed = append(failed, fmt.Sprintf("%s: %s", row.Repo, row.InviteErr))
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
	sortInvites(invites)
	return invites, failed, nil
}

func sortInvites(invites []Invite) {
	sort.Slice(invites, func(i, j int) bool {
		if a, b := strings.ToLower(invites[i].Name), strings.ToLower(invites[j].Name); a != b {
			return a < b
		}
		return invites[i].Login < invites[j].Login
	})
}

// StudentData is what Students and StudentInvites return, read together.
type StudentData struct {
	Students []StudentRow
	Invites  []Invite // on student and untagged repositories
	Failed   []string // repositories whose invitations could not be read
	// Checked of Total repositories have had their invitations read. They
	// differ only in progress reports.
	Checked, Total int
}

// inviteWorkers is how many repositories' invitations StudentData reads at
// once.
const inviteWorkers = 8

// StudentData reads students and their invitations in one pass. Calling
// Students and StudentInvites separately would read every repository's
// invitations twice.
//
// If progress is not nil it is called with what is known so far: first
// with every student listed but Unread, then after each repository's
// invitations are read. Calls never overlap, and each gets its own copy.
func (s *Service) StudentData(progress func(StudentData)) (StudentData, error) {
	repos, err := s.ListRepos()
	if err != nil {
		return StudentData{}, err
	}
	repos = s.candidateRepos(repos)
	rows := make([]StudentRow, len(repos))
	invites := make([][]Invite, len(repos))
	for i, r := range repos {
		rows[i] = newStudentRow(r)
		rows[i].Unread = true
	}

	snapshot := func() StudentData {
		d := StudentData{Total: len(repos)}
		for i, r := range repos {
			row := rows[i]
			if !row.Unread {
				d.Checked++
			}
			if row.InviteErr != "" {
				d.Failed = append(d.Failed, fmt.Sprintf("%s: %s", row.Repo, row.InviteErr))
			}
			d.Invites = append(d.Invites, invites[i]...)
			if isStudentRepo(r) {
				d.Students = append(d.Students, row)
			}
		}
		sort.Slice(d.Students, func(i, j int) bool { return d.Students[i].Repo < d.Students[j].Repo })
		sortInvites(d.Invites)
		return d
	}
	if progress != nil {
		progress(snapshot())
	}

	var (
		mu   sync.Mutex // guards rows and invites, and serializes progress
		wg   sync.WaitGroup
		next = make(chan int)
	)
	for range min(inviteWorkers, len(repos)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				invs, err := s.repoInvites(repos[i])
				mu.Lock()
				rows[i].Unread = false
				if err != nil {
					rows[i].InviteErr = concise(err)
				} else if len(invs) > 0 {
					rows[i].Invite = &invs[0]
					invites[i] = invs
				}
				if progress != nil {
					progress(snapshot())
				}
				mu.Unlock()
			}
		}()
	}
	for i := range repos {
		next <- i
	}
	close(next)
	wg.Wait()
	return snapshot(), nil
}

// Status is a short description for display, e.g. "pending, 5d left",
// "EXPIRED" or "FAILED".
func (i Invite) Status() string { return inviteStatus(i) }

// Usable reports whether the invitation can still be accepted.
func (i Invite) Usable() bool { return i.usable() }

// CourseLabel is the short course name, e.g. "CS283", which is also the
// "course" property on archived repositories.
func (s *Service) CourseLabel() string { return courseLabel(s.C) }

// CourseFullName is "CS283: Systems Programming" when a course_title is
// configured, otherwise the short label.
func (s *Service) CourseFullName() string { return courseFullName(s.C) }

// ErrorText renders an error on one line, without the full gh command.
func ErrorText(err error) string { return concise(err) }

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
