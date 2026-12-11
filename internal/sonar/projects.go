package sonar

import (
	"context"
	"net/url"
	"strconv"

	"github.com/Fong-fong/sonarqube-view/internal/core"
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
	v := c.Version(ctx)
	param, value := core.OpenIssueFilter(v)
	q := url.Values{"componentKeys": {project}, param: {value}, "ps": {"1"}, "facets": {core.SummaryFacets(v)}}
	if err := c.get(ctx, "/api/issues/search", q, &r); err != nil {
		return core.Summary{}, err
	}
	s := core.Summary{Total: r.Total, Severities: map[core.Severity]int{}, Types: map[string]int{}}
	impactSev, impactQual := map[string]int{}, map[string]int{}
	for _, f := range r.Facets {
		for _, fv := range f.Values {
			switch f.Property {
			case "severities":
				s.Severities[core.Severity(fv.Val)] = fv.Count
			case "types":
				s.Types[fv.Val] = fv.Count
			case "impactSeverities":
				impactSev[fv.Val] = fv.Count
			case "impactSoftwareQualities":
				impactQual[fv.Val] = fv.Count
			}
		}
	}
	core.AddImpactCounts(&s, impactSev, impactQual)
	var err error
	s.Gate, err = c.Gate(ctx, project)
	return s, err
}
