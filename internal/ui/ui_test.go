package ui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/config"
	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// fakeSource serves canned data and counts loads.
type fakeSource struct {
	rooms    []Classroom
	org      string
	students map[string]course.StudentData
	staff    map[string][]course.StaffRow
	archive  map[string][]course.ArchivedRepo
	partial  []course.StudentData // progress reports before Students returns
	errs     map[string]error     // by "alias/students" etc.
	calls    map[string]int
}

func (f *fakeSource) Classrooms() []Classroom { return f.rooms }
func (f *fakeSource) ArchiveOrg() string      { return f.org }
func (f *fakeSource) hit(k string) error      { f.calls[k]++; return f.errs[k] }
func (f *fakeSource) Students(a string, progress func(course.StudentData)) (course.StudentData, error) {
	if f.errs[a+"/students"] == nil {
		for _, p := range f.partial {
			progress(p)
		}
	}
	return f.students[a], f.hit(a + "/students")
}
func (f *fakeSource) Staff(a string) ([]course.StaffRow, error) {
	return f.staff[a], f.hit(a + "/staff")
}
func (f *fakeSource) Archived(a string) ([]course.ArchivedRepo, error) {
	return f.archive[a], f.hit(a + "/archive")
}

func invite(id, login, repo string, age time.Duration) course.Invite {
	created := time.Now().Add(-age)
	return course.Invite{ID: id, Name: login, Login: login, Repo: repo, URL: "https://github.com/accept/" + login,
		Created: created, Expired: age > course.InviteLifetime}
}

const day = 24 * time.Hour

func newFake() *fakeSource {
	bob, carol := invite("1", "bob", "cs283-bob", 9*day), invite("2", "carol", "cs283-carol", day)
	bob.Name, carol.Name = "Bob O'Neil", "Carol C"
	newProf, ta := invite("3", "newprof", "", 9*day), invite("4", "ta2", "", 9*day)
	return &fakeSource{
		org: "archive-org",
		rooms: []Classroom{
			{"cs283", "CS283", "CS283: Systems Programming", "SP-Class", "wi27"},
			{"cs472", "CS472", "CS472", "NET-Class", ""},
		},
		students: map[string]course.StudentData{
			"cs283": {
				Students: []course.StudentRow{
					{Repo: "cs283-alice", Name: "Alice A", GitHubID: "alice", URL: "https://github.com/SP-Class/cs283-alice"},
					{Repo: "cs283-bob", Name: "Bob O'Neil", GitHubID: "bob", Invite: &bob},
					{Repo: "cs283-carol", Name: "Carol C", GitHubID: "carol", Invite: &carol},
				},
				Invites: []course.Invite{bob, carol},
			},
			"cs472": {Students: []course.StudentRow{{Repo: "cs472-dan", Name: "Dan D", GitHubID: "dan"}}},
		},
		staff: map[string][]course.StaffRow{
			"cs283": {
				{Login: "newprof", Owner: true, Invite: &newProf},
				{Login: "prof", Owner: true, Grader: true},
				{Login: "solo", Owner: true},
				{Login: "ta2", Grader: true, Invite: &ta},
			},
			"cs472": {{Login: "prof", Owner: true, Grader: true}},
		},
		archive: map[string][]course.ArchivedRepo{
			"cs472": {
				{Name: "cs472-eve-wi26", Offering: "wi26", GitHubID: "eve", Archived: true, ArchivedOn: "2026-12-14"},
				{Name: "cs472-fay-wi26", Offering: "wi26", GitHubID: "fay"},
			},
		},
		errs:  map[string]error{},
		calls: map[string]int{},
	}
}

// harness drives the model the way Bubble Tea would.
type harness struct {
	t       *testing.T
	m       *model
	src     *fakeSource
	pending []tea.Cmd // loads not yet delivered, when hold is set
	hold    bool
	quit    bool
}

func start(t *testing.T, src *fakeSource, alias string) *harness {
	t.Helper()
	m, err := newModel(src, Options{Start: alias})
	if err != nil {
		t.Fatal(err)
	}
	m.copyText = func(string) (bool, error) { return true, nil } // never the real ones
	m.openURL = func(string) error { return nil }
	h := &harness{t: t, m: m, src: src}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 24})
	h.exec(m.Init())
	return h
}

func (h *harness) send(msg tea.Msg) {
	_, cmd := h.m.Update(msg)
	h.exec(cmd)
	h.checkSize()
}

func (h *harness) exec(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	if h.hold {
		h.pending = append(h.pending, cmd)
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			h.exec(c)
		}
	case tea.QuitMsg:
		h.quit = true
	case loadedMsg, progressMsg, flashMsg:
		h.send(msg)
	case spinner.TickMsg: // would tick forever
	}
}

func (h *harness) release() {
	h.hold = false
	for _, c := range h.pending {
		h.exec(c)
	}
	h.pending = nil
}

var keyTypes = map[string]tea.KeyType{
	"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
	"enter": tea.KeyEnter, "esc": tea.KeyEsc, "end": tea.KeyEnd, "ctrl+c": tea.KeyCtrlC,
}

func (h *harness) press(keys ...string) {
	for _, k := range keys {
		if kt, ok := keyTypes[k]; ok {
			h.send(tea.KeyMsg{Type: kt})
		} else {
			h.send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
		}
	}
}

// checkSize: the view must always fill the window exactly, or Bubble Tea
// cuts lines off.
func (h *harness) checkSize() {
	h.t.Helper()
	if h.m.width < minWidth || h.m.height < minHeight {
		return
	}
	lines := strings.Split(h.m.View(), "\n")
	if len(lines) != h.m.height {
		h.t.Fatalf("view has %d lines in a %d-line window:\n%s", len(lines), h.m.height, h.m.View())
	}
	for _, l := range lines {
		if lipgloss.Width(l) > h.m.width {
			h.t.Fatalf("line is %d wide in a %d-column window: %q", lipgloss.Width(l), h.m.width, l)
		}
	}
}

func (h *harness) see(want ...string) {
	h.t.Helper()
	v := h.m.View()
	for _, w := range want {
		if !strings.Contains(v, w) {
			h.t.Fatalf("view is missing %q:\n%s", w, v)
		}
	}
}

func (h *harness) notSee(bad ...string) {
	h.t.Helper()
	v := h.m.View()
	for _, b := range bad {
		if strings.Contains(v, b) {
			h.t.Fatalf("view should not contain %q:\n%s", b, v)
		}
	}
}

func (h *harness) wantCalls(k string, n int) {
	h.t.Helper()
	if h.src.calls[k] != n {
		h.t.Errorf("%s loaded %d times, want %d", k, h.src.calls[k], n)
	}
}

func TestStartsOnClassroomAndLoadsOnlyTheVisibleTab(t *testing.T) {
	h := start(t, newFake(), "cs283")
	h.see("CS283: Systems Programming · SP-Class · wi27", "▸ cs283", "All classes", "cs472",
		"Alice A", "accepted", "EXPIRED", "pending, 5d left", "Students 3")
	h.wantCalls("cs283/students", 1)
	h.wantCalls("cs283/staff", 0)
	h.wantCalls("cs472/students", 0)

	h.press("right")
	h.see("newprof", "owner, grader", "active")
	h.wantCalls("cs283/staff", 1)

	h.press("right") // Invites reuses both loads
	h.see("Bob O'Neil", "ta2", "Invites 4")
	h.wantCalls("cs283/students", 1)
	h.wantCalls("cs283/staff", 1)
}

func TestUnknownStartClassroom(t *testing.T) {
	if _, err := newModel(newFake(), Options{Start: "nope"}); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLoadingThenRefreshKeepsRowsAndSelection(t *testing.T) {
	src := newFake()
	m, _ := newModel(src, Options{Start: "cs283"})
	h := &harness{t: t, m: m, src: src, hold: true}
	h.send(tea.WindowSizeMsg{Width: 120, Height: 24})
	h.exec(m.Init())
	h.see("Loading from SP-Class")
	h.release()
	h.notSee("Loading")

	h.press("down") // bob
	h.hold = true
	h.press("r", "r") // the second r must not start another load
	h.see("Alice A", "loading")
	d := src.students["cs283"]
	d.Students = append([]course.StudentRow{{Repo: "cs283-aaron", Name: "Aaron", GitHubID: "aaron"}}, d.Students...)
	src.students["cs283"] = d
	h.release()
	h.wantCalls("cs283/students", 2)
	h.see("Aaron")
	if r, _ := h.m.selected(); r.id != "cs283-bob" {
		t.Errorf("selected %q after refresh, want cs283-bob", r.id)
	}
}

func TestSwitchingClassesIsCachedAndKeepsTheTab(t *testing.T) {
	h := start(t, newFake(), "cs283")
	h.press("right")                 // Staff
	h.press("left", "left")          // Students, sidebar
	h.press("right", "right")        // back into Staff
	h.press("left", "left", "down")  // highlight cs472
	h.see("▸ cs283")                 // not opened yet
	h.wantCalls("cs472/students", 0) // moving past a class loads nothing
	h.press("enter")
	h.see("▸ cs472", "CS472 · NET-Class · no offering set", "Dan D")
	h.press("left", "up", "enter")
	h.see("▸ cs283", "Alice A")
	h.wantCalls("cs283/students", 1)
	h.wantCalls("cs472/students", 1)
}

func TestExpiredStudentInviteShowsExactCommand(t *testing.T) {
	h := start(t, newFake(), "cs283")
	h.press("down")
	want := `mgc -c cs283 --apply student create --name "Bob O'Neil" --github bob --repo cs283-bob`
	h.see("Send a new invitation: " + want)
	h.press("enter")
	h.see(want, "Leave out --apply to preview it first.", "EXPIRED", "GitHub ID")
	h.notSee("│", "Accept at") // full width, and no dead link
	h.press("esc")
	h.see("Alice A")
}

func TestCommands(t *testing.T) {
	unnamed := invite("5", "zed", "cs283-zed", 9*day)
	src := newFake()
	d := src.students["cs283"]
	d.Invites = append(d.Invites, unnamed)
	src.students["cs283"] = d
	h := start(t, src, "cs283")
	got := map[string]string{}
	for _, tb := range []tab{tabStudents, tabStaff, tabInvites} {
		h.m.setTab(tb)
		h.exec(h.m.ensure(false))
		for _, r := range h.m.rows() {
			for _, a := range r.actions {
				got[tb.String()+" "+r.id] = a.cmd.String()
			}
		}
	}
	for k, want := range map[string]string{
		"Students cs283-alice":          "mgc -c cs283 student info cs283-alice",
		"Students cs283-carol":          "mgc -c cs283 student invites cs283-carol --message",
		"Staff newprof":                 "mgc -c cs283 --apply instructor add newprof",
		"Staff ta2":                     "mgc -c cs283 --apply team add ta2",
		"Staff solo":                    "mgc -c cs283 --apply instructor add solo",
		"Staff prof":                    "",
		"Invites staff/ta2":             "mgc -c cs283 --apply team add ta2",
		"Invites student/cs283-carol/2": "mgc -c cs283 student invites cs283-carol --message",
		"Invites student/cs283-zed/5":   `mgc -c cs283 --apply student create --name "STUDENT NAME" --github zed --repo cs283-zed`,
	} {
		if got[k] != want {
			t.Errorf("%s: command %q, want %q", k, got[k], want)
		}
	}
}

func TestFilter(t *testing.T) {
	h := start(t, newFake(), "cs283")
	h.press("/", "c", "a", "r", "q", "r") // q and r are text here
	if h.quit {
		t.Fatal("q quit while filtering")
	}
	h.see(`Nothing matches "carqr"`)
	h.press("esc", "/", "b", "o", "b", "enter")
	h.see("Bob O'Neil", "/bob", "1 of 1")
	h.notSee("Alice A")
	h.press("esc")
	h.see("Alice A")
	if r, _ := h.m.selected(); r.id != "cs283-bob" {
		t.Errorf("selected %q after clearing the filter, want cs283-bob", r.id)
	}
	h.press("/", "b", "enter", "right") // a new tab starts unfiltered
	h.see("newprof", "prof", "ta2")
}

func TestOverviewFillsInProgressively(t *testing.T) {
	src := newFake()
	src.errs["cs472/staff"] = errors.New("gh: Not Found (HTTP 404)")
	h := start(t, src, "")
	h.see("All classes", "STUDENTS", "ARCHIVED")
	line := func(alias string) string {
		for _, r := range h.m.rows() {
			if r.id == alias {
				var c []string
				for _, x := range r.cells {
					c = append(c, x.text)
				}
				return strings.Join(c, "|")
			}
		}
		return ""
	}
	if got, want := line("cs283"), "cs283|CS283|wi27|3|2 (1 to resend)|4|2 (2 to resend)|0"; got != want {
		t.Errorf("cs283 = %s, want %s", got, want)
	}
	if got, want := line("cs472"), "cs472|CS472|-|1|0|error|error|2"; got != want {
		t.Errorf("cs472 = %s, want %s", got, want)
	}
	h.press("down")
	h.see("HTTP 404")
	h.press("enter") // opening a class uses the overview's data
	h.see("▸ cs472", "Dan D")
	h.wantCalls("cs472/students", 1)

	// One dataset arriving fills only its own cells.
	src = newFake()
	m, _ := newModel(src, Options{})
	h = &harness{t: t, m: m, src: src, hold: true}
	h.exec(m.Init())
	h.send(loadedMsg{key: key{"cs283", dataStaff}, res: entry{staff: src.staff["cs283"]}})
	spin := m.spin.View()
	if got, want := line("cs283"), fmt.Sprintf("cs283|CS283|wi27|%s|%s|4|2 (2 to resend)|%s", spin, spin, spin); got != want {
		t.Errorf("partial cs283 = %s, want %s", got, want)
	}
}

func TestStudentsAppearBeforeInvitationsAreChecked(t *testing.T) {
	src := newFake()
	full := src.students["cs283"]
	partial := func(read int) course.StudentData {
		d := course.StudentData{Checked: read, Total: 3}
		for i, s := range full.Students {
			if i >= read {
				s.Unread, s.Invite = true, nil
			} else if s.Invite != nil {
				d.Invites = append(d.Invites, *s.Invite)
			}
			d.Students = append(d.Students, s)
		}
		return d
	}
	src.partial = []course.StudentData{partial(0), partial(2)}
	m, _ := newModel(src, Options{Start: "cs283"})
	h := &harness{t: t, m: m, src: src, hold: true}
	h.exec(m.Init())

	deliver := func(cmd tea.Cmd) tea.Cmd { // one message; returns the next receive
		_, next := h.m.Update(cmd())
		h.checkSize()
		return next
	}
	h.see("Loading from SP-Class")
	m.entry("cs283", dataStudents).loading = false // Init's own load is held
	next := deliver(m.load("cs283", dataStudents, false))
	h.see("Alice A", "Bob O'Neil", "checking", "Students 3", "checking invitations, 0 of 3")
	h.notSee("accepted", "EXPIRED")
	h.press("down", "enter") // usable while loading
	h.see("checking...")
	h.press("esc")
	next = deliver(next)
	h.see("accepted", "EXPIRED", "checking invitations, 2 of 3")
	m.active = overview
	h.see("2/3")
	m.active = 1
	next = deliver(next)
	if next != nil {
		t.Error("nothing should follow the finished load")
	}
	h.see("pending, 5d left", "updated")
	h.notSee("checking")

	// A refresh keeps the finished rows up and reports its progress.
	next = deliver(m.load("cs283", dataStudents, true))
	h.see("accepted", "EXPIRED", "pending, 5d left", "checking invitations, 0 of 3")
	deliver(deliver(next))
	h.see("updated")
	h.notSee("checking")
}

func TestErrorsAndRetry(t *testing.T) {
	src := newFake()
	src.errs["cs283/students"] = errors.New("gh: Bad credentials (HTTP 401)")
	h := start(t, src, "cs283")
	h.see("Bad credentials", "Press r to try again")
	h.press("right", "left") // coming back does not hammer GitHub
	h.wantCalls("cs283/students", 1)
	delete(src.errs, "cs283/students")
	h.press("r")
	h.see("Alice A")

	src.errs["cs283/students"] = errors.New("offline")
	h.press("r") // a failed refresh keeps the old rows
	h.see("Alice A", "could not load students: offline")
}

func TestUnreadableInvitationIsNotShownAsAccepted(t *testing.T) {
	src := newFake()
	src.students["cs283"] = course.StudentData{
		Students: []course.StudentRow{{Repo: "cs283-x", Name: "X", GitHubID: "x", InviteErr: "HTTP 500"}},
		Failed:   []string{"cs283-x: HTTP 500"},
	}
	h := start(t, src, "cs283")
	h.see("unknown", "invitations unknown for 1 repositories")
	h.notSee("accepted")
}

func TestArchiveTab(t *testing.T) {
	h := start(t, newFake(), "cs472")
	h.press("right", "right", "right")
	h.see("cs472-eve-wi26", "read-only", "NOT ARCHIVED", "2026-12-14")

	h = start(t, newFake(), "cs283")
	h.press("right", "right", "right")
	h.see("No CS283 repositories in archive-org yet.", "mgc -c cs283 archive migrate")

	src := newFake()
	src.org = ""
	h = start(t, src, "cs283")
	h.press("right", "right", "right")
	h.see("No archive organization is configured.")
	h.wantCalls("cs283/archive", 0)
}

func TestQuit(t *testing.T) {
	for _, k := range []string{"q", "ctrl+c"} {
		h := start(t, newFake(), "cs283")
		h.press(k)
		if !h.quit {
			t.Errorf("%s did not quit", k)
		}
	}
}

// Every view must fit every window; harness.checkSize does the checking.
func TestViewsFitAnyWindow(t *testing.T) {
	src := newFake()
	d := src.students["cs283"]
	for i := 0; i < 60; i++ {
		id := fmt.Sprintf("student%02d", i)
		d.Students = append(d.Students, course.StudentRow{Repo: "cs283-" + id, Name: "王小明 " + strings.Repeat("Long", i%9), GitHubID: id})
	}
	src.students["cs283"] = d
	for _, size := range [][2]int{{200, 60}, {120, 24}, {80, 24}, {76, 20}, {75, 20}, {40, 10}, {10, 3}} {
		for _, first := range []string{"cs283", ""} {
			h := start(t, src, first)
			h.send(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			h.press("down", "enter", "down", "down", "end", "esc", "end", "right", "enter", "esc", "right", "right", "left", "left", "left", "left", "end", "/", "x", "esc", "p", "c", "o", "p")
		}
	}
	h := start(t, src, "cs283")
	h.press("end")
	h.see("63 of 63", "student59")
}

func TestTerminalControlCharactersAreRemoved(t *testing.T) {
	src := newFake()
	src.students["cs283"] = course.StudentData{Students: []course.StudentRow{{Repo: "r", Name: "Evil\x1b[2J\nName", GitHubID: "e"}}}
	h := start(t, src, "cs283")
	h.see("Evil [2J Name")
	h.press("enter")
	h.notSee("\x1b[2J")
}

func TestCommandQuotingAndWrapping(t *testing.T) {
	c := command{"mgc", "--apply", "student", "create", "--name", `Pat "$HOME" O'Hara`, "--github", "pat"}
	if got, want := c.String(), `mgc --apply student create --name 'Pat "$HOME" O'\''Hara' --github pat`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	lines := c.lines(44)
	if len(lines) < 2 {
		t.Fatalf("not wrapped: %q", lines)
	}
	joined := ""
	for i, l := range lines {
		if lipgloss.Width(l) > 44 {
			t.Errorf("line too wide: %q", l)
		}
		if i < len(lines)-1 && !strings.HasSuffix(l, ` \`) {
			t.Errorf("no continuation: %q", l)
		}
		joined += strings.TrimPrefix(strings.TrimSuffix(l, `\`), "  ")
	}
	if joined != c.String() {
		t.Errorf("wrapped command changed: %s", joined)
	}
}

// recordingAPI answers every read with an empty list or object.
type recordingAPI struct{ calls []string }

func (r *recordingAPI) Run(args ...string) ([]byte, error) {
	r.calls = append(r.calls, strings.Join(args, " "))
	if strings.HasSuffix(args[len(args)-1], "/teams/graders") {
		return []byte(`{}`), nil
	}
	return []byte(`[]`), nil
}
func (r *recordingAPI) RunInput([]byte, ...string) ([]byte, error) { return nil, errors.New("write") }

func TestGitHubSource(t *testing.T) {
	cfg := config.Scaffold("cs101")
	cl := cfg.Classrooms["cs101"]
	cl.Organization, cl.CourseTitle, cl.Offering = "Org-101", "Intro", "fa27"
	cfg.Classrooms["cs101"] = cl
	api := &recordingAPI{}
	src, err := NewGitHubSource(cfg, api)
	if err != nil {
		t.Fatal(err)
	}
	want := Classroom{"cs101", "CS101", "CS101: Intro", "Org-101", "fa27"}
	if got := src.Classrooms(); len(got) != 1 || got[0] != want {
		t.Errorf("classrooms = %+v", got)
	}
	if _, err := src.Archived("cs101"); src.ArchiveOrg() != "" || err == nil {
		t.Errorf("archive should be unavailable: %v", err)
	}
	cfg.Archive.Organization = "arch"
	if src, err = NewGitHubSource(cfg, api); err != nil {
		t.Fatal(err)
	}
	_, e1 := src.Students("cs101", nil)
	_, e2 := src.Staff("cs101")
	_, e3 := src.Archived("cs101")
	if e1 != nil || e2 != nil || e3 != nil {
		t.Errorf("errors: %v, %v, %v", e1, e2, e3)
	}
	if len(api.calls) == 0 || !strings.Contains(strings.Join(api.calls, "\n"), "orgs/arch/repos") {
		t.Errorf("calls = %v", api.calls)
	}
}

func TestPendingOnly(t *testing.T) {
	h := start(t, newFake(), "cs283")
	h.press("down", "p") // bob is selected, and stays selected
	h.see("Bob O'Neil", "Carol C", "pending only", "1 of 2")
	h.notSee("Alice A")
	h.press("right") // stays on for Staff
	h.see("newprof", "ta2")
	h.notSee("solo")
	h.press("left", "left", "end", "enter") // and for the next class
	h.see("Nobody is pending")
	h.press("p")
	h.see("Dan D")
	h.notSee("pending only")
	h.press("right", "right", "p")
	h.see("p works on the Students and Staff tabs")

	// Someone whose invitation could not be read is not hidden.
	src := newFake()
	src.students["cs283"] = course.StudentData{Students: []course.StudentRow{{Repo: "r", Name: "Xena", GitHubID: "x", InviteErr: "HTTP 500"}}}
	h = start(t, src, "cs283")
	h.press("p")
	h.see("Xena")
}

func TestLastPushColumn(t *testing.T) {
	src := newFake()
	d := src.students["cs283"]
	d.Students[0].LastPush = time.Now().Add(-12*day - time.Hour)
	h := start(t, src, "cs283")
	h.see("LAST PUSH", "12d ago", "none yet")
	h.press("/", "n", "o", "n", "e", "enter") // find who has not started
	h.see("Bob O'Neil")
	h.notSee("Alice A")
	if got := ago(time.Now().Add(-5*time.Hour - time.Minute)); got != "5h ago" {
		t.Errorf("ago = %q", got)
	}
}

func TestNarrowStudentsDropTheRepositoryColumn(t *testing.T) {
	h := start(t, newFake(), "cs283")
	h.see("REPOSITORY", "cs283-carol")
	h.send(tea.WindowSizeMsg{Width: 80, Height: 24})
	h.see("pending, 5d left", "none yet")
	h.notSee("REPOSITORY")
	h.press("enter")
	h.see("cs283-alice")
}

func TestCopyAndOpen(t *testing.T) {
	src := newFake()
	src.staff["cs283"] = append(src.staff["cs283"], course.StaffRow{Login: "z@x.edu", Grader: true, Invite: &course.Invite{Name: "z@x.edu", Email: "z@x.edu", Expired: true}})
	h := start(t, src, "cs283")
	var copied, opened string
	sure, fail := true, error(nil)
	h.m.copyText = func(s string) (bool, error) { copied = s; return sure, fail }
	h.m.openURL = func(s string) error { opened = s; return fail }

	h.press("down", "c")
	if want := `mgc -c cs283 --apply student create --name "Bob O'Neil" --github bob --repo cs283-bob`; copied != want {
		t.Errorf("copied %q, want %q", copied, want)
	}
	h.see("Copied: mgc")
	h.press("o")
	if opened != "https://github.com/SP-Class/cs283-bob" {
		t.Errorf("opened %q", opened)
	}
	h.press("up")
	h.notSee("Opened") // gone at the next key

	copied = ""
	h.press("enter", "c") // works from the details page too
	if copied != "mgc -c cs283 student info cs283-alice" {
		t.Errorf("copied %q from details", copied)
	}
	h.see("Copied:", "GitHub ID")
	h.press("esc", "right", "end", "c", "o")
	if !strings.HasSuffix(copied, "team add GITHUB_ID") || !strings.HasSuffix(opened, "/orgs/SP-Class/people/pending_invitations") {
		t.Errorf("email invitation: copied %q, opened %q", copied, opened)
	}
	h.press("c")
	h.see("Replace GITHUB_ID before you run it")

	h.press("home", "up", "up", "up", "up", "up")
	sure = false
	h.press("c")
	h.see("Sent to your terminal's clipboard")
	fail = errors.New("no browser found")
	h.press("o")
	h.see("Could not open a browser. The page is https://github.com/newprof")
	copied = ""
	h.press("left", "left", "c")
	if h.see("No command to copy here"); copied != "" {
		t.Error("copied from the sidebar")
	}
}

func TestDesktopCommands(t *testing.T) {
	sys := func(goos, commands, env string) system {
		return system{goos,
			func(c string) bool { return strings.Contains(" "+commands+" ", " "+c+" ") },
			func(e string) string {
				if strings.Contains(env, e) {
					return "x"
				}
				return ""
			}}
	}
	for _, c := range []struct {
		name         string
		sys          system
		copier, open string // first choice
	}{
		{"mac", sys("darwin", "pbcopy open", ""), "pbcopy", "open"},
		{"mac over ssh", sys("darwin", "pbcopy open", "SSH_CONNECTION"), "", "open"},
		{"orbstack", sys("linux", "mac xclip xdg-open", ""), "mac pbcopy", "mac open"},
		{"linux desktop", sys("linux", "xclip xdg-open", "DISPLAY"), "xclip -selection clipboard", "xdg-open"},
		{"linux server", sys("linux", "xclip xdg-open", ""), "", ""},
		{"windows", sys("windows", "clip rundll32", ""), "clip", "rundll32 url.dll,FileProtocolHandler"},
	} {
		first := func(l [][]string) string {
			if len(l) == 0 {
				return ""
			}
			return strings.Join(l[0], " ")
		}
		if got := first(c.sys.copiers()); got != c.copier {
			t.Errorf("%s: copy with %q, want %q", c.name, got, c.copier)
		}
		if got := first(c.sys.openers()); got != c.open {
			t.Errorf("%s: open with %q, want %q", c.name, got, c.open)
		}
	}
	var b strings.Builder
	if err := terminalCopy(&b, "mgc"); err != nil || b.String() != "\x1b]52;c;bWdj\x07" {
		t.Errorf("terminal copy = %q, %v", b.String(), err)
	}
	if openURL("file:///etc/passwd") == nil {
		t.Error("only web pages may be opened")
	}
}
