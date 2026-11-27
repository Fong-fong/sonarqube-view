// sona pulls open issues and the quality gate from a SonarQube
// Community server: "sona tui" browses them, "sona export" writes a checklist
// for an AI agent, "sona ci" writes GitLab Code Quality JSON + HTML.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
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
  sona export   [flags]   write a Markdown checklist for an AI agent to fix
  sona ci       [flags]   write GitLab Code Quality JSON + HTML, exit 1 when the gate fails
  sona version

Environment: SONAR_HOST_URL, SONAR_TOKEN, SONAR_PROJECT_KEY (optional when
.scannerwork/report-task.txt exists). Run "sona <command> -h" for flags.
`

// run is the CI mode: writes the reports and returns the gate status.
func run(ctx context.Context, c *sonar.Client, project, taskFile, outDir string, wait time.Duration) (string, error) {
	r, err := c.Load(ctx, project, taskFile, wait)
	if err != nil {
		return "", err
	}
	if err := writeCI(outDir, c.Host, r); err != nil {
		return "", err
	}
	fmt.Printf("%s: quality gate %s, %d open issues -> %s\n", r.Project, r.Gate.Status, len(r.Issues), outDir)
	return r.Gate.Status, nil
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
	if err := os.WriteFile(filepath.Join(outDir, "gl-code-quality-report.json"), cq, 0o644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(outDir, "index.html"), page, 0o644)
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	switch cmd {
	case "version", "-v", "--version":
		fmt.Println("sona", version)
		return
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	case "tui", "export", "ci":
	default:
		fmt.Fprintf(os.Stderr, "sona: unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}

	fs := flag.NewFlagSet("sona "+cmd, flag.ExitOnError)
	taskFile := fs.String("task-file", ".scannerwork/report-task.txt", "report-task.txt written by sonar-scanner")
	wait := fs.Duration("wait", 5*time.Minute, "how long to wait for the server to finish the analysis")
	var out *string
	failGate := new(bool)
	switch cmd {
	case "export":
		out = fs.String("o", "sonar-issues.md", "output Markdown file")
	case "ci":
		out = fs.String("out", "sonar-report", "output directory")
		failGate = fs.Bool("fail-on-gate", true, "exit 1 when the quality gate is ERROR")
	}
	fs.Parse(os.Args[2:])

	host, token := os.Getenv("SONAR_HOST_URL"), os.Getenv("SONAR_TOKEN")
	if host == "" || token == "" {
		log.Fatal("SONAR_HOST_URL and SONAR_TOKEN must be set")
	}
	c := sonar.New(host, token)
	project := os.Getenv("SONAR_PROJECT_KEY")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	switch cmd {
	case "tui":
		st := store.New(func(ctx context.Context) (core.Result, error) {
			return c.Load(ctx, project, *taskFile, *wait)
		}, *wait+time.Minute) // a fetch may wait for the analysis, then reads issues and gate
		if err := runTUI(ctx, st, c.Host); err != nil {
			log.Fatal(err)
		}
	case "export":
		r, err := c.Load(ctx, project, *taskFile, *wait)
		if err == nil {
			err = os.WriteFile(*out, report.Markdown(c.Host, r), 0o644)
		}
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s: %d open issues -> %s\n", r.Project, len(r.Issues), *out)
	case "ci":
		status, err := run(ctx, c, project, *taskFile, *out, *wait)
		if err != nil {
			log.Fatal(err)
		}
		if *failGate && status == "ERROR" {
			fmt.Fprintln(os.Stderr, "quality gate failed")
			os.Exit(1)
		}
	}
}
