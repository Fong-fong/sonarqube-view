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
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"sonarqube-view/internal/core"
	"sonarqube-view/internal/report"
	"sonarqube-view/internal/sonar"
	"sonarqube-view/internal/store"
)

// version is set at release build time: -ldflags "-X main.version=..."
var version = "dev"

const usage = `sona: SonarQube Community issues in your terminal, CI and AI workflow

Usage:
  sona tui      [flags]   browse open issues interactively
  sona list     [flags]   print one issue per line (TSV, or -json for jq)
  sona export   [flags]   write a Markdown checklist for an AI agent to fix (-o - for stdout)
  sona ci       [flags]   write GitLab Code Quality JSON + HTML, exit 1 when the gate fails
  sona version

Environment: SONAR_HOST_URL, SONAR_TOKEN, SONAR_PROJECT_KEY (optional when
.scannerwork/report-task.txt exists). Run "sona <command> -h" for flags.
Data goes to stdout, status to stderr. Ctrl+C stops cleanly (exit 130); press it
again to quit at once.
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
	case "tui", "list", "export", "ci":
	default:
		fmt.Fprintf(stderr, "sona: unknown command %q\n\n%s", cmd, usage)
		return 2
	}

	fs := flag.NewFlagSet("sona "+cmd, flag.ContinueOnError)
	fs.SetOutput(stderr)
	taskFile := fs.String("task-file", ".scannerwork/report-task.txt", "report-task.txt written by sonar-scanner")
	wait := fs.Duration("wait", 5*time.Minute, "how long to wait for the server to finish the analysis")
	var out *string
	failGate, asJSON := new(bool), new(bool)
	switch cmd {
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

	var err error
	switch cmd {
	case "tui":
		st := store.New(func(ctx context.Context) (core.Result, error) {
			return c.Load(ctx, project, *taskFile, *wait)
		}, *wait+time.Minute) // a fetch may wait for the analysis, then reads issues and gate
		err = runTUI(ctx, st, c.Host)
	case "list":
		var r core.Result
		if r, err = c.Load(ctx, project, *taskFile, *wait); err == nil {
			b := report.TSV(r)
			if *asJSON {
				b, err = report.JSONLines(c.Host, r)
			}
			if err == nil {
				_, err = stdout.Write(b)
			}
		}
	case "export":
		var r core.Result
		if r, err = c.Load(ctx, project, *taskFile, *wait); err == nil {
			md := report.Markdown(c.Host, r)
			if *out == "-" {
				_, err = stdout.Write(md)
			} else {
				err = writeFileAtomic(*out, md)
			}
			if err == nil {
				fmt.Fprintf(stderr, "%s: %d open issues -> %s\n", r.Project, len(r.Issues), *out)
			}
		}
	case "ci":
		var r core.Result
		if r, err = runCI(ctx, c, project, *taskFile, *out, *wait); err == nil {
			fmt.Fprintf(stderr, "%s: quality gate %s, %d open issues -> %s\n", r.Project, r.Gate.Status, len(r.Issues), *out)
			if *failGate && r.Gate.Status.Failed() {
				fmt.Fprintln(stderr, "quality gate failed")
				return 1
			}
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "sona: interrupted")
			return 130 // 128 + SIGINT, what shells expect from Ctrl+C
		}
		fmt.Fprintln(stderr, "sona:", err)
		return 1
	}
	return 0
}

// runCI loads the project and writes the reports.
func runCI(ctx context.Context, c *sonar.Client, project, taskFile, outDir string, wait time.Duration) (core.Result, error) {
	r, err := c.Load(ctx, project, taskFile, wait)
	if err != nil {
		return core.Result{}, err
	}
	return r, writeCI(outDir, c.Host, r)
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
