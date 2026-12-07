// Package tui is `sona tui`: a dashboard of every project and the issue
// table of one, built on Bubble Tea.
package tui

import (
	"context"
	"regexp"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Fong-fong/sonarqube-view/internal/core"
	"github.com/Fong-fong/sonarqube-view/internal/sonar"
	"github.com/Fong-fong/sonarqube-view/internal/store"
)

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

// Run shows initial until the user quits or ctx ends.
func Run(ctx context.Context, initial tea.Model) error {
	_, err := tea.NewProgram(initial, tea.WithContext(ctx)).Run()
	return err
}

// New is the first screen: the issues of the configured project when include
// is nil (waiting for the scanner's analysis first), else the dashboard of
// every project whose key matches include. every is how often the dashboard
// re-reads its cards; 0 means only on r.
func New(ctx context.Context, c *sonar.Client, project, taskFile string, wait, every time.Duration, include *regexp.Regexp) tea.Model {
	if include == nil {
		st := store.New(func(ctx context.Context) (core.Result, error) {
			return c.Load(ctx, project, taskFile, wait)
		}, wait+time.Minute)
		return newModel(ctx, st, c.Host)
	}
	return pickerModel{ctx: ctx, client: c, include: include, wait: wait, every: every, loading: true, width: 100, height: 24,
		cards: map[string]card{}, sem: make(chan struct{}, 4), now: time.Now()}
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
