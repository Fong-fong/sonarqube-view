package report

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

var result = core.Result{
	Project: "proj",
	Gate:    core.Gate{Status: "ERROR", Conditions: []core.Condition{{Status: "ERROR", MetricKey: "new_bugs", Comparator: "GT", ErrorThreshold: "0", ActualValue: "1"}}},
	Issues: []core.Issue{ // already sorted by severity, as the shell hands them over
		{Key: "A2", Rule: "go:S200", Severity: "BLOCKER", Type: "BUG", Component: "proj:main.go", Message: "file level"},
		{Key: "A3", Rule: "common:S1", Severity: "MAJOR", Type: "CODE_SMELL", Component: "proj", Message: "project level"},
		{Key: "A1", Rule: "go:S100", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:pkg/a.go", Line: 10, Message: "rename <x>"},
	},
}

func TestCodeQualityJSON(t *testing.T) {
	b, err := CodeQualityJSON(result)
	if err != nil {
		t.Fatal(err)
	}
	var cq []CQIssue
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
}

func TestCodeQualityJSONEmptyIsArray(t *testing.T) {
	b, _ := CodeQualityJSON(core.Result{Project: "proj"})
	if string(b) != "[]" {
		t.Errorf("GitLab needs [] for no issues, got %s", b)
	}
}

func TestHTML(t *testing.T) {
	b, err := HTML("http://sq", result)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ERROR", "new_bugs", "project level", "(project)", "rename &lt;x&gt;", "pkg/a.go:10", "http://sq/project/issues?id=proj&open=A1"} {
		if !strings.Contains(string(b), want) {
			t.Errorf("HTML missing %q", want)
		}
	}
}

func TestMarkdown(t *testing.T) {
	r := core.Result{Project: "proj", Gate: core.Gate{Status: "OK"}, Issues: []core.Issue{
		{Key: "K1", Rule: "go:S1", Severity: "MAJOR", Type: "BUG", Component: "proj:b.go", Line: 9, Message: "second file"},
		{Key: "K2", Rule: "go:S2", Severity: "BLOCKER", Type: "BUG", Component: "proj:a.go", Line: 30, Message: "a late"},
		{Key: "K3", Rule: "go:S3", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:a.go", Line: 3, Message: "a early"},
	}}
	s := string(Markdown("http://sq", r))
	last := -1
	for _, w := range []string{"## a.go", "a.go:3", "a.go:30", "## b.go", "b.go:9"} {
		i := strings.Index(s, w)
		if i <= last {
			t.Fatalf("%q missing or out of order in:\n%s", w, s)
		}
		last = i
	}
	if !strings.Contains(s, "- [ ] `a.go:30` **BLOCKER BUG** a late — rule `go:S2` — http://sq/project/issues?id=proj&open=K2\n") {
		t.Errorf("unexpected checklist line in:\n%s", s)
	}
}

func TestHTMLEscapesIssueLink(t *testing.T) {
	r := core.Result{Project: "com.acme:app", Issues: []core.Issue{{Key: "K1", Severity: "MAJOR", Component: "com.acme:app:a.go"}}}
	b, _ := HTML("http://sq", r)
	if !strings.Contains(strings.ToLower(string(b)), "id=com.acme%3aapp&open=k1") {
		t.Errorf("HTML link not escaped:\n%s", b)
	}
}
