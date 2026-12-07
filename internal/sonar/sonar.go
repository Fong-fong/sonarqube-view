// Package sonar is the HTTP shell around SonarQube's Web API. It only moves
// bytes; every decision (paging, task status, project key) lives in core.
package sonar

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

type Client struct {
	Host, Token string
	HTTP        *http.Client
	PollEvery   time.Duration // how often WaitTask asks about the analysis

	versionMu sync.Mutex
	version   *core.Version // nil until read
}

func New(host, token string) *Client {
	return &Client{Host: strings.TrimRight(host, "/"), Token: token, HTTP: &http.Client{Timeout: 30 * time.Second}, PollEvery: 3 * time.Second}
}

func (c *Client) get(ctx context.Context, path string, q url.Values, out any) error {
	resp, err := c.getResponse(ctx, path, q)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *Client) getResponse(ctx context.Context, path string, q url.Values) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", c.Host+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.Token, "") // token as username works on every SonarQube version
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("GET %s: %s: %s", path, resp.Status, b)
	}
	return resp, nil
}

// Version reads the server's version once and remembers it. A server that
// will not say gives the zero Version, which sona treats as current.
func (c *Client) Version(ctx context.Context) core.Version {
	c.versionMu.Lock()
	defer c.versionMu.Unlock()
	if c.version != nil {
		return *c.version
	}
	var v core.Version
	resp, err := c.getResponse(ctx, "/api/server/version", url.Values{})
	if err == nil {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
		resp.Body.Close()
		v = core.ParseVersion(string(b))
	}
	if ctx.Err() == nil { // a cancelled read says nothing about the server: ask again next time
		c.version = &v
	}
	return v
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
		if done, err := core.TaskOutcome(id, r.Task.Status, r.Task.ErrorMessage); done {
			return err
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
func (c *Client) Issues(ctx context.Context, project string) ([]core.Issue, error) {
	var all []core.Issue
	param, value := core.OpenIssueFilter(c.Version(ctx))
	for p := 1; ; p++ {
		var r struct {
			Paging struct {
				Total int `json:"total"`
			} `json:"paging"`
			Issues []core.Issue `json:"issues"`
		}
		q := url.Values{"componentKeys": {project}, param: {value}, "ps": {"500"}, "p": {strconv.Itoa(p)}}
		if err := c.get(ctx, "/api/issues/search", q, &r); err != nil {
			return nil, err
		}
		all = append(all, r.Issues...)
		if !core.MorePages(len(all), len(r.Issues), r.Paging.Total) {
			core.FillFromImpacts(all)
			return core.SortBySeverity(all), nil
		}
	}
}

func (c *Client) Gate(ctx context.Context, project string) (core.Gate, error) {
	var r struct {
		ProjectStatus core.Gate `json:"projectStatus"`
	}
	err := c.get(ctx, "/api/qualitygates/project_status", url.Values{"projectKey": {project}}, &r)
	return r.ProjectStatus, err
}

// Load waits for the scanner's analysis (if taskFile exists) and reads issues and gate.
// project may be empty when taskFile names it.
func (c *Client) Load(ctx context.Context, project, taskFile string, wait time.Duration) (core.Result, error) {
	project, taskID, err := core.ResolveTask(project, ReadTaskFile(taskFile), taskFile)
	if err != nil {
		return core.Result{}, err
	}
	if taskID != "" {
		if err := c.WaitTask(ctx, taskID, wait); err != nil {
			return core.Result{}, err
		}
	}
	return c.LoadProject(ctx, project)
}

// ReadTaskFile reads the scanner's task metadata if the file exists.
func ReadTaskFile(path string) core.Task {
	content, _ := os.ReadFile(path) // a missing file just means "no scan to wait for"
	return core.ParseTaskFile(string(content))
}

// LoadProject reads a project's issues and gate without waiting on a scan.
func (c *Client) LoadProject(ctx context.Context, project string) (core.Result, error) {
	issues, err := c.Issues(ctx, project)
	if err != nil {
		return core.Result{}, err
	}
	gate, err := c.Gate(ctx, project)
	if err != nil {
		return core.Result{}, err
	}
	return core.Result{Project: project, Issues: issues, Gate: gate}, nil
}
