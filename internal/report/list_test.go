package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

var listResult = core.Result{Project: "com.acme:app", Issues: []core.Issue{
	{Key: "A1", Rule: "go:S1", Severity: "BLOCKER", Type: "BUG", Component: "com.acme:app:a.go", Line: 3, Message: "tab\there\nnew line"},
	{Key: "A2", Rule: "common:S1", Severity: "MINOR", Type: "CODE_SMELL", Component: "com.acme:app", Message: "project level"},
}}

func TestTSV(t *testing.T) {
	got := string(TSV(listResult))
	want := "BLOCKER\tBUG\ta.go:3\tgo:S1\ttab here new line\n" +
		"MINOR\tCODE_SMELL\t(project)\tcommon:S1\tproject level\n"
	if got != want {
		t.Errorf("got:\n%q\nwant:\n%q", got, want)
	}
}

func TestJSONLines(t *testing.T) {
	b, err := JSONLines("http://sq", listResult)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want one line per issue, got %d:\n%s", len(lines), b)
	}
	var first map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"key": "A1", "severity": "BLOCKER", "type": "BUG", "path": "a.go", "line": float64(3),
		"rule": "go:S1", "message": "tab\there\nnew line", "url": "http://sq/project/issues?id=com.acme%3Aapp&open=A1"}
	for k, v := range want {
		if first[k] != v {
			t.Errorf("%s = %v, want %v", k, first[k], v)
		}
	}
	if !strings.Contains(lines[1], `"path":""`) {
		t.Errorf("project-level issue should have an empty path: %s", lines[1])
	}
}

func TestListEmpty(t *testing.T) {
	b, _ := JSONLines("http://sq", core.Result{Project: "p"})
	if len(TSV(core.Result{Project: "p"})) != 0 || len(b) != 0 {
		t.Error("no issues should print nothing, so `| wc -l` says 0")
	}
}
