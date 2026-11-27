package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sonarqube-view/internal/sonar"
)

// TestRunCI covers the ci command end to end; field mapping is tested in internal/report.
func TestRunCI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/ce/task":
			w.Write([]byte(`{"task":{"status":"SUCCESS"}}`))
		case "/api/issues/search":
			w.Write([]byte(`{"paging":{"total":1},"issues":[{"key":"A1","rule":"go:S1","severity":"MAJOR","type":"BUG","component":"proj:a.go","line":2,"message":"m"}]}`))
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"ERROR"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	taskFile := filepath.Join(dir, "report-task.txt")
	os.WriteFile(taskFile, []byte("projectKey=proj\nceTaskId=T1\n"), 0o644)
	out := filepath.Join(dir, "out")

	r, err := runCI(context.Background(), sonar.New(srv.URL, "tok"), "", taskFile, out, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if gate := r.Gate.Status; gate != "ERROR" {
		t.Fatalf("gate = %q", gate)
	}
	b, err := os.ReadFile(filepath.Join(out, "gl-code-quality-report.json"))
	if err != nil || !strings.Contains(string(b), `"fingerprint": "A1"`) {
		t.Fatalf("code quality report: %v %s", err, b)
	}
	if _, err := os.Stat(filepath.Join(out, "index.html")); err != nil {
		t.Fatal(err)
	}
}
