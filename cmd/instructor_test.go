package cmd

import (
	"reflect"
	"testing"
)

// updateInstructorNames is the config half of 'instructor add/remove
// --name'; the GitHub half is tested in internal/course.
func TestUpdateInstructorNames(t *testing.T) {
	p := tempConfig(t)
	cfg, configPath, activeClassroom = load(t, p), p, "cs472"

	apply = false
	if err := updateInstructorNames("Prof. Drew Parkinson", true); err != nil {
		t.Fatal(err)
	}
	if got := load(t, p).Classrooms["cs472"].Instructors; len(got) != 0 {
		t.Fatalf("dry run changed config: %v", got)
	}

	apply = true
	for i := 0; i < 2; i++ { // the second add is a no-op
		if err := updateInstructorNames("Prof. Drew Parkinson", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := updateInstructorNames("Dr. Brian Mitchell", true); err != nil {
		t.Fatal(err)
	}
	if got, want := load(t, p).Classrooms["cs472"].Instructors, []string{"Prof. Drew Parkinson", "Dr. Brian Mitchell"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after add: %v, want %v", got, want)
	}

	if err := updateInstructorNames("prof. drew parkinson", false); err != nil { // case-insensitive
		t.Fatal(err)
	}
	if got, want := load(t, p).Classrooms["cs472"].Instructors, []string{"Dr. Brian Mitchell"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after remove: %v, want %v", got, want)
	}
	if err := updateInstructorNames("", true); err != nil { // no --name: nothing to do
		t.Fatal(err)
	}
	apply = false
}
