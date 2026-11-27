package main

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"sonarqube-view/internal/sonar"
)

func key(r rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: r, Text: string(r)} }

func loadedModel(t *testing.T) model {
	t.Helper()
	m := newModel(context.Background(), sonar.New("http://sq", ""), "proj", "", time.Second)
	var tm tea.Model = m
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	tm, _ = tm.Update(loadedMsg{project: "proj", gate: sonar.Gate{Status: "ERROR"}, issues: []sonar.Issue{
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
	tm, _ = tm.Update(loadedMsg{project: "proj", gate: sonar.Gate{Status: "OK"}})
	_ = tm.(model).View() // regression: Cursor() is -1 on an empty table
}
