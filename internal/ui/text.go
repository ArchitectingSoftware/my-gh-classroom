package ui

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/lipgloss"
)

// clean makes text from GitHub safe to draw: control characters (which
// could move the cursor or restyle the terminal) become spaces.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// fit truncates or pads unstyled text to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) > w {
		var b strings.Builder
		used := 0
		for _, r := range s {
			rw := lipgloss.Width(string(r))
			if used+rw > w-1 {
				break
			}
			b.WriteRune(r)
			used += rw
		}
		s = b.String() + "…"
	}
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// wrap breaks text into lines of at most w columns, at spaces where
// possible.
func wrap(s string, w int) []string {
	if w < 1 {
		return nil
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		for lipgloss.Width(word) > w { // e.g. a long URL in a narrow window
			if line != "" {
				out, line = append(out, line), ""
			}
			r := []rune(word)
			n := len(r)
			for n > 1 && lipgloss.Width(string(r[:n])) > w {
				n--
			}
			out, word = append(out, string(r[:n])), string(r[n:])
			if n == len(r) {
				break
			}
		}
		switch {
		case word == "":
		case line == "":
			line = word
		case lipgloss.Width(line)+1+lipgloss.Width(word) <= w:
			line += " " + word
		default:
			out, line = append(out, line), word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// quote quotes one shell argument when it needs it.
func quote(s string) string {
	plain := s != ""
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./:@%+=,", r)) {
			plain = false
			break
		}
	}
	switch {
	case plain:
		return s
	case !strings.ContainsAny(s, "\"$`\\!"):
		return `"` + s + `"`
	default:
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
}

// command is an mgc command line, one argument per element.
type command []string

func (c command) String() string {
	q := make([]string, len(c))
	for i, a := range c {
		q[i] = quote(clean(a))
	}
	return strings.Join(q, " ")
}

// lines renders the command within w columns. Long commands are continued
// with a trailing backslash, so the text still works when pasted.
func (c command) lines(w int) []string {
	if s := c.String(); lipgloss.Width(s) <= w {
		return []string{s}
	}
	var out []string
	line := ""
	for _, a := range c {
		a = quote(clean(a))
		switch {
		case line == "":
			line = a
		case lipgloss.Width(line)+1+lipgloss.Width(a) <= w-2:
			line += " " + a
		default:
			out = append(out, line+` \`)
			line = "  " + a
		}
	}
	return append(out, line)
}
