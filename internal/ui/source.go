// Package ui is the read-only 'mgc ui' dashboard. It never changes
// anything on GitHub: where an action makes sense it shows the mgc command
// to run instead.
//
// The Bubble Tea model (model.go) reads everything through Source, so
// tests drive it with a fake source and key messages, without a terminal.
package ui

import (
	"fmt"
	"io"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/gh"
)

// Classroom is what the sidebar and header show about one classroom.
type Classroom struct {
	Alias        string
	Label        string // short course name, e.g. "CS283"
	FullName     string // e.g. "CS283: Systems Programming"
	Organization string
	Offering     string // "" when not configured
}

// Source supplies the dashboard's data. The loading methods are slow and
// are called from background goroutines, several at a time.
type Source interface {
	// Classrooms lists the configured classrooms in display order.
	Classrooms() []Classroom
	// ArchiveOrg is the archive organization, or "" if none is configured.
	ArchiveOrg() string

	// Students calls progress with partial data as it arrives.
	Students(alias string, progress func(course.StudentData)) (course.StudentData, error)
	Staff(alias string) ([]course.StaffRow, error)
	// Archived lists the course's archived repositories, all offerings.
	Archived(alias string) ([]course.ArchivedRepo, error)
}

// maxRequests bounds how many gh requests run at once across all loads, so
// opening "All classes" does not start a burst for every classroom.
const maxRequests = 8

// limited is an API that runs at most cap(slots) requests at a time.
type limited struct {
	gh.API
	slots chan struct{}
}

func (l limited) Run(args ...string) ([]byte, error) {
	l.slots <- struct{}{}
	defer func() { <-l.slots }()
	return l.API.Run(args...)
}

type githubSource struct {
	classrooms []Classroom
	services   map[string]*course.Service
	archiver   *course.Archiver // nil when no archive is configured
}

// NewGitHubSource reads the configured classrooms from GitHub through api,
// which is wrapped so that only read requests get through.
func NewGitHubSource(cfg config.Config, api gh.API) (Source, error) {
	api = gh.ReadOnly(limited{api, make(chan struct{}, maxRequests)})
	s := &githubSource{services: map[string]*course.Service{}}
	for _, alias := range cfg.ClassroomAliases() {
		_, cl, err := cfg.ClassroomWithAlias(alias)
		if err != nil {
			return nil, err
		}
		svc := &course.Service{GH: api, C: cl, Out: io.Discard}
		s.services[alias] = svc
		s.classrooms = append(s.classrooms, Classroom{
			Alias:        alias,
			Label:        svc.CourseLabel(),
			FullName:     svc.CourseFullName(),
			Organization: cl.Organization,
			Offering:     cl.Offering,
		})
	}
	if org, err := cfg.ArchiveOrganization(); err == nil {
		s.archiver = &course.Archiver{GH: api, Org: org, Out: io.Discard}
	}
	return s, nil
}

func (s *githubSource) Classrooms() []Classroom { return s.classrooms }

func (s *githubSource) ArchiveOrg() string {
	if s.archiver == nil {
		return ""
	}
	return s.archiver.Org
}

func (s *githubSource) Students(alias string, progress func(course.StudentData)) (course.StudentData, error) {
	return s.services[alias].StudentData(progress)
}

func (s *githubSource) Staff(alias string) ([]course.StaffRow, error) {
	return s.services[alias].Staff()
}

func (s *githubSource) Archived(alias string) ([]course.ArchivedRepo, error) {
	if s.archiver == nil {
		return nil, fmt.Errorf("no archive organization is configured")
	}
	return s.archiver.ListArchived(s.services[alias].CourseLabel(), "")
}
