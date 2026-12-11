package sonar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestLoad(t *testing.T) {
	ceCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, _, _ := r.BasicAuth(); u != "tok" {
			http.Error(w, "unauthorized", 401)
			return
		}
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/ce/task":
			ceCalls++
			if ceCalls == 1 {
				w.Write([]byte(`{"task":{"status":"IN_PROGRESS"}}`))
			} else {
				w.Write([]byte(`{"task":{"status":"SUCCESS"}}`))
			}
		case "/api/issues/search":
			// resolved/resolutions are deprecated and silently return total=0 on CE 26.4
			if q.Get("componentKeys") != "proj" || q.Get("issueStatuses") != "OPEN,CONFIRMED" || q.Has("resolved") {
				t.Errorf("bad query: %s", r.URL.RawQuery)
			}
			if q.Get("p") == "1" {
				w.Write([]byte(`{"paging":{"total":2},"issues":[{"key":"A1","severity":"MINOR","component":"proj:a.go","line":3}]}`))
			} else {
				w.Write([]byte(`{"paging":{"total":2},"issues":[{"key":"A2","severity":"BLOCKER","component":"proj:b.go"}]}`))
			}
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"OK"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	taskFile := filepath.Join(t.TempDir(), "report-task.txt")
	os.WriteFile(taskFile, []byte("projectKey=proj\nceTaskId=T1\n"), 0o644)

	c := New(srv.URL, "tok")
	c.PollEvery = time.Millisecond
	r, err := c.Load(context.Background(), "", taskFile, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if r.Project != "proj" || r.Gate.Status != "OK" || ceCalls != 2 {
		t.Fatalf("got project=%q gate=%q ceCalls=%d", r.Project, r.Gate.Status, ceCalls)
	}
	if len(r.Issues) != 2 || r.Issues[0].Key != "A2" {
		t.Fatalf("want both pages sorted BLOCKER first, got %+v", r.Issues)
	}
}

func TestLoadNeedsProject(t *testing.T) {
	_, err := New("http://unused", "tok").Load(context.Background(), "", filepath.Join(t.TempDir(), "missing.txt"), time.Second)
	if err == nil {
		t.Fatal("want error when no project key is known")
	}
}

func TestSourceLinesWithLongLines(t *testing.T) {
	long := strings.Repeat("x", 64*1024-1) + "ก" + strings.Repeat("x", 64*1024)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(long + "\r\nshort line\r\n" + long + "\r\n\r\nlast line"))
	}))
	defer srv.Close()

	lines, err := New(srv.URL, "tok").SourceLines(t.Context(), "proj:file.js", 2, 6)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 4 {
		t.Fatalf("got %d lines, want 4", len(lines))
	}
	if !utf8.ValidString(lines[1]) || !strings.HasPrefix(lines[1], strings.Repeat("x", 64)) || len(lines[1]) >= len(long) || !strings.HasSuffix(lines[1], "…") {
		t.Errorf("expected a truncated long line, got %d bytes", len(lines[1]))
	}
	if got := []string{lines[0], lines[2], lines[3]}; !slices.Equal(got, []string{"short line", "", "last line"}) {
		t.Errorf("unexpected surrounding lines: %q", got)
	}
}

func TestWaitTaskStopsOnCancel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"task":{"status":"PENDING"}}`))
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	c := New(srv.URL, "tok")
	c.PollEvery = time.Hour // only cancellation can end the wait quickly
	start := time.Now()
	err := c.WaitTask(ctx, "T1", time.Hour)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want context.Canceled, got %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatal("WaitTask ignored cancellation")
	}
}

func TestSummaryCountsWithoutLoadingIssues(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/issues/search":
			if q.Get("componentKeys") != "proj" || q.Get("issueStatuses") != "OPEN,CONFIRMED" || q.Get("ps") != "1" || q.Get("facets") != "severities,types" {
				t.Errorf("bad query: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"total":7,"paging":{"total":7},"issues":[{"key":"X"}],"facets":[
				{"property":"severities","values":[{"val":"MAJOR","count":5},{"val":"BLOCKER","count":2}]},
				{"property":"types","values":[{"val":"BUG","count":3},{"val":"CODE_SMELL","count":4}]}]}`))
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"ERROR","conditions":[{"status":"ERROR","metricKey":"new_coverage"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	s, err := New(srv.URL, "tok").Summary(context.Background(), "proj")
	if err != nil {
		t.Fatal(err)
	}
	if s.Total != 7 || s.Severities["BLOCKER"] != 2 || s.Severities["MAJOR"] != 5 || s.Types["BUG"] != 3 || s.Types["CODE_SMELL"] != 4 || s.Gate.Status != "ERROR" || len(s.Gate.Conditions) != 1 {
		t.Fatalf("summary = %+v", s)
	}
}

// A server older than 10.4 ignores issueStatuses, so it is asked for
// resolved=false instead, and the two are never sent together.
func TestIssuesOnOldServerUseResolved(t *testing.T) {
	versionCalls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/server/version":
			versionCalls++
			w.Write([]byte("9.9.4.87374"))
		case "/api/issues/search":
			if q.Get("resolved") != "false" || q.Has("issueStatuses") {
				t.Errorf("bad query: %s", r.URL.RawQuery)
			}
			if q.Has("facets") {
				if q.Get("facets") != "severities,types" {
					t.Errorf("old server asked for facets it lacks: %s", r.URL.RawQuery)
				}
				w.Write([]byte(`{"total":0,"facets":[]}`))
				return
			}
			w.Write([]byte(`{"paging":{"total":1},"issues":[{"key":"A","severity":"MAJOR","type":"BUG"}]}`))
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"OK"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	if is, err := c.Issues(context.Background(), "proj"); err != nil || len(is) != 1 {
		t.Fatalf("issues = %+v, %v", is, err)
	}
	if _, err := c.Summary(context.Background(), "proj"); err != nil {
		t.Fatal(err)
	}
	if versionCalls != 1 {
		t.Fatalf("version read %d times, want once", versionCalls)
	}
}

// A server that sends only impacts still gets severities and types.
func TestImpactsFillMissingSeverityAndType(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/server/version":
			w.Write([]byte("2026.1.0.1"))
		case "/api/issues/search":
			if q.Has("facets") {
				w.Write([]byte(`{"total":3,"facets":[
					{"property":"impactSeverities","values":[{"val":"HIGH","count":1},{"val":"LOW","count":2}]},
					{"property":"impactSoftwareQualities","values":[{"val":"SECURITY","count":1},{"val":"MAINTAINABILITY","count":2}]}]}`))
				return
			}
			w.Write([]byte(`{"paging":{"total":2},"issues":[
				{"key":"A","impacts":[{"softwareQuality":"MAINTAINABILITY","severity":"LOW"}]},
				{"key":"B","impacts":[{"softwareQuality":"SECURITY","severity":"BLOCKER"}]}]}`))
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"OK"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := New(srv.URL, "tok")
	is, err := c.Issues(context.Background(), "proj")
	if err != nil || len(is) != 2 || is[0].Key != "B" || is[0].Severity != "BLOCKER" || is[0].Type != "VULNERABILITY" || is[1].Severity != "MINOR" || is[1].Type != "CODE_SMELL" {
		t.Fatalf("issues = %+v, %v", is, err)
	}
	s, err := c.Summary(context.Background(), "proj")
	if err != nil || s.Severities["CRITICAL"] != 1 || s.Severities["MINOR"] != 2 || s.Types["VULNERABILITY"] != 1 || s.Types["CODE_SMELL"] != 2 {
		t.Fatalf("summary = %+v, %v", s, err)
	}
}
