package web

import (
	"cmp"
	"context"
	"net/http"
	"regexp"
	"slices"
	"sync"
	"time"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/sonar"
	"sonarqube-view/internal/store"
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
	add := func(project sonar.Project) {
		key := project.Key
		if key == "" || !include.MatchString(key) || s.projects[key] != nil {
			return
		}
		if project.Name == "" {
			project.Name = key
		}
		s.projectList = append(s.projectList, project)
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
	for _, project := range list {
		add(project)
	}
	if err != nil {
		add(sonar.Project{Key: defaultProject})
	}
	slices.SortFunc(s.projectList, func(a, b sonar.Project) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Key, b.Key))
	})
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
