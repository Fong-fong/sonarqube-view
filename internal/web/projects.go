package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/core"
	"github.com/Fong-fong/sonarqube-view/internal/sonar"
	"github.com/Fong-fong/sonarqube-view/internal/store"
)

type projectState struct {
	store *store.Store
	start sync.Once
}

// NewDashboard discovers projects once per server start. Each visited project
// has a separate store and starts refreshing only after it is first selected.
func NewDashboard(ctx context.Context, client *sonar.Client, addr, defaultProject, taskFile string, include *regexp.Regexp, wait, every time.Duration) *Server {
	discoveryCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	list, err := client.Projects(discoveryCtx)
	cancel()

	s := New(nil, client, addr)
	s.projectCtx, s.refreshEvery = ctx, every
	if defaultProject == "" {
		defaultProject = sonar.ReadTaskFile(taskFile).ProjectKey
	}
	s.projects = make(map[string]*projectState)
	if err != nil {
		list = []sonar.Project{{Key: defaultProject}}
	}
	s.projectList = core.SelectProjects(list, include)
	for _, project := range s.projectList {
		key := project.Key
		s.projects[key] = &projectState{store: store.New(func(ctx context.Context) (core.Result, error) {
			task := sonar.ReadTaskFile(taskFile)
			if task.CETaskID != "" && (task.ProjectKey == key || task.ProjectKey == "" && key == defaultProject) {
				if err := client.WaitTask(ctx, task.CETaskID, wait); err != nil {
					return core.Result{}, err
				}
			}
			return client.LoadProject(ctx, key)
		}, wait+time.Minute)}
	}
	if s.projects[defaultProject] != nil {
		s.defaultProject = defaultProject
	}
	if s.defaultProject == "" && len(s.projectList) > 0 {
		s.defaultProject = s.projectList[0].Key
	}
	if err != nil {
		s.projectMessage = "Could not load the project list from SonarQube. Check the connection and token, then restart sona web."
	} else if len(s.projectList) == 0 {
		if len(list) > 0 && include.String() != "" {
			s.projectMessage = "No project keys match SONAR_PROJECT_INCLUDE."
		} else {
			s.projectMessage = "No projects found. The token must have Browse permission on a project."
		}
	}
	return s
}

// selectProject resolves a key from the immutable startup list before any
// request can use the SonarQube token.
func (s *Server) selectProject(w http.ResponseWriter, r *http.Request) (*store.Store, string, bool) {
	key := r.FormValue("project")
	if key == "" {
		key = s.defaultProject
	}
	if key == "" {
		return s.st, key, true
	}
	project := s.projects[key]
	if project == nil {
		refuse(w, r, http.StatusNotFound, "This project is not in the dashboard.")
		return nil, key, false
	}
	project.start.Do(func() {
		if s.refreshEvery > 0 {
			go project.store.RefreshEvery(s.projectCtx, s.refreshEvery)
		}
	})
	return project.store, key, true
}

// card is one project on the overview page.
type card struct {
	Project sonar.Project
	Summary core.Summary
	Err     error
}

func (c card) passed() bool { return c.Err == nil && c.Summary.Gate.Status == core.GateOK }

// overview caches the project cards. mu is held through a whole round, so
// concurrent page loads and polls share one round of SonarQube reads.
type overview struct {
	mu    sync.Mutex
	at    time.Time
	cards []card
}

// overviewCards returns the cached cards, re-reading SonarQube when forced or
// when the cache is older than -every (0 = only when forced).
func (s *Server) overviewCards(ctx context.Context, force bool) ([]card, time.Time) {
	o := &s.overview
	o.mu.Lock()
	defer o.mu.Unlock()
	if !force && !o.at.IsZero() && (s.refreshEvery <= 0 || time.Since(o.at) < s.refreshEvery) {
		return o.cards, o.at
	}
	ctx = context.WithoutCancel(ctx) // one leaving visitor must not fill the shared cache with errors
	cards := make([]card, len(s.projectList))
	sem := make(chan struct{}, 4) // a few projects at a time, to go easy on SonarQube
	var wg sync.WaitGroup
	for i, p := range s.projectList {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second) // the lock holds every page load until the slowest project answers
			defer cancel()
			sum, err := s.sonar.Summary(ctx, p.Key)
			cards[i] = card{p, sum, err}
		})
	}
	wg.Wait()
	o.cards, o.at = cards, time.Now()
	return cards, o.at
}

type overviewView struct {
	Cards          []card // after the hide filter
	Total, Failing int
	At             time.Time
	HidePassed     bool
	ProjectMessage string
}

// home is the overview of every project, or the issues page when a project is
// named or sona serves a single project.
func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if s.projects == nil || r.FormValue("project") != "" {
		s.issues(w, r)
		return
	}
	cards, at := s.overviewCards(r.Context(), false)
	v := overviewView{Total: len(cards), At: at, HidePassed: r.FormValue("hide") == "passed", ProjectMessage: s.projectMessage}
	for _, c := range cards {
		if c.Err == nil && c.Summary.Gate.Status.Failed() {
			v.Failing++
		}
		if !v.HidePassed || !c.passed() {
			v.Cards = append(v.Cards, c)
		}
	}
	w.Header().Add("Vary", "HX-Request-Type")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c := overviewPage(v)
	if r.Header.Get("HX-Request-Type") == "partial" {
		c = overviewCardList(v)
	}
	c.Render(r.Context(), w)
}

// reloadOverview re-reads every card, then sends the browser back to the overview.
func (s *Server) reloadOverview(w http.ResponseWriter, r *http.Request) {
	if s.projects != nil {
		s.overviewCards(r.Context(), true)
	}
	http.Redirect(w, r, overviewURL(r.FormValue("hide") == "passed"), http.StatusSeeOther)
}

func projectURL(key string) string { return "/issues?" + url.Values{"project": {key}}.Encode() }

func overviewURL(hidePassed bool) string {
	if hidePassed {
		return "/?hide=passed"
	}
	return "/"
}

func reloadURL(hidePassed bool) string {
	if hidePassed {
		return "/reload?hide=passed"
	}
	return "/reload"
}

// Tailwind classes spelled out in full so the scanner (input.css @source) finds them.
func cardBorder(c card) string {
	switch {
	case c.Err != nil || c.Summary.Gate.Status.Failed():
		return "border-red-300"
	case c.passed():
		return "border-green-300"
	default:
		return "border-slate-200"
	}
}

func mark(c card) string {
	switch {
	case c.Err != nil:
		return "!"
	case c.passed():
		return "✓"
	case c.Summary.Gate.Status.Failed():
		return "✗"
	default:
		return "·"
	}
}

func markClass(c card) string {
	if c.passed() {
		return "mr-1 text-green-700"
	}
	return "mr-1 text-red-700"
}

// severityLabel is "Critical" for CRITICAL.
func severityLabel(s core.Severity) string {
	return string(s[:1]) + strings.ToLower(string(s[1:]))
}
