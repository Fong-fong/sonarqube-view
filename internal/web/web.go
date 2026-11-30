// Package web is the `sona web` shell: HTTP handlers over the shared store,
// templ views and the embedded static files.
package web

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/store"
)

//go:generate go tool templ generate

//go:embed static
var staticFiles embed.FS

type Server struct {
	st                    *store.Store
	sonarHost, listenAddr string
}

// New serves st. listenAddr is the address sona listens on; its host is the
// only non-loopback Host header the server answers.
func New(st *store.Store, sonarHost, listenAddr string) *Server {
	return &Server{st: st, sonarHost: sonarHost, listenAddr: listenAddr}
}

type view struct {
	Snap      core.Snapshot
	Filter    core.Filter
	Shown     []core.Issue
	SonarHost string
}

func (v view) title() string {
	if p := v.Snap.Result.Project; p != "" {
		return "sona · " + p
	}
	return "sona"
}

func (v view) dashboardURL() string {
	return v.SonarHost + "/dashboard?" + url.Values{"id": {v.Snap.Result.Project}}.Encode()
}

func (s *Server) Handler() http.Handler {
	static, _ := fs.Sub(staticFiles, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	mux.HandleFunc("GET /{$}", s.issues)
	mux.HandleFunc("GET /issues", s.issues)
	mux.HandleFunc("POST /refresh", s.refresh)
	return s.guardHost(securityHeaders(http.NewCrossOriginProtection().Handler(mux)))
}

func (s *Server) issues(w http.ResponseWriter, r *http.Request) {
	snap := s.st.Get()
	if !snap.Loaded() { // first visit, or the last attempt failed: try now
		snap = s.st.Refresh(r.Context())
	}
	s.render(w, r, snap)
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, s.st.Refresh(r.Context()))
}

// render answers htmx with the results fragment and everyone else (first
// visit, reload, a pushed URL opened directly) with the whole page.
func (s *Server) render(w http.ResponseWriter, r *http.Request, snap core.Snapshot) {
	r.ParseForm() // a malformed query just yields no filter
	f := core.ParseFilter(r.Form)
	v := view{Snap: snap, Filter: f, Shown: f.Apply(snap.Result.Project, snap.Result.Issues), SonarHost: s.sonarHost}
	w.Header().Add("Vary", "HX-Request-Type")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c := page(v)
	if r.Header.Get("HX-Request-Type") == "partial" {
		c = results(v)
	}
	c.Render(r.Context(), w) // an error here means the client has gone
}

// guardHost answers only Host headers sona was started for. A DNS-rebinding
// page (evil.example resolving to 127.0.0.1) is same-origin to the browser;
// its Host header is the one thing that gives it away.
func (s *Server) guardHost(next http.Handler) http.Handler {
	allowed := map[string]bool{"localhost": true, "127.0.0.1": true, "::1": true}
	listenHost, _, _ := net.SplitHostPort(s.listenAddr)
	anyHost := listenHost == "" || net.ParseIP(listenHost).IsUnspecified() // -addr :8080 or 0.0.0.0: the user opted into every name
	allowed[strings.ToLower(listenHost)] = true
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if !anyHost && !allowed[strings.ToLower(strings.Trim(host, "[]"))] {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		next.ServeHTTP(w, r)
	})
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
// requests already running get up to 10 seconds to finish.
func Serve(ctx context.Context, ln net.Listener, h http.Handler) error {
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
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
