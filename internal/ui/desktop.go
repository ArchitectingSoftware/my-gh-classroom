package ui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// The clipboard and the browser. Both are reached through whatever command
// the system has, tried in order. None of this touches GitHub.

// system is the part of the environment these choices depend on.
type system struct {
	goos string
	has  func(command string) bool
	env  func(string) string
}

func thisSystem() system {
	return system{
		goos: runtime.GOOS,
		has:  func(c string) bool { _, err := exec.LookPath(c); return err == nil },
		env:  os.Getenv,
	}
}

func (s system) desktop() bool { return s.env("DISPLAY") != "" || s.env("WAYLAND_DISPLAY") != "" }

// installed keeps the candidates whose command exists.
func (s system) installed(candidates ...[]string) [][]string {
	var out [][]string
	for _, c := range candidates {
		if s.has(c[0]) {
			out = append(out, c)
		}
	}
	return out
}

// copiers are commands that put their input on the user's clipboard.
func (s system) copiers() [][]string {
	// In an OrbStack Linux machine, 'mac' runs a command on the Mac.
	out := [][]string{}
	if s.goos == "linux" {
		out = s.installed([]string{"mac", "pbcopy"})
	}
	if s.env("SSH_CONNECTION") != "" {
		return out // this machine's own clipboard is not the user's
	}
	switch s.goos {
	case "darwin":
		return s.installed([]string{"pbcopy"})
	case "windows":
		return s.installed([]string{"clip"})
	}
	if s.env("WAYLAND_DISPLAY") != "" {
		out = append(out, s.installed([]string{"wl-copy"})...)
	}
	if s.env("DISPLAY") != "" {
		out = append(out, s.installed([]string{"xclip", "-selection", "clipboard"}, []string{"xsel", "--clipboard", "--input"})...)
	}
	return append(out, s.installed([]string{"clip.exe"})...) // WSL
}

// openers are commands that open the URL given as their last argument.
func (s system) openers() [][]string {
	switch s.goos {
	case "darwin":
		return s.installed([]string{"open"})
	case "windows":
		return s.installed([]string{"rundll32", "url.dll,FileProtocolHandler"})
	}
	out := s.installed([]string{"mac", "open"}, []string{"wslview"})
	if s.desktop() { // without one, xdg-open may start a text browser here
		out = append(out, s.installed([]string{"xdg-open"})...)
	}
	return out
}

// copyText puts text on the clipboard. When no command can, it asks the
// terminal to (OSC 52), which cannot be confirmed: sure is then false.
func copyText(text string) (sure bool, err error) {
	for _, c := range thisSystem().copiers() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		cmd := exec.CommandContext(ctx, c[0], c[1:]...)
		cmd.Stdin = strings.NewReader(text)
		cmd.WaitDelay = time.Second // xclip leaves a child running
		err := cmd.Run()
		cancel()
		if err == nil || errors.Is(err, exec.ErrWaitDelay) {
			return true, nil
		}
	}
	return false, terminalCopy(os.Stdout, text)
}

func terminalCopy(w io.Writer, text string) error {
	_, err := fmt.Fprintf(w, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(text)))
	return err
}

// openURL opens a web page in the user's browser.
func openURL(url string) error {
	if !strings.HasPrefix(url, "https://") {
		return fmt.Errorf("not a web page: %s", url)
	}
	for _, c := range thisSystem().openers() {
		cmd := exec.Command(c[0], append(c[1:len(c):len(c)], url)...)
		if cmd.Start() != nil {
			continue
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		select {
		case err := <-done:
			if err == nil {
				return nil
			}
		case <-time.After(3 * time.Second): // still running: it is the browser
			return nil
		}
	}
	return errors.New("no browser found")
}
