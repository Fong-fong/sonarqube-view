package sonar

import (
	"context"
	"net/url"
	"strconv"

	"sonarqube-view/internal/core"
)

type Project struct {
	Key  string
	Name string
}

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
