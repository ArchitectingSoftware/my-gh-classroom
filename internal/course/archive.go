package course

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/gh"
)

// Archiver manages the shared archive organization that receives
// finished course offerings. It is deliberately separate from Service,
// which is bound to one classroom's organization.
type Archiver struct {
	GH    gh.API
	Org   string
	Apply bool
	Out   io.Writer
	// Sleep and Now default to time.Sleep and time.Now; tests replace them.
	Sleep func(time.Duration)
	Now   func() time.Time
}

func NewArchiver(org string, apply bool) *Archiver {
	return &Archiver{GH: gh.New(), Org: org, Apply: apply, Out: os.Stdout}
}

func (a *Archiver) printf(format string, v ...any) {
	out := a.Out
	if out == nil {
		out = os.Stdout
	}
	fmt.Fprintf(out, format, v...)
}

func (a *Archiver) json(out any, args ...string) error { return gh.JSON(a.GH, out, args...) }

// archivePropertyNames are the custom properties mgc sets on archived
// repositories. The first three match the student properties in course
// organizations, so they carry the same meaning in both places.
var archivePropertyNames = []struct{ Name, Description string }{
	{"repo_type", "Identifies course student repositories"},
	{"student_name", "Student name for course administration"},
	{"github_id", "Student GitHub username"},
	{"course", "Course the repository came from, e.g. CS472"},
	{"offering", "Course offering the repository belongs to, e.g. wi26"},
	{"archived_on", "Date mgc archived the repository (YYYY-MM-DD)"},
	{"source_org", "Organization the repository was archived from"},
}

// schemaNames returns the property names defined in org.
func (a *Archiver) schemaNames() (map[string]bool, error) {
	var schema []map[string]any
	if err := a.json(&schema, "api", fmt.Sprintf("orgs/%s/properties/schema", a.Org)); err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, p := range schema {
		have[str(p["property_name"])] = true
	}
	return have, nil
}

// missingProperties lists archive properties not yet defined, in order.
func (a *Archiver) missingProperties() ([]string, error) {
	have, err := a.schemaNames()
	if err != nil {
		return nil, err
	}
	var missing []string
	for _, p := range archivePropertyNames {
		if !have[p.Name] {
			missing = append(missing, p.Name)
		}
	}
	return missing, nil
}

// Setup creates the archive custom properties that are missing. Existing
// properties are left alone. Dry run unless Apply.
func (a *Archiver) Setup() error {
	have, err := a.schemaNames()
	if err != nil {
		return err
	}
	for _, p := range archivePropertyNames {
		if have[p.Name] {
			a.printf("SKIP      custom property '%s' already exists in %s\n", p.Name, a.Org)
			continue
		}
		if !a.Apply {
			a.printf("DRY RUN   would create custom property '%s' in %s\n", p.Name, a.Org)
			continue
		}
		body, _ := json.Marshal(map[string]any{"value_type": "string", "required": false, "description": p.Description})
		var out map[string]any
		if err := gh.JSONInput(a.GH, &out, body, "api", "--method", "PUT", fmt.Sprintf("orgs/%s/properties/schema/%s", a.Org, p.Name), "--input", "-"); err != nil {
			return err
		}
		a.printf("CREATED   custom property '%s' in %s\n", p.Name, a.Org)
	}
	return nil
}

// Verify checks that the archive organization is ready to receive
// repositories: it exists, the authenticated user owns it, and mgc's
// custom properties are defined. It also warns when the organization's
// base permission lets every member read archived repositories. It
// returns an error if any check fails; warnings do not fail it.
func (a *Archiver) Verify(retentionYears int) error {
	a.printf("Archive organization: %s\nRetention:            %d years\n", a.Org, retentionYears)

	var org map[string]any
	if err := a.json(&org, "api", fmt.Sprintf("orgs/%s", a.Org)); err != nil {
		if gh.IsNotFound(err) {
			a.printf("GitHub org:           FAIL (not found or not visible to you)\n")
			return fmt.Errorf("archive organization '%s' was not found", a.Org)
		}
		return err
	}
	a.printf("GitHub org:           OK (%s)\n", str(org["login"]))

	var failed []string

	var membership map[string]any
	switch err := a.json(&membership, "api", fmt.Sprintf("user/memberships/orgs/%s", a.Org)); {
	case gh.IsNotFound(err):
		a.printf("Your role:            FAIL (not a member)\n")
		failed = append(failed, "you are not a member of the archive organization")
	case err != nil:
		return err
	case str(membership["role"]) != "admin":
		a.printf("Your role:            FAIL (%s; owner required)\n", str(membership["role"]))
		failed = append(failed, "you must be an owner of the archive organization")
	default:
		a.printf("Your role:            OK (owner)\n")
	}

	missing, err := a.missingProperties()
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		a.printf("Custom properties:    OK (%d defined)\n", len(archivePropertyNames))
	} else {
		a.printf("Custom properties:    MISSING %s (run: mgc --apply archive setup)\n", strings.Join(missing, ", "))
		failed = append(failed, "custom properties are missing")
	}

	// default_repository_permission is only returned to owners.
	if perm := str(org["default_repository_permission"]); perm != "" {
		if perm == "none" {
			a.printf("Base permission:      OK (none)\n")
		} else {
			a.printf("Base permission:      WARNING (%s: every member of %s can see all archived repositories; consider \"No permission\")\n", perm, a.Org)
		}
	}
	if _, ok := org["total_private_repos"]; ok {
		n := 0
		for _, k := range []string{"public_repos", "total_private_repos"} {
			if f, ok := org[k].(float64); ok {
				n += int(f)
			}
		}
		a.printf("Repositories:         %d\n", n)
	}

	if len(failed) > 0 {
		return fmt.Errorf("archive organization is not ready: %s", strings.Join(failed, "; "))
	}
	return nil
}
