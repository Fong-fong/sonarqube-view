package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeSonar(t *testing.T) *httptest.Server {
	ceCalls := 0
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, _, _ := r.BasicAuth(); u != "tok" {
			http.Error(w, "unauthorized", 401)
			return
		}
		switch r.URL.Path {
		case "/api/ce/task":
			ceCalls++
			status := "IN_PROGRESS"
			if ceCalls > 1 {
				status = "SUCCESS"
			}
			w.Write([]byte(`{"task":{"status":"` + status + `"}}`))
		case "/api/issues/search":
			if r.URL.Query().Get("componentKeys") != "proj" || r.URL.Query().Get("resolved") != "false" {
				t.Errorf("bad query: %s", r.URL.RawQuery)
			}
			if r.URL.Query().Get("p") == "1" {
				w.Write([]byte(`{"paging":{"total":3},"issues":[
					{"key":"A1","rule":"go:S100","severity":"MINOR","type":"CODE_SMELL","component":"proj:pkg/a.go","line":10,"message":"rename <x>"},
					{"key":"A2","rule":"go:S200","severity":"BLOCKER","type":"BUG","component":"proj:main.go","message":"file level"}]}`))
			} else {
				w.Write([]byte(`{"paging":{"total":3},"issues":[
					{"key":"A3","rule":"common:S1","severity":"MAJOR","type":"CODE_SMELL","component":"proj","message":"project level"}]}`))
			}
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"ERROR","conditions":[{"status":"ERROR","metricKey":"new_bugs","comparator":"GT","errorThreshold":"0","actualValue":"1"}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestWriteMarkdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "issues.md")
	issues := []Issue{
		{Key: "K1", Rule: "go:S1", Severity: "MAJOR", Type: "BUG", Component: "proj:b.go", Line: 9, Message: "second file"},
		{Key: "K2", Rule: "go:S2", Severity: "BLOCKER", Type: "BUG", Component: "proj:a.go", Line: 30, Message: "a late"},
		{Key: "K3", Rule: "go:S3", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:a.go", Line: 3, Message: "a early"},
	}
	if err := writeMarkdown(path, "http://sq", "proj", Gate{Status: "OK"}, issues); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	order := []string{"## a.go", "a.go:3", "a.go:30", "## b.go", "b.go:9"}
	last := -1
	for _, w := range order {
		i := strings.Index(s, w)
		if i <= last {
			t.Fatalf("%q missing or out of order in:\n%s", w, s)
		}
		last = i
	}
	if !strings.Contains(s, "http://sq/project/issues?id=proj&open=K2") {
		t.Errorf("missing issue link:\n%s", s)
	}
}

func TestRun(t *testing.T) {
	srv := fakeSonar(t)
	defer srv.Close()
	pollEvery = time.Millisecond

	dir := t.TempDir()
	taskFile := filepath.Join(dir, "report-task.txt")
	os.WriteFile(taskFile, []byte("projectKey=proj\nserverUrl=http://x\nceTaskId=T1\n"), 0o644)
	out := filepath.Join(dir, "out")

	c := &client{host: srv.URL, token: "tok", http: srv.Client()}
	gate, err := run(c, "", taskFile, out, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if gate != "ERROR" {
		t.Fatalf("gate = %q", gate)
	}

	var cq []cqIssue
	b, _ := os.ReadFile(filepath.Join(out, "gl-code-quality-report.json"))
	if err := json.Unmarshal(b, &cq); err != nil {
		t.Fatal(err)
	}
	// project-level issue A3 has no file, so it is left out of the Code Quality report
	if len(cq) != 2 {
		t.Fatalf("want 2 code quality issues, got %d: %s", len(cq), b)
	}
	// sorted by severity: BLOCKER A2 first
	if cq[0].Fingerprint != "A2" || cq[0].Location.Lines.Begin != 1 || cq[0].Severity != "blocker" {
		t.Errorf("file-level issue should map to line 1: %+v", cq[0])
	}
	if cq[1].Fingerprint != "A1" || cq[1].Location.Path != "pkg/a.go" || cq[1].Location.Lines.Begin != 10 || cq[1].Severity != "minor" {
		t.Errorf("bad line-level issue: %+v", cq[1])
	}

	html, _ := os.ReadFile(filepath.Join(out, "index.html"))
	for _, want := range []string{"ERROR", "new_bugs", "project level", "rename &lt;x&gt;", "pkg/a.go:10"} {
		if !strings.Contains(string(html), want) {
			t.Errorf("index.html missing %q", want)
		}
	}
	// BLOCKER sorts before MINOR
	if strings.Index(string(html), "file level") > strings.Index(string(html), "rename") {
		t.Error("issues not sorted by severity")
	}
}
