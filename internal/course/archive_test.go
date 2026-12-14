package course

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

const archiveOrg = "test-archive"

func newArchiver(t *testing.T, apply bool) (*Archiver, *fakeGH, *bytes.Buffer) {
	t.Helper()
	f := newFake(t)
	var out bytes.Buffer
	return &Archiver{GH: f, Org: archiveOrg, Apply: apply, Out: &out}, f, &out
}

const schemaPath = "orgs/" + archiveOrg + "/properties/schema"

// fullArchiveSchema is a schema response with every archive property defined.
func fullArchiveSchema() string {
	var items []map[string]string
	for _, p := range archivePropertyNames {
		items = append(items, map[string]string{"property_name": p.Name})
	}
	b, _ := json.Marshal(items)
	return string(b)
}

func TestArchiveSetupDryRunMakesNoChanges(t *testing.T) {
	a, f, out := newArchiver(t, false)
	f.on("GET", schemaPath, `[]`)
	if err := a.Setup(); err != nil {
		t.Fatal(err)
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("dry run made changes: %v", m)
	}
	if got := strings.Count(out.String(), "DRY RUN   would create custom property"); got != len(archivePropertyNames) {
		t.Errorf("dry-run lines = %d, want %d:\n%s", got, len(archivePropertyNames), out)
	}
}

func TestArchiveSetupCreatesMissingInOrder(t *testing.T) {
	a, f, out := newArchiver(t, true)
	f.on("GET", schemaPath, `[{"property_name":"repo_type"},{"property_name":"offering"}]`)
	var want []string
	for _, p := range archivePropertyNames {
		if p.Name == "repo_type" || p.Name == "offering" {
			continue
		}
		f.on("PUT", schemaPath+"/"+p.Name, `{}`)
		want = append(want, "PUT "+schemaPath+"/"+p.Name)
	}
	if err := a.Setup(); err != nil {
		t.Fatal(err)
	}
	if got := f.mutations(); !reflect.DeepEqual(got, want) {
		t.Errorf("mutations = %v, want %v", got, want)
	}
	c, _ := f.find("PUT", schemaPath+"/course")
	var body map[string]any
	if err := json.Unmarshal(c.Input, &body); err != nil {
		t.Fatalf("PUT body: %v", err)
	}
	if body["value_type"] != "string" || body["required"] != false {
		t.Errorf("PUT body = %v", body)
	}
	for _, s := range []string{"SKIP      custom property 'repo_type'", "SKIP      custom property 'offering'", "CREATED   custom property 'archived_on'"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("output missing %q:\n%s", s, out)
		}
	}
}

func TestArchiveVerifyReady(t *testing.T) {
	a, f, out := newArchiver(t, false)
	f.on("GET", "orgs/"+archiveOrg, `{"login":"test-archive","default_repository_permission":"none","public_repos":0,"total_private_repos":12}`).
		on("GET", "user/memberships/orgs/"+archiveOrg, `{"role":"admin"}`).
		on("GET", schemaPath, fullArchiveSchema())
	if err := a.Verify(3); err != nil {
		t.Fatalf("unexpected error: %v\n%s", err, out)
	}
	for _, s := range []string{"Retention:            3 years", "GitHub org:           OK (test-archive)", "Your role:            OK (owner)", "Custom properties:    OK", "Base permission:      OK (none)", "Repositories:         12"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("output missing %q:\n%s", s, out)
		}
	}
	if m := f.mutations(); len(m) != 0 {
		t.Errorf("verify made changes: %v", m)
	}
}

func TestArchiveVerifyReportsProblems(t *testing.T) {
	a, f, out := newArchiver(t, false)
	f.on("GET", "orgs/"+archiveOrg, `{"login":"test-archive","default_repository_permission":"read"}`).
		on("GET", "user/memberships/orgs/"+archiveOrg, `{"role":"member"}`).
		on("GET", schemaPath, `[{"property_name":"repo_type"}]`)
	err := a.Verify(3)
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, s := range []string{"owner", "custom properties are missing"} {
		if !strings.Contains(err.Error(), s) {
			t.Errorf("error %q missing %q", err, s)
		}
	}
	for _, s := range []string{"Your role:            FAIL (member; owner required)", "MISSING student_name, github_id, course", "(run: mgc --apply archive setup)", "Base permission:      WARNING (read:"} {
		if !strings.Contains(out.String(), s) {
			t.Errorf("output missing %q:\n%s", s, out)
		}
	}
}

func TestArchiveVerifyOrgNotFound(t *testing.T) {
	a, f, out := newArchiver(t, false)
	f.fail("GET", "orgs/"+archiveOrg, errNotFound)
	err := a.Verify(3)
	if err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(out.String(), "GitHub org:           FAIL") {
		t.Errorf("output:\n%s", out)
	}
}
