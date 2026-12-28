package gh

import (
	"strings"
	"testing"
)

type countingAPI struct{ calls int }

func (c *countingAPI) Run(...string) ([]byte, error)              { c.calls++; return nil, nil }
func (c *countingAPI) RunInput([]byte, ...string) ([]byte, error) { c.calls++; return nil, nil }

func TestReadOnlyAllowsOnlyReads(t *testing.T) {
	cases := []struct {
		args string
		ok   bool
	}{
		{"api orgs/x/repos?per_page=100", true},
		{"api --paginate orgs/x/invitations", true},
		{"api --method GET orgs/x", true},
		{"api --method DELETE repos/x/y", false},
		{"api -X POST repos/x/y", false},
		{"api -XPOST repos/x/y", false},
		{"api --method=PUT repos/x/y", false},
		{"api repos/x/y -f name=z", false},
		{"api repos/x/y -F archived=true", false},
		{"api repos/x/y --input -", false},
		{"api graphql", false},
		{"api", false},
		{"repo delete x/y", false},
	}
	for _, c := range cases {
		inner := &countingAPI{}
		_, err := ReadOnly(inner).Run(strings.Fields(c.args)...)
		if (err == nil) != c.ok || (inner.calls == 1) != c.ok {
			t.Errorf("gh %s: err = %v, calls = %d, want allowed = %v", c.args, err, inner.calls, c.ok)
		}
	}
	inner := &countingAPI{}
	if _, err := ReadOnly(inner).RunInput([]byte("{}"), "api", "orgs/x"); err == nil || inner.calls != 0 {
		t.Errorf("RunInput should always be refused; err = %v, calls = %d", err, inner.calls)
	}
}
