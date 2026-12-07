package tui

import (
	"cmp"
	"context"
	"fmt"
	"image/color"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Fong-fong/sonarqube-view/internal/core"
	"github.com/Fong-fong/sonarqube-view/internal/sonar"
	"github.com/Fong-fong/sonarqube-view/internal/store"
)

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
