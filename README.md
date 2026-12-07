# sona

**English** · [ภาษาไทย](README.th.md)

sona shows the open issues and the quality gate of your SonarQube projects in a terminal, on a local web page, in CI, or as a checklist an AI coding agent can work through. It is a single binary for Windows, macOS and Linux, and talks to SonarQube only through its Web API.

It works with SonarQube Server and SonarQube Community Build. It handles both servers older than 10.4 and the newer issue model, where severity and type are replaced by "impacts".

| Command | What you get |
|---|---|
| `sona tui` | An interactive table of issues in the terminal, or a dashboard of every project |
| `sona web` | A local web page with project cards, issue filters, search and rule details |
| `sona list` | One issue per line (TSV) or JSON Lines, for `grep`, `awk` and `jq` |
| `sona export` | A Markdown checklist grouped by file, for an AI agent to fix |
| `sona ci` | GitLab Code Quality JSON plus an HTML report; exits 1 when the gate fails |
| `sona version` | The version |

![sona tui: a dashboard card for each project with its quality gate and issue counts](docs/images/tui-dashboard.svg)

## Quick start

1. Create a user token in SonarQube (**My Account → Security**). It needs **Browse** on the projects you want to see, and **See Source Code** if you want code snippets in `sona web`.
2. Set the environment:

   ```bash
   # macOS / Linux (bash, zsh)
   export SONAR_HOST_URL="https://sonar.example.com"
   export SONAR_TOKEN="<token>"
   ```

   ```powershell
   # Windows PowerShell
   $env:SONAR_HOST_URL = "https://sonar.example.com"
   $env:SONAR_TOKEN = "<token>"
   ```

3. Run `sona tui` or `sona web`. Without a project key, both start with a dashboard of every project the token can see.

## Install

### Run from source (always the latest code)

You need [Go](https://go.dev/dl/) 1.27 or newer (`brew install go` on macOS).

```bash
git clone https://github.com/Fong-fong/sonarqube-view.git
cd sonarqube-view
go run ./cmd/sona tui        # or: go run ./cmd/sona web, ... list, ...
```

`go run` compiles on every run, so you get each `git pull` immediately without a build step. To use it from any directory, add this function to `~/.zshrc` or `~/.bashrc`. It rebuilds only when the code changed (Go caches the build) and runs in your current directory, so `.scannerwork/` and exported files land where you expect:

```bash
sona() { go -C /path/to/sonarqube-view build -o "$HOME/.cache/sona-dev" ./cmd/sona && "$HOME/.cache/sona-dev" "$@"; }
```

### Install with Go

```bash
go install github.com/Fong-fong/sonarqube-view/cmd/sona@latest
```

This puts `sona` in `$(go env GOPATH)/bin`. Run it again to update.

### Build a binary

```bash
make build          # writes bin/sona
```

### Download a release

Pick the file for your machine from the release page:

| Machine | File |
|---|---|
| Windows | `sona-<ver>-windows-amd64.exe` (or `arm64`) |
| macOS Apple Silicon / Intel | `sona-<ver>-darwin-arm64` / `sona-<ver>-darwin-amd64` |
| Linux | `sona-<ver>-linux-amd64` (or `arm64`) |

Rename it to `sona` (`sona.exe` on Windows) and put it on your `PATH`. On macOS and Linux, run `chmod +x sona` first. The macOS binaries are not signed, so if Gatekeeper blocks one, run `xattr -d com.apple.quarantine sona`. `SHA256SUMS` lists the checksums.

## Configuration

| Variable | Meaning |
|---|---|
| `SONAR_HOST_URL` | Your SonarQube, e.g. `https://sonar.example.com` |
| `SONAR_TOKEN` | A user token |
| `SONAR_PROJECT_KEY` | The project to open. Optional: without it, sona reads `.scannerwork/report-task.txt`, and `tui`/`web` show every project |
| `SONAR_PROJECT_INCLUDE` | Optional Go regex that filters the project list by **project key** |

If `.scannerwork/report-task.txt` exists (you just ran `sonar-scanner`), sona waits for the server to finish that analysis, so you see the results of this scan and not the previous one.

Every command accepts `-task-file` (default `.scannerwork/report-task.txt`) and `-wait` (default `5m`). See all flags with `sona <command> -h`.

## sona tui

With a project key, the TUI opens that project's issues:

| Key | Action |
|---|---|
| `↑`/`↓` | Move |
| `s` | Cycle the severity filter |
| `e` | Export `sonar-issues.md` |
| `r` | Reload |
| `q` | Quit |

Without one, it shows a card for each project: the quality gate with its failing conditions, and issue counts by type and severity.

| Key | Action |
|---|---|
| `↑`/`↓`, `Enter` | Pick a card and open its issues |
| `Esc` | Back to the dashboard |
| `f` | Hide or show projects whose gate passed |
| `r` | Reload the project list |

The cards refresh every `-every` (default `1m`; `0` refreshes only on `r`). The issue list refreshes only when you press `r`.

![sona tui: the issues of one project, BLOCKER first](docs/images/tui-issues.svg)

## sona web

```bash
sona web                          # http://127.0.0.1:8080
sona web -addr 127.0.0.1:9000 -every 10m
```

The front page shows the same project cards as the TUI. Click a card to see its issues (`/issues?project=<key>`), where you can filter by severity and search by message, rule or file. The URL follows the filters, so you can share a link. **Details** shows the rule description and the code around the issue.

![sona web: the issues of one project with severity filter and search](docs/images/web-issues.png)

- sona caches the data and reads SonarQube again every `-every` (default `5m`; `0` reads only when you press **Reload from SonarQube**).
- The page polls every 30 seconds and gets `304 Not Modified` when nothing changed.
- The project list is read when sona starts. Restart it to see projects created later.
- Ctrl+C stops the server (exit 0).

To show only some projects:

```bash
SONAR_PROJECT_INCLUDE='^team-(api|web)-.*$' sona web
```

### Security

- By default sona listens only on `127.0.0.1`. The SonarQube token stays in the sona process and never reaches the browser.
- sona accepts only the Host `localhost`, `127.0.0.1`, `::1` or the host in `-addr` (against DNS rebinding), and rejects cross-site POSTs.
- The page runs under a strict CSP (`script-src 'self'`). htmx, Alpine and the CSS are embedded in the binary; nothing loads from a CDN.
- If you expose sona to other machines with `-addr`, everyone who can connect can read the issues and the source code shown under **Details**.

## Pipes and scripts

Data goes to stdout and status messages to stderr, so sona fits into shell pipelines:

```bash
sona list | grep BLOCKER | wc -l                 # count BLOCKER issues
sona list | cut -f1 | sort | uniq -c             # count by severity
sona list | awk -F'\t' '$3 ~ /^internal\//'      # only files under internal/
sona list -json | jq -r 'select(.severity=="BLOCKER") | .url'
sona export -o - | less
```

`sona list` columns are severity, type, `path:line`, rule and message, with no header.

Ctrl+C (or SIGTERM) cancels pending requests and exits with code 130; a second Ctrl+C quits at once. Reports are written to a temporary file and renamed into place, so an interrupted run never leaves a half-written file.

Exit codes: `0` success, `1` error or failed gate (`sona ci`), `2` bad command or flag, `130` cancelled.

## Fixing issues with an AI agent

```bash
export SONAR_PROJECT_KEY="my-project"
sona export                       # writes sonar-issues.md
```

Run it from the root of the repository you want to fix, then ask your agent to "fix the issues in sonar-issues.md one file at a time and tick each checkbox". Paths are relative to the project root in SonarQube. If you set `sonar.projectBaseDir` to a subfolder, run sona from that folder.

For Claude Code, copy [skills/sona](skills/sona) to `~/.claude/skills/sona`. The agent then knows how to use sona and how to work through the issues.

## GitLab CI

See [examples/gitlab-ci.yml](examples/gitlab-ci.yml). `sona ci` writes `gl-code-quality-report.json` and `index.html` into `-out` (default `sonar-report`) and fails the job when the gate is `ERROR` (turn that off with `-fail-on-gate=false`). GitLab Free shows Code Quality in the merge request widget. Inline annotations in the diff need a higher tier.

## Development

The `Makefile` is for development only. Run `make` to list the targets:

| Target | What it does |
|---|---|
| `test`, `vet` | Run the tests and `go vet` |
| `build` | Build `bin/sona` |
| `tui` | Run the TUI from source |
| `generate` | Regenerate `*_templ.go` from the `.templ` views |
| `css` | Build `internal/web/static/app.css` with Tailwind |
| `check-generated` | Check that generated files match what is committed (used in CI) |
| `dev` | Live reload of Go, templ and CSS at http://localhost:7331 |
| `release` | Cross-compile every platform into `dist/` with `SHA256SUMS` |
| `clean` | Remove build output |

The code is laid out as:

| Path | What it holds |
|---|---|
| `cmd/sona` | `main`: signal handling and exit code only |
| `internal/cli` | Commands and flags, wiring, exit codes |
| `internal/core` | Domain types and every decision, as pure functions (no I/O; a test enforces it) |
| `internal/sonar` | The HTTP client for SonarQube's Web API |
| `internal/store` | A shared, refreshable read of one project |
| `internal/report` | Renders TSV, JSON Lines, Markdown, Code Quality JSON and HTML (pure) |
| `internal/tui` | `sona tui`: the dashboard (`picker.go`) and the issue table (`issues.go`) |
| `internal/web` | `sona web`: handlers, templ views and the embedded static files |
| `internal/atomicfile` | Writes report files through a temp file and rename |

The web views live in `internal/web/views.templ`. After editing them, run `make generate css`. Tailwind classes that are built dynamically must also appear in full in `web.go`.

`app.css` must rebuild byte for byte, so only Tailwind CSS 4.3.5 is used. On Linux, macOS and CI, `make tailwind` downloads it into `bin/` and checks its pinned sha256 (macOS already has `make`, `curl` and `shasum`). On Windows:

```powershell
winget install --id TailwindLabs.TailwindCSS --version 4.3.5 --exact
```

This repository's own CI ([.gitlab-ci.yml](.gitlab-ci.yml)) runs `go vet` and `go test -race`, checks the generated files, and builds the release on tags.

### Vendored JavaScript

The files live in `internal/web/static/` with their licenses. Each comes from an npm tarball whose integrity was checked:

| File | Source | sha256 |
|---|---|---|
| `htmx.min.js` | `htmx.org@4.0.2` | `fd25ba3f…bc8aabd` |
| `hx-ptag.min.js` | `htmx.org@4.0.2` | `1993b23e…de9ca069` |
| `alpine-csp.min.js` | `dist/cdn.min.js` from `@alpinejs/csp@3.17.5` (LICENSE from tag `v3.17.5`) | `48c170c9…8d8e92c36` |

## License

MIT. See [LICENSE](LICENSE).
