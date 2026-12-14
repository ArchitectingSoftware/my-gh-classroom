package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// archiveConfig is sampleConfig with an archive organization and, when
// offering is not empty, an offering on the cs472 classroom.
func archiveConfig(t *testing.T, offering string) string {
	t.Helper()
	s := strings.Replace(sampleConfig, `"default_classroom": "cs472",`,
		`"default_classroom": "cs472",
  "archive": {"organization": "drexel-systems-archive", "retention_years": 3},`, 1)
	if offering != "" {
		s = strings.Replace(s, `"grader_team": "graders",`, `"grader_team": "graders",
      "offering": "`+offering+`",`, 1)
	}
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func wantErr(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err = %v, want containing %q", err, want)
	}
}

func TestArchiveCommandsRequireArchiveOrganization(t *testing.T) {
	p := tempConfig(t)
	for _, sub := range []string{"setup", "verify", "migrate", "list", "purge"} {
		t.Run(sub, func(t *testing.T) {
			wantErr(t, run(t, p, "archive", sub), "no archive organization is configured")
		})
	}
}

func TestArchiveStubsReportNotImplemented(t *testing.T) {
	p := archiveConfig(t, "wi26")
	for _, sub := range []string{"purge"} {
		t.Run(sub, func(t *testing.T) {
			wantErr(t, run(t, p, "archive", sub), "is not implemented yet")
		})
	}
}

func TestArchiveMigrateRequiresOffering(t *testing.T) {
	wantErr(t, run(t, archiveConfig(t, ""), "archive", "migrate"), `has no "offering"`)
}

func TestArchiveMigrateApplyRequiresConfirm(t *testing.T) {
	p := archiveConfig(t, "wi26")
	wantErr(t, run(t, p, "--apply", "archive", "migrate"), "--confirm CS472-Net-WI26")
	wantErr(t, run(t, p, "--apply", "archive", "migrate", "--confirm", "drexel-systems-archive"), "--confirm CS472-Net-WI26")
}

func TestArchivePurgeApplyRequiresConfirm(t *testing.T) {
	p := archiveConfig(t, "")
	wantErr(t, run(t, p, "--apply", "archive", "purge"), "--confirm drexel-systems-archive")
	wantErr(t, run(t, p, "--apply", "archive", "purge", "--confirm", "wrong-org"), "--confirm drexel-systems-archive")
	wantErr(t, run(t, p, "--apply", "archive", "purge", "--confirm", "drexel-systems-archive"), "is not implemented yet")
}
