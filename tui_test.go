package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/sonar"
)

func key(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func loadedModel(t *testing.T) model {
	t.Helper()
	m := newModel(context.Background(), sonar.New("http://sq", ""), "proj", "", time.Second)
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	tm, _ = tm.Update(loadedMsg{project: "proj", gate: core.Gate{Status: "ERROR"}, issues: []core.Issue{
		{Key: "K1", Rule: "go:S1", Severity: "BLOCKER", Type: "BUG", Component: "proj:a.go", Line: 3, Message: "boom"},
		{Key: "K2", Rule: "go:S2", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:b.go", Line: 7, Message: "meh"},
	}})
	return tm.(model)
}

func TestTUIFilterAndView(t *testing.T) {
	m := loadedModel(t)

	v := m.View()
	if !v.AltScreen {
		t.Error("TUI should use the alt screen")
	}
	for _, want := range []string{"proj", "ERROR", "2/2 issues", "go:S1", "open=K1"} {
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
	m := newModel(context.Background(), sonar.New("http://sq", ""), "proj", "", time.Second)
	var tm tea.Model = m
	tm, _ = tm.Update(loadedMsg{project: "proj", gate: core.Gate{Status: "OK"}})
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
