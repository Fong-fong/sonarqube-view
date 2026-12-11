// Command sona shows SonarQube's open issues and quality gate: "sona tui"
// browses them, "sona web" serves them as a page, "sona list" prints them for
// pipes, "sona export" writes a checklist for an AI agent, and "sona ci"
// writes GitLab Code Quality JSON + HTML.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/Fong-fong/sonarqube-view/internal/cli"
)

// version is set at release build time: -ldflags "-X main.version=..."
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	go func() {
		<-ctx.Done()
		stop() // restore default handling: a second Ctrl+C kills the process at once
	}()
	os.Exit(cli.Run(ctx, version, os.Args[1:], os.Getenv, os.Stdout, os.Stderr))
}
