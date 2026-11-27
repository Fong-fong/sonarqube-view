# Code-quality issue dashboard: UI patterns, SonarQube Web API, GOTH trade-offs (as of 2026-11-27)

Context: `sonarqube-view` (Go) already calls `/api/issues/search`, `/api/qualitygates/project_status` and `/api/ce/task` (waits on `ceTaskId` from `.scannerwork/report-task.txt`), and renders a static report with `html/template` (see `D:/SCRIPT/sonarqube-view/main.go`, lines ~11, 99, 269, 314).

## HTMX patterns for data tables, and where Alpine.js fits better

### Takeaway
Active search (`hx-trigger="input changed delay:500ms, ..."` + `hx-target` on a `<tbody>` + `hx-indicator`) is the canonical server-side filter pattern. htmx 4.0 shipped on 2026-08-28 and changes several defaults a table dashboard relies on (opt-in inheritance, error responses now swap, OOB swaps run after the main swap, no history snapshot cache), so pin a major version deliberately.

### Cited Findings
- Active search example uses `hx-post="/search"`, `hx-trigger="input changed delay:500ms, keyup[key=='Enter'], load"`, `hx-target="#search-results"` (a `<tbody>`), `hx-indicator=".htmx-indicator"`. `changed` skips requests when the value did not change (for example arrow keys), `delay` debounces, `load` fills the table on page load — [htmx active search](https://htmx.org/examples/active-search/)
- htmx 4.0.0 released 2026-08-28. The announcement says that for users it is "almost identical to htmx 2" — [htmx 4.0.0 announcement](https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released); secondary coverage: [InfoQ](https://www.infoq.com/news/2026/09/htmx-4-released/), [OpenReplay](https://blog.openreplay.com/htmx-4-0-release/)
- 2.x stays the npm `latest` tag until early 2027; ask for 4.x explicitly. A migration CLI checks for removed attributes, old event names and inheritance patterns — [search summary of htmx 4 release/docs](https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released)
- htmx 2 docs pages still reference htmx 2.0.11 — [htmx docs](https://htmx.org/docs/#security)
- htmx 4 breaking changes that matter for a table (all from [What's new in htmx 4](https://four.htmx.org/whats-new-in-htmx-4)):
  - Inheritance is opt-in: `hx-target:inherited`, `hx-include:inherited:append`; restore the old behaviour with `htmx.config.implicitInheritance = true`.
  - The main content swaps first, then `hx-swap-oob` and `<hx-partial>` elements in document order. OOB counters (for example "42 issues" badge, facet counts) must not depend on DOM the main swap creates.
  - Every response swaps except 204/304, so a 4xx/5xx HTML fragment replaces the target. Per-code handling uses `hx-status:422`; restore the old behaviour with `htmx.config.noSwap = [204, 304, '4xx', '5xx']`.
  - No localStorage/sessionStorage history snapshot: Back re-fetches. Optional `hx-history-cache` extension; `hx-history` attribute removed.
  - All requests use `fetch()`; `htmx.config.mode` (default `'same-origin'`) replaces `selfRequestsOnly`; `htmx:xhr:*` events removed.
  - `hx-delete` no longer includes enclosing form inputs (add `hx-include="closest form"`); `defaultTimeout` is now 60000 ms.
- `hx-push-url="true"` still exists in 4.x. A pushed URL must return a full page when opened directly. `HX-Push-Url` response header unchanged; event `htmx:pushedIntoHistory` renamed to `htmx:after:history:push` — [htmx 4 history docs](https://four.htmx.org/docs/features/history), [What's new](https://four.htmx.org/whats-new-in-htmx-4)
- Alpine CSP build restricts expressions: no property assignment like `user.name = ...` in handlers, no arrow functions, destructuring, template literals or spread, no globals (`console`, `document`, `window`, `Math`, `JSON`), no `x-html`. It now supports object/array literals, ternaries, `count++` and method calls like `items.push()`. Put logic in `Alpine.data()` components with getters — [Alpine CSP](https://alpinejs.dev/advanced/csp)

### Inferences
- Pattern for the issue table: one `<form id="filters" hx-get="/issues" hx-target="#rows" hx-push-url="true" hx-trigger="change, input changed delay:300ms from:input[name=q]">` holding severity/quality/rule/file selects and a search box. The server reads the same query string for a full-page load and an htmx partial (check the `HX-Request` header). Then every filter state is a shareable URL, which htmx 4 requires anyway.
- Sorting: column headers as `<a hx-get="/issues?sort=..." hx-include="#filters">`, or a hidden `sort` input in the form. Pagination: "Load more" or a last row with `hx-trigger="revealed"` and `hx-swap="afterend"` (the htmx click-to-load and infinite-scroll examples; not re-fetched this session). Map to SonarQube `p`/`ps` and stop at the 10,000 cap (see below).
- Counters (total, per-severity facet counts, gate badge): return them as `hx-swap-oob` fragments in the same response as the rows. Each one is a standalone `id` target, so the htmx 4 ordering change does not break them.
- Alpine fits state that never needs the server: expanding a row, a detail drawer's open/closed flag, a column-visibility toggle, copy-to-clipboard of `path:line` or a generated "fix this" prompt. HTMX fits anything that needs SonarQube data: lazily loading the drawer body (rule description + code snippet) with `hx-get="/issues/{key}/detail" hx-trigger="intersect once"` or on open.
- Under the Alpine CSP build, `navigator.clipboard.writeText(...)` inline is not allowed (globals blocked), so copy needs an `Alpine.data('copy', ...)` component.
- The existing app needs no SPA state: TUI keys `s` (filter severity), `e` (export), `r` (reload) map to a filter select, a download link (`/export.md`), and a reload button/poll.

### Gaps
- I did not re-fetch the htmx 4 `hx-indicator` docs. The What's new page does not cover it, apart from indicator CSS now using Constructable Stylesheets.
- I did not fetch the infinite-scroll/click-to-load example pages this session, so the attribute specifics above come from general knowledge.

## Live refresh and waiting on SonarQube Compute Engine tasks

### Takeaway
Polling is enough for a single-project internal dashboard, and htmx 4's `hx-ptag` makes unchanged polls cheap. SSE (rewritten in htmx 4 as `hx-sse`) only pays off if the server already watches CE tasks and pushes "analysis finished". The existing `/api/ce/task` wait loop can drive either one.

### Cited Findings
- htmx 4 adds an `hx-ptag` extension. The server returns an `HX-PTag` header (for example `"v42"`), and unchanged polls are skipped — [What's new in htmx 4](https://four.htmx.org/whats-new-in-htmx-4)
- The SSE and WebSocket extensions were rebuilt for htmx 4. Connection attributes are namespaced (SSE uses `hx-sse:connect`), and the extension takes over `text/event-stream` responses and streams messages into the DOM. Upgrade guide at `/extensions/hx-sse#upgrading-from-htmx-2x` — [htmx 4 announcement/SSE docs via search](https://four.htmx.org/announcements/2026-08-28-htmx-4.0.0-is-released), [What's new](https://four.htmx.org/whats-new-in-htmx-4)
- An HTMX + templ user found that the same templ component serves both the first render and periodic refreshes, with no loading placeholder — [Tom Elliott, "My 6 months with the GoTH stack" (2025-03-14)](https://thefridaydeploy.substack.com/p/my-6-months-with-the-goth-stack-building)
- `sonarqube-view` already polls `/api/ce/task?id=<ceTaskId>` (read from `report-task.txt`) and treats `IN_PROGRESS` as not done — `D:/SCRIPT/sonarqube-view/main.go` line 99, `main_test.go` lines 22-24

### Inferences
- Simplest live view: wrap the gate badge and summary in `<div hx-get="/summary" hx-trigger="load, every 30s" hx-swap="outerHTML">`. The server stores the last analysis date or CE task id and returns `HX-PTag`, or 204 when nothing changed. In htmx 2, return 286 to stop polling; that code was not re-verified for 4.
- To show "analysis running → done", poll `/api/ce/component?component=<key>` (queue + current task) or `/api/ce/task?id=` from the dashboard backend, not from the browser. The token stays server-side and one Go goroutine polls for all browser tabs (single writer).
- SSE only makes sense if the Go server already runs that goroutine. Even then, an SSE event that triggers `hx-get` of the table is simpler than streaming the table itself.

### Gaps
- I did not verify the exact htmx 4 `hx-sse` attribute syntax (connect, named event swap, reconnect backoff). The SSE docs URL returned 404 when fetched.
- `/api/ce/component`, `/api/ce/activity` and `/api/project_analyses/search` parameters and permissions were not verified against source this session. The Community Build in-product API docs (help → Web API) are the authority — [SonarQube Community Build Web API](https://docs.sonarsource.com/sonarqube-community-build/extension-guide/web-api)

## SonarQube Community Build Web API for a dashboard

### Takeaway
Everything a dashboard needs is in v1 (`/api/...`): issue search with facets, rule detail, raw source, transitions, gate and measures. Use `issueStatuses` and `impactSeverities`/`impactSoftwareQualities` going forward. `severities`/`types` were deprecated in 10.4 and then un-deprecated in 10.8, so both work. Issue search caps at 10,000 results.

### Cited Findings
- Auth: user token as `Authorization: Bearer <token>`. Responses include `SonarQube-Authentication-Token-Expiration`. POST bodies should be form data (`application/x-www-form-urlencoded`). API docs are in-product (help button). "Web API V2 will gradually replace" v1 as endpoints get deprecated — [Community Build Web API](https://docs.sonarsource.com/sonarqube-community-build/extension-guide/web-api)
- `/api/measures/component` (metrics such as coverage, duplications, ratings). Metric keys come from `/api/metrics` — [Community Build Web API](https://docs.sonarsource.com/sonarqube-community-build/extension-guide/web-api)
- `/api/issues/search` (from [SearchAction.java, master](https://raw.githubusercontent.com/SonarSource/sonarqube/master/server/sonar-webserver-webapi/src/main/java/org/sonar/server/issue/ws/SearchAction.java)):
  - Default page size 100; max is `SearchOptions.MAX_PAGE_SIZE` (500 in practice, widely reported).
  - New params: `impactSeverities`, `impactSoftwareQualities`, `cleanCodeAttributeCategories` (10.2), `issueStatuses` (10.4), `prioritizedRule` (10.6), `complianceStandards` (2025.6), `fromSonarQubeUpdate` (2025.5).
  - Deprecated: `statuses` and `resolutions` (10.4, use `issueStatuses`); `componentKeys` renamed `components` (10.2); `sansTop25` (10.0); `sinceLeakPeriod` removed (10.0). `CONFIRMED` issueStatus deprecated in 10.4.
  - `severities`/`types` and the `severity`/`type` response fields were deprecated in 10.4 and un-deprecated in 10.8. 10.8 added `INFO` and `BLOCKER` impact severities.
  - Response fields: `impacts`, `cleanCodeAttribute`, `cleanCodeAttributeCategory` (10.2), `issueStatus` (10.4, replaces `status`+`resolution`), `quickFixAvailable` (9.2), `ruleDescriptionContextKey` (9.6, also an `additionalFields` value), `internalTags` (2025.5). 9.8 deprecated the top-level `total`, `p`, `ps` in favour of the `paging` object.
  - Facets: `issueStatuses`, `impactSeverities`, `impactSoftwareQualities`, `cleanCodeAttributeCategories`, `rules`, `files`, `directories`, `languages`, `tags`, `author`, `assignees`, `severities`, `types`, plus security-standard facets. Use them for the counters and filter dropdowns in one call (`facets=...&ps=1`).
- Valid `issueStatuses` values in practice: OPEN, CONFIRMED, FALSE_POSITIVE, ACCEPTED, FIXED. A forum user notes the docs lagged — [community thread](https://community.sonarsource.com/t/status-vs-issuestatus-in-issues-search-api-response/116184)
- 10,000-result cap: Elasticsearch-backed, and `p` beyond it fails with "Can return only the first 10000 results". Official advice is to split queries with narrower filters (by facet value, date, file). The internal `/api/issues/pull` (since 9.5) bypasses it but is undocumented and unstable — [community: cannot get more than 10000](https://community.sonarsource.com/t/cannot-get-more-than-10000-results-through-web-api/3662), [community: how to get more than 10000](https://community.sonarsource.com/t/how-to-get-more-than-10000-results-through-web-api/2951)
- A 2026 Community Build (26.4) report says `resolutions=A,B,C` silently returns `total=0` for valid values. This is another reason to move to `issueStatuses` — [community thread](https://community.sonarsource.com/t/web-api-api-issues-search-resolutions-a-b-c-silently-returns-total-0-for-valid-values-ce-26-4/181703)
- `/api/issues/do_transition` (from [DoTransitionAction.java](https://raw.githubusercontent.com/SonarSource/sonarqube/master/server/sonar-webserver-webapi/src/main/java/org/sonar/server/issue/ws/DoTransitionAction.java)):
  - POST only; params `issue`, `transition`. Needs authentication plus Browse on the project.
  - `accept`, `wontfix`, `falsepositive` need the **Administer Issues** permission; hotspot transitions need Administer Security Hotspot.
  - Transitions: confirm, unconfirm, reopen, resolve, falsepositive, wontfix, accept (+ hotspot `resolveasreviewed`, `resetastoreview`). 10.4 added `accept` and deprecated wontfix/confirm/unconfirm in favour of it.
- `/api/rules/show?key=<rule>` (from [rule ShowAction.java](https://raw.githubusercontent.com/SonarSource/sonarqube/master/server/sonar-webserver-webapi/src/main/java/org/sonar/server/rule/ws/ShowAction.java)):
  - Use `descriptionSections` (9.5+; sections may carry a `context`). `htmlDesc` is no longer returned since 2025.1.
  - `contextKey` param (2026.5) filters sections to match the issue's `ruleDescriptionContextKey`.
  - Description fields are obfuscated for anonymous users since 2026.2, so the dashboard must call with a token.
  - Other fields: `impacts`, `cleanCodeAttribute`, `educationPrinciples`.
  - Section content is HTML from the server. Render it inside `hx-disable` and sanitize it, or trust it explicitly as SonarQube output.
- `/api/sources/raw?key=<fileKey>` — public, since 5.0, `text/plain` whole file, needs See Source Code (CODEVIEWER) permission — [RawAction.java](https://raw.githubusercontent.com/SonarSource/sonarqube/master/server/sonar-webserver-webapi/src/main/java/org/sonar/server/source/ws/RawAction.java)
- `/api/sources/lines?key=&from=&to=` — returns JSON per line (code, SCM author/revision/date, coverage, `isNew`) but is marked **internal**. Same CODEVIEWER permission — [LinesAction.java](https://raw.githubusercontent.com/SonarSource/sonarqube/master/server/sonar-webserver-webapi/src/main/java/org/sonar/server/source/ws/LinesAction.java)
- Monitor deprecated API usage via `api/system/logs?name=deprecation` (admin). The in-product docs hide deprecated items behind "Show Deprecated API" — [search summary of SonarSource docs/community](https://docs.sonarsource.com/sonarqube-server/2026.1/server-update-and-maintenance/maintenance/deprecations/monitoring-api-deprecation)

### Inferences
- Code snippet for the detail panel: fetch `/api/sources/raw` (public, stable), slice `line-5..line+5` server-side, and cache per file+analysis. This avoids depending on internal `/api/sources/lines`. Escape the code in templ; it auto-escapes.
- Issue `key` → `textRange.startLine/endLine` and `flows` give highlight ranges. `component` is the file key for `sources/raw`.
- `do_transition` is the only write. Most tokens used by a CI-oriented tool lack Administer Issues, so either hide the "false positive" button unless the token can do it, or make it opt-in (`-allow-write`). The 403 must render as a fragment (htmx 4 swaps errors by default).
- The 10,000 cap matters only for huge projects. Show "showing first 10,000 — narrow filters" instead of splitting queries in a UI.
- Multi-project list: `/api/projects/search` needs admin rights on many installs. `/api/components/search?qualifiers=TRK` is the usual read-only alternative. Not verified this session; see Gaps.

### Gaps
- I did not verify `/api/projects/search`, `/api/components/search`, `/api/measures/component` params and permissions, or `/api/qualitygates/project_status` changes, against source this session. next.sonarqube.com/web_api now redirects to a SonarQube Cloud marketing page, so the public live API browser was unavailable.
- I did not find which v1 endpoints the Community Build has already replaced with v2 equivalents for issues, rules or sources. None of the endpoints above showed a removal date.
- `MAX_PAGE_SIZE` = 500 is not visible in the fetched file. It is widely reported but unconfirmed here.

## Security for an internal dashboard holding a SonarQube token

### Takeaway
Keep the token in the Go process and only ever proxy rendered HTML. Bind 127.0.0.1 by default. Protect the one POST (`do_transition`) with a CSRF token sent through `hx-headers`. Use a nonce-based CSP with templ's `WithNonce`, the Alpine CSP build, and htmx's CSP-safe config: `allowEval=false` in htmx 2, the `hx-csp` extension in htmx 4.

### Cited Findings
- htmx: escape all user content; use `hx-disable` on containers holding raw or third-party HTML. Send CSRF tokens with `hx-headers` on `<html>`/`<body>`; token generation and checks are the backend's job. Example CSP `default-src 'self'` layered with `htmx.config.selfRequestsOnly` (default true). `htmx.config.allowEval=false` disables trigger filters (for example `keyup[key=='Enter']`), `hx-on:` and `js:` values — [htmx docs: security](https://htmx.org/docs/#security)
- htmx 4: `allowEval` and `allowScriptTags` removed. A new `hx-csp` extension targets strict CSP; `inlineScriptNonce` config for inline scripts; indicator CSS uses Constructable Stylesheets, so `inlineStyleNonce` was removed. Requests are same-origin by default (`htmx.config.mode`) — [What's new in htmx 4](https://four.htmx.org/whats-new-in-htmx-4)
- templ: `templ.WithNonce(ctx, nonce)` puts a nonce on the context, and templ adds it to the script tags it renders. The example middleware sets `Content-Security-Policy: script-src 'nonce-...'`. Generating a secure random nonce is the developer's job — [templ CSP guide](https://templ.guide/security/content-security-policy)
- Alpine CSP build avoids `unsafe-eval` (install `@alpinejs/csp`) at the cost of the expression limits listed above — [Alpine CSP](https://alpinejs.dev/advanced/csp)
- SonarQube: send POSTs as form data, not query params; Bearer tokens carry an expiry header — [Community Build Web API](https://docs.sonarsource.com/sonarqube-community-build/extension-guide/web-api)

### Inferences
- Defaults: `-listen 127.0.0.1:8080`. Refuse a non-loopback bind unless a flag is given, and warn that the token is exposed to anyone who can reach the port. The token stays in env (`SONAR_TOKEN`), is never rendered into HTML or JS, and is never logged.
- The trigger filter `keyup[key=='Enter']` from the active-search example needs eval in htmx 2. Under strict CSP, drop it (`input changed delay:...` is enough) or move it into the `hx-csp` setup in htmx 4.
- CSRF: on loopback with no cookies and no session, cross-site POSTs still reach `127.0.0.1` (DNS rebinding and plain form posts). Check `Host`/`Origin` against the bind address and require a per-process random token in an `X-CSRF-Token` header (via `hx-headers`). Go 1.25 `net/http.CrossOriginProtection` (Sec-Fetch-Site/Origin check) may cover most of this; not verified this session.
- Serve htmx/Alpine as embedded files (`//go:embed`) from 'self', not a CDN. That keeps CSP at `script-src 'self' 'nonce-…'` and makes the tool work offline.
- Rule descriptions are HTML from SonarQube. Render them inside an element with `hx-disable` and treat them as trusted only because the server is yours; or sanitize them with bluemonday.

### Gaps
- I did not verify the exact htmx 4 `hx-csp` extension options or the Go `CrossOriginProtection` API.

## Trade-offs: GOTH vs the existing static html/template report or one embedded HTML+JS page

### Takeaway
For one project, read-mostly issues and a single optional write, GOTH buys type-checked components and partial swaps. It costs a code-generation step (`templ generate`), a Tailwind build step and two JS libraries. The cheapest upgrade with most of the value is: keep `html/template`, add `net/http` handlers that return the same table template filtered server-side, and embed htmx (+ optional Alpine) plus a hand-written CSS file. Move to templ/Tailwind only if the UI grows to many components.

### Cited Findings
- Pros reported after 6 months of templ+Tailwind+HTMX: templ components compose like functions, Tailwind has a large example library, clear docs, and one component renders both the first page and refreshes. Cons: live reload needs a "complicated Makefile"; HTMX needs an extension to render errors well; templ has no early return, which pushes error handling up and sometimes sends error content with 2xx; LLM assistants handle React far better and ignore existing templ components; not API-first — [Tom Elliott, 2025-03-14](https://thefridaydeploy.substack.com/p/my-6-months-with-the-goth-stack-building)
- htmx 4 now swaps 4xx/5xx by default, which addresses the "errors need an extension" complaint — [What's new in htmx 4](https://four.htmx.org/whats-new-in-htmx-4)
- A 2026 starter-kit roundup calls templ the de facto standard for Go SSR with HTMX and says HTMX suits form-driven UIs, CRUD and dashboards. This is a vendor-ish listicle — [DEV: best Go HTMX SaaS starter kits 2026](https://dev.to/royce_fabbd83cb268312e928/best-go-htmx-saas-starter-kits-2026-5987)
- GOTH is pitched as strongly typed HTML validated at build time, with interactivity without SPA overhead — [GOTH talk abstract](https://sessionize.com/s/zackerydev/the-goth-stack-full-stack-apps-with-go-templ-htmx-/182375)
- Older templ criticism: rough edges, error messages without line numbers, and (at the time) no gofmt-style formatter. Likely outdated, since templ now ships `templ fmt` (not re-verified) — [brandur.org](https://brandur.org/atoms/goingos)
- General htmx criticism: complex UIs push more logic to the server ([Gumroad essay, hosted on htmx.org](https://four.htmx.org/essays/why-gumroad-didnt-choose-htmx)); "apparent simplicity, real complexity" as apps grow ([techelopment, 2025-12](https://techelopment-en.blogspot.com/2025/12/htmx-apparent-simplicity-real-complexity.html)); opaque errors like "Swap failed" ([DEV: dark side of HTML-first](https://dev.to/alex_aslam/the-dark-side-of-html-first-development-4e75)); [a modest critique of htmx](https://chrisdone.com/posts/htmx-critique/)
- The existing tool already uses `html/template` for `sonar-report/index.html` in CI mode — `D:/SCRIPT/sonarqube-view/main.go` line 11, `README.md`

### Inferences
- Option matrix for `sonarqube-view`:
  - **A. Static report (today):** zero new deps, works as a CI artifact, no server, no token exposure. Client-side filtering with a few lines of vanilla JS covers 90% of "dashboard" needs for under ~10k issues (the API cap anyway).
  - **B. Single embedded HTML+JS page** (`//go:embed`, `fetch('/api/issues.json')`): one file. Filtering and sorting run in the browser, fine at ≤10k rows. JSON endpoints double as an API for agents. No codegen. Downside: rendering lives in JS, so it duplicates the Go-side templates used by the CI report.
  - **C. html/template + htmx (no templ, no Tailwind):** reuses the CI report templates as partials. One vendored ~14–16 KB gz JS file (size not re-verified), no build step, `go build` stays the only command. Gets active search, push-url, OOB counters and polling.
  - **D. Full GOTH:** adds the `templ` CLI (generated `_templ.go` files are usually committed so `go install` works), the Tailwind standalone CLI binary in CI (or committed CSS output), and Alpine. Binary size impact is small (templ runtime is a Go lib; assets embedded). The real cost is toolchain and learning curve. It also breaks the README's `go run D:\SCRIPT\sonarqube-view` / `go install` story unless generated files are committed.
- Recommendation for the report writer: C is the smallest step that delivers server-side filtering and live refresh. D is worth it only if the dashboard grows multi-project views, many reusable components, or a team that already knows templ.
- Commit the generated templ files and the Tailwind output CSS if D is chosen. Per the user's rule, the script that generates them must go in the same MR.

### Gaps
- No quantitative data (binary size deltas, build-time numbers) for templ/Tailwind in comparable Go CLIs was found.
- Community opinion from 2025–2026 that is specific to templ (not htmx) is thin: mostly single-author blogs and starter-kit roundups. I found no dedicated HN thread on templ drawbacks.
