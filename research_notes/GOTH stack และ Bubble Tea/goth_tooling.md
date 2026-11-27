# GOTH stack tooling (Go + templ + HTMX + Tailwind CSS + Alpine.js), as of late November 2026

Context: small internal dashboard shipped as one Go binary, added to the existing Go 1.27 CLI `sonarqube-view`. Windows dev machine, GitLab CI, no Node.js if possible (pnpm only if Node turns out to be needed).

Note on dates: GitHub release pages list day and month without a year. The years below are inferred from the order of releases and from today's date (2026-11-27).

## 1. Current stable versions and notable recent changes

### Takeaway
templ is v0.3.1118 (still 0.x, no 1.0). htmx 4.0 went stable in Aug 2026 and is now at 4.0.2, but npm `latest` still points to 2.0.11, which htmx.org's quick start still uses. 4.0 becomes `latest` sometime in 2027. Tailwind is v4.3.5. Alpine is v3.17.5.

### Cited Findings
**templ (a-h/templ)**
- v0.3.1118 (12 Nov) is the latest. It added `ElseRange` to `IfExpression`, fixed parsing of if/for/switch in large files and a quadratic parsing case, and bumped `x/net` for HTML vulnerabilities — [templ releases](https://github.com/a-h/templ/releases)
- v0.3.1100 (26 Oct) is a security release. It tightens rules for mixed-case and dynamic attribute names, escapes `${ ... }` in JS template literals, fixes a formatter performance regression and an LSP issue with the Go module cache, and adds a warning for ambiguous component call syntax — [templ releases](https://github.com/a-h/templ/releases)
- v0.3.1070 (04 Oct) added experimental LSP support for Go files, `.templignore_fmt` and `.templignore_generate`, and Prettier formatting in the LSP. The `-cmd` flag of `templ generate --watch` now accepts shell commands, and Go comments are allowed inside HTML tag attributes — [templ releases](https://github.com/a-h/templ/releases)
- v0.3.1020 (10 May) added a `-check` flag and concurrent rendering of components. v0.3.1001 (28 Feb) added TLS support to the live-reload proxy — [templ releases](https://github.com/a-h/templ/releases)
- The templ CLI version must match the `github.com/a-h/templ` module version in go.mod. The docs warn that a mismatch can produce generated code that does not compile — [templ installation](https://templ.guide/quick-start/installation/)

**htmx (bigskysoftware/htmx)**
- 4.0.2 (18 Nov) is marked Latest on GitHub. It reverted a 4.0.1 workaround that broke swaps in Chrome 124-145 and removed the legacy `sse-*` and `ws-*` attributes. 4.0.1 shipped 01 Nov — [htmx releases](https://github.com/bigskysoftware/htmx/releases)
- 4.0.0 went stable on 28 Aug. It brought rewritten websocket/SSE extensions, morphing, focus restoration, an Alpine compatibility extension and a new Astro-based site. Betas ran from May to July. beta6 renamed `htmx:swap:finally` to `htmx:finally:swap` — [htmx releases](https://github.com/bigskysoftware/htmx/releases)
- The 2.x line is still getting releases: 2.0.11 on 01 Nov backported `<hx-partial>` from 4.0 and fixed OOB swaps on detached contexts — [htmx releases](https://github.com/bigskysoftware/htmx/releases)
- htmx.org says 4.0 is out but not yet tagged `latest` on npm, so 2.x users are not upgraded automatically. It becomes `latest` "at some point in 2027". The quick start pins 2.0.11 — [htmx.org](https://htmx.org/)
- htmx.org gives this CDN tag for 2.0.11: `https://cdn.jsdelivr.net/npm/htmx.org@2.0.11/dist/htmx.min.js`, integrity `sha384-2OatzQy1H+Zd/IIrjr1TcuDGqLXeHhbooAyJY1KdQMKnr4LZ22k31GBLdYKHmVjg` — [htmx.org](https://htmx.org/)
- Breaking changes from 2 to 4 ([htmx 4 migration guide](https://four.htmx.org/migration-guide-htmx-4/)):
  - Requests use `fetch()` instead of XHR, and this cannot be reverted.
  - Attribute inheritance is explicit: add `:inherited` to an attribute, or set `htmx.config.implicitInheritance = true` to restore the old behaviour.
  - Events are renamed to `htmx:phase:action` (for example `htmx:afterSwap` becomes `htmx:after:swap`).
  - 4xx/5xx responses are swapped by default. Only 204 and 304 are not swapped. Revert with `htmx.config.noSwap = [204, 304, '4xx', '5xx']`.
  - OOB swaps run after the main swap.
  - History no longer caches in localStorage; going back re-fetches the page.
  - Default timeout is 60 s (was 0).
  - `hx-disable` is renamed to `hx-ignore`, and `hx-disabled-elt` to `hx-disable`.
  - `hx-ext` is removed: you include extension scripts directly.
  - Request headers: `HX-Trigger` and `HX-Trigger-Name` are replaced by `HX-Source` (`tagName#id`). `HX-Target` uses the same format. `HX-Request-Type` (`full` or `partial`) is new, and core requests send `Accept: text/html`.
  - Response headers `HX-Trigger-After-Swap` and `HX-Trigger-After-Settle` are removed.

**Tailwind CSS**
- v4.3.5 (06 Nov) is Latest. v4.3.4 (02 Nov) fixed macOS code signing of the standalone binaries and Ruby/Pug class extraction. v4.3.3 (16 Jul) added `--watch --poll`. v4.3.2 (29 Jun) fixed a Windows crash in CLI `--watch` when an `@source` directory does not exist. v4.3.1 (12 Jun) added `--silent` and stopped the scanner from picking up the standalone CLI binary itself. v4.3.0 (08 May) added `@container-size`, scrollbar utilities and `zoom`. v4.2.3 (20 Apr): the standalone CLI honours `NODE_PATH` — [Tailwind releases](https://github.com/tailwindlabs/tailwindcss/releases)
- v4 is configured CSS-first: no `init` step and no `tailwind.config.js` needed — [search summary, Tailwind standalone CLI blog](https://tailwindcss.com/blog/standalone-cli)

**Alpine.js**
- v3.17.5 (20 Oct) is the latest. Its only change: x-cloak is no longer re-applied to rendered elements during morph. v3.17.4 (21 Sep) fixed mutation observer recovery after errors. v3.17.3 (14 Sep) fixed `$watch` and `x-modelable` firing after unwatch, made x-data skip `init()` during clone, and improved the CSP parser. v3.17.2 fixed CSP initialisation in sandboxed iframes — [Alpine releases](https://github.com/alpinejs/alpine/releases)

**Go**
- Go 1.27 release notes (August 2026) have no ServeMux, `tool`-directive or embed changes. net/http changes cover ALPN on user-provided connections, RFC 9218 priority for HTTP/2, `Server.MaxHeaderValueCount`, and automatic body draining when `Response.Body` is closed. `go fix` gains modernizers (`atomictypes`, `embedlit`, `slicesbackward`, `unsafefuncs`), and `waitgroup` is renamed to `waitgroupgo` — [Go 1.27 release notes](https://go.dev/doc/go1.27)

### Inferences
- For a new internal dashboard today there are two reasonable choices:
  - **htmx 2.0.11**: the documented default on htmx.org, the most tutorials and starters, and still maintained.
  - **htmx 4.0.x**: newer, but only about 3 months old and already had a Chrome-specific swap regression in 4.0.1.
- The project should pick one and pin it. Code written against one is not drop-in for the other (event names, inheritance, error-swap behaviour, request headers). For a small internal tool, 2.0.11 is the lower-risk default today. Choose 4.x if you want to avoid a migration in 2027.
- templ is still 0.x with frequent releases, some of them security fixes. Pin the version through the go.mod `tool` directive so the CLI and the module stay in sync.

### Gaps
- No official end-of-life date for htmx 2.x was found. htmx.org also gives no official CDN URL for 4.0.
- Exact years on release dates are inferred, not stated on the pages.

## 2. Tailwind v4 standalone CLI with .templ files, no Node

### Takeaway
Yes. The official standalone executable from GitHub releases runs without Node or npm. v4's automatic source detection scans every non-gitignored text file, which includes `.templ`. Add `@source` or `source(...)` to limit or extend the scan. Third-party JS plugins (e.g. daisyUI via npm) are the main thing lost without Node.

### Cited Findings
- The Tailwind CLI is available "as a standalone executable" for use without Node.js, from the GitHub releases page — [Tailwind CLI install](https://tailwindcss.com/docs/installation/tailwind-cli); [Standalone CLI blog](https://tailwindcss.com/blog/standalone-cli)
- The minimal input file is `@import "tailwindcss";`. The npm-based build command is `npx @tailwindcss/cli -i ./src/input.css -o ./src/output.css --watch`; the standalone binary takes the same `-i`/`-o`/`--watch`/`--minify` flags — [Tailwind CLI install](https://tailwindcss.com/docs/installation/tailwind-cli)
- Source detection treats files as plain text and matches class-like tokens, so class names must appear in full (no string concatenation). By default it scans everything except `.gitignore`d files, `node_modules`, binaries, CSS files and lock files — [Detecting classes](https://tailwindcss.com/docs/detecting-classes-in-source-files)
- Syntax ([Detecting classes](https://tailwindcss.com/docs/detecting-classes-in-source-files)):
  - Add a path: `@source "../path";`
  - Change the base path: `@import "tailwindcss" source("../src");`
  - Exclude a path: `@source not "../legacy";`
  - Scan only explicit sources: `@import "tailwindcss" source(none);`
  - Force-generate classes: `@source inline("{hover:,}bg-red-{50,{100..900..100},950}");`
- The base path defaults to the current working directory. Paths in `@source` are relative to the stylesheet — [Detecting classes](https://tailwindcss.com/docs/detecting-classes-in-source-files)
- Fixes relevant to Windows and standalone use:
  - v4.3.2 fixed a Windows `--watch` crash when an `@source` directory does not exist.
  - v4.3.1 stopped the standalone binary from scanning itself (relevant if the binary sits inside the repo).
  - v4.3.3 added `--watch --poll`.
  - [Tailwind releases](https://github.com/tailwindlabs/tailwindcss/releases)
- Without Node you cannot install third-party plugins — [search result summary; pytailwindcss / third-party READMEs](https://pypi.org/project/pytailwindcss). daisyUI documents a standalone setup separately — [daisyUI standalone](https://daisyui.com/docs/install/standalone/)
- templ's own docs use `npx --yes @tailwindcss/cli -i ./input.css -o ./assets/styles.css --minify --watch` in their live-reload Makefile, which assumes Node — [templ live reload](https://templ.guide/developer-tools/live-reload-with-other-tools/)

### Inferences
- Suggested `web/input.css`, using `source(none)` so generated `*_templ.go` files, the binary and `research_notes/` are not scanned:
  ```css
  @import "tailwindcss" source(none);
  @source "../internal/web";   /* folder that holds the .templ files */
  ```
- Scanning `_templ.go` files would also work, since they contain the same class strings, but it is redundant.
- Pin the binary version in a script, Makefile or CI job, e.g. download `tailwindcss-windows-x64.exe` or `tailwindcss-linux-x64` for v4.3.5 from GitHub releases. Do not commit the binary, or add it to `.gitignore`.
- Commit the built CSS, or build it in CI before `go build`, so the `embed` step has a file to include.

### Gaps
- The exact Windows asset filename could not be read from the releases page (assets were collapsed). From memory it is `tailwindcss-windows-x64.exe`; verify on the v4.3.5 release.
- Docs do not state whether `@source` accepts glob patterns in v4.3; only plain paths are shown.

## 3. Embedding htmx.min.js, alpine.min.js and the built CSS with embed.FS, vs CDN

### Takeaway
For a single-binary internal tool, vendor pinned copies of `htmx.min.js`, Alpine's `cdn.min.js` and the built CSS under a `static/` folder, then embed them with `//go:embed static`. In development, serve from disk so changes show up without rebuilding the binary.

### Cited Findings
- templ's docs tell you to serve the htmx JS file yourself and reference it with a script tag in `<head>` — [templ + htmx](https://templ.guide/server-side-rendering/htmx/)
- In development, serve assets from disk with `http.Dir` rather than an embedded `http.FS`, since the binary is not rebuilt when assets change. Also set `Cache-Control: no-store` in dev — [templ live reload](https://templ.guide/developer-tools/live-reload-with-other-tools/)
- CDN options:
  - htmx 2.0.11: the jsDelivr URL with SRI hash given in section 1 — [htmx.org](https://htmx.org/)
  - Alpine CSP build: `https://cdn.jsdelivr.net/npm/@alpinejs/csp@<version>/dist/cdn.min.js` — [Alpine CSP](https://alpinejs.dev/advanced/csp)

### Inferences (standard Go, not from a fetched source)
- Pattern:
  ```go
  //go:embed static
  var staticFS embed.FS
  sub, _ := fs.Sub(staticFS, "static")
  mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(sub)))
  ```
  `http.FileServerFS` has existed since Go 1.22.
- Switch between `os.DirFS("static")` and the embedded FS with a dev flag or build tag.
- Add a version string or content hash to asset URLs and set long `Cache-Control` in production.
- CDN is a poor fit here: an internal network may block it, it adds an external runtime dependency, and it complicates CSP.
- To get the files without npm, download the pinned dist files once, e.g. from `cdn.jsdelivr.net/npm/htmx.org@2.0.11/dist/htmx.min.js` and `cdn.jsdelivr.net/npm/alpinejs@3.17.5/dist/cdn.min.js`, and commit them.

### Gaps
- No official Go-specific embed guide from templ was fetched. The pattern above is standard library usage.

## 4. Dev workflow: templ watch + proxy, air, Tailwind watch, committing *_templ.go, the go.mod `tool` directive

### Takeaway
Pin templ with `go get -tool github.com/a-h/templ/cmd/templ@<ver>` and run it as `go tool templ`. For live reload, run several watchers in parallel:
- `go tool templ generate --watch --proxy=http://localhost:8080` (or `-cmd`)
- air for Go rebuilds
- the Tailwind binary with `--watch`
- `templ generate --notify-proxy` when CSS/JS change

templ's docs do not take a position on committing generated files.

### Cited Findings
- Installing as a project tool: `go get -tool github.com/a-h/templ/cmd/templ@latest`, then run `go tool templ`. Both this and `go install` require Go 1.24+ — [templ installation](https://templ.guide/quick-start/installation/)
- The Docker image `ghcr.io/a-h/templ` should be pinned to the go.mod module version — [templ installation](https://templ.guide/quick-start/installation/)
- Official live-reload recipe ([templ live reload](https://templ.guide/developer-tools/live-reload-with-other-tools/)):
  - templ watcher: `templ generate --watch --proxy="http://localhost:8080" --open-browser=false`
  - Go rebuilds: air pinned via `go run github.com/air-verse/air@v1.63.0`, building to `tmp/bin/main`
  - Reload trigger: a second air process runs `templ generate --notify-proxy` with `--build.bin "true"` when `assets/` CSS/JS change
  - Runner: `make -j5 live/templ live/server live/tailwind live/esbuild live/sync_assets`
- `templ generate --watch -cmd` accepts shell commands (v0.3.1070). The proxy supports TLS (v0.3.1001). The `-check` flag was added in v0.3.1020 — [templ releases](https://github.com/a-h/templ/releases)
- The templ FAQ page does not discuss committing generated files — [templ FAQ](https://templ.guide/faq/). The installation page's Docker example runs `templ generate` during the build — [templ installation](https://templ.guide/quick-start/installation/)

### Inferences
- Committing `*_templ.go` makes `go build` / `go install` work without the templ CLI and keeps GitLab CI simple. The cost is generated diffs in MRs.
- Not committing requires `go tool templ generate` before every build. Either way, add a CI step that runs `go tool templ generate` and then `git diff --exit-code`, so stale output fails the pipeline.
- Because the `tool` directive pins the CLI to the same module version, CI and every dev machine generate identical code.
- On Windows, GNU `make -j` and `--build.bin "true"` need Git Bash/WSL or replacements. Options:
  - A small Go or PowerShell runner.
  - `templ generate --watch -cmd "go run ."` with Tailwind `--watch` in a second terminal; this avoids air entirely.
  - air's Windows config (bin `tmp\\main.exe`).
- Tailwind v4.3.3+ `--poll` can help if file events are unreliable on network or WSL paths.

### Gaps
- No primary source found that recommends for or against committing `_templ.go`. This is a team choice.
- No Windows-specific templ live-reload docs were found.

## 5. Routing: stdlib ServeMux vs chi/echo; HX-Request and partials; templ fragments

### Takeaway
Go 1.22+ `ServeMux` with method and wildcard patterns (`GET /issues/{key}`) is enough for a small HTMX dashboard. For partials, either check `HX-Request: true` and render a smaller component, or use templ fragments (`@templ.Fragment("name")` + `templ.WithFragments`). Under htmx 4 you can also read `HX-Request-Type: partial`.

### Cited Findings
- Fragments: mark part of a template with `@templ.Fragment("name")`; nesting is allowed and a typed key avoids name clashes. `templ.Handler(c, templ.WithFragments("name"))` runs the whole template but writes only that fragment. `templ.RenderFragments(ctx, w, c, "name")` does the same outside a handler. The official example chooses the fragment from a `?template=` query parameter, not from `HX-Request` — [templ fragments](https://templ.guide/syntax-and-usage/fragments/)
- templ's htmx example returns the full page and uses `hx-select="#countsForm"` plus `hx-swap="outerHTML"` to pick the element on the client. This is the "no partial endpoint" approach — [templ + htmx](https://templ.guide/server-side-rendering/htmx/)
- In htmx 4, `HX-Request-Type` (`full`/`partial`) is new, `HX-Target`/`HX-Source` use `tagName#id`, and `HX-Trigger`/`HX-Trigger-Name` are gone — [htmx 4 migration](https://four.htmx.org/migration-guide-htmx-4/)
- Go 1.27 made no ServeMux changes — [Go 1.27 release notes](https://go.dev/doc/go1.27)

### Inferences
- Handler sketch:
  ```go
  mux.HandleFunc("GET /issues", func(w http.ResponseWriter, r *http.Request) {
      list := views.IssueTable(issues)
      if r.Header.Get("HX-Request") == "true" { list.Render(r.Context(), w); return }
      views.Page(list).Render(r.Context(), w)
  })
  ```
- When the same URL can return a partial or a full page, set `Vary: HX-Request`, so the browser cache and back-navigation do not show a fragment as a full page.
- chi or echo add little for a small app on Go 1.22+. Middleware can be plain `func(http.Handler) http.Handler` chains. ServeMux pattern routing (method prefix, `{name}`, `{path...}`, `r.PathValue`) is from the Go 1.22 release notes, which were not re-fetched here.
- With htmx 4 swapping 4xx/5xx bodies by default, error handlers should return a small HTML error component, not a full error page.

### Gaps
- The Go 1.22 release notes and the ServeMux docs were not fetched in this session.

## 6. Known pitfalls: Alpine + HTMX, htmx inheritance, CSP, templ formatting/LSP

### Takeaway
The main issues:
- Alpine state is lost or re-initialised when htmx swaps the DOM around it. htmx 4 ships an Alpine compatibility extension; Alpine 3.17.5 fixed x-cloak during morph.
- htmx 4 makes attribute inheritance opt-in (`:inherited`).
- A strict CSP needs the Alpine CSP build (which forbids arrow functions, template literals and globals in expressions) and, on htmx 4, the `hx-csp` extension or a nonce.
- templ does not sanitise `hx-vals`, `hx-headers`, `hx-vars` or `hx-trigger` filters.

### Cited Findings
**Alpine + htmx**
- htmx 4 provides the `hx-alpine-compat` extension "to run htmx alongside Alpine.js without conflicts" — [htmx 4 migration](https://four.htmx.org/migration-guide-htmx-4/); the 4.0.0 release notes list an Alpine compatibility extension — [htmx releases](https://github.com/bigskysoftware/htmx/releases)
- Alpine v3.17.5 stopped re-applying x-cloak to rendered elements during morph. v3.17.4 fixed mutation observer recovery after errors — [Alpine releases](https://github.com/alpinejs/alpine/releases)

**Inheritance**
- htmx 4: inheritance is explicit (`hx-confirm:inherited`, `:append`), or restore the old behaviour with `htmx.config.implicitInheritance = true` — [htmx 4 migration](https://four.htmx.org/migration-guide-htmx-4/)
- htmx 1 to 2 changes ([htmx 2 migration](https://htmx.org/migration-guide-htmx-1/)):
  - Extensions moved out of core.
  - `hx-on` switched to the `hx-on:` kebab-case form.
  - DELETE sends params in the body.
  - `selfRequestsOnly` defaults to true.
  - IE is dropped.

**CSP**
- Alpine CSP build ([Alpine CSP](https://alpinejs.dev/advanced/csp)):
  - Package `@alpinejs/csp`; use it when `script-src` has no `'unsafe-eval'`.
  - Supported in expressions: literals, comparisons, ternaries, simple assignments, method calls.
  - Not supported: property assignment, arrow functions, destructuring, template literals, spread, globals (`window`, `Math`, `JSON`), `x-html`.
  - Move logic into `Alpine.data()`.
- htmx 4 CSP support: the `hx-csp` extension, `inlineScriptNonce`, and indicator CSS via Constructable Stylesheets (`inlineStyleNonce` removed) — [htmx 4 migration](https://four.htmx.org/migration-guide-htmx-4/)
- templ sanitises `hx-on` attributes only. `hx-vals`, `hx-headers`, `hx-vars` and `hx-trigger` filters can execute JS and are not sanitised. Use `templ.JSONString` for `hx-vals`, and `templ.JSFuncCall` for dynamic `hx-on` — [templ + htmx](https://templ.guide/server-side-rendering/htmx/)
- templ v0.3.1100 tightened mixed-case and dynamic attribute names and escapes `${}` in JS template literals (security) — [templ releases](https://github.com/a-h/templ/releases)

**templ formatting and LSP**
- v0.3.1070 added `.templignore_fmt`, Prettier formatting in the LSP and experimental Go-file LSP. v0.3.1100 fixed a formatter performance regression and an LSP issue with the Go module cache — [templ releases](https://github.com/a-h/templ/releases)

### Inferences (from general knowledge, not fetched this session; verify)
- Alpine's MutationObserver initialises `x-data` elements that htmx inserts, so no manual `Alpine.initTree` is usually needed after a swap. The common bug is the opposite: swapping an element that holds Alpine state, which resets it.
- Keep Alpine-stateful wrappers outside `hx-target`, or use morph swaps (idiomorph in htmx 2; built-in `innerMorph`/`outerMorph` in htmx 4) with the Alpine morph plugin.
- htmx 2 already had `htmx.config.disableInheritance` and `hx-inherit`. Not verified in this session.
- The standard Alpine build needs `'unsafe-eval'`. For an internal tool, a pragmatic CSP is `script-src 'self'` with the Alpine CSP build and vendored files, with no inline scripts.
- The templ VS Code extension and `go tool templ fmt` should use the same pinned version as the `tool` directive.

### Gaps
- The `four.htmx.org` Alpine-compat extension page returned 404, so its exact file name and behaviour are unconfirmed.
- No primary source for htmx 2 `disableInheritance` was fetched.

## 7. Starter templates and example repos

### Takeaway
Several GOTH starters exist. The newest that target Tailwind v4 are PauloHFS/goth (March 2026, templ 0.3.x, HTMX 2.x, Tailwind v4, Alpine, SQLite) and CloudParallax/parallax (Fiber v3). Piszmog/go-htmx-template is a frequently recommended reference. anthdm/gothstarter and atridadl/goth.stack are older or likely stale. None was found targeting htmx 4.

### Cited Findings
- PauloHFS/goth: templ 0.3.x, HTMX 2.x, Tailwind v4, Alpine.js, SQLite, OAuth2; MIT; published Mar 4, 2026 — [pkg.go.dev](https://pkg.go.dev/github.com/PauloHFS/goth)
- Piszmog/go-htmx-template: templ, sqlc, Playwright E2E tests, Tailwind — [GitHub](https://github.com/Piszmog/go-htmx-template). A DEV article recommends it as a clean reference — [DEV](https://dev.to/royce_fabbd83cb268312e928/best-go-htmx-saas-starter-kits-2026-5987)
- CloudParallax/parallax: Fiber v3, HTMX, Tailwind v4, templ, air — [GitHub](https://github.com/CloudParallax/parallax)
- grindlemire/gothem-stack — [pkg.go.dev](https://pkg.go.dev/github.com/grindlemire/gothem-stack)
- atridadl/goth.stack: created January 2024, DaisyUI — [ecosyste.ms](https://awesome.ecosyste.ms/projects/github.com%2Fatridadl%2Fgoth.stack)
- anthdm/gothstarter: listing last synced about a year ago, possibly stale — [ecosyste.ms](https://awesome.ecosyste.ms/projects/github.com%2Fanthdm%2Fgothstarter)
- gopherine/go-htmx-tailwind-vite-starter uses Vite, so it needs Node — [GitHub](https://github.com/gopherine/go-htmx-tailwind-vite-starter)

### Inferences
- For `sonarqube-view`, copying a starter adds more than it saves (auth, DB, Fiber). The official templ docs plus about 5 files are enough:
  - a `web/` package with `.templ` files
  - `static/` with vendored JS and built CSS
  - `input.css`
  - `embed.go`
  - one `serve` subcommand on the existing CLI
- Use the starters as references only.

### Gaps
- Commit activity and maintenance status of each starter were not checked (no repo pages fetched beyond search results).
- Most starters likely use `npx` for Tailwind; none was confirmed to use the standalone binary.
