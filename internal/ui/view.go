package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/ArchitectingSoftware/my-gh-classroom/internal/course"
	"github.com/charmbracelet/lipgloss"
)

// Colors are the terminal's own 16, so the user's theme applies.
var (
	styleBold     = lipgloss.NewStyle().Bold(true)
	styleDim      = lipgloss.NewStyle().Faint(true)
	styleSelected = lipgloss.NewStyle().Reverse(true)
	styleAccent   = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	styleTones    = map[tone]lipgloss.Style{
		toneNone: lipgloss.NewStyle(),
		toneGood: lipgloss.NewStyle().Foreground(lipgloss.Color("2")),
		toneWarn: lipgloss.NewStyle().Foreground(lipgloss.Color("3")),
		toneBad:  lipgloss.NewStyle().Foreground(lipgloss.Color("1")).Bold(true),
		toneDim:  styleDim,
	}
)

const (
	minWidth, minHeight = 40, 10
	// Below this width the sidebar and the table take turns on screen.
	narrowWidth = 76
	maxSidebar  = 32
	// Lines around the table: header, tabs, filter, column names, status,
	// command, keys.
	chromeLines = 7
)

func (m *model) pageSize() int { return max(1, m.height-chromeLines) }

func (m *model) View() string {
	if m.width < minWidth || m.height < minHeight {
		return fmt.Sprintf("Please enlarge the window\n(at least %dx%d). q quits.", minWidth, minHeight)
	}
	if m.detail != "" {
		if r, ok := m.detailRow(); ok {
			return m.detailView(r)
		}
	}
	bodyH := m.height - 2
	var body []string
	switch {
	case m.width >= narrowWidth:
		sw := m.sidebarWidth()
		side := m.sidebarView(sw, bodyH)
		main := m.mainView(m.width-sw-3, bodyH)
		for i := range side {
			body = append(body, side[i]+styleDim.Render(" │ ")+main[i])
		}
	case m.sidebar:
		body = m.sidebarView(m.width, bodyH)
	default:
		body = m.mainView(m.width, bodyH)
	}
	body = append(body, m.hintLine(), m.keysLine())
	return strings.Join(body, "\n")
}

// ---------------------------------------------------------------- sidebar

func sidebarText(r Classroom) string {
	s := r.Label
	if r.Offering != "" {
		s += " · " + r.Offering
	}
	return clean(s)
}

func (m *model) aliasWidth() int {
	w := 0
	for _, r := range m.rooms {
		w = max(w, lipgloss.Width(r.Alias))
	}
	return min(w, 14)
}

func (m *model) sidebarWidth() int {
	w := lipgloss.Width("▸ All classes")
	for _, r := range m.rooms {
		w = max(w, 2+m.aliasWidth()+2+lipgloss.Width(sidebarText(r)))
	}
	return min(w, maxSidebar)
}

func (m *model) sidebarView(w, h int) []string {
	aw := m.aliasWidth()
	lines := []string{styleBold.Render(fit("Classes", w)), fit("", w)}
	first := scrollStart(m.sideCur, len(m.rooms)+1, h-len(lines))
	for i := first; i <= len(m.rooms) && len(lines) < h; i++ {
		mark := "  "
		if i == m.active {
			mark = "▸ "
		}
		name, extra := "All classes", ""
		if i > 0 {
			r := m.rooms[i-1]
			name, extra = fit(r.Alias, aw), "  "+sidebarText(r)
		}
		switch line := fit(mark+name+extra, w); {
		case m.sidebar && i == m.sideCur:
			lines = append(lines, styleSelected.Render(line))
		case i == m.active:
			lines = append(lines, styleBold.Render(line))
		default:
			lines = append(lines, line)
		}
	}
	return padLines(lines, w, h)
}

// scrollStart is the first visible item so that item cur of n fits in h
// lines.
func scrollStart(cur, n, h int) int {
	if h < 1 || n <= h {
		return 0
	}
	return max(0, min(cur-h/2, n-h))
}

func padLines(lines []string, w, h int) []string {
	for len(lines) < h {
		lines = append(lines, strings.Repeat(" ", max(0, w)))
	}
	return lines[:h]
}

// ---------------------------------------------------------------- main area

func (m *model) mainView(w, h int) []string {
	lines := []string{m.headerLine(w), m.tabsLine(w), m.filterLine(w)}
	tableH := h - len(lines) - 1 // the last line is the status
	lines = append(lines, m.tableView(w, tableH)...)
	return append(lines, m.statusLine(w))
}

func (m *model) headerLine(w int) string {
	if m.active == overview {
		return styleBold.Render(fit("All classes", w))
	}
	r := m.room()
	offering := r.Offering
	if offering == "" {
		offering = "no offering set"
	}
	return styleBold.Render(fit(clean(r.FullName+" · "+r.Organization+" · "+offering), w))
}

// tabCountText is the tab's row count once its data has loaded.
func (m *model) tabCountText(t tab) string {
	r := m.room()
	n := 0
	for _, d := range tabData(t) {
		e := m.entry(r.Alias, d)
		if !e.loaded && !(t == tabStudents && e.partial) {
			return ""
		}
	}
	st, sf := m.entry(r.Alias, dataStudents), m.entry(r.Alias, dataStaff)
	switch t {
	case tabStudents:
		n = len(st.students.Students)
	case tabStaff:
		n = len(sf.staff)
	case tabInvites:
		n = len(st.students.Invites) + staffInvites(sf.staff)
	case tabArchive:
		n = len(m.entry(r.Alias, dataArchive).archive)
	}
	return fmt.Sprintf(" %d", n)
}

func (m *model) tabsLine(w int) string {
	if m.active == overview {
		return styleDim.Render(fit(fmt.Sprintf("%d configured", len(m.rooms)), w))
	}
	var labels []string
	total := 0
	for t := tab(0); t < tabCount; t++ {
		l := " " + t.String() + m.tabCountText(t) + " "
		labels = append(labels, l)
		total += lipgloss.Width(l) + 1
	}
	if total > w { // drop the counts
		for t := range labels {
			labels[t] = tab(t).String() + " "
		}
	}
	out, used := "", 0
	for t, l := range labels {
		l = fit(l, min(lipgloss.Width(l), max(0, w-used)))
		used += lipgloss.Width(l)
		switch {
		case tab(t) != m.tab:
			out += l
		case m.sidebar:
			out += styleBold.Underline(true).Render(l)
		default:
			out += styleSelected.Bold(true).Render(l)
		}
		if used < w {
			out, used = out+" ", used+1
		}
	}
	return out + strings.Repeat(" ", max(0, w-used))
}

func (m *model) filterLine(w int) string {
	var on []string
	if m.hidesAccepted() {
		on = append(on, "pending only (p shows everyone)")
	}
	if v := m.filter.Value(); v != "" {
		on = append(on, "/"+clean(v)+" (esc clears)")
	}
	switch {
	case m.filtering:
		m.filter.Width = max(1, w-3)
		v := m.filter.View()
		return v + strings.Repeat(" ", max(0, w-lipgloss.Width(v)))
	case len(on) > 0:
		return styleAccent.Render(fit(strings.Join(on, "  "), w))
	}
	return fit("", w)
}

func (m *model) columns() []string {
	if m.active == overview {
		return []string{"CLASS", "COURSE", "OFFERING", "STUDENTS", "PENDING", "STAFF", "PENDING", "ARCHIVED"}
	}
	switch m.tab {
	case tabStudents:
		return []string{"STUDENT", "GITHUB ID", "REPOSITORY", "INVITATION", "LAST PUSH"}
	case tabStaff:
		return []string{"GITHUB ID", "ROLE", "STATUS"}
	case tabInvites:
		return []string{"NAME", "GITHUB ID", "INVITED TO", "INVITATION"}
	default:
		return []string{"REPOSITORY", "STUDENT", "GITHUB ID", "OFFERING", "ARCHIVED ON", "STATE"}
	}
}

const columnGap = 2

func without[T any](s []T, i int) []T {
	return append(append([]T{}, s[:i]...), s[i+1:]...)
}

// naturalWidth is the width a table needs to show everything.
func naturalWidth(head []string, rows []row) int {
	total := columnGap * (len(head) - 1)
	for _, w := range columnWidths(head, rows, math.MaxInt) {
		total += w
	}
	return total
}

// columnWidths sizes columns to their content, then shrinks the widest
// until they fit in w.
func columnWidths(head []string, rows []row, w int) []int {
	widths := make([]int, len(head))
	total := columnGap * (len(head) - 1)
	for i, h := range head {
		widths[i] = lipgloss.Width(h)
		for _, r := range rows {
			widths[i] = max(widths[i], lipgloss.Width(r.cells[i].text))
		}
		total += widths[i]
	}
	for ; total > w; total-- {
		big := 0
		for i := range widths {
			if widths[i] > widths[big] {
				big = i
			}
		}
		if widths[big] <= 3 {
			break
		}
		widths[big]--
	}
	return widths
}

func (m *model) tableView(w, h int) []string {
	rows := m.rows()
	if len(rows) == 0 {
		var lines []string
		for _, p := range m.emptyText() {
			for _, l := range wrap(p, w) {
				lines = append(lines, fit(l, w))
			}
		}
		return padLines(lines, w, h)
	}
	head := m.columns()
	if m.active != overview && m.tab == tabStudents && naturalWidth(head, rows) > w {
		// Better to drop the repository name (it is in the details) than to
		// cut off how long an invitation has left.
		const repository = 2
		head = without(head, repository)
		rows = append([]row{}, rows...)
		for i := range rows {
			rows[i].cells = without(rows[i].cells, repository)
		}
	}
	widths := columnWidths(head, rows, w)
	gap := strings.Repeat(" ", columnGap)

	cells := make([]string, len(head))
	for i, c := range head {
		cells[i] = fit(c, widths[i])
	}
	lines := []string{styleDim.Render(fit(strings.Join(cells, gap), w))}

	first := scrollStart(m.cursor, len(rows), h-1)
	for i := first; i < len(rows) && len(lines) < h; i++ {
		used := 0
		for j, c := range rows[i].cells {
			cells[j] = fit(c.text, widths[j])
			used += widths[j] + columnGap
		}
		if i == m.cursor && !m.sidebar {
			lines = append(lines, styleSelected.Render(fit(strings.Join(cells, gap), w)))
			continue
		}
		if used-columnGap > w { // too narrow even after shrinking
			lines = append(lines, fit(strings.Join(cells, gap), w))
			continue
		}
		for j, c := range rows[i].cells {
			cells[j] = styleTones[c.tone].Render(cells[j])
		}
		lines = append(lines, strings.Join(cells, gap)+strings.Repeat(" ", w-used+columnGap))
	}
	return padLines(lines, w, h)
}

// emptyText explains a table with no rows: still loading, failed, filtered
// out, or really empty.
func (m *model) emptyText() []string {
	if m.active == overview {
		return []string{fmt.Sprintf("No classes match \"%s\".", clean(m.filter.Value()))}
	}
	r := m.room()
	if m.tab == tabArchive && m.archiveOrg == "" {
		return []string{"No archive organization is configured.", `Set "archive": {"organization": "YOUR_ARCHIVE_ORG"} in config.json, then run: mgc archive verify`}
	}
	var errs []string
	loading := false
	for _, d := range tabData(m.tab) {
		e := m.entry(r.Alias, d)
		loading = loading || e.loading && !e.loaded
		if e.err != "" && !e.loading {
			errs = append(errs, "Could not load: "+e.err, "Press r to try again.")
		}
	}
	switch {
	case loading:
		s := m.spin.View() + " Loading from " + r.Organization + "..."
		if e := m.entry(r.Alias, dataStudents); (m.tab == tabInvites || m.tab == tabStudents) && e.progress != "" {
			s = m.spin.View() + " Checking invitations, " + e.progress + "..."
		} else if m.tab == tabArchive {
			s = m.spin.View() + " Loading from " + m.archiveOrg + "..."
		}
		return append(errs, s)
	case len(errs) > 0:
		return errs
	case len(m.allRows()) > 0 && m.filter.Value() == "":
		return []string{"Nobody is pending. Everyone who was invited has accepted. (p shows everyone)"}
	case len(m.allRows()) > 0:
		return []string{fmt.Sprintf("Nothing matches \"%s\".", clean(m.filter.Value()))}
	}
	b := m.builder(r)
	switch m.tab {
	case tabStudents:
		return []string{"No student repositories in " + r.Organization + " yet.", "Preview creating them from a roster with: " + b.cmd("classroom", "import", "ROSTER.csv").String()}
	case tabStaff:
		return []string{"No owners or graders found in " + r.Organization + "."}
	case tabInvites:
		if len(m.entry(r.Alias, dataStudents).students.Failed) > 0 {
			return []string{"No pending invitations found, but some repositories could not be read."}
		}
		return []string{"No pending invitations. Everyone who was invited has accepted."}
	default:
		s := []string{fmt.Sprintf("No %s repositories in %s yet.", clean(r.Label), m.archiveOrg)}
		if r.Offering == "" {
			return append(s, `Set "offering" for this classroom in config.json before archiving it.`)
		}
		return append(s, "When "+r.Offering+" is over, preview the move with: "+b.cmd("archive", "migrate").String())
	}
}

// statusLine sums up the table: position, age, and problems.
func (m *model) statusLine(w int) string {
	var parts []string
	style := styleDim
	if n := len(m.rows()); n > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d", m.cursor+1, n))
	}
	if m.active == overview {
		loading := 0
		for _, e := range m.cache {
			if e.loading {
				loading++
			}
		}
		if loading > 0 {
			parts = append(parts, m.spin.View()+" loading")
		}
		if r, ok := m.selected(); ok && len(r.notes) > 0 {
			style = styleTones[toneBad]
			parts = append(parts, r.notes[0])
		}
		return style.Render(fit(strings.Join(parts, " · "), w))
	}

	hasRows := len(m.allRows()) > 0
	for _, d := range tabData(m.tab) {
		e := m.entry(m.room().Alias, d)
		switch {
		case !hasRows: // emptyText covers loading and errors
		case e.loading:
			s := " loading"
			if e.progress != "" {
				s = " checking invitations, " + e.progress
			}
			parts = append(parts, m.spin.View()+s)
		case e.err != "":
			style = styleTones[toneBad]
			parts = append(parts, "could not load "+[...]string{"students", "staff", "archive"}[d]+": "+e.err)
		case e.loaded && d == tabData(m.tab)[0]:
			parts = append(parts, "updated "+e.at.Format("15:04"))
		}
		if n := len(e.students.Failed); d == dataStudents && n > 0 {
			style = styleTones[toneBad]
			parts = append(parts, fmt.Sprintf("invitations unknown for %d repositories (r retries)", n))
		}
	}
	return style.Render(fit(strings.Join(parts, " · "), w))
}

// ---------------------------------------------------------------- footer

// hintLine shows the selected row's command when there is room for it.
func (m *model) hintLine() string {
	if m.flash != "" {
		return styleBold.Render(fit(m.flash, m.width))
	}
	r, ok := m.selected()
	if !ok || m.sidebar || len(r.actions) == 0 {
		return fit("", m.width)
	}
	a := r.actions[0]
	s := a.why + ": " + a.cmd.String()
	if lipgloss.Width(s) > m.width {
		s = a.why + ": press enter for the command"
	}
	return styleAccent.Render(fit(s, m.width))
}

// keysLine lists the keys. In a narrow window the obvious ones go first.
func (m *model) keysLine() string {
	keys := []string{"←→ tabs", "↑↓ move", "/ filter", "enter details", "c copy", "o open", "r refresh", "q quit"}
	switch {
	case m.filtering:
		keys = []string{"type to filter", "↑↓ move", "enter keep", "esc clear"}
	case m.sidebar:
		keys = []string{"↑↓ move", "enter or → open", "r refresh", "q quit"}
	case m.active == overview:
		keys = []string{"← classes", "↑↓ move", "/ filter", "enter open class", "o open on GitHub", "r refresh", "q quit"}
	case m.canHideAccepted():
		keys = append(keys[:3:3], append([]string{"p pending"}, keys[3:]...)...)
	}
	s := strings.Join(keys, "  ")
	for len(keys) > 1 && lipgloss.Width(s) > m.width {
		keys = keys[1:]
		s = strings.Join(keys, "  ")
	}
	return styleDim.Render(fit(s, m.width))
}

// ---------------------------------------------------------------- details

// detailLines lays out a row's details. They use the full width with no
// sidebar, so a command can be selected with the mouse and pasted.
func (m *model) detailLines(r row) []string {
	w := m.width
	lines := []string{styleBold.Render(fit(clean(r.title), w)), ""}
	nameW := 0
	for _, f := range r.fields {
		nameW = max(nameW, lipgloss.Width(f.name))
	}
	for _, f := range r.fields {
		name := fit(f.name, nameW)
		for i, l := range wrap(clean(f.value), w-nameW-2) {
			if i > 0 {
				name = fit("", nameW)
			}
			lines = append(lines, styleDim.Render(name)+"  "+l)
		}
	}
	for _, n := range r.notes {
		lines = append(lines, "")
		lines = append(lines, wrap(n, w)...)
	}
	for _, a := range r.actions {
		lines = append(lines, "")
		lines = append(lines, wrap(a.why+":", w)...)
		for _, l := range a.cmd.lines(w) {
			lines = append(lines, styleAccent.Render(l))
		}
		for _, arg := range a.cmd {
			if arg == "--apply" {
				lines = append(lines, styleDim.Render(fit("Leave out --apply to preview it first.", w)))
			}
		}
	}
	return lines
}

// detailOverflow is how many detail lines do not fit on screen.
func (m *model) detailOverflow() int {
	r, ok := m.detailRow()
	if !ok {
		return 0
	}
	return max(0, len(m.detailLines(r))-(m.height-1))
}

func (m *model) detailView(r row) string {
	lines := m.detailLines(r)
	h := m.height - 1
	off := max(0, min(m.detailOff, len(lines)-h))
	lines = padLines(lines[off:], 0, h)
	if m.flash != "" {
		return strings.Join(append(lines, styleBold.Render(fit(m.flash, m.width))), "\n")
	}
	s := "esc back  o open in browser  r refresh  q quit"
	if len(r.actions) > 0 {
		s = "c copy command  " + s
	}
	if m.detailOverflow() > 0 {
		s = "↑↓ scroll  " + s
	}
	if m.anyLoading() {
		s += "  " + m.spin.View()
	}
	return strings.Join(append(lines, styleDim.Render(fit(s, m.width))), "\n")
}

// ---------------------------------------------------------------- overview

func staffInvites(staff []course.StaffRow) int {
	n := 0
	for _, s := range staff {
		if s.Invite != nil {
			n++
		}
	}
	return n
}

// pendingCell counts invitations and calls out unusable ones.
func pendingCell(invites []course.Invite, incomplete bool) cell {
	bad := 0
	for _, i := range invites {
		if !i.Usable() {
			bad++
		}
	}
	c := cell{text: fmt.Sprint(len(invites))}
	switch {
	case bad > 0:
		c = cell{fmt.Sprintf("%d (%d to resend)", len(invites), bad), toneBad}
	case len(invites) > 0:
		c.tone = toneWarn
	}
	if incomplete {
		c.text += "?"
		c.tone = toneBad
	}
	return c
}

// overviewRows is one row per classroom, filled in as its data arrives.
func (m *model) overviewRows() []row {
	var out []row
	for _, r := range m.rooms {
		out = append(out, m.overviewRow(r))
	}
	return out
}

func (m *model) overviewRow(r Classroom) row {
	o := row{id: r.Alias, title: r.Alias, url: "https://github.com/" + r.Organization}
	// show returns the cells for one dataset: its counts, or its state.
	show := func(d dataset, n int, counts func(*entry) []cell) []cell {
		e := m.entry(r.Alias, d)
		if e.err != "" && !e.loading {
			o.notes = append(o.notes, e.err)
		}
		if e.loaded {
			return counts(e)
		}
		if e.partial { // students are listed; still counting invitations
			return []cell{{text: fmt.Sprint(len(e.students.Students))}, {m.spin.View() + " " + strings.ReplaceAll(e.progress, " of ", "/"), toneDim}}
		}
		c := cell{"-", toneDim}
		switch {
		case e.loading:
			c.text = m.spin.View()
		case e.err != "":
			c = cell{"error", toneBad}
		}
		cells := make([]cell, n)
		for i := range cells {
			cells[i] = c
		}
		return cells
	}
	o.cells = []cell{text(r.Alias), text(r.Label), text(orDash(r.Offering))}
	o.cells = append(o.cells, show(dataStudents, 2, func(e *entry) []cell {
		d := e.students
		return []cell{{text: fmt.Sprint(len(d.Students))}, pendingCell(d.Invites, len(d.Failed) > 0)}
	})...)
	o.cells = append(o.cells, show(dataStaff, 2, func(e *entry) []cell {
		var invs []course.Invite
		for _, s := range e.staff {
			if s.Invite != nil {
				invs = append(invs, *s.Invite)
			}
		}
		return []cell{{text: fmt.Sprint(len(e.staff))}, pendingCell(invs, false)}
	})...)
	o.cells = append(o.cells, show(dataArchive, 1, func(e *entry) []cell {
		return []cell{{text: fmt.Sprint(len(e.archive))}}
	})...)
	return o
}
