package web

import (
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/microcosm-cc/bluemonday"

	"github.com/Fong-fong/sonarqube-view/internal/core"
)

// No attributes: upstream markup cannot install htmx or Alpine handlers.
var ruleMarkup = bluemonday.NewPolicy().AllowElements(
	"p", "br", "div", "span", "h2", "h3", "h4", "h5", "h6", "strong", "b", "em", "i", "big",
	"ul", "ol", "li", "pre", "code", "blockquote", "table", "thead", "tbody", "tr", "th", "td",
)

type detailView struct {
	Issue       core.Issue
	Project     string
	SonarHost   string
	RuleName    string
	Description string
	FirstLine   int
	Source      []string
}

func detailURL(key, project string) string {
	path := "/issues/" + url.PathEscape(key) + "/detail"
	if project != "" {
		path += "?" + url.Values{"project": {project}}.Encode()
	}
	return path
}

func (s *Server) issueDetail(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	st, _, ok := s.selectProject(w, r)
	if !ok {
		return
	}
	if st == nil {
		refuse(w, r, http.StatusNotFound, "No project is available.")
		return
	}
	result := st.Get().Result
	index := slices.IndexFunc(result.Issues, func(issue core.Issue) bool { return issue.Key == r.PathValue("key") })
	if index < 0 {
		refuse(w, r, http.StatusNotFound, "This issue is no longer in the dashboard.")
		return
	}
	issue := result.Issues[index]
	v := detailView{Issue: issue, Project: result.Project, SonarHost: s.sonar.Host}
	if rule, err := s.sonar.Rule(r.Context(), issue.Rule); err == nil {
		v.RuleName = rule.Name
		var description strings.Builder
		for _, section := range rule.DescriptionSections {
			description.WriteString(ruleMarkup.Sanitize(section.Content))
		}
		v.Description = description.String()
		if v.Description == "" {
			v.Description = ruleMarkup.Sanitize(rule.HTMLDesc)
		}
	}
	if issue.Line > 0 && core.FilePath(result.Project, issue.Component) != "" {
		v.FirstLine = max(1, issue.Line-5)
		last := issue.Line + min(5, math.MaxInt-issue.Line)
		if lines, err := s.sonar.SourceLines(r.Context(), issue.Component, v.FirstLine, last); err == nil && len(lines) > issue.Line-v.FirstLine {
			v.Source = lines
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	issueDetail(v).Render(r.Context(), w)
}
