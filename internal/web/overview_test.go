package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/sonar"
)

// newOverview serves a dashboard over a fake SonarQube with a failing alpha
// and a passing beta; summaries counts the facet reads.
func newOverview(t *testing.T) (*fixture, *atomic.Int32) {
	t.Helper()
	var summaries atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/api/server/version":
			fmt.Fprint(w, "10.6.0.92116")
		case "/api/components/search":
			fmt.Fprint(w, `{"paging":{"total":2},"components":[{"key":"beta","name":"Beta"},{"key":"alpha","name":"Alpha"}]}`)
		case "/api/issues/search":
			switch {
			case q.Get("facets") == "":
				fmt.Fprint(w, `{"paging":{"total":0},"issues":[]}`)
			case q.Get("componentKeys") == "alpha":
				summaries.Add(1)
				fmt.Fprint(w, `{"total":3,"facets":[{"property":"severities","values":[{"val":"CRITICAL","count":3}]},{"property":"types","values":[{"val":"BUG","count":3}]}]}`)
			default:
				summaries.Add(1)
				fmt.Fprint(w, `{"total":0,"facets":[]}`)
			}
		case "/api/qualitygates/project_status":
			if q.Get("projectKey") == "alpha" {
				fmt.Fprint(w, `{"projectStatus":{"status":"ERROR","conditions":[{"status":"ERROR","metricKey":"new_coverage","comparator":"LT","errorThreshold":"80","actualValue":"40"}]}}`)
				return
			}
			fmt.Fprint(w, `{"projectStatus":{"status":"OK"}}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	s := NewDashboard(t.Context(), sonar.New(srv.URL, "tok"), "127.0.0.1:8080", "", "missing", regexp.MustCompile(""), time.Second, time.Hour)
	return &fixture{h: s.Handler()}, &summaries
}

func TestOverviewShowsProjectCards(t *testing.T) {
	f, _ := newOverview(t)
	rec := f.do(t, "GET", "/", nil)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body, "<!doctype html>", "2 projects", "1 failing",
		`href="/issues?project=alpha"`, ">Alpha</a>", "ERROR", "new_coverage 40 &lt; 80", "Bug", "Critical",
		`href="/issues?project=beta"`, ">Beta</a>", "OK", "updated", `href="/?hide=passed"`, `action="/reload"`)
	if strings.Index(body, ">Alpha</a>") > strings.Index(body, ">Beta</a>") {
		t.Error("cards should be sorted by name")
	}
	if strings.Contains(body, `id="project"`) {
		t.Error("the overview replaces the project dropdown")
	}
}

func TestOverviewHidesPassedProjects(t *testing.T) {
	f, _ := newOverview(t)
	body := f.do(t, "GET", "/?hide=passed", nil).Body.String()
	mustContain(t, body, ">Alpha</a>", `href="/"`)
	if strings.Contains(body, ">Beta</a>") {
		t.Error("hide=passed still shows the passing project")
	}
}

func TestOverviewPollIsAFragmentFromCache(t *testing.T) {
	f, summaries := newOverview(t)
	f.do(t, "GET", "/", nil)
	rec := f.do(t, "GET", "/", map[string]string{"HX-Request": "true", "HX-Request-Type": "partial"})
	body := rec.Body.String()
	if rec.Code != 200 || strings.Contains(body, "<html") || !strings.Contains(body, ">Alpha</a>") {
		t.Fatalf("status %d, want a cards fragment:\n%s", rec.Code, body)
	}
	if n := summaries.Load(); n != 2 {
		t.Fatalf("summary reads = %d, want 2 (the poll must use the cache)", n)
	}
}

func TestOverviewReloadRereadsSonarQube(t *testing.T) {
	f, summaries := newOverview(t)
	f.do(t, "GET", "/", nil)
	rec := f.do(t, "POST", "/reload?hide=passed", map[string]string{"Sec-Fetch-Site": "same-origin"})
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/?hide=passed" {
		t.Fatalf("status %d location %q", rec.Code, rec.Header().Get("Location"))
	}
	if n := summaries.Load(); n != 4 {
		t.Fatalf("summary reads = %d, want 4", n)
	}
	if rec := f.do(t, "POST", "/reload", map[string]string{"Sec-Fetch-Site": "cross-site"}); rec.Code != http.StatusForbidden {
		t.Fatalf("cross-site reload status %d", rec.Code)
	}
}

func TestProjectPageLinksBackToOverview(t *testing.T) {
	f, _ := newOverview(t)
	body := f.do(t, "GET", "/issues?project=alpha", nil).Body.String()
	mustContain(t, body, `href="/"`, "All projects", "Quality gate")
	if strings.Contains(body, `id="project"`) {
		t.Error("project page should link back instead of showing the dropdown")
	}
}
