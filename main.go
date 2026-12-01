// sona pulls open issues and the quality gate from a SonarQube
// Community server: "sona tui" browses them, "sona list" prints them for
// pipes, "sona export" writes a checklist for an AI agent, "sona ci" writes
// GitLab Code Quality JSON + HTML.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"syscall"
	"time"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/report"
	"sonarqube-view/internal/sonar"
	"sonarqube-view/internal/web"
)

// version is set at release build time: -ldflags "-X main.version=..."
var version = "dev"

const usage = `sona: SonarQube Community issues in your terminal, CI and AI workflow

Usage:
  sona tui      [flags]   browse open issues interactively
  sona web      [flags]   serve the issues as a live web page (default http://127.0.0.1:8080)
  sona list     [flags]   print one issue per line (TSV, or -json for jq)
  sona export   [flags]   write a Markdown checklist for an AI agent to fix (-o - for stdout)
  sona ci       [flags]   write GitLab Code Quality JSON + HTML, exit 1 when the gate fails
  sona version

Environment: SONAR_HOST_URL, SONAR_TOKEN, SONAR_PROJECT_KEY (optional for
web and tui, or when the scanner task file has a project key).
SONAR_PROJECT_INCLUDE filters discovered project keys by regex in web and tui.
Run "sona <command> -h" for flags.
Data goes to stdout, status to stderr. Ctrl+C stops list/export/ci cleanly
(exit 130; press it again to quit at once) and shuts sona web down (exit 0).
In the TUI, q or Ctrl+C quits.
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop() // restore default handling: a second Ctrl+C kills the process at once
	}()
	os.Exit(cli(ctx, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}

// cli is the whole program minus process wiring, so tests can run it with
// their own args, environment and output streams. It returns the exit code.
func cli(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	cmd := args[0]
	switch cmd {
	case "version", "-v", "--version":
		fmt.Fprintln(stdout, "sona", version)
		return 0
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "tui", "web", "list", "export", "ci":
	default:
		fmt.Fprintf(stderr, "sona: unknown command %q\n\n%s", cmd, usage)
		return 2
	}

	fs := flag.NewFlagSet("sona "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	taskFile := fs.String("task-file", ".scannerwork/report-task.txt", "report-task.txt written by sonar-scanner")
	wait := fs.Duration("wait", 5*time.Minute, "how long to wait for the server to finish the analysis")
	out, failGate, asJSON := new(string), new(bool), new(bool) // set below only for the commands that take them
	addr, every := new(string), new(time.Duration)
	switch cmd {
	case "web":
		addr = fs.String("addr", "127.0.0.1:8080", "address to listen on; keep 127.0.0.1 unless others should read your issues")
		every = fs.Duration("every", 5*time.Minute, "re-read SonarQube this often so open pages pick up new analyses (0 = only on Reload)")
	case "tui":
		every = fs.Duration("every", time.Minute, "re-read every project's gate and issue counts on the dashboard this often (0 = only on r)")
	case "list":
		asJSON = fs.Bool("json", false, "print JSON Lines instead of tab-separated values")
	case "export":
		out = fs.String("o", exportFile, `output Markdown file, or "-" for stdout`)
	case "ci":
		out = fs.String("out", "sonar-report", "output directory")
		failGate = fs.Bool("fail-on-gate", true, "exit 1 when the quality gate is ERROR")
	}
	if err := fs.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	host, token := getenv("SONAR_HOST_URL"), getenv("SONAR_TOKEN")
	if host == "" || token == "" {
		fmt.Fprintln(stderr, "sona: SONAR_HOST_URL and SONAR_TOKEN must be set")
		return 1
	}
	c := sonar.New(host, token)
	project := getenv("SONAR_PROJECT_KEY")

	// load preserves scanner task waiting for commands with a configured project.
	load := func(ctx context.Context) (core.Result, error) { return c.Load(ctx, project, *taskFile, *wait) }
	var err error
	var include *regexp.Regexp
	if cmd == "web" || cmd == "tui" && project == "" && sonar.ReadTaskFile(*taskFile).ProjectKey == "" {
		include, err = regexp.Compile(getenv("SONAR_PROJECT_INCLUDE"))
		if err != nil {
			fmt.Fprintln(stderr, "sona: invalid SONAR_PROJECT_INCLUDE:", err)
			return 2
		}
	}
	switch cmd {
	case "tui":
		err = runTUI(ctx, newTUIModel(ctx, c, project, *taskFile, *wait, *every, include))
	case "web":
		err = serveWeb(ctx, c, *addr, project, *taskFile, include, *wait, *every, stderr)
	default:
		var r core.Result
		if r, err = load(ctx); err == nil {
			err = run(cmd, r, c.Host, *out, *asJSON, *failGate, stdout, stderr)
		}
	}
	if errors.Is(err, errGateFailed) {
		fmt.Fprintln(stderr, "quality gate failed")
		return 1
	}
	if isBrokenPipe(err) {
		return 0 // the reader (head, grep -m1) has what it wanted
	}
	if err != nil {
		if ctx.Err() != nil && errors.Is(err, context.Canceled) { // only when the signal caused it
			fmt.Fprintln(stderr, "sona: interrupted")
			return 130 // 128 + SIGINT, what shells expect from Ctrl+C
		}
		fmt.Fprintln(stderr, "sona:", err)
		return 1
	}
	return 0
}

var errGateFailed = errors.New("quality gate failed")

// run writes a loaded result the way cmd asks: list and export to stdout or a
// file, ci to a report directory. failGate only applies to ci.
func run(cmd string, r core.Result, host, out string, asJSON, failGate bool, stdout, stderr io.Writer) error {
	switch cmd {
	case "list":
		if asJSON {
			b, err := report.JSONLines(host, r)
			if err != nil {
				return err
			}
			_, err = stdout.Write(b)
			return err
		}
		_, err := stdout.Write(report.TSV(r))
		return err
	case "export":
		md := report.Markdown(host, r)
		dest := out
		if out == "-" {
			dest = "stdout"
			if _, err := stdout.Write(md); err != nil {
				return err
			}
		} else if err := writeFileAtomic(out, md); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%s: %d open issues -> %s\n", r.Project, len(r.Issues), dest)
		return nil
	default: // ci
		if err := writeCI(out, host, r); err != nil {
			return err
		}
		fmt.Fprintf(stderr, "%s: quality gate %s, %d open issues -> %s\n", r.Project, r.Gate.Status, len(r.Issues), out)
		if failGate && r.Gate.Status.Failed() {
			return errGateFailed
		}
		return nil
	}
}

// writeCI puts the rendered reports on disk: gl-code-quality-report.json and index.html.
func writeCI(outDir, host string, r core.Result) error {
	cq, err := report.CodeQualityJSON(r)
	if err != nil {
		return err
	}
	page, err := report.HTML(host, r)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(outDir, "gl-code-quality-report.json"), cq); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(outDir, "index.html"), page)
}

// isBrokenPipe reports whether err means stdout's reader has gone.
func isBrokenPipe(err error) bool {
	for _, e := range brokenPipeErrs {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// serveWeb runs `sona web` until ctx ends (Ctrl+C), then shuts down cleanly.
func serveWeb(ctx context.Context, client *sonar.Client, addr, project, taskFile string, include *regexp.Regexp, wait, every time.Duration, stderr io.Writer) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	host, port, _ := net.SplitHostPort(ln.Addr().String())
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		host = "localhost" // a clickable URL for "all interfaces"
	}
	fmt.Fprintf(stderr, "sona web: http://%s\n", net.JoinHostPort(host, port))
	if !web.IsLoopbackAddr(addr) {
		fmt.Fprintf(stderr, "sona web: warning: listening on %s; anyone who can reach it can read your issues and source snippets (open it by IP address or the host in -addr)\n", addr)
	}
	return web.Serve(ctx, ln, web.NewDashboard(ctx, client, addr, project, taskFile, include, wait, every).Handler())
}
