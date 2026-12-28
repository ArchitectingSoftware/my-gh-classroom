package cmd

import (
	"reflect"
	"testing"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/ui"
)

// stubUI pretends there is a terminal and records how the dashboard is
// started instead of running it.
func stubUI(t *testing.T, terminal bool) *[]ui.Options {
	t.Helper()
	var got []ui.Options
	oldRun, oldTerm := runUI, isTerminal
	t.Cleanup(func() { runUI, isTerminal = oldRun, oldTerm })
	runUI = func(_ ui.Source, o ui.Options) error { got = append(got, o); return nil }
	isTerminal = func() bool { return terminal }
	return &got
}

func TestUIStartsOnSelectedClassroom(t *testing.T) {
	p := tempConfig(t)
	for _, args := range [][]string{{"ui"}, {"-c", "cs472", "ui"}} {
		got := stubUI(t, true)
		if err := run(t, p, args...); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		// The config was chosen with --config, so shown commands repeat it.
		want := []ui.Options{{Start: "cs472", Command: []string{"mgc", "--config", p}}}
		if !reflect.DeepEqual(*got, want) {
			t.Errorf("%v: started with %+v, want %+v", args, *got, want)
		}
	}
}

func TestUIRefusals(t *testing.T) {
	p := tempConfig(t)
	cases := []struct {
		args     []string
		terminal bool
		want     string
	}{
		{[]string{"--apply", "ui"}, true, "read-only"},
		{[]string{"-c", "nope", "ui"}, true, "classroom 'nope' does not exist"},
		{[]string{"ui"}, false, "needs an interactive terminal"},
	}
	for _, c := range cases {
		got := stubUI(t, c.terminal)
		wantErr(t, run(t, p, c.args...), c.want)
		if len(*got) != 0 {
			t.Errorf("%v: dashboard should not start", c.args)
		}
	}
}
