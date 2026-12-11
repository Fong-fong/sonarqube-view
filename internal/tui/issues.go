package tui

import (
	"context"
	"fmt"
	"strconv"

	"charm.land/bubbles/v2/table"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Fong-fong/sonarqube-view/internal/atomicfile"
	"github.com/Fong-fong/sonarqube-view/internal/core"
	"github.com/Fong-fong/sonarqube-view/internal/report"
	"github.com/Fong-fong/sonarqube-view/internal/store"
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

// refreshCmd is the shell side of loading: it goes through the shared store.
func refreshCmd(ctx context.Context, st *store.Store) tea.Cmd {
	return func() tea.Msg { return snapshotMsg(st.Refresh(ctx)) }
}

// export is the shell side of the "e" key: it writes the checklist to disk.
func export(host string, r core.Result) tea.Cmd {
	return func() tea.Msg {
		return exportedMsg{len(r.Issues), atomicfile.Write(report.ExportFile, report.Markdown(host, r))}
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
			m.status = "exported " + strconv.Itoa(msg.n) + " issues to " + report.ExportFile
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
	help := dim.Render("↑/↓ move · s severity filter · e export " + report.ExportFile + " · r reload" + back + " · q quit")
	return head + "\n" + m.tbl.View() + "\n" + lipgloss.NewStyle().Width(m.width).Render(detail) + "\n" + help + "  " + m.status
}
