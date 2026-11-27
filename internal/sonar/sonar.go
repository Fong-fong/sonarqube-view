// Package sonar reads open issues and the quality gate from a SonarQube
// Community server through its Web API.
package sonar

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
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

// Location is "path:line", "path" for file-level issues, "" for project-level ones.
func (is Issue) Location(project string) string {
	p := FilePath(project, is.Component)
	if p == "" || is.Line <= 0 {
		return p
	}
	return p + ":" + strconv.Itoa(is.Line)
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

var severityRank = map[string]int{"BLOCKER": 0, "CRITICAL": 1, "MAJOR": 2, "MINOR": 3, "INFO": 4}

type Client struct {
	Host, Token string
	HTTP        *http.Client
	PollEvery   time.Duration // how often WaitTask asks about the analysis
}

func New(host, token string) *Client {
	return &Client{Host: strings.TrimRight(host, "/"), Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}, PollEvery: 3 * time.Second}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Host+path+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.Token, "") // token as username works on every SonarQube version
	resp, err := c.HTTP.Do(req)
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

// WaitTask blocks until the background analysis the scanner queued is done,
// so the issues we read are from this pipeline's scan, not the previous one.
func (c *Client) WaitTask(ctx context.Context, id string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		var r struct {
			Task struct {
				Status       string `json:"status"`
				ErrorMessage string `json:"errorMessage"`
			} `json:"task"`
		}
		if err := c.get(ctx, "/api/ce/task", url.Values{"id": {id}}, &r); err != nil {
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
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(c.PollEvery):
		}
	}
}

// Issues returns the project's open issues, sorted BLOCKER first.
func (c *Client) Issues(ctx context.Context, project string) ([]Issue, error) {
	var all []Issue
	for p := 1; ; p++ {
		var r struct {
			Paging struct {
				Total int `json:"total"`
			} `json:"paging"`
			Issues []Issue `json:"issues"`
		}
		// issueStatuses replaces resolved/resolutions, deprecated since 10.4
		q := url.Values{"componentKeys": {project}, "issueStatuses": {"OPEN,CONFIRMED"}, "ps": {"500"}, "p": {strconv.Itoa(p)}}
		if err := c.get(ctx, "/api/issues/search", q, &r); err != nil {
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

func (c *Client) Gate(ctx context.Context, project string) (Gate, error) {
	var r struct {
		ProjectStatus Gate `json:"projectStatus"`
	}
	err := c.get(ctx, "/api/qualitygates/project_status", url.Values{"projectKey": {project}}, &r)
	return r.ProjectStatus, err
}

// Load waits for the scanner's analysis (if taskFile exists) and reads issues and gate.
// project may be empty when taskFile names it.
func (c *Client) Load(ctx context.Context, project, taskFile string, wait time.Duration) (Result, error) {
	task := ReadTaskFile(taskFile)
	if project == "" {
		project = task["projectKey"]
	}
	if project == "" {
		return Result{}, fmt.Errorf("set SONAR_PROJECT_KEY or run after sonar-scanner so %s exists", taskFile)
	}
	if id := task["ceTaskId"]; id != "" {
		if err := c.WaitTask(ctx, id, wait); err != nil {
			return Result{}, err
		}
	}
	issues, err := c.Issues(ctx, project)
	if err != nil {
		return Result{}, err
	}
	gate, err := c.Gate(ctx, project)
	if err != nil {
		return Result{}, err
	}
	return Result{Project: project, Issues: issues, Gate: gate}, nil
}

// ReadTaskFile parses the key=value file sonar-scanner leaves in .scannerwork.
func ReadTaskFile(path string) map[string]string {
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

// FilePath turns "projectKey:src/a.go" into "src/a.go"; "" for project-level issues.
func FilePath(project, component string) string {
	p, ok := strings.CutPrefix(component, project+":")
	if !ok {
		return ""
	}
	return p
}
