package cmd

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// capture runs the CLI with args exactly as given (no --config added, so
// __complete can come first) and returns what it wrote to stdout.
func capture(t *testing.T, args ...string) (string, error) {
	t.Helper()
	apply, classroomAlias, configPath = false, "", ""
	// Flags persist on the shared root command between Executes in one test
	// binary; a --help left set by an earlier test disables completion.
	if f := rootCmd.Flags().Lookup("help"); f != nil {
		_ = f.Value.Set("false")
		f.Changed = false
	}
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	defer rootCmd.SetOut(nil)
	rootCmd.SetArgs(args)
	err := rootCmd.Execute()
	return out.String(), err
}

func TestCompletionScriptNeedsNoConfig(t *testing.T) {
	// Cobra fixes the completion command's output stream when it first
	// creates it, so only the outcome is checked here, not the script.
	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, err := capture(t, "--config", missing, "completion", "zsh"); err != nil {
		t.Fatalf("completion failed without a config: %v", err)
	}
	// __complete exists only while Cobra serves a completion request.
	if !skipsConfig(&cobra.Command{Use: cobra.ShellCompRequestCmd}) {
		t.Error("__complete should run without loading the config")
	}
	for _, args := range [][]string{{"completion"}, {"completion", "zsh"}, {"version"}, {"init"}} {
		c, _, err := rootCmd.Find(args)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !skipsConfig(c) {
			t.Errorf("%v should run without loading the config", args)
		}
	}
	for _, args := range [][]string{{"doctor"}, {"classroom", "list"}, {"archive", "migrate"}} {
		c, _, _ := rootCmd.Find(args)
		if skipsConfig(c) {
			t.Errorf("%v must load the config", args)
		}
	}
}

func TestCompleteClassroomAliases(t *testing.T) {
	p := tempConfig(t)
	for _, args := range [][]string{
		{"__complete", "--config", p, "-c", ""},
		{"__complete", "--config", p, "classroom", "verify", "cs4"},
	} {
		out, err := capture(t, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, "cs472\tCS472-Net-WI26") {
			t.Errorf("%v: missing alias suggestion:\n%s", args, out)
		}
		if strings.Contains(out, "Classroom:") {
			t.Errorf("%v: completion output polluted by the classroom banner:\n%s", args, out)
		}
	}
}

func TestCompletionWithoutConfigIsQuiet(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.json")
	out, err := capture(t, "__complete", "--config", missing, "-c", "")
	if err != nil {
		t.Fatalf("completion failed: %v", err)
	}
	if strings.Contains(out, "cs472") || strings.Contains(out, "ERROR") {
		t.Errorf("expected no suggestions:\n%s", out)
	}
}

func TestCompleteArchiveOfferings(t *testing.T) {
	out, err := capture(t, "__complete", "--config", archiveConfig(t, "wi26"), "archive", "list", "--offering", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "wi26\n") {
		t.Errorf("missing offering suggestion:\n%s", out)
	}
}

func TestRootHelpIsGroupedWithCommonTasks(t *testing.T) {
	out, err := capture(t, "--config", tempConfig(t), "--help")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Common tasks:", "Setup:", "Staff and students:", "  instructor", "End of an offering:", "  archive", "Additional Commands:"} {
		if !strings.Contains(out, want) {
			t.Errorf("help missing %q", want)
		}
	}
}
