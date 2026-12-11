package report

import (
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

var update = flag.Bool("update", false, "rewrite testdata/*.golden from the current output")

// The golden files pin the exact bytes GitLab, browsers and AI agents receive.
// They were first written from output checked byte-for-byte against the
// original single-file sona; review any diff before running with -update.
var goldenResult = core.Result{
	Project: "com.acme:app",
	Gate: core.Gate{Status: "ERROR", Conditions: []core.Condition{
		{Status: "ERROR", MetricKey: "new_vulnerabilities", Comparator: "GT", ErrorThreshold: "0", ActualValue: "1"},
		{Status: "OK", MetricKey: "new_coverage", Comparator: "LT", ErrorThreshold: "80", ActualValue: "85.2"},
	}},
	Issues: []core.Issue{
		{Key: "A2", Rule: "go:S2068", Severity: "BLOCKER", Type: "VULNERABILITY", Component: "com.acme:app:config/db.go", Line: 7, Message: `"password" detected <here> & there`},
		{Key: "A1", Rule: "go:S1186", Severity: "CRITICAL", Type: "CODE_SMELL", Component: "com.acme:app:internal/api/handler.go", Line: 42, Message: "Add a nested comment"},
		{Key: "A4", Rule: "common-go:DuplicatedBlocks", Severity: "MAJOR", Type: "CODE_SMELL", Component: "com.acme:app:main.go", Message: "1 duplicated blocks of code must be removed"},
		{Key: "A5", Rule: "common:S1", Severity: "MAJOR", Type: "CODE_SMELL", Component: "com.acme:app", Message: "project level"},
		{Key: "A3", Rule: "go:S117", Severity: "MINOR", Type: "CODE_SMELL", Component: "com.acme:app:internal/api/handler.go", Line: 12, Message: "Rename this local variable"},
	},
}

func checkGolden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test ./internal/report -update to create it)", err)
	}
	if string(got) != string(want) {
		t.Errorf("%s differs from golden; diff the output, then rerun with -update if the change is intended\n--- got ---\n%s", name, got)
	}
}

func TestGoldenCodeQuality(t *testing.T) {
	b, err := CodeQualityJSON(goldenResult)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "gl-code-quality-report.json.golden", b)
}

func TestGoldenHTML(t *testing.T) {
	b, err := HTML("http://sq", goldenResult)
	if err != nil {
		t.Fatal(err)
	}
	checkGolden(t, "index.html.golden", b)
}

func TestGoldenMarkdown(t *testing.T) {
	checkGolden(t, "sonar-issues.md.golden", Markdown("http://sq", goldenResult))
}
