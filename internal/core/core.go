// Package core is sona's functional core: domain types and every decision,
// as pure functions. No HTTP, files or env here; the shell does the I/O.
package core

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Severity is SonarQube's issue severity, BLOCKER (worst) to INFO.
type Severity string

const (
	Blocker  Severity = "BLOCKER"
	Critical Severity = "CRITICAL"
	Major    Severity = "MAJOR"
	Minor    Severity = "MINOR"
	Info     Severity = "INFO"
)

// Severities lists every severity, worst first.
var Severities = []Severity{Blocker, Critical, Major, Minor, Info}

// GateStatus is a quality gate result: OK, ERROR or NONE (no gate computed).
type GateStatus string

const (
	GateOK    GateStatus = "OK"
	GateError GateStatus = "ERROR"
	GateNone  GateStatus = "NONE"
)

// Failed reports whether the gate blocks: only ERROR does.
func (g GateStatus) Failed() bool { return g == GateError }

type Issue struct {
	Key       string   `json:"key"`
	Rule      string   `json:"rule"`
	Severity  Severity `json:"severity"`
	Type      string   `json:"type"`
	Component string   `json:"component"`
	Line      int      `json:"line"`
	Message   string   `json:"message"`
	Impacts   []Impact `json:"impacts"`
}

type Condition struct {
	Status         string `json:"status"`
	MetricKey      string `json:"metricKey"`
	Comparator     string `json:"comparator"`
	ErrorThreshold string `json:"errorThreshold"`
	ActualValue    string `json:"actualValue"`
}

type Gate struct {
	Status     GateStatus  `json:"status"`
	Conditions []Condition `json:"conditions"`
}

// Result is one consistent read of a project: its open issues and gate.
type Result struct {
	Project string
	Issues  []Issue // sorted BLOCKER first
	Gate    Gate
}

// Summary is a project's dashboard card: its gate and open-issue counts.
type Summary struct {
	Gate       Gate
	Total      int
	Severities map[Severity]int
	Types      map[string]int // BUG, VULNERABILITY, CODE_SMELL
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

// SortBySeverity returns a copy sorted BLOCKER first, keeping order within a severity.
func SortBySeverity(issues []Issue) []Issue {
	out := slices.Clone(issues)
	slices.SortStableFunc(out, func(a, b Issue) int {
		return slices.Index(Severities, a.Severity) - slices.Index(Severities, b.Severity)
	})
	return out
}

// FilterBySeverity keeps the issues of one severity.
func FilterBySeverity(issues []Issue, severity Severity) []Issue {
	var out []Issue
	for _, is := range issues {
		if is.Severity == severity {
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

// Task is what sona needs from the report-task.txt sonar-scanner writes.
type Task struct {
	ProjectKey string
	CETaskID   string // background analysis to wait for; "" when none
}

// ParseTaskFile parses the key=value report-task.txt.
func ParseTaskFile(content string) Task {
	var t Task
	for _, line := range strings.Split(content, "\n") {
		k, v, _ := strings.Cut(strings.TrimRight(line, "\r"), "=")
		switch k {
		case "projectKey":
			t.ProjectKey = v
		case "ceTaskId":
			t.CETaskID = v
		}
	}
	return t
}

// ResolveTask picks the project key (explicit value first, then the task file)
// and the analysis task to wait for ("" when there is none).
func ResolveTask(explicitProject string, task Task, taskFile string) (project, ceTaskID string, err error) {
	project = explicitProject
	if project == "" {
		project = task.ProjectKey
	}
	if project == "" {
		return "", "", fmt.Errorf("set SONAR_PROJECT_KEY or run after sonar-scanner so %s exists", taskFile)
	}
	return project, task.CETaskID, nil
}

// Snapshot is what the TUI and web show: the last good Result, when it was
// loaded, and the error of the latest refresh if that one failed.
type Snapshot struct {
	Result Result
	At     time.Time
	Err    error
	Gen    uint64 // counts refreshes, failed ones too; the clock can repeat, this can't
}

// Loaded reports whether any refresh has succeeded yet.
func (s Snapshot) Loaded() bool { return !s.At.IsZero() }

// NextSnapshot applies a refresh outcome: success replaces the data, failure
// keeps the last good data so the screen never goes blank.
func NextSnapshot(prev Snapshot, r Result, err error, at time.Time) Snapshot {
	if err != nil {
		prev.Err = err
		prev.Gen++
		return prev
	}
	return Snapshot{Result: r, At: at, Gen: prev.Gen + 1}
}

// DashboardURL links to the project's page in the SonarQube UI.
func DashboardURL(host, project string) string {
	return host + "/dashboard?" + url.Values{"id": {project}}.Encode()
}

// IssueURL links to one issue in the SonarQube UI, with the query escaped.
func IssueURL(host, project, key string) string {
	return host + "/project/issues?" + url.Values{"id": {project}, "open": {key}}.Encode()
}

// Filter is what the web view narrows issues by. The zero value shows all.
type Filter struct {
	Severity Severity // "" for every severity
	Query    string   // case-insensitive match on message, rule or file
}

// ParseFilter reads a filter from a URL query (?severity=MAJOR&q=password).
// An unknown severity is dropped rather than trusted.
func ParseFilter(v url.Values) Filter {
	f := Filter{Query: strings.TrimSpace(v.Get("q"))}
	if s := Severity(v.Get("severity")); slices.Contains(Severities, s) {
		f.Severity = s
	}
	return f
}

// Apply returns the issues that match the filter, in their original order.
func (f Filter) Apply(project string, issues []Issue) []Issue {
	q := strings.ToLower(f.Query)
	var out []Issue
	for _, is := range issues {
		if f.Severity != "" && is.Severity != f.Severity {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(is.Message+"\n"+is.Rule+"\n"+FilePath(project, is.Component)), q) {
			continue
		}
		out = append(out, is)
	}
	return out
}

// PollTag identifies what a polling page currently shows: the snapshot's
// generation and the filter. Same tag means nothing to swap (hx-ptag).
// epoch differs per sona run, because Gen starts over when sona restarts
// while a page stays open.
func PollTag(epoch string, s Snapshot, f Filter) string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%d\x00%s\x00%s", epoch, s.Gen, f.Severity, f.Query)
	return strconv.FormatUint(h.Sum64(), 36)
}

// Project is a SonarQube project as the component search lists it.
type Project struct {
	Key  string
	Name string
}

// SelectProjects keeps the projects whose key matches include, drops empty and
// repeated keys, names unnamed projects by key, and sorts by name, then key.
func SelectProjects(list []Project, include *regexp.Regexp) []Project {
	var out []Project
	seen := make(map[string]bool)
	for _, p := range list {
		if p.Key == "" || seen[p.Key] || !include.MatchString(p.Key) {
			continue
		}
		seen[p.Key] = true
		p.Name = cmp.Or(p.Name, p.Key)
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Project) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Key, b.Key)) })
	return out
}

// FailingConditions describes the gate's failing conditions, like "new_coverage 40 < 80".
func FailingConditions(g Gate) []string {
	var out []string
	for _, c := range g.Conditions {
		if c.Status == string(GateError) {
			op := map[string]string{"LT": "<", "GT": ">"}[c.Comparator]
			out = append(out, strings.Join(strings.Fields(c.MetricKey+" "+c.ActualValue+" "+op+" "+c.ErrorThreshold), " "))
		}
	}
	return out
}
