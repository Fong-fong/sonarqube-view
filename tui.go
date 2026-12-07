package main

import (
	"cmp"
	"context"
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/report"
	"sonarqube-view/internal/sonar"
	"sonarqube-view/internal/store"
)

const exportFile = "sonar-issues.md"

// Table column widths; the message column takes what is left.
const (
	sevWidth  = 9
	typeWidth = 13
	locWidth  = 40
	cellPad   = 10 // padding the table adds around the four columns
)

var (
	bold     = lipgloss.NewStyle().Bold(true)
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	gateOK   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2"))
	gateFail = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
)

type snapshotMsg core.Snapshot

type exportedMsg struct {
	n   int
	err error
}

type model struct {
	ctx  context.Context
	st   *store.Store
	host string

	loading bool
	snap    core.Snapshot
	shown   []core.Issue
	filter  int // 0 = all severities, i = core.Severities[i-1]
	status  string
	width   int
	height  int
	tbl     table.Model
	back    tea.Model // the dashboard esc returns to; nil when a project was configured
}

func newModel(ctx context.Context, st *store.Store, host string) model {
	tbl := table.New(table.WithFocused(true))
	styles := table.DefaultStyles()
	styles.Selected = styles.Selected.Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	tbl.SetStyles(styles)
	return model{ctx: ctx, st: st, host: host, loading: true, width: 100, tbl: tbl}
}

func runTUI(ctx context.Context, initial tea.Model) error {
	_, err := tea.NewProgram(initial, tea.WithContext(ctx)).Run()
	return err
}

// A nil include means a project was already configured; preserve scanner waiting.
// every is how often the dashboard re-reads its cards; 0 means only on r.
func newTUIModel(ctx context.Context, c *sonar.Client, project, taskFile string, wait, every time.Duration, include *regexp.Regexp) tea.Model {
	if include == nil {
		st := store.New(func(ctx context.Context) (core.Result, error) {
			return c.Load(ctx, project, taskFile, wait)
		}, wait+time.Minute)
		return newModel(ctx, st, c.Host)
	}
	return pickerModel{ctx: ctx, client: c, include: include, wait: wait, every: every, loading: true, width: 100, height: 24,
		cards: map[string]card{}, sem: make(chan struct{}, 4), now: time.Now()}
}

type projectsMsg struct {
	projects []sonar.Project
	err      error
}

type summaryMsg struct {
	round   int
	key     string
	summary core.Summary
	err     error
}

// tickMsg is the dashboard's one-second clock; gen drops ticks from a clock
// that was replaced while the issue view was open.
type tickMsg struct {
	gen int
	at  time.Time
}

// resumeMsg brings the dashboard back from the issue view at the current size.
type resumeMsg struct{ width, height int }

// card is what the dashboard knows about one project; loaded stays false until its summary arrives.
type card struct {
	summary core.Summary
	err     error
	loaded  bool
}

func (c card) passed() bool { return c.loaded && c.err == nil && c.summary.Gate.Status == core.GateOK }

// pickerModel is the multi-project dashboard: one card per project with its
// gate, issue types and severities; enter opens the project's issues.
type pickerModel struct {
	ctx           context.Context
	client        *sonar.Client
	include       *regexp.Regexp
	wait, every   time.Duration
	projects      []sonar.Project
	cards         map[string]card
	sem           chan struct{} // caps concurrent summary reads against SonarQube
	err           error
	loading       bool
	hidePassed    bool
	cursor        int // index into visible()
	width, height int

	round, pending int       // the current summary round and its unanswered reads
	refreshed      time.Time // when the last round finished
	now            time.Time // the clock's last tick, for "updated Xs ago"
	gen            int       // the live clock's generation
	ticking        bool
}

func (m pickerModel) discover() tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
		defer cancel()
		projects, err := m.client.Projects(ctx)
		return projectsMsg{projects, err}
	}
}

// refresh starts a new round reading every card's gate and counts, a few projects at a time.
func (m *pickerModel) refresh() tea.Cmd {
	m.round++
	m.pending = len(m.projects)
	round := m.round
	cmds := make([]tea.Cmd, len(m.projects))
	for i, p := range m.projects {
		cmds[i] = func() tea.Msg {
			select {
			case m.sem <- struct{}{}:
				defer func() { <-m.sem }()
			case <-m.ctx.Done():
				return summaryMsg{round: round, key: p.Key, err: m.ctx.Err()}
			}
			ctx, cancel := context.WithTimeout(m.ctx, 30*time.Second)
			defer cancel()
			s, err := m.client.Summary(ctx, p.Key)
			return summaryMsg{round, p.Key, s, err}
		}
	}
	return tea.Batch(cmds...)
}

func tick(gen int) tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return tickMsg{gen, t} })
}

func (m pickerModel) Init() tea.Cmd { return m.discover() }

// visible is the projects the dashboard shows: all, or only those not passing the gate.
func (m pickerModel) visible() []sonar.Project {
	if !m.hidePassed {
		return m.projects
	}
	var out []sonar.Project
	for _, p := range m.projects {
		if !m.cards[p.Key].passed() {
			out = append(out, p)
		}
	}
	return out
}

// Display strings from SonarQube must not contain terminal control characters.
func terminalText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

func (m pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case resumeMsg:
		m.width, m.height = msg.width, msg.height
		m.gen++ // the old clock's ticks went to the issue view
		cmd := tick(m.gen)
		if m.pending == 0 {
			cmd = tea.Batch(cmd, m.refresh())
		}
		return m, cmd
	case projectsMsg:
		m.loading, m.err = false, msg.err
		m.projects, m.cards, m.cursor = core.SelectProjects(msg.projects, m.include), map[string]card{}, 0
		cmd := m.refresh()
		if !m.ticking {
			m.ticking = true
			cmd = tea.Batch(cmd, tick(m.gen))
		}
		return m, cmd
	case summaryMsg:
		if msg.round != m.round {
			return m, nil // from before r re-listed the projects: the current round reads them again
		}
		m.cards[msg.key] = card{msg.summary, msg.err, true}
		if m.pending--; m.pending == 0 {
			m.refreshed = time.Now()
		}
		return m, nil
	case tickMsg:
		if msg.gen != m.gen {
			return m, nil
		}
		m.now = msg.at
		cmd := tick(m.gen)
		if m.every > 0 && !m.loading && m.err == nil && m.pending == 0 && msg.at.Sub(m.refreshed) >= m.every {
			cmd = tea.Batch(cmd, m.refresh())
		}
		return m, cmd
	case tea.KeyPressMsg:
		vis := m.visible()
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "up", "k":
			m.cursor = max(min(m.cursor, len(vis)-1)-1, 0)
		case "down", "j":
			m.cursor = min(m.cursor+1, max(len(vis)-1, 0))
		case "f":
			m.hidePassed = !m.hidePassed
			m.cursor = 0
		case "r":
			if !m.loading {
				m.loading, m.err = true, nil
				return m, m.discover()
			}
		case "enter":
			if !m.loading && m.err == nil && len(vis) > 0 {
				project := vis[min(m.cursor, len(vis)-1)].Key
				st := store.New(func(ctx context.Context) (core.Result, error) { return m.client.LoadProject(ctx, project) }, m.wait+time.Minute)
				next := newModel(m.ctx, st, m.client.Host)
				next.back = m
				resized, _ := next.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
				return resized, resized.Init()
			}
		}
	}
	return m, nil
}

// Card layout: outer border 2 + boxes (bottom border 2 + 2 rows); titles sit on the top borders.
const cardHeight = 6

var (
	selectedBorder = lipgloss.Color("3")
	plainBorder    = lipgloss.Color("8")
)

// gateMark is the card's leading icon and the colored gate status.
func gateMark(c card) (string, string) {
	switch {
	case !c.loaded:
		return dim.Render("…"), dim.Render("loading")
	case c.err != nil:
		return gateFail.Render("!"), gateFail.Render("error")
	case c.summary.Gate.Status == core.GateOK:
		return gateOK.Render("✓"), gateOK.Render("OK")
	case c.summary.Gate.Status.Failed():
		return gateFail.Render("✗"), gateFail.Render("ERROR")
	default:
		return dim.Render("·"), dim.Render(cmp.Or(string(c.summary.Gate.Status), "NONE"))
	}
}

// count renders "label n", the number bold only when it is not zero.
func count(label string, n int) string {
	if n == 0 {
		return dim.Render(label + " 0")
	}
	return label + " " + bold.Render(strconv.Itoa(n))
}

// titled draws a rounded box width columns wide with left and right labels
// set into its top border: ╭ left ─────── right ╮.
func titled(left, right string, width int, border color.Color, body string) string {
	bs := lipgloss.NewStyle().Foreground(border)
	if right != "" {
		right = " " + right + " "
	}
	left = ansi.Truncate(left, max(width-4-lipgloss.Width(right), 1), "…")
	fill := max(width-4-lipgloss.Width(left)-lipgloss.Width(right), 0)
	top := bs.Render("╭ ") + left + bs.Render(" "+strings.Repeat("─", fill)) + right + bs.Render("╮")
	return top + "\n" + lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderTop(false).BorderForeground(border).Width(width).Render(body)
}

func (m pickerModel) renderCard(p sonar.Project, c card, selected bool) string {
	mark, status := gateMark(c)
	head := mark + " " + bold.Render(terminalText(p.Name)) + "  " + dim.Render(terminalText(p.Key))
	summary := status
	if c.loaded && c.err == nil {
		summary += dim.Render(" · ") + strconv.Itoa(c.summary.Total) + " issues"
	}

	gate, types, sevs := []string{status, ""}, []string{"", ""}, []string{"", ""}
	if c.err != nil {
		gate = []string{gateFail.Render("could not load"), terminalText(c.err.Error())}
	} else if c.loaded {
		if failing := core.FailingConditions(c.summary.Gate); len(failing) > 0 {
			gate[1] = terminalText(failing[0])
			if len(failing) > 1 {
				gate[1] += dim.Render(fmt.Sprintf(" +%d", len(failing)-1))
			}
		}
		sev, typ := c.summary.Severities, c.summary.Types
		types = []string{count("bug", typ["BUG"]) + "  " + count("vulnerability", typ["VULNERABILITY"]), count("code smell", typ["CODE_SMELL"])}
		sevs = []string{
			count("blocker", sev[core.Blocker]) + "  " + count("critical", sev[core.Critical]),
			count("major", sev[core.Major]) + "  " + count("minor", sev[core.Minor]) + "  " + count("info", sev[core.Info]),
		}
	}
	boxW := max((m.width-4)/3, 6) // three boxes inside the card's border and padding
	box := func(title string, rows []string) string {
		for i := range rows {
			rows[i] = " " + ansi.Truncate(rows[i], boxW-3, "…")
		}
		return titled(bold.Render(title), "", boxW, plainBorder, strings.Join(rows, "\n"))
	}
	boxes := lipgloss.JoinHorizontal(lipgloss.Top, box("gate", gate), box("type", types), box("severity", sevs))
	border := plainBorder
	if selected {
		border = selectedBorder
	}
	return titled(head, summary, max(m.width, 8), border, lipgloss.NewStyle().Padding(0, 1).Render(boxes))
}

// ago is a short age like "5s", "3m" or "2h".
func ago(d time.Duration) string {
	d = max(d, 0)
	switch {
	case d < time.Minute:
		return strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	default:
		return strconv.Itoa(int(d.Hours())) + "h"
	}
}

func (m pickerModel) View() tea.View {
	var body string
	vis := m.visible()
	switch {
	case m.loading:
		body = "Loading projects…"
	case m.err != nil:
		body = "Could not load projects: " + terminalText(m.err.Error()) + "\n\nr retry · q quit"
	case len(m.projects) == 0:
		body = "No projects found or matching SONAR_PROJECT_INCLUDE.\n\nr retry · q quit"
	case len(vis) == 0:
		body = fmt.Sprintf("All %d projects pass the quality gate.\n\nf show passed · r reload · q quit", len(m.projects))
	default:
		failing := 0
		for _, c := range m.cards {
			if c.loaded && c.err == nil && c.summary.Gate.Status.Failed() {
				failing++
			}
		}
		cursor := min(m.cursor, len(vis)-1)
		per := max((m.height-2)/cardHeight, 1)
		first := max(cursor-per+1, 0)
		var cards []string
		for i := first; i < min(first+per, len(vis)); i++ {
			p := vis[i]
			cards = append(cards, m.renderCard(p, m.cards[p.Key], i == cursor))
		}
		hide := "f hide passed"
		if m.hidePassed {
			hide = "f show passed"
		}
		status := ""
		switch {
		case m.pending > 0:
			status = "refreshing…"
		case !m.refreshed.IsZero():
			status = "updated " + ago(m.now.Sub(m.refreshed)) + " ago"
			if m.every > 0 {
				status += " · next " + ago(m.every-m.now.Sub(m.refreshed))
			}
		}
		body = fmt.Sprintf("%s  %d projects  %s\n", bold.Render("sona"), len(m.projects), gateFail.Render(strconv.Itoa(failing)+" failing")) +
			strings.Join(cards, "\n") + "\n" + dim.Render("↑/↓ select · enter open · "+hide+" · r reload · q quit  "+status)
	}
	lines := strings.Split(body, "\n")
	lines = lines[:min(len(lines), max(m.height, 0))]
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], max(m.width, 0), "")
	}
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}

// refreshCmd is the shell side of loading: it goes through the shared store.
func refreshCmd(ctx context.Context, st *store.Store) tea.Cmd {
	return func() tea.Msg { return snapshotMsg(st.Refresh(ctx)) }
}

// export is the shell side of the "e" key: it writes the checklist to disk.
func export(host string, r core.Result) tea.Cmd {
	return func() tea.Msg {
		return exportedMsg{len(r.Issues), writeFileAtomic(exportFile, report.Markdown(host, r))}
	}
}

func (m model) Init() tea.Cmd { return refreshCmd(m.ctx, m.st) }

// filterName is the header label for the current severity filter.
func (m model) filterName() string {
	if m.filter == 0 {
		return "ALL"
	}
	return string(core.Severities[m.filter-1])
}

// rebuildRows recomputes the visible issues and table rows; it fetches nothing.
func (m *model) rebuildRows() {
	m.shown = m.snap.Result.Issues
	if m.filter > 0 {
		m.shown = core.FilterBySeverity(m.shown, core.Severities[m.filter-1])
	}
	msgW := max(m.width-sevWidth-typeWidth-locWidth-cellPad, 20)
	m.tbl.SetColumns([]table.Column{{Title: "Severity", Width: sevWidth}, {Title: "Type", Width: typeWidth}, {Title: "Location", Width: locWidth}, {Title: "Message", Width: msgW}})
	rows := make([]table.Row, len(m.shown))
	for i, is := range m.shown {
		rows[i] = table.Row{string(is.Severity), terminalText(is.Type), terminalText(report.Loc(m.snap.Result.Project, is)), terminalText(is.Message)}
	}
	m.tbl.SetRows(rows)
	m.tbl.SetCursor(min(max(m.tbl.Cursor(), 0), len(rows)-1)) // keep the cursor on a row; -1 only when empty
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.tbl.SetWidth(msg.Width)
		m.tbl.SetHeight(max(msg.Height-8, 3)) // head 1 + table header 2 + detail 2 + help 1 + spare
		m.rebuildRows()
		return m, nil
	case snapshotMsg:
		m.loading, m.snap = false, core.Snapshot(msg)
		if m.snap.Err != nil {
			m.status = gateFail.Render("refresh failed: " + terminalText(m.snap.Err.Error()))
		} else {
			m.status = "loaded " + m.snap.At.Format("15:04:05")
		}
		m.rebuildRows()
		return m, nil
	case exportedMsg:
		if msg.err != nil {
			m.status = "export failed: " + msg.err.Error()
		} else {
			m.status = "exported " + strconv.Itoa(msg.n) + " issues to " + exportFile
		}
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			return m, tea.Quit
		case "esc":
			if m.back != nil {
				return m.back.Update(resumeMsg{m.width, m.height})
			}
		case "s":
			m.filter = (m.filter + 1) % (len(core.Severities) + 1)
			m.rebuildRows()
			return m, nil
		case "r":
			m.loading = true
			return m, refreshCmd(m.ctx, m.st)
		case "e":
			r := m.snap.Result
			r.Issues = m.shown
			return m, export(m.host, r)
		}
	}
	var cmd tea.Cmd
	m.tbl, cmd = m.tbl.Update(msg)
	return m, cmd
}

func (m model) View() tea.View {
	v := tea.NewView(m.body())
	v.AltScreen = true
	return v
}

func (m model) body() string {
	r := m.snap.Result
	if !m.snap.Loaded() {
		if m.snap.Err != nil {
			return gateFail.Render("error: ") + terminalText(m.snap.Err.Error()) + "\n\n" + dim.Render("r retry · q quit") + "\n"
		}
		if m.loading {
			return "Waiting for SonarQube analysis and loading issues…\n"
		}
	}
	g := gateOK.Render(string(r.Gate.Status))
	if r.Gate.Status != "OK" { // ERROR, or NONE when no gate is set
		g = gateFail.Render(string(r.Gate.Status))
	}
	head := fmt.Sprintf("%s  gate %s  %d/%d issues  filter %s", bold.Render(terminalText(r.Project)), g, len(m.shown), len(r.Issues), bold.Render(m.filterName()))
	if m.loading {
		head += dim.Render("  reloading…")
	}
	detail := ""
	if i := m.tbl.Cursor(); i >= 0 && i < len(m.shown) { // Cursor is -1 on an empty table
		is := m.shown[i]
		detail = fmt.Sprintf("%s  %s\n%s", bold.Render(terminalText(is.Rule)), terminalText(is.Message),
			dim.Render(core.IssueURL(m.host, r.Project, is.Key)))
	}
	back := ""
	if m.back != nil {
		back = " · esc projects"
	}
	help := dim.Render("↑/↓ move · s severity filter · e export " + exportFile + " · r reload" + back + " · q quit")
	return head + "\n" + m.tbl.View() + "\n" + lipgloss.NewStyle().Width(m.width).Render(detail) + "\n" + help + "  " + m.status
}
