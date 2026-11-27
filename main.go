// sona pulls open issues and the quality gate from a SonarQube
// Community server: "sona tui" browses them, "sona export" writes a checklist
// for an AI agent, "sona ci" writes GitLab Code Quality JSON + HTML.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"html/template"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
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

// cqIssue is one entry of GitLab's Code Quality report format.
type cqIssue struct {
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

var severityRank = map[string]int{"BLOCKER": 0, "CRITICAL": 1, "MAJOR": 2, "MINOR": 3, "INFO": 4}

var pollEvery = 3 * time.Second

type client struct {
	host, token string
	http        *http.Client
}

func (c *client) get(path string, q url.Values, out any) error {
	req, err := http.NewRequest("GET", c.host+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.token, "") // token as username works on every SonarQube version
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("GET %s: %s: %s", path, resp.Status, b)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// waitTask blocks until the background analysis the scanner queued is done,
// so the issues we read are from this pipeline's scan, not the previous one.
func (c *client) waitTask(id string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		var r struct {
			Task struct {
				Status       string `json:"status"`
				ErrorMessage string `json:"errorMessage"`
			} `json:"task"`
		}
		if err := c.get("/api/ce/task", url.Values{"id": {id}}, &r); err != nil {
			return err
		}
		switch r.Task.Status {
		case "SUCCESS":
			return nil
		case "FAILED", "CANCELED":
			return fmt.Errorf("analysis task %s %s: %s", id, r.Task.Status, r.Task.ErrorMessage)
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("analysis task %s still %s after %s", id, r.Task.Status, timeout)
		}
		time.Sleep(pollEvery)
	}
}

func (c *client) issues(project string) ([]Issue, error) {
	var all []Issue
	for p := 1; ; p++ {
		var r struct {
			Paging struct {
				Total int `json:"total"`
			} `json:"paging"`
			Issues []Issue `json:"issues"`
		}
		q := url.Values{"componentKeys": {project}, "resolved": {"false"}, "ps": {"500"}, "p": {strconv.Itoa(p)}}
		if err := c.get("/api/issues/search", q, &r); err != nil {
			return nil, err
		}
		all = append(all, r.Issues...)
		// shortcut: SonarQube refuses to page past 10,000 issues; split the query by type/severity if a project ever gets there.
		if len(r.Issues) == 0 || len(all) >= r.Paging.Total || len(all) >= 10000 {
			sort.SliceStable(all, func(i, j int) bool { return severityRank[all[i].Severity] < severityRank[all[j].Severity] })
			return all, nil
		}
	}
}

func (c *client) gate(project string) (Gate, error) {
	var r struct {
		ProjectStatus Gate `json:"projectStatus"`
	}
	err := c.get("/api/qualitygates/project_status", url.Values{"projectKey": {project}}, &r)
	return r.ProjectStatus, err
}

// readTaskFile parses the key=value file sonar-scanner leaves in .scannerwork.
func readTaskFile(path string) map[string]string {
	m := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return m
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		if k, v, ok := strings.Cut(s.Text(), "="); ok {
			m[k] = v
		}
	}
	return m
}

// filePath turns "projectKey:src/a.go" into "src/a.go"; "" for project-level issues.
func filePath(project, component string) string {
	p, ok := strings.CutPrefix(component, project+":")
	if !ok {
		return ""
	}
	return p
}

func toCodeQuality(project string, issues []Issue) []cqIssue {
	out := []cqIssue{}
	for _, is := range issues {
		path := filePath(project, is.Component)
		if path == "" {
			continue // GitLab needs a file path; these still show in the HTML report
		}
		var cq cqIssue
		cq.Description = is.Message
		cq.CheckName = is.Rule
		cq.Fingerprint = is.Key
		cq.Severity = strings.ToLower(is.Severity) // BLOCKER..INFO map 1:1 onto GitLab's names
		cq.Location.Path = path
		cq.Location.Lines.Begin = max(is.Line, 1)
		out = append(out, cq)
	}
	return out
}

var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><title>SonarQube · {{.Project}}</title>
<style>
body{font:14px system-ui,sans-serif;margin:2rem;color:#1f2328}
table{border-collapse:collapse;width:100%}th,td{text-align:left;padding:.35rem .6rem;border-bottom:1px solid #d0d7de;vertical-align:top}
th{background:#f6f8fa}.OK{color:#1a7f37}.ERROR{color:#cf222e}code{font-size:12px}
.BLOCKER,.CRITICAL{color:#cf222e;font-weight:600}.MAJOR{color:#bc4c00}.MINOR{color:#9a6700}.INFO{color:#57606a}
</style></head><body>
<h1>{{.Project}}</h1>
<p>Quality gate: <strong class="{{.Gate.Status}}">{{.Gate.Status}}</strong> · {{len .Issues}} open issues · <a href="{{.Host}}/dashboard?id={{.Project}}">open in SonarQube</a></p>
{{if .Gate.Conditions}}<table><tr><th>Status</th><th>Metric</th><th>Actual</th><th>Threshold</th></tr>
{{range .Gate.Conditions}}<tr><td class="{{.Status}}">{{.Status}}</td><td>{{.MetricKey}}</td><td>{{.ActualValue}}</td><td>{{.Comparator}} {{.ErrorThreshold}}</td></tr>{{end}}
</table>{{end}}
<h2>Issues</h2>
<table><tr><th>Severity</th><th>Type</th><th>Location</th><th>Message</th><th>Rule</th></tr>
{{range .Issues}}<tr><td class="{{.Severity}}">{{.Severity}}</td><td>{{.Type}}</td><td><code>{{$.Loc .}}</code></td>
<td><a href="{{$.Host}}/project/issues?id={{$.Project}}&open={{.Key}}">{{.Message}}</a></td><td><code>{{.Rule}}</code></td></tr>{{end}}
</table></body></html>`))

type pageData struct {
	Project, Host string
	Gate          Gate
	Issues        []Issue
}

func (d pageData) Loc(is Issue) string {
	p := filePath(d.Project, is.Component)
	if p == "" {
		return "(project)"
	}
	if is.Line > 0 {
		return p + ":" + strconv.Itoa(is.Line)
	}
	return p
}

// writeMarkdown writes issues as a per-file checklist an AI agent can work through.
func writeMarkdown(path, host, project string, gate Gate, issues []Issue) error {
	sorted := append([]Issue(nil), issues...)
	sort.SliceStable(sorted, func(i, j int) bool {
		pi, pj := filePath(project, sorted[i].Component), filePath(project, sorted[j].Component)
		if pi != pj {
			return pi < pj
		}
		return sorted[i].Line < sorted[j].Line
	})
	var b strings.Builder
	fmt.Fprintf(&b, "# SonarQube issues: %s\n\nQuality gate: %s. %d open issues, grouped by file (paths are relative to the repo root).\n"+
		"Fix each issue in the code, then tick its box. Rule docs: %s/coding_rules?open=<rule>\n", project, gate.Status, len(sorted), host)
	cur := "\x00"
	for _, is := range sorted {
		p := filePath(project, is.Component)
		if p != cur {
			cur = p
			title := p
			if p == "" {
				title = "(project-level)"
			}
			fmt.Fprintf(&b, "\n## %s\n\n", title)
		}
		loc := p
		if is.Line > 0 {
			loc += ":" + strconv.Itoa(is.Line)
		}
		fmt.Fprintf(&b, "- [ ] `%s` **%s %s** %s — rule `%s` — %s/project/issues?id=%s&open=%s\n",
			loc, is.Severity, is.Type, is.Message, is.Rule, host, url.QueryEscape(project), is.Key)
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// load waits for the scanner's analysis (if a task file exists) and fetches issues and gate.
func load(c *client, project, taskFile string, wait time.Duration) (string, []Issue, Gate, error) {
	task := readTaskFile(taskFile)
	if project == "" {
		project = task["projectKey"]
	}
	if project == "" {
		return "", nil, Gate{}, fmt.Errorf("set SONAR_PROJECT_KEY or run after sonar-scanner so %s exists", taskFile)
	}
	if id := task["ceTaskId"]; id != "" {
		if err := c.waitTask(id, wait); err != nil {
			return "", nil, Gate{}, err
		}
	}
	issues, err := c.issues(project)
	if err != nil {
		return "", nil, Gate{}, err
	}
	gate, err := c.gate(project)
	return project, issues, gate, err
}

// run is the CI mode: writes the reports and returns the gate status.
func run(c *client, project, taskFile, outDir string, wait time.Duration) (string, error) {
	project, issues, gate, err := load(c, project, taskFile, wait)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(toCodeQuality(project, issues), "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(outDir, "gl-code-quality-report.json"), b, 0o644); err != nil {
		return "", err
	}
	f, err := os.Create(filepath.Join(outDir, "index.html"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := page.Execute(f, pageData{project, c.host, gate, issues}); err != nil {
		return "", err
	}
	fmt.Printf("%s: quality gate %s, %d open issues -> %s\n", project, gate.Status, len(issues), outDir)
	return gate.Status, nil
}

// version is set at release build time: -ldflags "-X main.version=..."
var version = "dev"

const usage = `sona: SonarQube Community issues in your terminal, CI and AI workflow

Usage:
  sona tui      [flags]   browse open issues interactively
  sona export   [flags]   write a Markdown checklist for an AI agent to fix
  sona ci       [flags]   write GitLab Code Quality JSON + HTML, exit 1 when the gate fails
  sona version

Environment: SONAR_HOST_URL, SONAR_TOKEN, SONAR_PROJECT_KEY (optional when
.scannerwork/report-task.txt exists). Run "sona <command> -h" for flags.
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	switch cmd {
	case "version", "-v", "--version":
		fmt.Println("sona", version)
		return
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	case "tui", "export", "ci":
	default:
		fmt.Fprintf(os.Stderr, "sona: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}

	fs := flag.NewFlagSet("sona "+cmd, flag.ExitOnError)
	taskFile := fs.String("task-file", ".scannerwork/report-task.txt", "report-task.txt written by sonar-scanner")
	wait := fs.Duration("wait", 5*time.Minute, "how long to wait for the server to finish the analysis")
	var out *string
	failGate := new(bool)
	switch cmd {
	case "export":
		out = fs.String("o", "sonar-issues.md", "output Markdown file")
	case "ci":
		out = fs.String("out", "sonar-report", "output directory")
		failGate = fs.Bool("fail-on-gate", true, "exit 1 when the quality gate is ERROR")
	}
	fs.Parse(os.Args[2:])

	host := strings.TrimRight(os.Getenv("SONAR_HOST_URL"), "/")
	token := os.Getenv("SONAR_TOKEN")
	if host == "" || token == "" {
		log.Fatal("SONAR_HOST_URL and SONAR_TOKEN must be set")
	}
	c := &client{host: host, token: token, http: &http.Client{Timeout: 30 * time.Second}}
	project := os.Getenv("SONAR_PROJECT_KEY")

	switch cmd {
	case "tui":
		if err := runTUI(c, project, *taskFile, *wait); err != nil {
			log.Fatal(err)
		}
	case "export":
		p, issues, gate, err := load(c, project, *taskFile, *wait)
		if err == nil {
			err = writeMarkdown(*out, host, p, gate, issues)
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s: %d open issues -> %s\n", p, len(issues), *out)
	case "ci":
		status, err := run(c, project, *taskFile, *out, *wait)
		if err != nil {
			log.Fatal(err)
		}
		if *failGate && status == "ERROR" {
			fmt.Fprintln(os.Stderr, "quality gate failed")
			os.Exit(1)
		}
	}
}
