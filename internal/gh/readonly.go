package gh

import (
	"fmt"
	"strings"
)

// ReadOnly wraps api so that only read requests ('gh api' GETs) reach
// GitHub; anything else is refused before gh runs. mgc ui uses it, so the
// dashboard cannot change anything even by mistake.
func ReadOnly(api API) API { return readOnly{api} }

type readOnly struct{ api API }

func (r readOnly) Run(args ...string) ([]byte, error) {
	if !isRead(args) {
		return nil, refused(args)
	}
	return r.api.Run(args...)
}

// RunInput sends a request body, which reads never need.
func (r readOnly) RunInput(_ []byte, args ...string) ([]byte, error) {
	return nil, refused(args)
}

func refused(args []string) error {
	return fmt.Errorf("refused in read-only mode: gh %s", strings.Join(args, " "))
}

// isRead accepts 'gh api [--paginate] [--method GET] PATH' and nothing
// else. Unknown flags are refused: several (-f, -F, --input) silently turn
// a request into a POST.
func isRead(args []string) bool {
	if len(args) < 2 || args[0] != "api" {
		return false
	}
	path := ""
	for i := 1; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--paginate":
		case a == "--method" || a == "-X":
			i++
			if i >= len(args) || args[i] != "GET" {
				return false
			}
		case strings.HasPrefix(a, "-") || path != "":
			return false
		default:
			path = a
		}
	}
	return path != "" && path != "graphql"
}
