package main

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/store"
)

func key(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

var twoIssues = core.Result{Project: "proj", Gate: core.Gate{Status: "ERROR"}, Issues: []core.Issue{
	{Key: "K1", Rule: "go:S1", Severity: "BLOCKER", Type: "BUG", Component: "proj:a.go", Line: 3, Message: "boom"},
	{Key: "K2", Rule: "go:S2", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:b.go", Line: 7, Message: "meh"},
}}

func fakeStore(r core.Result, err error) *store.Store {
	return store.New(func(context.Context) (core.Result, error) { return r, err }, time.Second)
}

func loadedModel(t *testing.T) model {
	t.Helper()
	m := newModel(context.Background(), fakeStore(twoIssues, nil), "http://sq")
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	tm, _ = tm.Update(snapshotMsg{Result: twoIssues, At: time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)})
	return tm.(model)
}

func TestTUIFilterAndView(t *testing.T) {
	m := loadedModel(t)

	v := m.View()
	if !v.AltScreen {
		t.Error("TUI should use the alt screen")
	}
	for _, want := range []string{"proj", "ERROR", "2/2 issues", "go:S1", "open=K1", "loaded 10:00:00"} {
		if !strings.Contains(v.Content, want) {
			t.Errorf("view missing %q", want)
		}
	}

	tm, _ := m.Update(key('s')) // ALL -> BLOCKER
	m = tm.(model)
	if len(m.shown) != 1 || m.shown[0].Key != "K1" {
		t.Fatalf("BLOCKER filter: got %+v", m.shown)
	}
	if !strings.Contains(m.View().Content, "1/2 issues") {
		t.Error("header should show filtered count")
	}
}

func TestTUIQuit(t *testing.T) {
	m := loadedModel(t)
	for _, k := range []tea.KeyPressMsg{key('q'), {Code: 'c', Mod: tea.ModCtrl}} {
		_, cmd := m.Update(k)
		if cmd == nil {
			t.Fatalf("%s: no command", k)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%s should quit", k)
		}
	}
}

func TestTUIEmptyTableDoesNotPanic(t *testing.T) {
	m := newModel(context.Background(), fakeStore(core.Result{}, nil), "http://sq")
	var tm tea.Model = m
	tm, _ = tm.Update(snapshotMsg{Result: core.Result{Project: "proj", Gate: core.Gate{Status: "OK"}}})
	_ = tm.(model).View() // regression: Cursor() is -1 on an empty table
}

// Update stays pure: "e" only returns a command, the shell writes the file.
func TestTUIExportIsACommand(t *testing.T) {
	t.Chdir(t.TempDir())
	m := loadedModel(t)
	tm, _ := m.Update(key('s')) // export only what the filter shows: the BLOCKER
	tm, cmd := tm.Update(key('e'))
	if cmd == nil {
		t.Fatal("e should return an export command")
	}
	if _, err := os.Stat(exportFile); err == nil {
		t.Fatal("Update must not write files")
	}

	msg := cmd()
	b, err := os.ReadFile(exportFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "open=K1") || strings.Contains(string(b), "open=K2") {
		t.Errorf("export should hold only the filtered issue:\n%s", b)
	}
	tm, _ = tm.Update(msg)
	if got := tm.(model).status; !strings.Contains(got, "exported 1 issues") {
		t.Errorf("status = %q", got)
	}
}

// A failed refresh keeps the rows on screen and says what went wrong.
func TestTUIFailedRefreshKeepsRows(t *testing.T) {
	m := loadedModel(t)
	last := m.snap
	last.Err = errors.New("sonarqube down")
	tm, _ := m.Update(snapshotMsg(last))
	c := tm.(model).View().Content
	for _, want := range []string{"2/2 issues", "open=K1", "sonarqube down"} {
		if !strings.Contains(c, want) {
			t.Errorf("view missing %q", want)
		}
	}
}

// "r" goes through the shared store, so a web refresh and the TUI share one fetch.
func TestTUIReloadUsesStore(t *testing.T) {
	m := newModel(context.Background(), fakeStore(twoIssues, nil), "http://sq")
	_, cmd := m.Update(key('r'))
	if cmd == nil {
		t.Fatal("r should return a refresh command")
	}
	msg, ok := cmd().(snapshotMsg)
	if !ok || len(msg.Result.Issues) != 2 {
		t.Fatalf("got %#v", msg)
	}
}

func TestTUIIssueLinkIsEscaped(t *testing.T) {
	r := core.Result{Project: "com.acme:app", Gate: core.Gate{Status: "OK"}, Issues: []core.Issue{
		{Key: "K1", Rule: "go:S1", Severity: "MAJOR", Component: "com.acme:app:a.go", Line: 1, Message: "m"},
	}}
	var tm tea.Model = newModel(context.Background(), fakeStore(r, nil), "http://sq")
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	tm, _ = tm.Update(snapshotMsg{Result: r, At: time.Now()})
	if c := tm.(model).View().Content; !strings.Contains(c, "http://sq/project/issues?id=com.acme%3Aapp&open=K1") {
		t.Errorf("link not escaped in:\n%s", c)
	}
}

func TestTUIFilterCyclesBackToAll(t *testing.T) {
	var tm tea.Model = loadedModel(t)
	for range len(core.Severities) + 1 { // ALL -> BLOCKER .. INFO -> ALL
		tm, _ = tm.Update(key('s'))
	}
	m := tm.(model)
	if m.filterName() != "ALL" || len(m.shown) != 2 {
		t.Fatalf("filter %s shows %d issues", m.filterName(), len(m.shown))
	}
}
