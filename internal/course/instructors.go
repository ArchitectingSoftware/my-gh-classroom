package course

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/gh"
)

// Instructors are organization owners: they can see and administer every
// repository, run mgc against the organization themselves, and are also
// put on the grader team so they appear alongside the TAs.

// orgMembership returns a user's organization state ("active" or
// "pending") and role ("admin" or "member"); ok is false if they are
// neither a member nor invited.
func (s *Service) orgMembership(login string) (state, role string, ok bool, err error) {
	var m map[string]any
	err = s.json(&m, "api", fmt.Sprintf("orgs/%s/memberships/%s", s.C.Organization, login))
	if gh.IsNotFound(err) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return str(m["state"]), str(m["role"]), true, nil
}

// ownerInvite is a pending organization invitation and its role.
type ownerInvite struct {
	Invite
	Role string // "admin" for owners, "direct_member" for members
}

// orgInvites returns pending organization invitations, sorted by login.
func (s *Service) orgInvites() ([]ownerInvite, error) {
	var raw []map[string]any
	if err := s.json(&raw, "api", "--paginate", fmt.Sprintf("orgs/%s/invitations", s.C.Organization)); err != nil {
		return nil, err
	}
	var out []ownerInvite
	for _, inv := range raw {
		login, email := str(inv["login"]), str(inv["email"])
		name := login
		if name == "" {
			name = email
		}
		created, _ := time.Parse(time.RFC3339, str(inv["created_at"]))
		out = append(out, ownerInvite{
			Invite: Invite{
				ID: idString(inv["id"]), Name: name, Login: login, Email: email,
				URL: s.OrgInviteURL(), Created: created,
				Expired: !created.IsZero() && now().After(created.Add(InviteLifetime)),
			},
			Role: str(inv["role"]),
		})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

func findOrgInvite(invs []ownerInvite, login string) (ownerInvite, bool) {
	for _, i := range invs {
		if strings.EqualFold(i.Login, login) {
			return i, true
		}
	}
	return ownerInvite{}, false
}

// owners returns the logins of active organization owners.
func (s *Service) owners() ([]string, error) {
	var raw []map[string]any
	if err := s.json(&raw, "api", "--paginate", fmt.Sprintf("orgs/%s/members?role=admin", s.C.Organization)); err != nil {
		return nil, err
	}
	var out []string
	for _, m := range raw {
		out = append(out, str(m["login"]))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out, nil
}

func (s *Service) inviteOwner(login string) error {
	_, err := s.GH.Run("api", "--method", "PUT", fmt.Sprintf("orgs/%s/memberships/%s", s.C.Organization, login), "-f", "role=admin")
	return err
}

// InstructorAdd makes user an owner of the organization and, once they
// have accepted, a member of team. Safe to re-run: someone still pending
// is left alone (or re-invited if the invitation expired or was only for
// membership), and a re-run after they accept adds them to team.
func (s *Service) InstructorAdd(user, team string) error {
	u, err := s.UserGet(user)
	if err != nil {
		return err
	}
	login := str(u["login"])
	state, role, member, err := s.orgMembership(login)
	if err != nil {
		return err
	}

	switch {
	case !member:
		if !s.Apply {
			s.printf("DRY RUN   would invite %s as an owner of %s\n", login, s.C.Organization)
			return nil
		}
		if err := s.inviteOwner(login); err != nil {
			return err
		}
		s.printf("INVITED   %s as an owner of %s\n          accept at: %s (signed in as %s)\n", login, s.C.Organization, s.OrgInviteURL(), login)
		s.printf("          after they accept, re-run this command to add them to '%s'\n", team)
		return nil

	case state == "pending":
		invs, err := s.orgInvites()
		if err != nil {
			return err
		}
		inv, found := findOrgInvite(invs, login)
		if found && inv.Role == "admin" && inv.usable() {
			s.printf("SKIP      %s has already been invited as an owner (%s)\n          accept at: %s\n", login, inviteStatus(inv.Invite), inv.URL)
			return nil
		}
		why := "their invitation expired"
		if found && inv.Role != "admin" {
			why = "they were invited as a member, not an owner"
		}
		if !s.Apply {
			s.printf("DRY RUN   would re-invite %s as an owner of %s (%s)\n", login, s.C.Organization, why)
			return nil
		}
		if found {
			if err := s.cancelOrgInvite(inv.ID); err != nil {
				return fmt.Errorf("could not cancel the old invitation for %s: %w", login, err)
			}
		}
		if err := s.inviteOwner(login); err != nil {
			return err
		}
		s.printf("REINVITED %s as an owner of %s (%s)\n          accept at: %s (signed in as %s)\n", login, s.C.Organization, why, s.OrgInviteURL(), login)
		s.printf("          after they accept, re-run this command to add them to '%s'\n", team)
		return nil

	case role == "admin":
		s.printf("SKIP      %s is already an owner of %s\n", login, s.C.Organization)

	default: // active member
		if !s.Apply {
			s.printf("DRY RUN   would make %s an owner of %s (currently a member)\n", login, s.C.Organization)
		} else {
			if err := s.inviteOwner(login); err != nil {
				return err
			}
			s.printf("PROMOTED  %s to owner of %s\n", login, s.C.Organization)
		}
	}

	// Active members and owners can be added to the team directly.
	if _, ok, err := s.TeamGet(team); err != nil {
		return err
	} else if !ok {
		s.printf("NOTE      team '%s' does not exist; create it with: mgc --apply team create\n", team)
		return nil
	}
	return s.AddTeamMember(team, login)
}

// InstructorRemove demotes an owner to a regular member, or cancels a
// pending invitation. It refuses to demote the person running mgc or the
// last owner. Team membership is left alone.
func (s *Service) InstructorRemove(user string) error {
	var me map[string]any
	if err := s.json(&me, "api", "user"); err != nil {
		return err
	}
	if strings.EqualFold(str(me["login"]), user) {
		return fmt.Errorf("refusing to remove yourself (%s) as an owner of %s", str(me["login"]), s.C.Organization)
	}
	state, role, member, err := s.orgMembership(user)
	if err != nil {
		return err
	}
	switch {
	case !member:
		s.printf("SKIP      %s is not a member of %s and has no pending invitation\n", user, s.C.Organization)
		return nil

	case state == "pending":
		invs, err := s.orgInvites()
		if err != nil {
			return err
		}
		inv, found := findOrgInvite(invs, user)
		if !found {
			s.printf("SKIP      no pending invitation found for %s\n", user)
			return nil
		}
		if !s.Apply {
			s.printf("DRY RUN   would cancel the pending invitation for %s to %s\n", inv.Name, s.C.Organization)
			return nil
		}
		if err := s.cancelOrgInvite(inv.ID); err != nil {
			return err
		}
		s.printf("CANCELLED invitation for %s to %s\n", inv.Name, s.C.Organization)
		return nil

	case role != "admin":
		s.printf("SKIP      %s is a member of %s but not an owner\n", user, s.C.Organization)
		return nil
	}

	owners, err := s.owners()
	if err != nil {
		return err
	}
	if len(owners) <= 1 {
		return fmt.Errorf("%s is the only owner of %s; add another owner first", user, s.C.Organization)
	}
	if !s.Apply {
		s.printf("DRY RUN   would make %s a regular member of %s (no longer an owner)\n", user, s.C.Organization)
		return nil
	}
	if _, err := s.GH.Run("api", "--method", "PUT", fmt.Sprintf("orgs/%s/memberships/%s", s.C.Organization, user), "-f", "role=member"); err != nil {
		return err
	}
	s.printf("DEMOTED   %s to a regular member of %s\n          still on any teams; remove with: mgc --apply team remove %s\n", user, s.C.Organization, user)
	return nil
}

// InstructorList prints the organization's owners, pending owner
// invitations, and the configured instructor names. It returns a
// ready-to-paste message for each owner invitation that can still be
// accepted.
func (s *Service) InstructorList(names []string) ([]Message, error) {
	owners, err := s.owners()
	if err != nil {
		return nil, err
	}
	invs, err := s.orgInvites()
	if err != nil {
		return nil, err
	}
	var pending []ownerInvite
	for _, i := range invs {
		if i.Role == "admin" {
			pending = append(pending, i)
		}
	}
	s.printf("Owners of %s (%d active, %d invited):\n", s.C.Organization, len(owners), len(pending))
	for _, o := range owners {
		s.printf("  %s\n", o)
	}
	var msgs []Message
	for _, i := range pending {
		s.printf("  %-24s invited, %s\n", i.Name, strings.TrimPrefix(inviteStatus(i.Invite), "pending, "))
		if i.usable() {
			msgs = append(msgs, s.instructorInviteMessage(i.Invite))
		}
	}
	if len(pending) > 0 {
		s.printf("\nInvited owners accept at %s\n", s.OrgInviteURL())
	}
	if len(names) > 0 {
		s.printf("\nMessages are signed by (config \"instructors\"): %s\n", strings.Join(names, ", "))
	} else {
		s.printf("\nNo \"instructors\" configured; messages are signed \"%s\".\n", s.signature())
	}
	return msgs, nil
}
