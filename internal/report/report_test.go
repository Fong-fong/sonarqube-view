package report

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sonarqube-view/internal/sonar"
)

var result = sonar.Result{
	Project: "proj",
	Gate:    sonar.Gate{Status: "ERROR", Conditions: []sonar.Condition{{Status: "ERROR", MetricKey: "new_bugs", Comparator: "GT", ErrorThreshold: "0", ActualValue: "1"}}},
	Issues: []sonar.Issue{ // already sorted by severity, as sonar.Client.Issues returns them
		{Key: "A2", Rule: "go:S200", Severity: "BLOCKER", Type: "BUG", Component: "proj:main.go", Message: "file level"},
		{Key: "A3", Rule: "common:S1", Severity: "MAJOR", Type: "CODE_SMELL", Component: "proj", Message: "project level"},
		{Key: "A1", Rule: "go:S100", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:pkg/a.go", Line: 10, Message: "rename <x>"},
	},
}

func TestWriteCI(t *testing.T) {
	out := filepath.Join(t.TempDir(), "out")
	if err := WriteCI(out, "http://sq", result); err != nil {
		t.Fatal(err)
	}

	var cq []CQIssue
	b, _ := os.ReadFile(filepath.Join(out, "gl-code-quality-report.json"))
	if err := json.Unmarshal(b, &cq); err != nil {
		t.Fatal(err)
	}
	// project-level A3 has no file, so it is left out of the Code Quality report
	if len(cq) != 2 {
		t.Fatalf("want 2 code quality issues, got %d: %s", len(cq), b)
	}
	if cq[0].Fingerprint != "A2" || cq[0].Location.Lines.Begin != 1 || cq[0].Severity != "blocker" {
		t.Errorf("file-level issue should map to line 1: %+v", cq[0])
	}
	if cq[1].Fingerprint != "A1" || cq[1].Location.Path != "pkg/a.go" || cq[1].Location.Lines.Begin != 10 || cq[1].Severity != "minor" {
		t.Errorf("bad line-level issue: %+v", cq[1])
	}

	html, _ := os.ReadFile(filepath.Join(out, "index.html"))
	for _, want := range []string{"ERROR", "new_bugs", "project level", "(project)", "rename &lt;x&gt;", "pkg/a.go:10", "http://sq/project/issues?id=proj&open=A1"} {
		if !strings.Contains(string(html), want) {
			t.Errorf("index.html missing %q", want)
		}
	}
}

func TestWriteMarkdown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "issues.md")
	r := sonar.Result{Project: "proj", Gate: sonar.Gate{Status: "OK"}, Issues: []sonar.Issue{
		{Key: "K1", Rule: "go:S1", Severity: "MAJOR", Type: "BUG", Component: "proj:b.go", Line: 9, Message: "second file"},
		{Key: "K2", Rule: "go:S2", Severity: "BLOCKER", Type: "BUG", Component: "proj:a.go", Line: 30, Message: "a late"},
		{Key: "K3", Rule: "go:S3", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:a.go", Line: 3, Message: "a early"},
	}}
	if err := WriteMarkdown(path, "http://sq", r); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	s := string(b)
	last := -1
	for _, w := range []string{"## a.go", "a.go:3", "a.go:30", "## b.go", "b.go:9"} {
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
