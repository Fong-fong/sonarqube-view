package main

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"time"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/report"
	"sonarqube-view/internal/sonar"
)

const exportFile = "sonar-issues.md"

var filters = []string{"ALL", "BLOCKER", "CRITICAL", "MAJOR", "MINOR", "INFO"}

var (
	bold     = lipgloss.NewStyle().Bold(true)
	dim      = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	gateOK   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2"))
	gateFail = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
)

type loadedMsg struct {
	project string
	issues  []core.Issue
	gate    core.Gate
	at      time.Time
	err     error
}

type exportedMsg struct {
	n   int
	err error
}

type model struct {
	ctx               context.Context
	c                 *sonar.Client
	project, taskFile string
	wait              time.Duration

	loading bool
	err     error
	gate    core.Gate
	issues  []core.Issue
	shown   []core.Issue
	filter  int
	status  string
	width   int
	tbl     table.Model
}

func newModel(ctx context.Context, c *sonar.Client, project, taskFile string, wait time.Duration) model {
	tbl := table.New(table.WithFocused(true))
	st := table.DefaultStyles()
	st.Selected = st.Selected.Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	tbl.SetStyles(st)
	return model{ctx: ctx, c: c, project: project, taskFile: taskFile, wait: wait, loading: true, width: 100, tbl: tbl}
}

func runTUI(ctx context.Context, c *sonar.Client, project, taskFile string, wait time.Duration) error {
	_, err := tea.NewProgram(newModel(ctx, c, project, taskFile, wait), tea.WithContext(ctx)).Run()
	return err
}

func (m model) load() tea.Cmd {
	return func() tea.Msg {
		r, err := m.c.Load(m.ctx, m.project, m.taskFile, m.wait)
		return loadedMsg{r.Project, r.Issues, r.Gate, time.Now(), err}
	}
}

// export is the shell side of the "e" key: it writes the checklist to disk.
func export(host string, r core.Result) tea.Cmd {
	return func() tea.Msg {
		return exportedMsg{len(r.Issues), os.WriteFile(exportFile, report.Markdown(host, r), 0o644)}
	}
}

func (m model) Init() tea.Cmd { return m.load() }

func (m *model) refresh() {
	m.shown = core.FilterBySeverity(m.issues, filters[m.filter])
	msgW := max(m.width-9-13-40-10, 20)
	m.tbl.SetColumns([]table.Column{{Title: "Severity", Width: 9}, {Title: "Type", Width: 13}, {Title: "Location", Width: 40}, {Title: "Message", Width: msgW}})
	rows := make([]table.Row, len(m.shown))
	for i, is := range m.shown {
		rows[i] = table.Row{is.Severity, is.Type, report.Loc(m.project, is), is.Message}
	}
	m.tbl.SetRows(rows)
	m.tbl.SetCursor(min(max(m.tbl.Cursor(), 0), len(rows)-1)) // keep the cursor on a row; -1 only when empty
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.tbl.SetWidth(msg.Width)
		m.tbl.SetHeight(max(msg.Height-8, 3)) // head 1 + table header 2 + detail 2 + help 1 + spare
		m.refresh()
		return m, nil
	case loadedMsg:
		m.loading, m.err = false, msg.err
		if msg.err == nil {
			m.project, m.issues, m.gate = msg.project, msg.issues, msg.gate
			m.status = "loaded " + msg.at.Format("15:04:05")
		}
		m.refresh()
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
		case "s":
			m.filter = (m.filter + 1) % len(filters)
			m.refresh()
			return m, nil
		case "r":
			m.loading = true
			return m, m.load()
		case "e":
			return m, export(m.c.Host, core.Result{Project: m.project, Issues: m.shown, Gate: m.gate})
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
	if m.err != nil {
		return gateFail.Render("error: ") + m.err.Error() + "\n\n" + dim.Render("r retry · q quit") + "\n"
	}
	if m.loading && m.issues == nil {
		return "Waiting for SonarQube analysis and loading issues…\n"
	}
	g := gateOK.Render(m.gate.Status)
	if m.gate.Status != "OK" {
		g = gateFail.Render(m.gate.Status)
	}
	head := fmt.Sprintf("%s  gate %s  %d/%d issues  filter %s", bold.Render(m.project), g, len(m.shown), len(m.issues), bold.Render(filters[m.filter]))
	if m.loading {
		head += dim.Render("  reloading…")
	}
	detail := ""
	if i := m.tbl.Cursor(); i >= 0 && i < len(m.shown) { // Cursor is -1 on an empty table
		is := m.shown[i]
		detail = fmt.Sprintf("%s  %s\n%s", bold.Render(is.Rule), is.Message,
			dim.Render(m.c.Host+"/project/issues?id="+m.project+"&open="+is.Key))
	}
	help := dim.Render("↑/↓ move · s severity filter · e export " + exportFile + " · r reload · q quit")
	return head + "\n" + m.tbl.View() + "\n" + lipgloss.NewStyle().Width(m.width).Render(detail) + "\n" + help + "  " + m.status
}
