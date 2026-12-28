package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
)

type tone int

const (
	toneNone tone = iota
	toneGood
	toneWarn
	toneBad
	toneDim
)

type cell struct {
	text string
	tone tone
}

type field struct{ name, value string }

// action is a command worth running for a row. The dashboard only shows it.
type action struct {
	why  string
	cmd  command
	fill string // placeholder in cmd the user must replace, or ""
}

// row is one table line plus what its details page shows.
type row struct {
	id      string // stable across refreshes, to keep the selection
	cells   []cell
	title   string
	fields  []field
	notes   []string
	actions []action
	url     string // page the o key opens, or ""
	pending bool   // still to accept, or could not be checked
}

func (r row) matches(q string) bool {
	if q == "" {
		return true
	}
	q = strings.ToLower(q)
	for _, c := range r.cells {
		if strings.Contains(strings.ToLower(c.text), q) {
			return true
		}
	}
	return false
}

func text(s string) cell { return cell{text: clean(s)} }

func orDash(s string) string {
	if strings.TrimSpace(s) == "" {
		return "-"
	}
	return s
}

func inviteCell(i course.Invite) cell {
	if !i.Usable() {
		return cell{i.Status(), toneBad}
	}
	return cell{i.Status(), toneWarn}
}

const timeLayout = "2006-01-02 15:04"

func inviteFields(i course.Invite) []field {
	f := []field{{"Invitation", i.Status()}}
	if i.Failed != "" && i.Failed != "failed" {
		f = append(f, field{"Reason", i.Failed})
	}
	if !i.Created.IsZero() {
		f = append(f,
			field{"Invited", i.Created.Local().Format(timeLayout)},
			field{"Expires", i.Expires().Local().Format(timeLayout)})
	}
	if i.Usable() {
		f = append(f, field{"Accept at", i.URL})
	}
	return f
}

// builder makes rows for one classroom. base starts every command, e.g.
// {"mgc", "-c", "cs283"}.
type builder struct {
	base command
	room Classroom
}

func (b builder) cmd(args ...string) command {
	return append(append(command{}, b.base...), args...)
}

// studentInviteActions are the commands for a pending invitation to repo.
// id and name may be "" when mgc does not know them.
func (b builder) studentInviteActions(i course.Invite, repo, id, name string) (acts []action, notes []string) {
	if id == "" {
		id = i.Login
	}
	if i.Usable() {
		return []action{{"Write a reminder you can paste into an email or Canvas", b.cmd("student", "invites", repo, "--message"), ""}}, nil
	}
	fill := ""
	if name == "" {
		name, fill = "STUDENT NAME", "STUDENT NAME"
		notes = append(notes, "mgc has no student name for this repository. Replace STUDENT NAME in the command: it is saved on the repository.")
	}
	return []action{{"Send a new invitation", b.cmd("--apply", "student", "create", "--name", name, "--github", id, "--repo", repo), fill}}, notes
}

// ago is a rough age for a table, e.g. "5h ago" or "12d ago".
func ago(t time.Time) string {
	switch d := time.Since(t); {
	case d < time.Hour:
		return "just now"
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func (b builder) repoURL(repo string) string {
	return "https://github.com/" + b.room.Organization + "/" + repo
}

// staffURL is a person's profile, or for someone invited by email the
// organization's list of pending invitations.
func (b builder) staffURL(s course.StaffRow) string {
	if s.Invite != nil && s.Invite.Login == "" {
		return "https://github.com/orgs/" + b.room.Organization + "/people/pending_invitations"
	}
	return "https://github.com/" + s.Login
}

func (b builder) students(d course.StudentData) []row {
	var out []row
	for _, s := range d.Students {
		r := row{
			id:    s.Repo,
			title: orDash(s.Name),
			url:   b.repoURL(s.Repo),
			fields: []field{
				{"Student", orDash(s.Name)}, {"GitHub ID", s.GitHubID}, {"Repository", s.Repo}, {"URL", s.URL},
			},
			pending: s.Invite != nil || s.InviteErr != "",
		}
		push := cell{"none yet", toneDim}
		if s.LastPush.IsZero() {
			r.fields = append(r.fields, field{"Last push", "none since the repository was set up"})
		} else {
			push = cell{text: ago(s.LastPush)}
			r.fields = append(r.fields, field{"Last push", s.LastPush.Local().Format(timeLayout) + " (by anyone, to any branch)"})
		}
		var status cell
		switch {
		case s.Unread:
			status = cell{"checking", toneDim}
			r.fields = append(r.fields, field{"Invitation", "checking..."})
		case s.InviteErr != "":
			status = cell{"unknown", toneBad}
			r.fields = append(r.fields, field{"Invitation", "could not be read: " + s.InviteErr})
		case s.Invite == nil:
			status = cell{"accepted", toneGood}
			r.fields = append(r.fields, field{"Invitation", "none pending"})
			r.actions = []action{{"Check the student's access and permissions", b.cmd("student", "info", s.Repo), ""}}
		default:
			status = inviteCell(*s.Invite)
			r.fields = append(r.fields, inviteFields(*s.Invite)...)
			id := s.GitHubID
			if id == s.Repo { // the data layer's stand-in for an unknown ID
				id = ""
			}
			r.actions, r.notes = b.studentInviteActions(*s.Invite, s.Repo, id, s.Name)
		}
		r.cells = []cell{text(orDash(s.Name)), text(s.GitHubID), text(s.Repo), status, push}
		out = append(out, r)
	}
	return out
}

func (b builder) staffInviteActions(s course.StaffRow) (acts []action, notes []string) {
	i := *s.Invite
	switch {
	case i.Usable() && s.Owner:
		return []action{{"Write a reminder you can paste into an email", b.cmd("instructor", "list", "--message"), ""}}, nil
	case i.Usable():
		return []action{{"Write a reminder you can paste into an email", b.cmd("team", "invites", s.Login, "--message"), ""}}, nil
	case i.Login == "":
		return []action{{"Send a new invitation", b.cmd("--apply", "team", "add", "GITHUB_ID"), "GITHUB_ID"}},
			[]string{"This person was invited by email. Replace GITHUB_ID in the command with their GitHub username."}
	case s.Owner:
		return []action{{"Send a new invitation", b.cmd("--apply", "instructor", "add", i.Login), ""}}, nil
	default:
		return []action{{"Send a new invitation", b.cmd("--apply", "team", "add", i.Login), ""}}, nil
	}
}

func (b builder) staff(staff []course.StaffRow) []row {
	var out []row
	for _, s := range staff {
		r := row{
			id:      strings.ToLower(s.Login),
			title:   s.Login,
			fields:  []field{{"GitHub ID", s.Login}, {"Role", s.Role()}},
			url:     b.staffURL(s),
			pending: s.Invite != nil,
		}
		status := cell{"active", toneGood}
		if s.Invite != nil {
			status = inviteCell(*s.Invite)
			r.fields = append(r.fields, inviteFields(*s.Invite)...)
			r.actions, r.notes = b.staffInviteActions(s)
		} else if s.Owner && !s.Grader {
			r.notes = []string{"This owner is not on the grader team."}
			r.actions = []action{{"Add them to the grader team", b.cmd("--apply", "instructor", "add", s.Login), ""}}
		}
		r.cells = []cell{text(s.Login), text(s.Role()), status}
		out = append(out, r)
	}
	return out
}

// invites lists everyone who has not accepted: students, then staff.
func (b builder) invites(d course.StudentData, staff []course.StaffRow) []row {
	students := map[string]course.StudentRow{}
	for _, s := range d.Students {
		students[s.Repo] = s
	}
	var out []row
	for n, i := range d.Invites {
		s := students[i.Repo]
		id := s.GitHubID
		if id == s.Repo {
			id = ""
		}
		r := row{
			id:     fmt.Sprintf("student/%s/%s", i.Repo, i.ID),
			title:  i.Name,
			url:    b.repoURL(i.Repo),
			fields: append([]field{{"Student", orDash(s.Name)}, {"Invited as", orDash(i.Login)}, {"Repository", i.Repo}}, inviteFields(i)...),
			cells:  []cell{text(i.Name), text(orDash(i.Login)), text(i.Repo), inviteCell(i)},
		}
		if i.ID == "" {
			r.id += fmt.Sprint(n)
		}
		r.actions, r.notes = b.studentInviteActions(i, i.Repo, id, s.Name)
		if s.Repo == "" {
			r.notes = append([]string{"This repository is not tagged as a student repository, which usually means an import was interrupted."}, r.notes...)
		}
		out = append(out, r)
	}
	for _, s := range staff {
		if s.Invite == nil {
			continue
		}
		r := row{
			id:     "staff/" + strings.ToLower(s.Login),
			title:  s.Login,
			url:    b.staffURL(s),
			fields: append([]field{{"Invited as", s.Login}, {"Role", s.Role()}}, inviteFields(*s.Invite)...),
			cells:  []cell{text(s.Invite.Name), text(orDash(s.Invite.Login)), text(s.Role()), inviteCell(*s.Invite)},
		}
		r.actions, r.notes = b.staffInviteActions(s)
		out = append(out, r)
	}
	return out
}

func (b builder) archived(org string, repos []course.ArchivedRepo) []row {
	var out []row
	for _, a := range repos {
		state := cell{"read-only", toneGood}
		r := row{
			id:    a.Name,
			title: a.Name,
			url:   fmt.Sprintf("https://github.com/%s/%s", org, a.Name),
			fields: []field{
				{"Repository", a.Name}, {"Student", orDash(a.StudentName)}, {"GitHub ID", orDash(a.GitHubID)},
				{"Offering", orDash(a.Offering)}, {"Archived on", orDash(a.ArchivedOn)},
				{"URL", fmt.Sprintf("https://github.com/%s/%s", org, a.Name)},
			},
		}
		if !a.Archived {
			state = cell{"NOT ARCHIVED", toneBad}
			r.notes = []string{"This repository is still read-write. A migrate may have stopped partway, or access was opened for a student. Check it on GitHub."}
		}
		r.fields = append(r.fields, field{"State", state.text})
		r.cells = []cell{text(a.Name), text(orDash(a.StudentName)), text(orDash(a.GitHubID)), text(orDash(a.Offering)), text(orDash(a.ArchivedOn)), state}
		out = append(out, r)
	}
	return out
}
