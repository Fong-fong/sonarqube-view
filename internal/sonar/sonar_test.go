package sonar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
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

func TestLocation(t *testing.T) {
	cases := []struct {
		is   Issue
		want string
	}{
		{Issue{Component: "proj:a/b.go", Line: 9}, "a/b.go:9"},
		{Issue{Component: "proj:a/b.go"}, "a/b.go"},
		{Issue{Component: "proj"}, ""},
	}
	for _, c := range cases {
		if got := c.is.Location("proj"); got != c.want {
			t.Errorf("%+v: got %q want %q", c.is, got, c.want)
		}
	}
}
