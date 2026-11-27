package main

import (
	"context"
	"fmt"
	"os"
	"strconv"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/report"
	"sonarqube-view/internal/store"
)

const exportFile = "sonar-issues.md"

var filters = []string{"ALL", "BLOCKER", "CRITICAL", "MAJOR", "MINOR", "INFO"}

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
	filter  int
	status  string
	width   int
	tbl     table.Model
}

func newModel(ctx context.Context, st *store.Store, host string) model {
	tbl := table.New(table.WithFocused(true))
	styles := table.DefaultStyles()
	styles.Selected = styles.Selected.Foreground(lipgloss.Color("0")).Background(lipgloss.Color("6"))
	tbl.SetStyles(styles)
	return model{ctx: ctx, st: st, host: host, loading: true, width: 100, tbl: tbl}
}

func runTUI(ctx context.Context, st *store.Store, host string) error {
	_, err := tea.NewProgram(newModel(ctx, st, host), tea.WithContext(ctx)).Run()
	return err
}

// refreshCmd is the shell side of loading: it goes through the shared store.
func refreshCmd(ctx context.Context, st *store.Store) tea.Cmd {
	return func() tea.Msg { return snapshotMsg(st.Refresh(ctx)) }
}

// export is the shell side of the "e" key: it writes the checklist to disk.
func export(host string, r core.Result) tea.Cmd {
	return func() tea.Msg {
		return exportedMsg{len(r.Issues), os.WriteFile(exportFile, report.Markdown(host, r), 0o644)}
	}
}

func (m model) Init() tea.Cmd { return refreshCmd(m.ctx, m.st) }

func (m *model) refresh() {
	m.shown = core.FilterBySeverity(m.snap.Result.Issues, filters[m.filter])
	msgW := max(m.width-9-13-40-10, 20)
	m.tbl.SetColumns([]table.Column{{Title: "Severity", Width: 9}, {Title: "Type", Width: 13}, {Title: "Location", Width: 40}, {Title: "Message", Width: msgW}})
	rows := make([]table.Row, len(m.shown))
	for i, is := range m.shown {
		rows[i] = table.Row{is.Severity, is.Type, report.Loc(m.snap.Result.Project, is), is.Message}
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
	case snapshotMsg:
		m.loading, m.snap = false, core.Snapshot(msg)
		if m.snap.Err != nil {
			m.status = gateFail.Render("refresh failed: " + m.snap.Err.Error())
		} else {
			m.status = "loaded " + m.snap.At.Format("15:04:05")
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
	if m.snap.At.IsZero() { // nothing loaded yet
		if m.snap.Err != nil {
			return gateFail.Render("error: ") + m.snap.Err.Error() + "\n\n" + dim.Render("r retry · q quit") + "\n"
		}
		if m.loading {
			return "Waiting for SonarQube analysis and loading issues…\n"
		}
	}
	g := gateOK.Render(r.Gate.Status)
	if r.Gate.Status != "OK" {
		g = gateFail.Render(r.Gate.Status)
	}
	head := fmt.Sprintf("%s  gate %s  %d/%d issues  filter %s", bold.Render(r.Project), g, len(m.shown), len(r.Issues), bold.Render(filters[m.filter]))
	if m.loading {
		head += dim.Render("  reloading…")
	}
	detail := ""
	if i := m.tbl.Cursor(); i >= 0 && i < len(m.shown) { // Cursor is -1 on an empty table
		is := m.shown[i]
		detail = fmt.Sprintf("%s  %s\n%s", bold.Render(is.Rule), is.Message,
			dim.Render(m.host+"/project/issues?id="+r.Project+"&open="+is.Key))
	}
	help := dim.Render("↑/↓ move · s severity filter · e export " + exportFile + " · r reload · q quit")
	return head + "\n" + m.tbl.View() + "\n" + lipgloss.NewStyle().Width(m.width).Render(detail) + "\n" + help + "  " + m.status
}
