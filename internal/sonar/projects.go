package sonar

import (
	"context"
	"net/url"
	"strconv"

	"sonarqube-view/internal/core"
)

type Project = core.Project

// Projects lists projects visible to the token through the component index.
func (c *Client) Projects(ctx context.Context) ([]Project, error) {
	var projects []Project
	for page := 1; ; page++ {
		var result struct {
			Paging     struct{ Total int }
			Components []Project
		}
		query := url.Values{"qualifiers": {"TRK"}, "ps": {"500"}, "p": {strconv.Itoa(page)}}
		if err := c.get(ctx, "/api/components/search", query, &result); err != nil {
			return nil, err
		}
		projects = append(projects, result.Components...)
		if !core.MorePages(len(projects), len(result.Components), result.Paging.Total) {
			return projects, nil
		}
	}
}

// Summary reads a project's gate and open-issue counts with facets, without
// paging through the issues themselves.
func (c *Client) Summary(ctx context.Context, project string) (core.Summary, error) {
	var r struct {
		Total  int
		Facets []struct {
			Property string
			Values   []struct {
				Val   string
				Count int
			}
		}
	}
	q := url.Values{"componentKeys": {project}, "issueStatuses": {"OPEN,CONFIRMED"}, "ps": {"1"}, "facets": {"severities,types"}}
	if err := c.get(ctx, "/api/issues/search", q, &r); err != nil {
		return core.Summary{}, err
	}
	s := core.Summary{Total: r.Total, Severities: map[core.Severity]int{}, Types: map[string]int{}}
	for _, f := range r.Facets {
		for _, v := range f.Values {
			switch f.Property {
			case "severities":
				s.Severities[core.Severity(v.Val)] = v.Count
			case "types":
				s.Types[v.Val] = v.Count
			}
		}
	}
	var err error
	s.Gate, err = c.Gate(ctx, project)
	return s, err
}
