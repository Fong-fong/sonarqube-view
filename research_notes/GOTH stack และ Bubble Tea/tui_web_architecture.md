# One Go binary with a Bubble Tea TUI and a web UI sharing core logic (as of 2026-11-27)

Context: `sonarqube-view` is Go 1.27.4, a single `package main` (main.go about 352 lines: SonarQube `client`, `load()`, CI/export modes via stdlib `flag`; tui.go about 148 lines: `table.Model` view). It pins `github.com/charmbracelet/bubbletea v1.3.10`, `bubbles v1.0.0` and `lipgloss v1.1.0` (local `go.mod`). The goal is to add a GOTH dashboard (templ + HTMX + Tailwind + Alpine).

## 1. Bubble Tea current versions, v2 changes, and whether to migrate

### Takeaway
v2 is stable and has been the main line for nine months. Bubble Tea v2.0.0 shipped on 2026-02-24 and is now at v2.2.0 (2026-11-26). Lip Gloss v2 (now v2.1.1) and Bubbles v2 (now v2.2.2) share the vanity import path `charm.land/...`. v1.3.10 (2025-09-17) is the last v1 release in the feed, and all fixes now land on v2, including two security fixes in v2.1.1 and v2.1.3. Migrating now is recommended. For this project the migration is small: one `tea.KeyMsg` case, one `View()` and one `tea.WithAltScreen()`.

### Cited Findings
- **Release timeline (GitHub releases API):**
  - Bubble Tea: v2.0.0 on 2026-02-24, then v2.0.6 to v2.0.10 (Apr to Sep 2026), v2.1.0 on 2026-10-08, v2.1.1 on 2026-10-28, v2.1.2 on 2026-11-18, v2.1.3 on 2026-11-25 and v2.2.0 on 2026-11-26. v1.3.10 was published 2025-09-17. — [bubbletea releases](https://github.com/charmbracelet/bubbletea/releases)
  - Bubbles: v1.0.0 on 2026-02-10, v2.0.0 on 2026-02-24, v2.1.0 on 2026-03-26, v2.2.0 on 2026-08-21 and v2.2.2 on 2026-11-20. v1.0.0 came out only two weeks before v2.0.0, so it is effectively a final v1 tag. — [bubbles releases](https://github.com/charmbracelet/bubbles/releases)
  - Lip Gloss: v2.0.0 on 2026-02-24, v2.0.6 on 2026-08-11, v2.1.0 on 2026-11-09 and v2.1.1 on 2026-11-15. — [lipgloss releases](https://github.com/charmbracelet/lipgloss/releases)
  - Fang v2.0.0 and Wish v2.0.0 both shipped 2026-03-09. Wish is now at v2.0.6 (2026-11-25). — [fang releases](https://github.com/charmbracelet/fang/releases), [wish releases](https://github.com/charmbracelet/wish/releases)
- **Module paths** (from each repo's `go.mod` on main):
  - `module charm.land/bubbletea/v2`, `module charm.land/bubbles/v2` (with `go 1.26.0`), `module charm.land/lipgloss/v2`, `module charm.land/fang/v2` — [bubbletea go.mod](https://github.com/charmbracelet/bubbletea/blob/main/go.mod), [bubbles go.mod](https://github.com/charmbracelet/bubbles/blob/main/go.mod), [fang go.mod](https://github.com/charmbracelet/fang/blob/main/go.mod)
- **Recent v2 changes:**
  - v2.2.0 adds the Program Resume protocol (OSC 7577, `ProgramResume` View field).
  - v2.1.3 fixes a crash on malformed escape sequences with more than 32 params (a security fix) and returns write errors from `Program.Run`.
  - v2.1.2 stops redrawing when nothing changed and makes terminal restore more reliable after panics and suspends.
  - v2.1.1 ignores implausible resize reports (a security fix).
  - v2.1.0 adds Program Status (OSC 7501).
  - — [bubbletea releases](https://github.com/charmbracelet/bubbletea/releases)
- **v2 API changes (official upgrade guide):** — [UPGRADE_GUIDE_V2.md](https://github.com/charmbracelet/bubbletea/blob/main/UPGRADE_GUIDE_V2.md)
  - Imports change: `tea "charm.land/bubbletea/v2"` and `"charm.land/lipgloss/v2"`.
  - `View() string` becomes `View() tea.View`. Use `tea.NewView(s)` or `v.SetContent(s)`.
  - Declarative terminal features: `WithAltScreen`, `WithMouseCellMotion`, `EnterAltScreen`, `SetWindowTitle` and similar are removed. Set View fields instead: `AltScreen`, `MouseMode`, `ReportFocus`, `WindowTitle`, `Cursor`, `ProgressBar`, `ProgramStatus`, `KeyboardEnhancements`, `OnMouse`.
  - Keys: `tea.KeyMsg` is now an interface, so match `tea.KeyPressMsg`. Field renames: `msg.Type` to `msg.Code` (a rune), `msg.Runes` to `msg.Text` (a string), `msg.Alt` to `msg.Mod.Contains(tea.ModAlt)`. `msg.String()` returns `"space"` instead of `" "`. `tea.KeyCtrlC` is gone; match `"ctrl+c"`.
  - Paste is now `tea.PasteMsg`. Mouse messages split into `MouseClickMsg`, `MouseReleaseMsg`, `MouseWheelMsg` and `MouseMotionMsg`, and `tea.MouseButtonLeft` becomes `tea.MouseLeft`.
  - Removed: `p.Start()`. Renamed: `tea.Sequentially` to `tea.Sequence`, `tea.WindowSize()` to `tea.RequestWindowSize`.
  - New options: `tea.WithColorProfile(p)` and `tea.WithWindowSize(w, h)`, both "great for testing".
- **Renderer and colours (v2.0.0 notes):** — [v2.0.0 release notes](https://github.com/charmbracelet/bubbletea/releases/tag/v2.0.0)
  - The new "Cursed Renderer" is based on the ncurses algorithm. It needs no code changes, and it cuts Wish bandwidth "by orders of magnitude".
  - Progressive keyboard enhancements (Kitty protocol) enable keys like shift+enter and key-release events.
  - Lip Gloss is now "pure": Bubble Tea owns all I/O, so the two no longer fight over stdin.
  - Colour downsampling is built in through `colorprofile`.
- **Bubbles v2:** — [bubbles UPGRADE_GUIDE_V2.md](https://github.com/charmbracelet/bubbles/blob/main/UPGRADE_GUIDE_V2.md)
  - New import path: `charm.land/bubbles/v2`.
  - Exported `Width`/`Height` fields became `SetWidth()`/`Width()` methods (filepicker, help, progress, table, textinput, viewport).
  - `DefaultKeyMap` variables became functions.
  - `NewModel` aliases are removed.
  - `table` already had `SetWidth`/`SetHeight` in v1, so it changes little.
  - Because `AdaptiveColor` is removed, style constructors take `isDark bool`. The recommended way to get it is `tea.RequestBackgroundColor`, then `tea.BackgroundColorMsg.IsDark()`. `compat.HasDarkBackground()` also works but blocks and does not work over SSH.
- **Lip Gloss v2:** — [lipgloss UPGRADE_GUIDE_V2.md](https://github.com/charmbracelet/lipgloss/blob/main/UPGRADE_GUIDE_V2.md)
  - `lipgloss.Color` is now a function that returns `image/color.Color`. `TerminalColor` is removed.
  - The renderer is removed. Use `lipgloss.Println` outside Bubble Tea so colours are downsampled.
  - The `compat` package provides `AdaptiveColor` for a quick port.
  - Subpackages move to `charm.land/lipgloss/v2/{table,tree,list}`.

### Inferences
- **Migration size for this repo** (from grepping `tui.go`):
  - Swap three imports.
  - `case tea.KeyMsg:` becomes `case tea.KeyPressMsg:`.
  - `View() string` becomes `View() tea.View`, with `v.AltScreen = true` replacing `tea.WithAltScreen()` on line 53.
  - `lipgloss.Color("8")` calls keep compiling, because `Color` is now a function with the same call syntax.
  - `table.DefaultStyles()`, `SetColumns` and `SetRows` look unchanged.
  - Estimate: under 15 changed lines. Do it before or alongside the web work so the codebase isn't on a dead branch.
- The v2.1.1 and v2.1.3 security fixes mean staying on v1.3.10 carries a small but real risk for anything that parses untrusted terminal input, such as over SSH with Wish.

### Gaps
- No official statement found that v1 is end-of-life. The "v1 receives no more fixes" claim is inferred from no v1 tags appearing after 2025-09-17 in the releases feed.
- Not checked whether bubbles v2 `table` changed `DefaultStyles()` to take `isDark`. The guide lists help and list explicitly but does not mention table.

## 2. Sharing a core package between TUI and web: layout, CLI library, serve-vs-embedded, opening a browser

### Takeaway
- Move the SonarQube client and the issue/report logic out of `package main` into `internal/` packages. The TUI and the web handlers then become thin adapters over the same `Load(ctx) (Gate, []Issue, error)` call.
- With 3 to 4 modes (TUI, `serve`, `ci`, `export`), use subcommands. Stdlib `flag` with a hand-rolled `switch os.Args[1]` is enough. Cobra + `charm.land/fang/v2` is the Charm-native upgrade if styled help and completions are wanted.
- Offer both ways to run the web UI: a `serve` subcommand (headless, CI/server) and a key in the TUI that starts the same `http.Handler` on localhost and opens the browser.

### Cited Findings
- **Go's official layout guidance:** "It's recommended to keep packages in internal as much as possible." The documented layout for several commands is `cmd/prog1`, `cmd/prog2` plus shared `internal/...`. Server projects "typically won't have packages for export". — [go.dev: Organizing a Go module](https://go.dev/doc/modules/layout)
- **Soft Serve (Charm)** is the reference example of one binary with a local TUI, an SSH TUI and an HTTP server. Packages from the repo tree on main:
  - Commands: `cmd/soft/main.go`, `cmd/soft/serve/{serve.go,server.go}`, `cmd/soft/browse/browse.go` (the local TUI), `cmd/soft/admin`, `cmd/soft/hook`.
  - Shared core: `pkg/backend` (repo, user, auth logic).
  - Front ends: `pkg/ssh`, `pkg/web`, `pkg/daemon`.
  - Supporting: `pkg/config`, `pkg/db`.
  - Dependencies: `charm.land/bubbletea/v2 v2.0.8`, `charm.land/wish/v2 v2.0.3`, `spf13/cobra v1.10.2`.
  - — [soft-serve repo](https://github.com/charmbracelet/soft-serve), [soft-serve go.mod](https://github.com/charmbracelet/soft-serve/blob/main/go.mod)
- **Soft Serve's server wiring** (`cmd/soft/serve/server.go`): `NewServer(ctx)` pulls `config.FromContext(ctx)`, `backend.FromContext(ctx)` and `db.FromContext(ctx)`, then builds `sshsrv.NewSSHServer(ctx)`, `daemon.NewGitDaemon(ctx)`, `web.NewHTTPServer(ctx)` and `stats.NewStatsServer(ctx)`. `Start()` runs them under `errgroup.WithContext`. All front ends share one `*backend.Backend`. — [server.go](https://github.com/charmbracelet/soft-serve/blob/main/cmd/soft/serve/server.go)
- **TUIOS** (Bubble Tea v2 + Wish v2 + Cobra/fang):
  - Binaries: `cmd/tuios` (main binary plus all subcommands) and `cmd/tuios-web` (browser server, a separate binary).
  - `internal/served` is "the per-connection model shared by the SSH and web servers".
  - `pkg/tuios` lets other Bubble Tea programs embed it.
  - — [TUIOS architecture](https://tuios.dev/docs/architecture)
- **cem `serve`** (`bennypowers.dev/cem/serve/tui`, Bubble Tea v2) runs a server goroutine next to the TUI:
  - The TUI model takes a `Callbacks` struct (`InitServer`, `RebuildManifest`, `OpenBrowser`, `Shutdown`). The docs say this is to avoid "importing serve package (which would create a cycle)".
  - A `Logger` buffers messages until `SetProgram(p)`, then forwards them with `p.Send()`, and it also broadcasts to WebSocket clients.
  - Message types include `ServerReadyMsg`, `ServerDoneMsg`, `OpenBrowserResultMsg`.
  - — [pkg.go.dev cem/serve/tui](https://pkg.go.dev/bennypowers.dev/cem/serve/tui)
- **Fang** is "a small, experimental library for batteries-included Cobra applications". It adds styled help and errors, automatic `--version`, a hidden `man` command, a `completion` command and themes. Entry point: `fang.Execute(ctx, rootCmd)`. Module `charm.land/fang/v2`, which depends on lipgloss v2. — [fang README](https://github.com/charmbracelet/fang), [fang go.mod](https://github.com/charmbracelet/fang/blob/main/go.mod)
- **CLI library status:** urfave/cli is at v3.14.0 (2026-10-02) and actively pushed. spf13/cobra's latest release is v1.10.2 (2025-12-04). — [urfave/cli releases](https://github.com/urfave/cli/releases), [cobra releases](https://github.com/spf13/cobra/releases)
- **A common pattern** per a 2026 comparison blog (secondary source): Cobra for top-level routing and flags, with the Bubble Tea TUI launched inside a specific subcommand. — [pistack.xyz CLI libraries comparison](https://www.pistack.xyz/posts/2026-06-22-go-cli-libraries-cobra-urfave-cli-bubble-tea-promptui/)
- **Opening a browser:** `github.com/pkg/browser` was last pushed 2024-01-02. `github.com/cli/browser` (the GitHub CLI's library) was pushed 2026-11-24. — GitHub API metadata for [pkg/browser](https://github.com/pkg/browser) and [cli/browser](https://github.com/cli/browser)
- **Running external commands from Bubble Tea:** v2 has `tea.ExecProcess(*exec.Cmd, ExecCallback)` and `tea.Exec`, which suspend the TUI while the process runs. A browser launch returns immediately, so a plain `tea.Cmd` that calls `browser.OpenURL` is enough. — [bubbletea exec.go](https://github.com/charmbracelet/bubbletea/blob/main/exec.go)

### Inferences
Suggested layout for this repo. Keep one module and one binary. The root `main.go` can stay to avoid a `cmd/` folder; for a single binary that is optional per go.dev.

```
main.go                 // subcommand switch: "" (tui) | serve | ci | export
internal/sonar/         // client, Issue, Gate, waitTask, readTaskFile (moved from main.go)
internal/report/        // toCodeQuality, writeMarkdown, filePath, Loc() (pure, easy to test)
internal/store/         // cached snapshot + Refresh(ctx); single writer (see section 5)
internal/tui/           // Bubble Tea model; depends on store, not on web
internal/web/           // http.Handler, templ components (*.templ + *_templ.go), static/ via embed.FS
```

Other points:
- **Subcommands with stdlib flag.** Keep the current flags, which are user-facing. Make `serve` a new `flag.NewFlagSet("serve", ...)` with `-addr 127.0.0.1:8080` and `-open`. Keep `-ci` and `-export` as flags on the root for backward compatibility. Moving to cobra+fang adds three or more dependencies for help styling only; worth it only if the command count grows.
- **Running the web UI from inside the TUI.** The TUI model receives a `func(ctx) (url string, err error)` callback, as in the cem pattern. That keeps `internal/tui` from importing `internal/web` and avoids an import cycle. Bind on `127.0.0.1:0` and read the real port from `net.Listener.Addr()`, so two instances don't clash.
- **Choosing an approach.** `serve` alone is simplest and works in CI or Docker. TUI-embedded is a convenience. Both reuse `web.NewHandler(store)`, so supporting both costs about 20 lines.

### Gaps
- No well-known open-source Go project was found that ships a Bubble Tea TUI plus an HTMX/templ web dashboard in one binary. Soft Serve (SSH TUI + HTTP git, no HTML dashboard), TUIOS (web via a separate binary) and cem (TUI around a dev server) are the closest. A search for "bubbletea" plus "templ" in the same go.mod was not run; GitHub code search needs authentication.
- No release or tag info was retrieved for cli/browser (its releases endpoint returned nothing). Pin by pseudo-version or check its tags.

## 3. Real projects with TUI + web, and Wish (TUI over SSH) as an alternative

### Takeaway
Soft Serve is the canonical Charm example: one `soft` binary, `soft serve` runs the SSH TUI, HTTP and git daemon over one shared backend, and `soft browse` is the local TUI. Wish v2 can serve this project's existing Bubble Tea model over SSH almost for free. It needs a PTY-capable SSH client and gives no clickable links, charts or sharing, so it complements a GOTH dashboard rather than replacing it.

### Cited Findings
- **Soft Serve:**
  - Layout: `cmd/soft/{serve,browse,admin,hook}` plus shared `pkg/backend`, `pkg/web`, `pkg/ssh`.
  - The serve command starts SSH, git daemon, HTTP and stats servers under one errgroup.
  - — [soft-serve tree](https://github.com/charmbracelet/soft-serve), [server.go](https://github.com/charmbracelet/soft-serve/blob/main/cmd/soft/serve/server.go)
- **Wish's bubbletea middleware:** "Each SSH session will get their own `tea.Program` with the SSH pty input and output connected", and window resizes are handled natively. Other middlewares are `activeterm` (require a PTY), `accesscontrol` and `logging`. Wish is built on gliderlabs/ssh and does not need OpenSSH. — [wish README](https://github.com/charmbracelet/wish)
- **Wish v2 example:**
  - Imports: `charm.land/bubbletea/v2`, `charm.land/wish/v2`, `charm.land/wish/v2/bubbletea`, `charm.land/ssh`.
  - Server: `wish.NewServer(wish.WithAddress(...), wish.WithHostKeyPath(".ssh/id_ed25519"), wish.WithMiddleware(bubbletea.Middleware(teaHandler), activeterm.Middleware(), logging.Middleware()))`.
  - The handler signature is `func(ssh.Session) (tea.Model, []tea.ProgramOption)`.
  - Shutdown uses `s.Shutdown(ctx)` on signal.
  - — [wish examples/bubbletea/main.go](https://github.com/charmbracelet/wish/blob/main/examples/bubbletea/main.go)
- **Apps built with Wish** (per the README): Soft Serve, Wishlist, VHS, pico.sh and others. — [wish README](https://github.com/charmbracelet/wish)
- **Bubbles v2 over SSH:** detecting a remote client's background colour requires `tea.RequestBackgroundColor`; `compat.HasDarkBackground()` "will not detect remote client backgrounds over SSH". — [bubbles UPGRADE_GUIDE_V2.md](https://github.com/charmbracelet/bubbles/blob/main/UPGRADE_GUIDE_V2.md)
- **TUIOS** serves the same Bubble Tea app over SSH (`internal/server`, Wish v2) and in a browser (`cmd/tuios-web`, using the `sip` transport). It is an example of "web UI = the TUI streamed to a browser" rather than a separate HTML UI. — [TUIOS architecture](https://tuios.dev/docs/architecture)

### Inferences
- **Wish for sonarqube-view.** It would need a host key on disk, a listening port and the module tree `charm.land/wish/v2` + `charm.land/ssh`. Every SSH session would call `sonar.Load` unless it reads from the shared `store`. The value for a team dashboard is low compared with a browser page anyone can open. Treat it as a "skip unless asked" option.
- **Current dependency compatibility.** Wish v2 requires Bubble Tea v2 (its example imports `charm.land/bubbletea/v2`), which is another reason to migrate first.

### Gaps
- No primary source was found for rclone's `ncdu` TUI plus `rcd --rc-web-gui` (tview-based, not Bubble Tea), so it was left out.

## 4. Testing Bubble Tea models (teatest / golden) and HTTP handlers (httptest) in one repo

### Takeaway
- **TUI:** test `Update()` directly as a pure function for most logic. Use `github.com/charmbracelet/x/exp/teatest/v2` (v2-compatible, still under `exp/`) for end-to-end and golden-output tests, with `tea.WithWindowSize` and `tea.WithColorProfile` for deterministic output.
- **Web:** test handlers and templ components with stdlib `net/http/httptest`.
- Both front ends sit on the same fake `sonar` client, for example an `httptest.Server` that serves canned SonarQube JSON. The existing `main_test.go` (121 lines) can move into `internal/sonar` and `internal/report`.

### Cited Findings
- **teatest v2 module and API:**
  - The v2 module lives at `github.com/charmbracelet/x/exp/teatest/v2`, requires `charm.land/bubbletea/v2`, and uses `github.com/charmbracelet/x/exp/golden` for golden files.
  - `NewTestModel(tb, m, ...TestOption)` creates the test model. Options include `WithInitialTermSize(x, y)` and `WithProgramOptions(...)`.
  - `WaitFor(tb, r, func([]byte) bool, WithDuration(d), WithCheckInterval(d))` polls for a condition; the defaults are 1s and 50ms.
  - `tm.Output()`, `tm.FinalModel(tb, WithFinalTimeout(d))`, `tm.FinalOutput(tb)` and `tm.WaitFinished(tb)` give access to output and final state.
  - — [teatest v2 go.mod](https://github.com/charmbracelet/x/blob/main/exp/teatest/v2/go.mod), [teatest.go](https://github.com/charmbracelet/x/blob/main/exp/teatest/v2/teatest.go)
- **Dependency note:** the teatest v2 `go.mod` still requires `charm.land/bubbletea/v2 v2.0.0-rc.1`. Go's minimal version selection uses the newer version the app requires. The package is still experimental (`exp/`). — [teatest v2 go.mod](https://github.com/charmbracelet/x/blob/main/exp/teatest/v2/go.mod)
- **Options for deterministic tests:** Bubble Tea v2's `WithColorProfile(p)` and `WithWindowSize(w, h)` are described as useful for testing. — [UPGRADE_GUIDE_V2.md](https://github.com/charmbracelet/bubbletea/blob/main/UPGRADE_GUIDE_V2.md), [options.go](https://github.com/charmbracelet/bubbletea/blob/main/options.go)

### Inferences
Test pyramid for this repo:
1. Pure `internal/report` and `internal/sonar` unit tests, with SonarQube faked by `httptest.NewServer`.
2. `tui` `Update()` table tests: send a `tea.KeyPressMsg{Code: 'j'}` and assert on the model's cursor or filter.
3. One teatest golden test per screen. Golden files live in `testdata/*.golden`; regenerate them with `go test ./internal/tui -update`, the golden package's flag.
4. `web` handler tests: `httptest.NewRecorder()` plus `handler.ServeHTTP`. Assert the status, the `HX-Request` partial-vs-full-page branch, and that the issue rows render.
5. A templ component can be rendered directly to a `bytes.Buffer` via `component.Render(ctx, &buf)`.

Golden files need `.gitattributes` `*.golden -text` on Windows, so CRLF conversion does not break ANSI output comparisons. This is a known teatest caveat but was not verified in this session.

### Gaps
- The teatest README and `-update` flag name were not fetched in this session. The flag comes from `x/exp/golden`; verify it before documenting.
- templ's own testing guidance and HTMX test patterns are out of scope here (another researcher covers GOTH).

## 5. Concurrency: a cached issue list shared by TUI and server, refresh, cancellation

### Takeaway
- **One owner of the cache:** a `store` that holds an immutable snapshot (`Gate`, `[]Issue`, `FetchedAt`, `Err`) behind `sync.RWMutex` or `atomic.Pointer[Snapshot]`. Only `store.Refresh(ctx)` writes it. Readers (TUI `Cmd`s, HTTP handlers) get the snapshot pointer and never mutate it.
- **Duplicate refreshes:** coalesce with `golang.org/x/sync/singleflight` or a "refresh in progress" flag. That way an `r` keypress and a web "Reload" button don't double-hit SonarQube.
- **Notifying the TUI of web-triggered refreshes:** call `p.Send(SnapshotMsg{...})`. `Send` is safe from other goroutines and is a no-op after exit.
- **Cancellation:** one root `signal.NotifyContext`, passed to `tea.WithContext(ctx)` and to `http.Server` via `BaseContext` and `Shutdown`.

### Cited Findings
- **`Program.Send` semantics:**
  - Send "messages to be injected from outside the program". It "will be a blocking operation" if the program hasn't started yet. It is "a no-op, so it's safe to send messages after the program has exited". The implementation selects on `p.ctx.Done()`.
  - `p.Quit()` is a safe no-op when the program has not started or has exited. `p.Kill()` skips the final render and makes `Run` return `ErrProgramKilled`.
  - — [bubbletea tea.go](https://github.com/charmbracelet/bubbletea/blob/main/tea.go)
- **Program options in v2:** `WithContext(ctx)` ("lets you specify a context in which to run the Program"), `WithoutSignalHandler()`, `WithoutRenderer()` (headless) and `WithFilter(func(Model, Msg) Msg)`. — [bubbletea options.go](https://github.com/charmbracelet/bubbletea/blob/main/options.go)
- **Signal handling:** v2.1.0 fixed "a signal goroutine deadlock", and v2.1.2 made terminal restoration more reliable after panics, errors and suspends. Both matter when an HTTP server goroutine shares the process. — [bubbletea releases](https://github.com/charmbracelet/bubbletea/releases)
- **Prior art for server-to-TUI messages:** cem buffers log messages until the `*tea.Program` exists (`SetProgram`), then forwards with `p.Send()`. This works around `Send` blocking before `Run` starts. — [pkg.go.dev cem/serve/tui](https://pkg.go.dev/bennypowers.dev/cem/serve/tui)
- **Prior art for lifecycle:** Soft Serve runs every server under `errgroup.WithContext(s.ctx)`, so one failing server cancels the others. — [soft-serve server.go](https://github.com/charmbracelet/soft-serve/blob/main/cmd/soft/serve/server.go)

### Inferences
Sketch for this repo. It applies the CLAUDE.md single-writer and idempotent-refresh rules.

```go
// internal/store
type Snapshot struct { Gate sonar.Gate; Issues []sonar.Issue; At time.Time; Err error }
type Store struct {
    load func(context.Context) (sonar.Gate, []sonar.Issue, error)
    cur  atomic.Pointer[Snapshot]
    sf   singleflight.Group
    onChange func(*Snapshot) // set to func(s){ p.Send(snapshotMsg{s}) } in TUI mode
}
func (s *Store) Get() *Snapshot { return s.cur.Load() }
func (s *Store) Refresh(ctx context.Context) *Snapshot {
    v, _, _ := s.sf.Do("r", func() (any, error) {
        g, is, err := s.load(ctx)
        snap := &Snapshot{g, is, time.Now(), err}
        if err != nil && s.cur.Load() != nil { snap = &Snapshot{s.cur.Load().Gate, s.cur.Load().Issues, s.cur.Load().At, err} } // keep last good data
        s.cur.Store(snap)
        if s.onChange != nil { s.onChange(snap) }
        return snap, nil
    })
    return v.(*Snapshot)
}
```

Wiring and behaviour:
- **TUI refresh.** The `r` key returns `func() tea.Msg { return snapshotMsg{store.Refresh(ctx)} }`. A web refresh triggers `onChange`, which calls `p.Send`. Only call `p.Send` after `p.Run` has started, or from inside `onChange` once the program is set.
- **HTTP refresh.** `POST /refresh` calls `store.Refresh(r.Context())`, then renders the table partial for HTMX. `GET /` reads `store.Get()` only, so page views never hit SonarQube.
- **Cancellation.** `ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)`. Pass it into `tea.NewProgram(m, tea.WithContext(ctx))`. Run the server with `srv := &http.Server{Addr: addr, Handler: h, BaseContext: func(net.Listener) context.Context { return ctx }}`. When the TUI exits, call `srv.Shutdown(shutdownCtx)`.
- **Context timeouts.** Give each SonarQube call a `context.WithTimeout`. The current `client.get` takes no `ctx`, so threading `ctx` through `get`, `waitTask`, `issues` and `gate` is a required refactor.
- **Singleflight and cancellation.** With `singleflight`, the first caller's `ctx` governs the shared fetch. If a browser tab closes mid-refresh, the TUI waiter also gets a cancelled result. To avoid that, run the load with `context.WithoutCancel(ctx)` plus its own timeout. `context.WithoutCancel` has been in the stdlib since Go 1.21.
- **Safe sharing.** `[]Issue` in a snapshot must be treated as read-only. The TUI's `shown` filter already builds a new slice, so sharing is safe if nothing sorts in place. Check `refresh()` in tui.go before sharing.

### Gaps
- Bubble Tea docs give no guidance on running an `http.Server` in the same process beyond `Send`/`WithContext`. The pattern above is inferred from the API docs plus Soft Serve and cem.
- Not verified: how `tea.WithContext` cancellation interacts with terminal restore on Windows (the user's host). Check manually with Ctrl+C while the server is busy.
