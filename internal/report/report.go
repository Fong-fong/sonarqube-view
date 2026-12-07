// Package report renders a core.Result as bytes: GitLab Code Quality JSON,
// a static HTML page and a Markdown checklist for AI agents. Pure: the shell
// decides where the bytes go.
package report

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

// ExportFile is where `sona export` and the TUI's e key write the checklist.
const ExportFile = "sonar-issues.md"

// CQIssue is one entry of GitLab's Code Quality report format.
type CQIssue struct {
	Description string `json:"description"`
	CheckName   string `json:"check_name"`
	Fingerprint string `json:"fingerprint"`
	Severity    string `json:"severity"`
	Location    struct {
		Path  string `json:"path"`
		Lines struct {
			Begin int `json:"begin"`
		} `json:"lines"`
	} `json:"location"`
}

func codeQuality(project string, issues []core.Issue) []CQIssue {
	out := []CQIssue{}
	for _, is := range issues {
		path := core.FilePath(project, is.Component)
		if path == "" {
			continue // GitLab needs a file path; these still show in the HTML report
		}
		var cq CQIssue
		cq.Description = is.Message
		cq.CheckName = is.Rule
		cq.Fingerprint = is.Key
		cq.Severity = strings.ToLower(string(is.Severity)) // BLOCKER..INFO map 1:1 onto GitLab's names
		cq.Location.Path = path
		cq.Location.Lines.Begin = max(is.Line, 1)
		out = append(out, cq)
	}
	return out
}

// CodeQualityJSON is gl-code-quality-report.json.
func CodeQualityJSON(r core.Result) ([]byte, error) {
	return json.MarshalIndent(codeQuality(r.Project, r.Issues), "", "  ")
}

//go:embed index.html.tmpl
var pageTmpl string

var page = template.Must(template.New("page").Parse(pageTmpl))

type pageData struct {
	Host string
	core.Result
}

func (d pageData) Loc(is core.Issue) string { return Loc(d.Project, is) }

// Loc is Issue.Location with "(project)" for project-level issues, for tables.
func Loc(project string, is core.Issue) string {
	if l := is.Location(project); l != "" {
		return l
	}
	return "(project)"
}

// HTML is the static index.html report.
func HTML(host string, r core.Result) ([]byte, error) {
	var b bytes.Buffer
	err := page.Execute(&b, pageData{host, r})
	return b.Bytes(), err
}

// Markdown is a per-file checklist an AI agent can work through.
func Markdown(host string, r core.Result) []byte {
	sorted := slices.Clone(r.Issues)
	slices.SortStableFunc(sorted, func(a, b core.Issue) int {
		if c := strings.Compare(core.FilePath(r.Project, a.Component), core.FilePath(r.Project, b.Component)); c != 0 {
			return c
		}
		return a.Line - b.Line
	})
	var b strings.Builder
	fmt.Fprintf(&b, "# SonarQube issues: %s\n\nQuality gate: %s. %d open issues, grouped by file (paths are relative to the repo root).\n"+
		"Fix each issue in the code, then tick its box. Rule docs: %s/coding_rules?open=<rule>\n", r.Project, r.Gate.Status, len(sorted), host)
	cur := "\x00"
	for _, is := range sorted {
		p := core.FilePath(r.Project, is.Component)
		if p != cur {
			cur = p
			title := p
			if p == "" {
				title = "(project-level)"
			}
			fmt.Fprintf(&b, "\n## %s\n\n", title)
		}
		fmt.Fprintf(&b, "- [ ] `%s` **%s %s** %s — rule `%s` — %s\n",
			is.Location(r.Project), is.Severity, is.Type, is.Message, is.Rule, core.IssueURL(host, r.Project, is.Key))
	}
	return []byte(b.String())
}
