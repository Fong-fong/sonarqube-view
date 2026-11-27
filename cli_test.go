package main

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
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
