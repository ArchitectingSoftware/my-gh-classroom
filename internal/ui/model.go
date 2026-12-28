package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type tab int

const (
	tabStudents tab = iota
	tabStaff
	tabInvites
	tabArchive
	tabCount
)

func (t tab) String() string { return [...]string{"Students", "Staff", "Invites", "Archive"}[t] }

// dataset is one separately loaded (and cached) piece of a classroom.
type dataset int

const (
	dataStudents dataset = iota
	dataStaff
	dataArchive
)

type key struct {
	alias string
	data  dataset
}

// entry is a cached load. After a failed refresh the earlier values are
// kept and err is set.
type entry struct {
	loading bool
	loaded  bool
	err     string
	at      time.Time

	// partial means the first load is still running but students already
	// has usable rows. progress is how far a load (or refresh) has got.
	partial  bool
	progress string // e.g. "12 of 52", or ""

	students course.StudentData
	staff    []course.StaffRow
	archive  []course.ArchivedRepo
}

// loadedMsg delivers a finished load.
type loadedMsg struct {
	key key
	res entry
	err error
}

// progressMsg delivers partial student data. The rest of the same load
// follows on next, ending with a loadedMsg.
type progressMsg struct {
	key  key
	data course.StudentData
	next chan tea.Msg
}

// flashMsg shows a short result in place of the command line.
type flashMsg string

func receive(ch chan tea.Msg) tea.Cmd { return func() tea.Msg { return <-ch } }

// Options configure the dashboard.
type Options struct {
	// Start is the classroom alias to open; "" opens "All classes".
	Start string
	// Command begins every command shown, e.g. {"mgc"} or
	// {"mgc", "--config", "other.json"}.
	Command []string
}

// overview is the active index of the "All classes" entry; classroom i is
// at index i+1.
const overview = 0

type model struct {
	src        Source
	rooms      []Classroom
	archiveOrg string
	command    command

	cache map[key]*entry

	active  int // what the right side shows
	sideCur int // highlighted sidebar entry
	sidebar bool
	tab     tab
	cursor  int

	detail    string // id of the row whose details are open, or ""
	detailOff int

	filter    textinput.Model
	filtering bool

	// pendingOnly hides everyone who has accepted, on the tabs where that
	// means something. It stays on across tabs and classes.
	pendingOnly bool

	flash string // result of the last key, shown until the next one

	// Replaced in tests.
	copyText func(string) (sure bool, err error)
	openURL  func(string) error

	spin     spinner.Model
	spinning bool

	width, height int
}

func newModel(src Source, opt Options) (*model, error) {
	m := &model{
		src:        src,
		rooms:      src.Classrooms(),
		archiveOrg: src.ArchiveOrg(),
		command:    opt.Command,
		cache:      map[key]*entry{},
		filter:     textinput.New(),
		spin:       spinner.New(spinner.WithSpinner(spinner.MiniDot)),
		copyText:   copyText,
		openURL:    openURL,
		width:      80,
		height:     24,
	}
	if len(m.command) == 0 {
		m.command = command{"mgc"}
	}
	m.filter.Prompt = "/"
	m.filter.Cursor.SetMode(cursor.CursorStatic)
	if opt.Start != "" {
		for i, r := range m.rooms {
			if r.Alias == opt.Start {
				m.active = i + 1
			}
		}
		if m.active == overview {
			return nil, fmt.Errorf("classroom '%s' does not exist", opt.Start)
		}
	}
	m.sideCur = m.active
	return m, nil
}

// Run shows the dashboard until the user quits.
func Run(src Source, opt Options) error {
	m, err := newModel(src, opt)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

func (m *model) Init() tea.Cmd { return m.ensure(false) }

// ---------------------------------------------------------------- loading

func (m *model) entry(alias string, d dataset) *entry {
	k := key{alias, d}
	e, ok := m.cache[k]
	if !ok {
		e = &entry{}
		m.cache[k] = e
	}
	return e
}

func tabData(t tab) []dataset {
	switch t {
	case tabStudents:
		return []dataset{dataStudents}
	case tabStaff:
		return []dataset{dataStaff}
	case tabInvites:
		return []dataset{dataStudents, dataStaff}
	default:
		return []dataset{dataArchive}
	}
}

// ensure loads what the current view needs. Data already cached (or that
// failed to load) is left alone unless refresh is set.
func (m *model) ensure(refresh bool) tea.Cmd {
	var cmds []tea.Cmd
	if m.active == overview {
		for _, r := range m.rooms {
			for _, d := range []dataset{dataStaff, dataArchive, dataStudents} {
				cmds = append(cmds, m.load(r.Alias, d, refresh))
			}
		}
	} else {
		for _, d := range tabData(m.tab) {
			cmds = append(cmds, m.load(m.room().Alias, d, refresh))
		}
	}
	if !m.spinning && m.anyLoading() {
		m.spinning = true
		cmds = append(cmds, m.spin.Tick)
	}
	return tea.Batch(cmds...)
}

func (m *model) load(alias string, d dataset, refresh bool) tea.Cmd {
	if d == dataArchive && m.archiveOrg == "" {
		return nil
	}
	e := m.entry(alias, d)
	if e.loading || (!refresh && (e.loaded || e.err != "")) {
		return nil
	}
	e.loading = true
	src := m.src
	if d == dataStudents {
		return func() tea.Msg {
			ch := make(chan tea.Msg)
			go func() {
				msg := loadedMsg{key: key{alias, d}}
				msg.res.students, msg.err = src.Students(alias, func(p course.StudentData) {
					ch <- progressMsg{msg.key, p, ch}
				})
				ch <- msg
			}()
			return <-ch
		}
	}
	return func() tea.Msg {
		msg := loadedMsg{key: key{alias, d}}
		switch d {
		case dataStaff:
			msg.res.staff, msg.err = src.Staff(alias)
		case dataArchive:
			msg.res.archive, msg.err = src.Archived(alias)
		}
		return msg
	}
}

// advance shows partial student data. During a refresh the complete
// earlier rows stay up, and only the progress changes.
func (m *model) advance(msg progressMsg) {
	m.keepSelection(func() {
		e := m.entry(msg.key.alias, msg.key.data)
		e.progress = fmt.Sprintf("%d of %d", msg.data.Checked, msg.data.Total)
		if !e.loaded {
			e.students, e.partial, e.err = msg.data, true, ""
		}
	})
}

func (m *model) finish(msg loadedMsg) {
	m.keepSelection(func() {
		e := m.entry(msg.key.alias, msg.key.data)
		if msg.err != nil {
			e.loading, e.progress, e.err = false, "", clean(course.ErrorText(msg.err))
		} else {
			*e = msg.res
			e.loaded, e.at = true, time.Now()
		}
	})
}

// keepSelection runs change, which may add or move rows, and keeps the
// same row selected.
func (m *model) keepSelection(change func()) {
	selected := ""
	if r, ok := m.selected(); ok {
		selected = r.id
	}
	change()
	rows := m.rows()
	for i, r := range rows {
		if r.id == selected {
			m.cursor = i
		}
	}
	m.moveTo(m.cursor)
	if m.detail != "" {
		if _, ok := m.detailRow(); !ok {
			m.detail = ""
		}
	}
}

func (m *model) anyLoading() bool {
	for _, e := range m.cache {
		if e.loading {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------- current view

// room is the active classroom; only valid when active != overview.
func (m *model) room() Classroom { return m.rooms[m.active-1] }

func (m *model) builder(r Classroom) builder {
	return builder{base: append(append(command{}, m.command...), "-c", r.Alias), room: r}
}

// allRows are the current table's rows before filtering.
func (m *model) allRows() []row {
	if m.active == overview {
		return m.overviewRows()
	}
	r := m.room()
	b := m.builder(r)
	switch m.tab {
	case tabStudents:
		return b.students(m.entry(r.Alias, dataStudents).students)
	case tabStaff:
		return b.staff(m.entry(r.Alias, dataStaff).staff)
	case tabInvites:
		return b.invites(m.entry(r.Alias, dataStudents).students, m.entry(r.Alias, dataStaff).staff)
	default:
		return b.archived(m.archiveOrg, m.entry(r.Alias, dataArchive).archive)
	}
}

func (m *model) rows() []row {
	q := strings.TrimSpace(m.filter.Value())
	var out []row
	for _, r := range m.allRows() {
		if r.matches(q) && (r.pending || !m.hidesAccepted()) {
			out = append(out, r)
		}
	}
	return out
}

// canHideAccepted is whether the current table mixes accepted and pending
// people.
func (m *model) canHideAccepted() bool {
	return m.active != overview && (m.tab == tabStudents || m.tab == tabStaff)
}

func (m *model) hidesAccepted() bool { return m.pendingOnly && m.canHideAccepted() }

func (m *model) selected() (row, bool) {
	rows := m.rows()
	if m.cursor < 0 || m.cursor >= len(rows) {
		return row{}, false
	}
	return rows[m.cursor], true
}

func (m *model) detailRow() (row, bool) {
	for _, r := range m.allRows() {
		if r.id == m.detail {
			return r, true
		}
	}
	return row{}, false
}

// ---------------------------------------------------------------- update

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case loadedMsg:
		m.finish(msg)
	case flashMsg:
		m.flash = string(msg)
	case progressMsg:
		m.advance(msg)
		return m, receive(msg.next)
	case spinner.TickMsg:
		if !m.anyLoading() {
			m.spinning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	k := msg.String()
	m.flash = ""
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.filtering {
		return m.filterKey(msg)
	}
	switch k {
	case "q":
		return tea.Quit
	case "r":
		return m.ensure(true)
	case "c":
		return m.copyCommand()
	case "o":
		return m.openPage()
	}
	if m.detail != "" {
		m.detailKey(k)
		return nil
	}

	switch k {
	case "/":
		m.sidebar, m.filtering = false, true
		return m.filter.Focus()
	case "esc":
		m.clearFilter()
	case "p":
		if !m.canHideAccepted() {
			m.flash = "p works on the Students and Staff tabs"
			return nil
		}
		m.keepSelection(func() { m.pendingOnly = !m.pendingOnly })
	case "left":
		m.left()
		return m.ensure(false)
	case "right":
		return m.right()
	case "enter":
		if m.sidebar {
			return m.open(m.sideCur)
		}
		if r, ok := m.selected(); ok {
			if m.active == overview {
				return m.openAlias(r.id)
			}
			m.detail, m.detailOff = r.id, 0
		}
	default:
		if m.sidebar {
			m.sideCur = step(k, m.sideCur, len(m.rooms)+1, m.pageSize())
		} else {
			m.moveTo(step(k, m.cursor, len(m.rows()), m.pageSize()))
		}
	}
	return nil
}

// target is the row c and o act on.
func (m *model) target() (row, bool) {
	switch {
	case m.detail != "":
		return m.detailRow()
	case m.sidebar:
		return row{}, false
	}
	return m.selected()
}

func (m *model) copyCommand() tea.Cmd {
	r, ok := m.target()
	if !ok || len(r.actions) == 0 {
		m.flash = "No command to copy here"
		return nil
	}
	a, copyText := r.actions[0], m.copyText
	return func() tea.Msg {
		text := a.cmd.String()
		sure, err := copyText(text)
		if err != nil {
			return flashMsg("Could not copy: " + clean(err.Error()))
		}
		s := "Copied: " + text
		if !sure {
			s = "Sent to your terminal's clipboard. If it does not paste, press enter and select the command."
		}
		if a.fill != "" {
			s = "Copied. Replace " + a.fill + " before you run it."
		}
		return flashMsg(s)
	}
}

func (m *model) openPage() tea.Cmd {
	r, ok := m.target()
	if !ok || r.url == "" {
		m.flash = "No page to open here"
		return nil
	}
	openURL := m.openURL
	return func() tea.Msg {
		if err := openURL(r.url); err != nil {
			return flashMsg("Could not open a browser. The page is " + clean(r.url))
		}
		return flashMsg("Opened " + clean(r.url))
	}
}

// step applies an up/down style key to position i of n.
func step(k string, i, n, page int) int {
	switch k {
	case "up":
		i--
	case "down":
		i++
	case "pgup":
		i -= page
	case "pgdown":
		i += page
	case "home":
		i = 0
	case "end":
		i = n - 1
	}
	return max(0, min(i, n-1))
}

func (m *model) moveTo(i int) { m.cursor = max(0, min(i, len(m.rows())-1)) }

func (m *model) filterKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "enter":
		m.filtering = false
		m.filter.Blur()
		return nil
	case "esc":
		m.clearFilter()
		return nil
	case "up", "down", "pgup", "pgdown":
		m.moveTo(step(msg.String(), m.cursor, len(m.rows()), m.pageSize()))
		return nil
	}
	before := m.filter.Value()
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(msg)
	if m.filter.Value() != before {
		m.cursor = 0
	}
	return cmd
}

func (m *model) clearFilter() {
	r, ok := m.selected()
	m.filtering = false
	m.filter.Blur()
	m.filter.SetValue("")
	if !ok {
		m.cursor = 0
		return
	}
	for i, x := range m.rows() {
		if x.id == r.id {
			m.cursor = i
		}
	}
}

func (m *model) detailKey(k string) {
	switch k {
	case "esc", "enter", "left":
		m.detail = ""
	default:
		m.detailOff = step(k, m.detailOff, m.detailOverflow()+1, m.pageSize())
	}
}

// left moves to the previous tab, and from the first one to the sidebar.
func (m *model) left() {
	switch {
	case m.sidebar:
	case m.active == overview || m.tab == 0:
		m.sidebar, m.sideCur = true, m.active
	default:
		m.setTab(m.tab - 1)
	}
}

// right leaves the sidebar for the highlighted entry, or moves to the next
// tab.
func (m *model) right() tea.Cmd {
	switch {
	case m.sidebar:
		return m.open(m.sideCur)
	case m.active != overview && m.tab < tabCount-1:
		m.setTab(m.tab + 1)
	}
	return m.ensure(false)
}

func (m *model) setTab(t tab) {
	m.tab = t
	m.resetTable()
}

// resetTable starts a different table at the top, unfiltered.
func (m *model) resetTable() {
	m.clearFilter()
	m.cursor = 0
}

// open shows sidebar entry i. Only the view changes, never the config's
// default classroom. The current tab is kept, to compare classes.
func (m *model) open(i int) tea.Cmd {
	m.sidebar, m.sideCur = false, i
	if i != m.active {
		m.active = i
		m.resetTable()
	}
	return m.ensure(false)
}

func (m *model) openAlias(alias string) tea.Cmd {
	for i, r := range m.rooms {
		if r.Alias == alias {
			return m.open(i + 1)
		}
	}
	return nil
}
