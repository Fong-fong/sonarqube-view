package web

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Fong-fong/sonarqube-view/internal/core"
	"github.com/Fong-fong/sonarqube-view/internal/sonar"
	"github.com/Fong-fong/sonarqube-view/internal/store"
)

var twoIssues = core.Result{Project: "proj", Gate: core.Gate{Status: "ERROR"}, Issues: []core.Issue{
	{Key: "K1", Rule: "go:S2068", Severity: "BLOCKER", Type: "VULNERABILITY", Component: "proj:config/db.go", Line: 7, Message: "Hard-coded <password>"},
	{Key: "K2", Rule: "go:S117", Severity: "MINOR", Type: "CODE_SMELL", Component: "proj:internal/api.go", Line: 3, Message: "Rename variable"},
}}

type fixture struct {
	h       http.Handler
	fetches atomic.Int32
}

func newFixture(t *testing.T, r core.Result, err error) *fixture {
	t.Helper()
	f := &fixture{}
	st := store.New(func(context.Context) (core.Result, error) {
		f.fetches.Add(1)
		return r, err
	}, time.Second)
	f.h = New(st, sonar.New("http://sq", ""), "127.0.0.1:8080").Handler()
	return f
}

func (f *fixture) do(t *testing.T, method, target string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	req.Host = "127.0.0.1:8080"
	for k, v := range header {
		if k == "Host" {
			req.Host = v
			continue
		}
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec
}

func mustContain(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(body, w) {
			t.Errorf("body missing %q", w)
		}
	}
}

func TestFullPage(t *testing.T) {
	rec := newFixture(t, twoIssues, nil).do(t, "GET", "/", nil)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	body := rec.Body.String()
	mustContain(t, body, "<!doctype html>", `src="/static/htmx.min.js"`, `href="/static/app.css"`,
		"Hard-coded &lt;password&gt;", "Rename variable", "config/db.go:7",
		"http://sq/project/issues?id=proj&amp;open=K1", `id="filters"`, `hx-get="/issues"`)
	if strings.Contains(body, "<password>") {
		t.Error("issue message must be HTML-escaped")
	}
	csp := rec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'self'") || strings.Contains(csp, "unsafe") {
		t.Errorf("CSP = %q", csp)
	}
}

func TestIssueDetail(t *testing.T) {
	calls := make(chan string, 10)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path + " " + r.URL.Query().Get("key")
		if token, _, _ := r.BasicAuth(); token != "test-token" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/api/rules/show":
			if r.URL.Query().Get("key") == "go:legacy" {
				io.WriteString(w, `{"rule":{"name":"Legacy rule","htmlDesc":"<p>Project description</p>"}}`)
				return
			}
			io.WriteString(w, `{"rule":{"name":"Rule title","descriptionSections":[{"content":"<p x-init=\"bad\">Use <code>safe</code> values.</p>"}]}}`)
		case "/api/sources/raw":
			if r.URL.Query().Get("key") == "proj:internal/api.go" {
				http.Error(w, "private upstream response", http.StatusForbidden)
				return
			}
			for n := 1; n <= 14; n++ {
				io.WriteString(w, "sample line "+strconv.Itoa(n)+" <tag>\r\n")
			}
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(upstream.Close)
	result := twoIssues
	result.Issues = append(result.Issues, core.Issue{Key: "K3", Rule: "go:legacy", Component: "proj"})
	st := store.New(func(context.Context) (core.Result, error) { return result, nil }, time.Second)
	f := &fixture{h: New(st, sonar.New(upstream.URL, "test-token"), "127.0.0.1:8080").Handler()}
	f.do(t, "GET", "/", nil)
	if rec := f.do(t, "GET", "/issues/unknown/detail", nil); rec.Code != http.StatusNotFound || len(calls) != 0 {
		t.Fatalf("unknown key: status %d and %d upstream calls", rec.Code, len(calls))
	}
	rec := f.do(t, "GET", "/issues/K1/detail", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("detail status %d, headers %v", rec.Code, rec.Header())
	}
	body := rec.Body.String()
	mustContain(t, body, "Rule title", "Use <code>safe</code> values.", "config/db.go:7", "sample line 2 &lt;tag&gt;", "sample line 12 &lt;tag&gt;")
	for _, forbidden := range []string{"x-init", "<tag>", "sample line 1 &", "sample line 13 &", "test-token"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("detail contains %q", forbidden)
		}
	}
	if len(calls) != 2 {
		t.Fatalf("want two upstream calls, got %d", len(calls))
	}
	got := map[string]bool{<-calls: true, <-calls: true}
	if !got["/api/rules/show go:S2068"] || !got["/api/sources/raw proj:config/db.go"] {
		t.Errorf("upstream calls: %v", got)
	}
	partial := f.do(t, "GET", "/issues/K2/detail", nil)
	if partial.Code != http.StatusOK || strings.Contains(partial.Body.String(), "private upstream response") {
		t.Fatalf("partial detail: %d %s", partial.Code, partial.Body.String())
	}
	mustContain(t, partial.Body.String(), "Rule title", "Source code unavailable")
	<-calls
	<-calls
	project := f.do(t, "GET", "/issues/K3/detail", nil)
	if project.Code != http.StatusOK || len(calls) != 1 || <-calls != "/api/rules/show go:legacy" {
		t.Fatalf("project-level issue should only look up its rule: status %d", project.Code)
	}
	mustContain(t, project.Body.String(), "Project description", "This issue has no source line.")
}

// htmx asks for a partial and gets only the results fragment; the same URL
// opened directly (a pushed URL, a reload, no JS) gets the whole page.
func TestIssuesPartialAndFull(t *testing.T) {
	f := newFixture(t, twoIssues, nil)

	part := f.do(t, "GET", "/issues?severity=BLOCKER", map[string]string{"HX-Request": "true", "HX-Request-Type": "partial"})
	body := part.Body.String()
	if part.Code != 200 || strings.Contains(body, "<html") {
		t.Fatalf("status %d, want a fragment:\n%s", part.Code, body)
	}
	mustContain(t, body, "Hard-coded", "1 of 2 open issues")
	if strings.Contains(body, "Rename variable") {
		t.Error("MINOR issue should be filtered out")
	}
	if !strings.Contains(part.Header().Get("Vary"), "HX-Request-Type") {
		t.Error("partial and full responses share a URL, so Vary must name HX-Request-Type")
	}

	full := f.do(t, "GET", "/issues?severity=BLOCKER&q=password", nil)
	mustContain(t, full.Body.String(), "<!doctype html>", `<option value="BLOCKER" selected`, `value="password"`, "1 of 2 open issues")
}

func TestRefresh(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	f.do(t, "GET", "/", nil) // first load

	rec := f.do(t, "POST", "/refresh?severity=MINOR", map[string]string{"Sec-Fetch-Site": "same-origin", "HX-Request-Type": "partial"})
	if rec.Code != 200 || f.fetches.Load() != 2 {
		t.Fatalf("status %d, fetches %d", rec.Code, f.fetches.Load())
	}
	mustContain(t, rec.Body.String(), "Rename variable", "1 of 2 open issues")
}

// Another site must not be able to make the browser trigger refreshes.
func TestRefreshRejectsCrossSite(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	rec := f.do(t, "POST", "/refresh", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rec.Code != http.StatusForbidden || f.fetches.Load() != 0 {
		t.Fatalf("status %d, fetches %d", rec.Code, f.fetches.Load())
	}
}

// DNS rebinding: a page on evil.example resolving to 127.0.0.1 is same-origin
// to the browser, so only the Host header gives it away. Reading issues needs
// a host sona was started for.
func TestUnknownHostRejected(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	for _, host := range []string{"evil.example:8080", "evil.example"} {
		if rec := f.do(t, "GET", "/", map[string]string{"Host": host}); rec.Code != http.StatusMisdirectedRequest {
			t.Errorf("%s: status %d", host, rec.Code)
		}
	}
	for _, host := range []string{"localhost:8080", "127.0.0.1:8080", "[::1]:8080"} {
		if rec := f.do(t, "GET", "/", map[string]string{"Host": host}); rec.Code != 200 {
			t.Errorf("%s: status %d", host, rec.Code)
		}
	}
	if f.fetches.Load() != 1 {
		t.Errorf("rejected requests must not reach SonarQube; fetches=%d", f.fetches.Load())
	}
}

func TestStaticAssetsAreEmbedded(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	js := f.do(t, "GET", "/static/htmx.min.js", nil)
	if js.Code != 200 || !strings.HasPrefix(js.Body.String(), "var htmx=") || !strings.Contains(js.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("htmx: status %d type %q", js.Code, js.Header().Get("Content-Type"))
	}
	if css := f.do(t, "GET", "/static/app.css", nil); css.Code != 200 || !strings.Contains(css.Header().Get("Content-Type"), "css") {
		t.Fatalf("css: status %d", css.Code)
	}
	if rec := f.do(t, "GET", "/static/../web_test.go", nil); rec.Code == 200 {
		t.Error("static handler must only serve the embedded files")
	}
}

// SonarQube down on the first load: the page still renders and says why.
func TestFirstLoadFailureShowsError(t *testing.T) {
	rec := newFixture(t, core.Result{}, errors.New("connection refused")).do(t, "GET", "/", nil)
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	mustContain(t, rec.Body.String(), `role="alert"`, "connection refused")
}

// Ctrl+C: Serve stops taking new connections but lets a running request finish.
func TestServeShutsDownGracefully(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started, release := make(chan struct{}), make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		io.WriteString(w, "finished")
	})

	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, ln, h) }()

	got := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			got <- "error: " + err.Error()
			return
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		got <- string(b)
	}()
	<-started
	cancel()

	select {
	case err := <-served:
		t.Fatalf("Serve returned (%v) while a request was still running", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	if body := <-got; body != "finished" {
		t.Fatalf("in-flight request got %q", body)
	}
	if err := <-served; err != nil {
		t.Fatalf("Serve: %v", err)
	}
}

// A page waiting on SonarQube (minutes, during an analysis) must not hold
// Ctrl+C hostage: shutdown cancels request contexts, and Serve returns nil.
func TestServeCancelsWaitingRequests(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done() // like store.Refresh(r.Context()) waiting on a long fetch
	})
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- Serve(ctx, ln, h) }()
	go http.Get("http://" + ln.Addr().String() + "/")
	<-started
	cancel()
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("Serve: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Serve waited for a request that only ends when cancelled")
	}
}

// htmx 4 swaps 4xx responses into the page, so refusals are small HTML
// fragments, not plain text.
func TestRefusalsAreFragments(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	for name, rec := range map[string]*httptest.ResponseRecorder{
		"cross-site POST": f.do(t, "POST", "/refresh", map[string]string{"Sec-Fetch-Site": "cross-site"}),
		"unknown Host":    f.do(t, "GET", "/", map[string]string{"Host": "evil.example"}),
	} {
		body := rec.Body.String()
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || !strings.Contains(body, `role="alert"`) || strings.Contains(body, "<html") {
			t.Errorf("%s: status %d type %q body %q", name, rec.Code, rec.Header().Get("Content-Type"), body)
		}
	}
}

// Binding every interface (-addr :8080) must keep the rebinding guard: LAN
// users come in by IP address, an attacker's page only by its domain name.
func TestHostGuardOnAllInterfaces(t *testing.T) {
	cases := []struct {
		listen, host string
		want         int
	}{
		{":8080", "evil.example:8080", http.StatusMisdirectedRequest},
		{"0.0.0.0:8080", "evil.example", http.StatusMisdirectedRequest},
		{":8080", "192.168.1.5:8080", 200},
		{":8080", "[fe80::1]:8080", 200},
		{":8080", "localhost:8080", 200},
		{"MyHost:8080", "myhost:8080", 200}, // the name the user chose in -addr
		{"myhost:8080", "otherhost:8080", http.StatusMisdirectedRequest},
	}
	for _, c := range cases {
		st := store.New(func(context.Context) (core.Result, error) { return twoIssues, nil }, time.Second)
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = c.host
		rec := httptest.NewRecorder()
		New(st, sonar.New("http://sq", ""), c.listen).Handler().ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("listen %s, Host %s: status %d want %d", c.listen, c.host, rec.Code, c.want)
		}
	}
}

func TestIsLoopbackAddr(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:8080": true, "localhost:8080": true, "[::1]:8080": true, "LOCALHOST:1": true,
		":8080": false, "0.0.0.0:8080": false, "[::]:8080": false, "192.168.1.5:8080": false, "myhost:8080": false,
	} {
		if got := IsLoopbackAddr(addr); got != want {
			t.Errorf("%s: got %v", addr, got)
		}
	}
}

// GET is safe: after a failed load, page views (or an <img src> on some other
// site) must not keep hitting SonarQube. Retrying is the Reload button's POST.
func TestGetDoesNotRetryAfterFailure(t *testing.T) {
	f := newFixture(t, core.Result{}, errors.New("connection refused"))
	f.do(t, "GET", "/", nil)
	f.do(t, "GET", "/", nil)
	f.do(t, "GET", "/issues?severity=MAJOR", nil)
	if n := f.fetches.Load(); n != 1 {
		t.Fatalf("GETs fetched %d times, want only the first visit", n)
	}
	f.do(t, "POST", "/refresh", map[string]string{"Sec-Fetch-Site": "same-origin"})
	if n := f.fetches.Load(); n != 2 {
		t.Fatalf("Reload should fetch again; fetches=%d", n)
	}
}

// The summary (gate, counts) lives outside #results and is updated
// out of band, so the table swap and the counters stay in step.
func TestPartialCarriesOOBSummary(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	full := f.do(t, "GET", "/", nil).Body.String()
	mustContain(t, full, `id="summary"`, `src="/static/hx-ptag.min.js"`, `hx-trigger="every 30s"`, `hx-ptag="`)
	if strings.Contains(full, "hx-swap-oob") {
		t.Error("the full page renders the summary in place, not out of band")
	}
	part := f.do(t, "GET", "/issues?severity=BLOCKER", map[string]string{"HX-Request-Type": "partial"}).Body.String()
	mustContain(t, part, `id="summary"`, `hx-swap-oob="true"`, "1 of 2 open issues")
}

// Polling every 30 s costs nothing while the data and filter are unchanged.
func TestPollUnchangedIs304(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	first := f.do(t, "GET", "/issues?severity=MAJOR", map[string]string{"HX-Request-Type": "partial"})
	tag := first.Header().Get("HX-PTag")
	if tag == "" {
		t.Fatal("responses must carry HX-PTag")
	}

	same := f.do(t, "GET", "/issues?severity=MAJOR", poll(tag))
	if same.Code != http.StatusNotModified || same.Body.Len() != 0 {
		t.Fatalf("unchanged poll: status %d, %d bytes", same.Code, same.Body.Len())
	}

	other := f.do(t, "GET", "/issues?severity=MINOR", poll(tag))
	if other.Code != 200 || other.Header().Get("HX-PTag") == tag {
		t.Fatalf("changed filter: status %d tag %q", other.Code, other.Header().Get("HX-PTag"))
	}

	f.do(t, "POST", "/refresh?severity=MAJOR", map[string]string{"Sec-Fetch-Site": "same-origin"}) // new snapshot time
	after := f.do(t, "GET", "/issues?severity=MAJOR", poll(tag))
	if after.Code != 200 {
		t.Fatalf("after a reload the poll must bring the new data, got %d", after.Code)
	}
	if f.fetches.Load() != 2 {
		t.Errorf("polls must read the cache, not SonarQube; fetches=%d", f.fetches.Load())
	}
}

// poll is what #results sends every 30 s once it holds a tag.
func poll(tag string) map[string]string {
	return map[string]string{"HX-Request": "true", "HX-Request-Type": "partial", "HX-Source": "main#results", "HX-PTag": tag}
}

// The hx-ptag extension stores a tag on whatever element sent a request, so
// the form or the Reload button may send one too. Only #results polls; any
// other sender must get the content.
func TestPtagOnlyCountsForThePoller(t *testing.T) {
	f := newFixture(t, twoIssues, nil)
	tag := f.do(t, "GET", "/issues", map[string]string{"HX-Request-Type": "partial"}).Header().Get("HX-PTag")
	fromForm := map[string]string{"HX-Request-Type": "partial", "HX-Source": "form#filters", "HX-PTag": tag}
	if rec := f.do(t, "GET", "/issues", fromForm); rec.Code != 200 {
		t.Fatalf("form request with a matching tag: status %d", rec.Code)
	}
	if rec := f.do(t, "GET", "/issues", poll(tag)); rec.Code != http.StatusNotModified {
		t.Fatalf("poll with a matching tag: status %d", rec.Code)
	}
	if vary := f.do(t, "GET", "/issues", nil).Header().Values("Vary"); !strings.Contains(strings.Join(vary, ","), "HX-PTag") || !strings.Contains(strings.Join(vary, ","), "HX-Source") {
		t.Errorf("Vary = %v", vary)
	}
}

// A page left open across a sona restart must not get a 304 for a tag the
// old process issued, even though generations start over.
func TestRestartInvalidatesTags(t *testing.T) {
	st := store.New(func(context.Context) (core.Result, error) { return twoIssues, nil }, time.Second)
	get := func(h http.Handler, hdr map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/issues", nil)
		req.Host = "127.0.0.1:8080"
		for k, v := range hdr {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	before := New(st, sonar.New("http://sq", ""), "127.0.0.1:8080").Handler()
	tag := get(before, map[string]string{"HX-Request-Type": "partial"}).Header().Get("HX-PTag")
	after := New(st, sonar.New("http://sq", ""), "127.0.0.1:8080").Handler() // a new sona process
	if rec := get(after, poll(tag)); rec.Code != 200 {
		t.Fatalf("poll across a restart: status %d", rec.Code)
	}
}

// Polls and filter changes share one request queue (#filters): a poll is
// dropped while a filter request runs, and a filter change replaces a poll in
// flight, so an old poll can't land over newer results. The summary is the
// live region screen readers announce. The summary is the
// live region screen readers announce.
func TestPollingMarkup(t *testing.T) {
	body := newFixture(t, twoIssues, nil).do(t, "GET", "/", nil).Body.String()
	mustContain(t, body, `id="filters"`, `hx-sync="this:replace"`, `hx-sync="#filters:drop"`, `hx-trigger="every 30s"`, `id="summary"`, `aria-live="polite"`)
	if strings.Count(body, `aria-live="polite"`) != 1 {
		t.Error("only the summary should be a live region; announcing the whole table on every poll is noise")
	}
}
