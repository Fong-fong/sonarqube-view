// Package web is the `sona web` shell: HTTP handlers over the shared store,
// templ views and the embedded static files.
package web

import (
	"cmp"
	"context"
	"crypto/rand"
	"embed"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/core"
	"github.com/Fong-fong/sonarqube-view/internal/sonar"
	"github.com/Fong-fong/sonarqube-view/internal/store"
)

//go:generate go tool templ generate

//go:embed static
var staticFiles embed.FS

type Server struct {
	st         *store.Store
	sonar      *sonar.Client
	listenAddr string
	epoch      string // differs per process, so poll tags from an older run never match

	projectCtx     context.Context
	refreshEvery   time.Duration
	projects       map[string]*projectState
	projectList    []sonar.Project
	defaultProject string
	projectMessage string
	overview       overview
}

// New serves st. listenAddr is the address sona listens on; its host is the
// only non-loopback Host header the server answers.
func New(st *store.Store, client *sonar.Client, listenAddr string) *Server {
	return &Server{st: st, sonar: client, listenAddr: listenAddr, epoch: rand.Text()}
}

type view struct {
	Snap           core.Snapshot
	Filter         core.Filter
	Shown          []core.Issue
	SonarHost      string
	Tag            string // core.PollTag of what this view shows
	Project        string
	HasProject     bool
	MultiProject   bool // link back to the project overview
	ProjectMessage string
}

// Tailwind classes, spelled out in full here so the Tailwind scanner
// (input.css @source) finds the ones the views build from Go values.
const (
	thClass    = "border-b border-slate-300 bg-slate-50 px-2 py-1 text-left"
	tdClass    = "border-b border-slate-200 px-2 py-1 align-top"
	alertClass = "mb-3 rounded border border-red-600 bg-red-50 px-3 py-2"
)

var severityClass = map[core.Severity]string{
	core.Blocker:  "font-semibold text-red-700",
	core.Critical: "font-semibold text-red-700",
	core.Major:    "text-orange-700",
	core.Minor:    "text-yellow-700",
	core.Info:     "text-slate-500",
}

func gateClass(g core.GateStatus) string {
	if g == core.GateOK {
		return "text-green-700"
	}
	return "text-red-700" // ERROR, or NONE when no gate is set
}

func (v view) title() string {
	if p := cmp.Or(v.Project, v.Snap.Result.Project); p != "" {
		return "sona · " + p
	}
	return "sona"
}

func (s *Server) Handler() http.Handler {
	static, _ := fs.Sub(staticFiles, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /issues", s.issues)
	mux.HandleFunc("GET /issues/{key}/detail", s.issueDetail)
	mux.HandleFunc("POST /refresh", s.refresh)
	mux.HandleFunc("POST /reload", s.reloadOverview)
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		refuse(w, r, http.StatusForbidden, "Refused: this request came from another site.")
	}))
	return securityHeaders(s.guardHost(cop.Handler(mux)))
}

// refuse answers with an HTML fragment: htmx 4 swaps 4xx bodies into the page.
func refuse(w http.ResponseWriter, r *http.Request, status int, msg string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	alert(msg).Render(r.Context(), w)
}

func (s *Server) issues(w http.ResponseWriter, r *http.Request) {
	st, project, ok := s.selectProject(w, r)
	if !ok {
		return
	}
	var snap core.Snapshot
	if st != nil {
		snap = st.Get()
		if !snap.Loaded() && snap.Err == nil { // first visit; retries are POST /refresh
			snap = st.Refresh(r.Context())
		}
	}
	s.render(w, r, project, st != nil, snap)
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	st, project, ok := s.selectProject(w, r)
	if !ok {
		return
	}
	if st == nil {
		refuse(w, r, http.StatusNotFound, "No project is available to refresh.")
		return
	}
	s.render(w, r, project, true, st.Refresh(r.Context()))
}

// render answers htmx with the results fragment and everyone else (first
// visit, reload, a pushed URL opened directly) with the whole page.
func (s *Server) render(w http.ResponseWriter, r *http.Request, project string, hasProject bool, snap core.Snapshot) {
	r.ParseForm() // a malformed query just yields no filter
	f := core.ParseFilter(r.Form)
	v := view{Snap: snap, Filter: f, Shown: f.Apply(snap.Result.Project, snap.Result.Issues), SonarHost: s.sonar.Host,
		Tag: core.PollTag(s.epoch+"\x00"+project, snap, f), Project: project, HasProject: hasProject,
		MultiProject: s.projects != nil, ProjectMessage: s.projectMessage}
	w.Header().Add("Vary", "HX-Request-Type, HX-Source, HX-PTag")
	w.Header().Set("HX-PTag", v.Tag)
	// Only #results polls. hx-ptag also stores tags on the form and the Reload
	// button, and those must always get content.
	if r.Header.Get("HX-Source") == "main#results" && r.Header.Get("HX-PTag") == v.Tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c := page(v)
	if r.Header.Get("HX-Request-Type") == "partial" {
		c = partial(v)
	}
	c.Render(r.Context(), w) // an error here means the client has gone
}

// guardHost answers only Host headers sona was started for. A DNS-rebinding
// page (evil.example resolving to 127.0.0.1) is same-origin to the browser;
// its Host header, a domain name, is the one thing that gives it away. So an
// IP address, localhost and the host named in -addr pass; other names don't,
// even when sona listens on every interface.
func (s *Server) guardHost(next http.Handler) http.Handler {
	listenHost, _, _ := net.SplitHostPort(s.listenAddr)
	listenHost = strings.ToLower(listenHost)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.ToLower(strings.Trim(host, "[]"))
		if net.ParseIP(host) == nil && host != "localhost" && (listenHost == "" || host != listenHost) {
			refuse(w, r, http.StatusMisdirectedRequest, "Unknown host "+r.Host+": open sona through localhost, an IP address, or the host given in -addr.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// IsLoopbackAddr reports whether a listen address like "127.0.0.1:8080" only
// accepts connections from this machine. ":8080" and "0.0.0.0:8080" do not.
func IsLoopbackAddr(addr string) bool {
	host, _, _ := net.SplitHostPort(addr)
	ip := net.ParseIP(host)
	return strings.EqualFold(host, "localhost") || ip != nil && ip.IsLoopback()
}

// The page loads its script and style from /static only, so the policy needs
// no inline or eval exceptions.
const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// Serve runs h on ln until ctx ends, then shuts down: no new connections, and
// requests already running get up to 10 seconds to finish. Their contexts come
// from ctx, so one waiting on SonarQube is cancelled instead of holding up exit.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		return err
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
