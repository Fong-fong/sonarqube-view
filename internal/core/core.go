// Package core is sona's functional core: domain types and every decision,
// as pure functions. No HTTP, files or env here; the shell does the I/O.
package core

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Issue struct {
	Key       string `json:"key"`
	Rule      string `json:"rule"`
	Severity  string `json:"severity"`
	Type      string `json:"type"`
	Component string `json:"component"`
	Line      int    `json:"line"`
	Message   string `json:"message"`
}

type Condition struct {
	Status         string `json:"status"`
	MetricKey      string `json:"metricKey"`
	Comparator     string `json:"comparator"`
	ErrorThreshold string `json:"errorThreshold"`
	ActualValue    string `json:"actualValue"`
}

type Gate struct {
	Status     string      `json:"status"` // OK, ERROR or NONE
	Conditions []Condition `json:"conditions"`
}

// Result is one consistent read of a project: its open issues and gate.
type Result struct {
	Project string
	Issues  []Issue // sorted BLOCKER first
	Gate    Gate
}

// FilePath turns "projectKey:src/a.go" into "src/a.go"; "" for project-level issues.
func FilePath(project, component string) string {
	p, ok := strings.CutPrefix(component, project+":")
	if !ok {
		return ""
	}
	return p
}

// Location is "path:line", "path" for file-level issues, "" for project-level ones.
func (is Issue) Location(project string) string {
	p := FilePath(project, is.Component)
	if p == "" || is.Line <= 0 {
		return p
	}
	return p + ":" + strconv.Itoa(is.Line)
}

var severityRank = map[string]int{"BLOCKER": 0, "CRITICAL": 1, "MAJOR": 2, "MINOR": 3, "INFO": 4}

// SortBySeverity returns a copy sorted BLOCKER first, keeping order within a severity.
func SortBySeverity(issues []Issue) []Issue {
	out := slices.Clone(issues)
	slices.SortStableFunc(out, func(a, b Issue) int { return severityRank[a.Severity] - severityRank[b.Severity] })
	return out
}

// FilterBySeverity keeps issues of one severity; "ALL" keeps every issue.
func FilterBySeverity(issues []Issue, severity string) []Issue {
	var out []Issue
	for _, is := range issues {
		if severity == "ALL" || is.Severity == severity {
			out = append(out, is)
		}
	}
	return out
}

// MaxIssues is the most /api/issues/search will page through (an Elasticsearch limit).
const MaxIssues = 10000

// MorePages says whether to request another page of issues.
// shortcut: stops at MaxIssues; split the query by type/severity if a project ever gets there.
func MorePages(fetched, lastPage, total int) bool {
	return lastPage > 0 && fetched < total && fetched < MaxIssues
}

// TaskOutcome reads a Compute Engine task status: done reports whether to stop
// polling, and err is set when the analysis failed.
func TaskOutcome(id, status, errorMessage string) (done bool, err error) {
	switch status {
	case "SUCCESS":
		return true, nil
	case "FAILED", "CANCELED":
		return true, fmt.Errorf("analysis task %s %s: %s", id, status, errorMessage)
	}
	return false, nil
}

// ParseTaskFile parses the key=value report-task.txt sonar-scanner writes.
func ParseTaskFile(content string) map[string]string {
	m := map[string]string{}
	for _, line := range strings.Split(content, "\n") {
		if k, v, ok := strings.Cut(strings.TrimRight(line, "\r"), "="); ok {
			m[k] = v
		}
	}
	return m
}

// ResolveTask picks the project key (explicit value first, then the task file)
// and the analysis task to wait for ("" when there is none).
func ResolveTask(explicitProject string, task map[string]string, taskFile string) (project, ceTaskID string, err error) {
	project = explicitProject
	if project == "" {
		project = task["projectKey"]
	}
	if project == "" {
		return "", "", fmt.Errorf("set SONAR_PROJECT_KEY or run after sonar-scanner so %s exists", taskFile)
	}
	return project, task["ceTaskId"], nil
}

// Snapshot is what the TUI and web show: the last good Result, when it was
// loaded, and the error of the latest refresh if that one failed.
type Snapshot struct {
	Result Result
	At     time.Time
	Err    error
}

// NextSnapshot applies a refresh outcome: success replaces the data, failure
// keeps the last good data so the screen never goes blank.
func NextSnapshot(prev Snapshot, r Result, err error, at time.Time) Snapshot {
	if err != nil {
		prev.Err = err
		return prev
	}
	return Snapshot{Result: r, At: at}
}

// IssueURL links to one issue in the SonarQube UI, with the query escaped.
func IssueURL(host, project, key string) string {
	return host + "/project/issues?" + url.Values{"id": {project}, "open": {key}}.Encode()
}
