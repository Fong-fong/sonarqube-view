package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func fakeSonarQube(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/issues/search":
			w.Write([]byte(`{"paging":{"total":2},"issues":[
				{"key":"A2","rule":"go:S2","severity":"MINOR","type":"CODE_SMELL","component":"proj:b.go","line":9,"message":"minor one"},
				{"key":"A1","rule":"go:S1","severity":"BLOCKER","type":"BUG","component":"proj:a.go","line":3,"message":"blocker one"}]}`))
		case "/api/qualitygates/project_status":
			w.Write([]byte(`{"projectStatus":{"status":"ERROR"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runSona runs the CLI in a temp dir (no .scannerwork, so nothing to wait for).
func runSona(t *testing.T, ctx context.Context, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Chdir(t.TempDir())
	var out, errOut bytes.Buffer
	code = cli(ctx, args, func(k string) string { return env[k] }, &out, &errOut)
	return code, out.String(), errOut.String()
}

func sonarEnv(srv *httptest.Server) map[string]string {
	return map[string]string{"SONAR_HOST_URL": srv.URL, "SONAR_TOKEN": "tok", "SONAR_PROJECT_KEY": "proj"}
}

func TestCLIListIsPipeable(t *testing.T) {
	code, out, errOut := runSona(t, context.Background(), sonarEnv(fakeSonarQube(t)), "list")
	want := "BLOCKER\tBUG\ta.go:3\tgo:S1\tblocker one\nMINOR\tCODE_SMELL\tb.go:9\tgo:S2\tminor one\n"
	if code != 0 || out != want || errOut != "" {
		t.Fatalf("code=%d\nstdout=%q\nstderr=%q", code, out, errOut)
	}
}

func TestCLIListJSON(t *testing.T) {
	code, out, _ := runSona(t, context.Background(), sonarEnv(fakeSonarQube(t)), "list", "-json")
	if code != 0 || strings.Count(out, "\n") != 2 || !strings.HasPrefix(out, `{"key":"A1","severity":"BLOCKER"`) {
		t.Fatalf("code=%d stdout=%s", code, out)
	}
}

func TestCLIExportToStdout(t *testing.T) {
	code, out, errOut := runSona(t, context.Background(), sonarEnv(fakeSonarQube(t)), "export", "-o", "-")
	if code != 0 || !strings.HasPrefix(out, "# SonarQube issues: proj\n") {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
	if !strings.Contains(errOut, "2 open issues") {
		t.Errorf("status belongs on stderr, got %q", errOut)
	}
	if _, err := os.Stat("-"); err == nil {
		t.Error(`"-" must mean stdout, not a file named "-"`)
	}
}

func TestCLIExportToFile(t *testing.T) {
	code, out, errOut := runSona(t, context.Background(), sonarEnv(fakeSonarQube(t)), "export")
	b, err := os.ReadFile(exportFile)
	if code != 0 || err != nil || !strings.HasPrefix(string(b), "# SonarQube issues: proj\n") {
		t.Fatalf("code=%d err=%v file=%q", code, err, b)
	}
	if out != "" || !strings.Contains(errOut, "-> "+exportFile) {
		t.Errorf("stdout=%q stderr=%q", out, errOut)
	}
}

func TestCLIExitCodes(t *testing.T) {
	srv := fakeSonarQube(t)
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	cases := []struct {
		name    string
		ctx     context.Context
		env     map[string]string
		args    []string
		code    int
		stderrs string
	}{
		{"no command", context.Background(), nil, nil, 2, "Usage:"},
		{"unknown command", context.Background(), nil, []string{"nope"}, 2, `unknown command "nope"`},
		{"bad flag", context.Background(), sonarEnv(srv), []string{"list", "-nope"}, 2, "-nope"},
		{"missing env", context.Background(), nil, []string{"list"}, 1, "SONAR_HOST_URL"},
		{"gate failed", context.Background(), sonarEnv(srv), []string{"ci"}, 1, "quality gate failed"},
		{"interrupted", cancelled, sonarEnv(srv), []string{"list"}, 130, "interrupted"},
		{"version", context.Background(), nil, []string{"version"}, 0, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, _, errOut := runSona(t, c.ctx, c.env, c.args...)
			if code != c.code || !strings.Contains(errOut, c.stderrs) {
				t.Errorf("code=%d (want %d) stderr=%q (want %q)", code, c.code, errOut, c.stderrs)
			}
		})
	}
}

// brokenPipeWriter is stdout after the reader (head, Select-Object -First) has gone.
type brokenPipeWriter struct{ err error }

func (w brokenPipeWriter) Write([]byte) (int, error) {
	return 0, &os.PathError{Op: "write", Path: "/dev/stdout", Err: w.err}
}

// `sona list | head -1` is a normal way to use sona, not an error.
func TestCLIBrokenPipeIsNotAnError(t *testing.T) {
	t.Chdir(t.TempDir())
	env := sonarEnv(fakeSonarQube(t))
	for _, perr := range brokenPipeErrs { // every form the OS reports it in
		var errOut bytes.Buffer
		code := cli(context.Background(), []string{"list"}, func(k string) string { return env[k] }, brokenPipeWriter{perr}, &errOut)
		if code != 0 || errOut.Len() != 0 {
			t.Errorf("%v: code=%d stderr=%q", perr, code, errOut.String())
		}
	}
}

// Ctrl+C while sona is waiting on SonarQube cancels the request and exits 130.
func TestCLICancelMidRequest(t *testing.T) {
	started := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done() // hang until sona gives up
	}))
	t.Cleanup(srv.Close)

	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-started; cancel() }()
	code, out, errOut := runSona(t, ctx, sonarEnv(srv), "list")
	if code != 130 || out != "" || !strings.Contains(errOut, "interrupted") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

// failingWriter cancels the context and then fails for an unrelated reason.
type failingWriter struct{ cancel context.CancelFunc }

func (w failingWriter) Write([]byte) (int, error) {
	w.cancel()
	return 0, errors.New("disk full")
}

// An error that is not the cancellation must not be hidden behind "interrupted".
func TestCLIRealErrorWinsOverInterrupt(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var errOut bytes.Buffer
	env := sonarEnv(fakeSonarQube(t))
	code := cli(ctx, []string{"list"}, func(k string) string { return env[k] }, failingWriter{cancel}, &errOut)
	if code != 1 || !strings.Contains(errOut.String(), "disk full") {
		t.Fatalf("code=%d stderr=%q", code, errOut.String())
	}
}

func TestCLICIWritesReports(t *testing.T) {
	srv := fakeSonarQube(t) // its gate is ERROR
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"ci"}, 1},
		{[]string{"ci", "-fail-on-gate=false"}, 0},
	} {
		code, out, errOut := runSona(t, context.Background(), sonarEnv(srv), c.args...)
		if code != c.code || out != "" || !strings.Contains(errOut, "quality gate ERROR, 2 open issues -> sonar-report") {
			t.Errorf("%v: code=%d stdout=%q stderr=%q", c.args, code, out, errOut)
		}
		for _, f := range []string{"sonar-report/gl-code-quality-report.json", "sonar-report/index.html"} {
			if _, err := os.Stat(f); err != nil {
				t.Errorf("%v: %v", c.args, err)
			}
		}
	}
}

// sona web serves the page and, on Ctrl+C, shuts down and exits 0.
func TestCLIWebServesAndStops(t *testing.T) {
	env := sonarEnv(fakeSonarQube(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Chdir(t.TempDir())

	pr, pw := io.Pipe()
	done := make(chan int, 1)
	go func() {
		done <- cli(ctx, []string{"web", "-addr", "127.0.0.1:0"}, func(k string) string { return env[k] }, io.Discard, pw)
		pw.Close()
	}()

	line, err := bufio.NewReader(pr).ReadString('\n') // "sona web: http://127.0.0.1:NNNN"
	if err != nil {
		t.Fatal(err)
	}
	url := strings.TrimSpace(line[strings.Index(line, "http://"):])
	go io.Copy(io.Discard, pr)

	resp, err := http.Get(url + "/issues?severity=BLOCKER")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "blocker one") || strings.Contains(string(body), "minor one") {
		t.Fatalf("status %d body:\n%s", resp.StatusCode, body)
	}

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d, want 0 after a clean shutdown", code)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("sona web did not stop")
	}
}

func TestCLIWebBadAddr(t *testing.T) {
	code, _, errOut := runSona(t, context.Background(), sonarEnv(fakeSonarQube(t)), "web", "-addr", "not-an-address")
	if code != 1 || !strings.Contains(errOut, "not-an-address") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}
