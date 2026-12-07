package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/sonar"
	"sonarqube-view/internal/store"
)

func TestTUIChooseDiscoveredProject(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/server/version":
			fmt.Fprint(w, "10.6.0.92116")
		case "/api/components/search":
			fmt.Fprint(w, `{"paging":{"total":3},"components":[{"key":"beta","name":"Beta"},{"key":"other","name":"Other"},{"key":"alpha","name":"Alpha"}]}`)
		case "/api/issues/search":
			if got := r.URL.Query().Get("componentKeys"); got != "beta" {
				t.Errorf("issues project = %q", got)
			}
			fmt.Fprint(w, `{"paging":{"total":0},"issues":[]}`)
		case "/api/qualitygates/project_status":
			fmt.Fprint(w, `{"projectStatus":{"status":"OK"}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "task.txt")
	if err := os.WriteFile(path, []byte("ceTaskId=unrelated\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var m tea.Model = newTUIModel(t.Context(), sonar.New(srv.URL, "tok"), "", path, time.Second, 0, regexp.MustCompile(`^(alpha|beta)$`))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = m.Update(m.Init()())
	view := m.View().Content
	if !strings.Contains(view, "Alpha") || !strings.Contains(view, "Beta") || strings.Contains(view, "Other") || strings.Index(view, "Alpha") > strings.Index(view, "Beta") {
		t.Fatalf("unexpected picker: %q", view)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("selection did not load project")
	}
	m, _ = m.Update(cmd())
	if view = m.View().Content; !strings.Contains(view, "beta") || !strings.Contains(view, "gate") {
		t.Fatalf("unexpected issues view: %q", view)
	}
	_, cmd = m.Update(key('r'))
	if cmd == nil {
		t.Fatal("refresh did not load project")
	}
	m, _ = m.Update(cmd())
	if !strings.Contains(m.View().Content, "beta") {
		t.Fatal("refresh lost selected project")
	}
}

func TestTUIDirectProjectWaitsForScanner(t *testing.T) {
	var requests []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path)
		switch r.URL.Path {
		case "/api/server/version":
			fmt.Fprint(w, "10.6.0.92116")
		case "/api/ce/task":
			fmt.Fprint(w, `{"task":{"status":"SUCCESS"}}`)
		case "/api/issues/search":
			if got := r.URL.Query().Get("componentKeys"); got != "explicit" {
				t.Errorf("project = %q", got)
			}
			fmt.Fprint(w, `{"paging":{"total":0},"issues":[]}`)
		case "/api/qualitygates/project_status":
			fmt.Fprint(w, `{"projectStatus":{"status":"OK"}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "task.txt")
	if err := os.WriteFile(path, []byte("projectKey=scanner\nceTaskId=task\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var m tea.Model = newTUIModel(t.Context(), sonar.New(srv.URL, "tok"), "explicit", path, time.Second, 0, nil)
	m, _ = m.Update(m.Init()())
	if !strings.Contains(m.View().Content, "explicit") || len(requests) != 4 || requests[0] != "/api/ce/task" {
		t.Fatalf("view=%q requests=%v", m.View().Content, requests)
	}
}

func TestTUIPickerRetryEmptyAndSafeBoundedView(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch calls {
		case 1:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		case 2:
			fmt.Fprint(w, `{"paging":{"total":0},"components":[]}`)
		default:
			fmt.Fprint(w, `{"paging":{"total":3},"components":[{"key":"a","name":"A\u001b[31m"},{"key":"b","name":"B"},{"key":"c","name":"C"}]}`)
		}
	}))
	defer srv.Close()
	var m tea.Model = newTUIModel(t.Context(), sonar.New(srv.URL, "tok"), "", "missing", time.Second, 0, regexp.MustCompile(""))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 24, Height: 4})
	m, _ = m.Update(m.Init()())
	if !strings.Contains(m.View().Content, "retry") {
		t.Fatal("missing error retry")
	}
	m, cmd := m.Update(key('r'))
	m, _ = m.Update(cmd())
	if !strings.Contains(m.View().Content, "No projects") {
		t.Fatal("missing empty state")
	}
	m, cmd = m.Update(key('r'))
	m, _ = m.Update(cmd())
	view := m.View().Content
	if strings.Contains(view, "\x1b[31m") || len(strings.Split(view, "\n")) > 4 {
		t.Fatalf("unsafe or unbounded view: %q", view)
	}
	_, cmd = m.Update(key('q'))
	if cmd == nil {
		t.Fatal("quit missing")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("q did not quit")
	}
}

func TestCLITUIRejectsInvalidDiscoveryRegex(t *testing.T) {
	env := map[string]string{"SONAR_HOST_URL": "http://localhost", "SONAR_TOKEN": "tok", "SONAR_PROJECT_INCLUDE": "["}
	code, _, errOut := runSona(t, t.Context(), env, "tui")
	if code != 2 || !strings.Contains(errOut, "invalid SONAR_PROJECT_INCLUDE") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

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

// drain runs cmd and feeds every message it yields back into m, expanding
// batches. Commands still blocked after 100ms (the dashboard clock) are dropped.
func drain(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(100 * time.Millisecond):
		return m
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = drain(t, m, c)
		}
		return m
	}
	m, next := m.Update(msg)
	return drain(t, m, next)
}

func TestTUIDashboardCardsAndBack(t *testing.T) {
	alphaBugs := 3
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/server/version":
			fmt.Fprint(w, "10.6.0.92116")
		case "/api/components/search":
			fmt.Fprint(w, `{"paging":{"total":2},"components":[{"key":"beta","name":"Beta"},{"key":"alpha","name":"Alpha"}]}`)
		case "/api/issues/search":
			switch {
			case q.Get("facets") == "":
				fmt.Fprint(w, `{"paging":{"total":0},"issues":[]}`)
			case q.Get("componentKeys") == "alpha":
				fmt.Fprintf(w, `{"total":%d,"facets":[{"property":"severities","values":[{"val":"CRITICAL","count":%d}]},{"property":"types","values":[{"val":"BUG","count":%d}]}]}`, alphaBugs, alphaBugs, alphaBugs)
			default:
				fmt.Fprint(w, `{"total":0,"facets":[]}`)
			}
		case "/api/qualitygates/project_status":
			if q.Get("projectKey") == "alpha" {
				fmt.Fprint(w, `{"projectStatus":{"status":"ERROR","conditions":[{"status":"ERROR","metricKey":"new_coverage","comparator":"LT","errorThreshold":"80","actualValue":"40"}]}}`)
				return
			}
			fmt.Fprint(w, `{"projectStatus":{"status":"OK"}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	var m tea.Model = newTUIModel(t.Context(), sonar.New(srv.URL, "tok"), "", "missing", time.Second, time.Minute, regexp.MustCompile(""))
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = drain(t, m, m.Init())
	view := m.View().Content
	for _, want := range []string{"Alpha", "Beta", "ERROR", "new_coverage 40 < 80", "bug 3", "critical 3", "OK", "╭ gate", "╭ type", "╭ severity", "updated"} {
		if !strings.Contains(ansi.Strip(view), want) {
			t.Fatalf("dashboard lacks %q:\n%s", want, ansi.Strip(view))
		}
	}
	if lines := strings.Count(view, "\n") + 1; lines > 1+2*6+1 { // head, two 6-line cards, help
		t.Fatalf("cards too tall: %d lines\n%s", lines, ansi.Strip(view))
	}

	m, _ = m.Update(key('f'))
	if view = m.View().Content; strings.Contains(view, "Beta") || !strings.Contains(view, "Alpha") {
		t.Fatalf("f did not hide the passing project:\n%s", ansi.Strip(view))
	}
	m, _ = m.Update(key('f'))
	if !strings.Contains(m.View().Content, "Beta") {
		t.Fatal("second f did not show passing projects again")
	}

	alphaBugs = 5
	m, cmd := m.Update(tickMsg{at: time.Now().Add(30 * time.Second)})
	if m = drain(t, m, cmd); strings.Contains(ansi.Strip(m.View().Content), "bug 5") {
		t.Fatal("refreshed before -every elapsed")
	}
	m, cmd = m.Update(tickMsg{at: time.Now().Add(2 * time.Minute)})
	if m = drain(t, m, cmd); !strings.Contains(ansi.Strip(m.View().Content), "bug 5") {
		t.Fatalf("tick after -every did not refresh:\n%s", ansi.Strip(m.View().Content))
	}

	m, cmd = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = drain(t, m, cmd)
	if view = m.View().Content; !strings.Contains(view, "alpha") || !strings.Contains(view, "gate") || strings.Contains(view, "Beta") {
		t.Fatalf("enter did not open alpha:\n%s", view)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if view = m.View().Content; !strings.Contains(view, "Beta") || !strings.Contains(view, "new_coverage") {
		t.Fatalf("esc did not return to the dashboard:\n%s", view)
	}
	// The clock that ran before the issue view opened was replaced; its ticks
	// must not start rounds, or every esc would add another clock.
	if _, cmd = m.Update(tickMsg{gen: 0, at: time.Now().Add(time.Hour)}); cmd != nil {
		t.Fatal("a tick from the replaced clock was acted on")
	}
}

// Issue text comes from source code anyone with commit access controls; an
// ESC byte in it must not reach the terminal as a command (OSC 52 writes the clipboard).
func TestTUIStripsTerminalControlFromIssues(t *testing.T) {
	evil := core.Result{Project: "proj", Gate: core.Gate{Status: "OK"}, Issues: []core.Issue{
		{Key: "K1", Rule: "go:\x1b]0;rule\x07S1", Severity: "BLOCKER", Type: "BUG", Component: "proj:a\x1b[2J.go", Line: 3, Message: "boom\x1b]52;c;cHduZWQ=\x07"},
	}}
	var tm tea.Model = newModel(context.Background(), fakeStore(evil, nil), "http://sq")
	tm, _ = tm.Update(tea.WindowSizeMsg{Width: 200, Height: 30})
	tm, _ = tm.Update(snapshotMsg{Result: evil, At: time.Now()})
	if v := tm.View().Content; strings.ContainsAny(v, "\x07") || strings.Contains(v, "\x1b]") || strings.Contains(v, "\x1b[2J") {
		t.Fatalf("control sequence reached the view: %q", v)
	}
	tm, _ = tm.Update(snapshotMsg{Result: evil, At: time.Now(), Err: errors.New("GET: 500: \x1b]52;c;eA==\x07")})
	if v := tm.View().Content; strings.ContainsAny(v, "\x07") || strings.Contains(v, "\x1b]") {
		t.Fatalf("control sequence in the error reached the view: %q", v)
	}
}

// A summary read started before r re-listed the projects must not land in
// the new round: it would count against the wrong round or bring back a card.
func TestTUIDropsSummaryFromEarlierRound(t *testing.T) {
	m := pickerModel{ctx: context.Background(), include: regexp.MustCompile(""), width: 120, height: 30,
		cards: map[string]card{}, sem: make(chan struct{}, 4), round: 2, pending: 1,
		projects: []sonar.Project{{Key: "a", Name: "A"}}}
	tm, _ := m.Update(summaryMsg{round: 1, key: "gone", summary: core.Summary{Gate: core.Gate{Status: core.GateError}}})
	got := tm.(pickerModel)
	if _, ok := got.cards["gone"]; ok || got.pending != 1 {
		t.Fatalf("stale summary applied: cards=%v pending=%d", got.cards, got.pending)
	}
	tm, _ = got.Update(summaryMsg{round: 2, key: "a", summary: core.Summary{Gate: core.Gate{Status: core.GateOK}}})
	if got = tm.(pickerModel); !got.cards["a"].loaded || got.pending != 0 || got.refreshed.IsZero() {
		t.Fatalf("current summary not applied: %+v", got)
	}
}
