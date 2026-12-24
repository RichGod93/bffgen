# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [3.17.0] - 2026-12-24

### Added
- Go (experimental): aggregates. `bff.config.yaml` takes a top-level `aggregates` list with the same
  keys as `bffgen.config.json` (`name`, `exposeAs`, `requiresAuth`, `roles`, `sources` with `backend`,
  `path`, `as`, `required`; `backend` names a key of `services`), checked by the same rules. `bffgen
  generate` writes one `GET` route per aggregate in `main.go`, inside the rate-limited group, using
  the new runtime file `internal/upstream/aggregate.go`. The sources are called in parallel through
  their backend's client (timeout, retries, circuit breaker) and the answer is the same as in the
  Node.js and FastAPI targets: `{"data", "sources"}` in config order; an optional source that fails
  leaves its data `null` with its error code, sent with `Cache-Control: no-store`; a failed required
  source, or every source failing, fails the request as a proxied route would (502/503/504, or the
  backend's 4xx passed through; the first such source in config order decides). A backend used only
  by aggregates needs no endpoints. Existing projects: `bffgen generate` adds `aggregate.go` (no other
  runtime file changes). The Go e2e suite now runs all of `checks.js` except the Node.js demo login,
  including the 16 aggregate checks. Design: `docs/design/GO_AGGREGATES_G3.md`.

### Changed
- `bffgen convert` carries `aggregates` between `bffgen.config.json` and `bff.config.yaml` in both
  directions; it used to drop them with a warning.
- `docs/RELEASING.md`: merged release branches may be kept; deleting them is optional.

### Deprecated
- `bffgen add-aggregator` (Go projects): it writes `aggregators.json`, which `bffgen generate` has never
  read, so it never added routes. It now says so when run, is hidden from `--help`, and will be
  removed in a later minor release. Use `aggregates` in the config instead.

## [3.16.0] - 2026-12-24

### Added
- Prometheus metrics in generated Express, Fastify, Apollo and FastAPI BFFs, served on a port of
  their own (`METRICS_PORT`, default 9464; never the public port). Request latency per route template
  (`http_server_request_duration_seconds`) and per backend attempt
  (`http_client_request_duration_seconds`), named after the OpenTelemetry HTTP semantic conventions;
  backend calls by outcome (`bffgen_upstream_requests_total`: `ok`, `client_error`,
  `UPSTREAM_TIMEOUT`, `UPSTREAM_UNAVAILABLE`, `UPSTREAM_ERROR`, `CIRCUIT_OPEN`); circuit breaker state
  (`bffgen_circuit_breaker_state`); aggregate results (`bffgen_aggregate_responses_total`:
  `complete`, `partial`, `failed`; Apollo labels them with the GraphQL field); process and runtime
  metrics. `METRICS_ENABLED=false` turns them off; `METRICS_HOST` and `METRICS_PATH` are settable.
  New runtime file `src/utils/metrics.js` (prom-client 15.1.3) or `utils/metrics.py`
  (prometheus-client). See `docs/OBSERVABILITY.md`.
- OpenTelemetry tracing with `bffgen init --tracing` (Node.js and FastAPI): a tracing file of the
  user's (`src/tracing.js`, required first in `src/index.js`; `tracing.py`, set up from `main.py`)
  with the HTTP, Express or Fastify (`@fastify/otel`), FastAPI and httpx instrumentations and an
  OTLP/HTTP exporter. Active once `OTEL_EXPORTER_OTLP_ENDPOINT` is set; one client span per backend
  attempt with `bff.backend` and `bff.attempt`; buffered spans are sent on shutdown; health checks are
  not traced. Refused for Go.
- Go (experimental): JWT auth, roles, rate limiting and request IDs. `bffgen generate` writes
  `internal/bff`, a new runtime package (golang-jwt v5.4.0, which `init` pins in `go.mod`), and the
  routes in `main.go` use it:
  - `requiresAuth` needs an HS256 token signed with `JWT_SECRET` (Bearer header or `access_token`
    cookie), answered as in the Node.js targets: 401 `UNAUTHENTICATED` / `TOKEN_EXPIRED` /
    `INVALID_TOKEN` with `WWW-Authenticate`. `roles` (which imply `requiresAuth`) answer 403
    `INSUFFICIENT_ROLE` without one of them; `JWT_ROLES_CLAIM` names another claim.
  - With `ENVIRONMENT=production` the server refuses to start with a missing, placeholder or short
    (under 32 characters) `JWT_SECRET`; elsewhere an unset secret is random per process, with a warning.
  - Every route except `/health` is rate limited per client IP: `RATE_LIMIT` requests (default 100)
    per `RATE_LIMIT_WINDOW` ms (default 15 minutes), `RateLimit-*` headers, 429 `RATE_LIMITED` with
    `Retry-After`; `RATE_LIMIT=0` turns it off.
  - `X-Request-ID` is kept when well formed, otherwise generated, returned and forwarded to backends,
    with `traceparent` and `tracestate` (`internal/upstream` runtime 2).
  - CORS uses the origins `init` asks for, stored as `settings.corsOrigins` in `bff.config.yaml`
    (`CORS_ORIGINS` overrides them; without the key, any origin as before). Credentials are allowed
    unless the origin `*` is.
  The Go e2e suite now runs the auth, RBAC and request-ID checks of `checks.js`, the production
  secret checks and the rate-limit check. Design: `docs/design/GO_AUTH_G2.md`.
- Checked end to end in CI: `test/e2e/metrics-checks.js` scrapes every generated Node.js and FastAPI
  project after the HTTP and fault-tolerance checks; `test/e2e/tracing.js` runs projects created with
  `--tracing` against an OTLP receiver (new CI jobs for Express, Fastify, Apollo and FastAPI).

### Changed
- Generated routes forward the W3C trace headers `traceparent` and `tracestate` to backends, with or
  without tracing, so a trace started before the BFF reaches the backends.
- Runtime files updated by `bffgen generate` (the previous copies are kept as `.bak`): Node.js
  `upstream.js` 5, `httpClient.js` 3, `circuit-breaker.js` 2, `graphql.js` 2; Python `upstream.py` 4,
  `http_client.py` 2, `circuit_breaker.py` 2. `generate` adds the metrics runtime file and prints how
  to turn metrics on in an existing project (install the client library, two lines in `src/index.js`
  or `main.py`); it stops before writing anything if a file of the user's is at that path.
- New projects' `bffgen.config.json` no longer has `features.monitoring`, which nothing read.
- Go: `generate` and `convert` no longer warn that `requiresAuth` and `roles` are not enforced, since they
  are. Role names are checked as in `bffgen.config.json` (no empty names, spaces or commas).

### Fixed
- Fastify: rate limiting did not count requests that the routes' `authenticate` hook rejected (401),
  so floods and token guessing without a valid token were never limited, and it did limit `/health`,
  `/ready` and `/live`, so a probe could get 429. The limit is now checked in an application-wide
  `onRequest` hook (before the routes' hooks) and skips the health checks. Existing projects: in
  `src/index.js`, register `@fastify/rate-limit` with `global: false` and add the hook as in a new
  project.
- FastAPI: nothing was rate limited (the slowapi `Limiter` had no limits and no middleware), and
  `RATE_LIMIT_PER_MINUTE` / `RATE_LIMIT_ENABLED` were ignored. slowapi's middleware cannot be used
  instead: it finds no routes included with `include_router` in current FastAPI (0.168), so it would
  limit nothing either. New projects get `utils/rate_limit.py` (runtime file, pure ASGI, no
  dependency) instead of slowapi, which they no longer install: `RATE_LIMIT_PER_MINUTE` per client per
  minute on every route except `/health` and `/ready`, counted before routing (401s count), with
  429, `Retry-After` and the same `RateLimit-*` headers as Express. Existing projects: `bffgen
  generate` adds `utils/rate_limit.py`; replace the slowapi lines in `main.py` with the
  `app.add_middleware(RateLimitMiddleware, ...)` call of a new project.
- `test/e2e/run.sh` checks rate limiting for every target: a limit of 3, the fourth request without a
  token gets 429 with `Retry-After`, and the health check still answers.

## [3.15.0] - 2026-12-24

### Added
- GraphQL target: `bffgen init --lang nodejs-apollo` creates an Apollo Server 6 BFF on Express 5,
  and `bffgen generate` builds its schema and resolvers from `bffgen.config.json`: GET endpoints as
  `Query` fields, other methods as `Mutation` fields (path parameters as `ID!` arguments, plus
  `query` and `input`), aggregates as fields with one sub-field per source and partial degradation.
  Fields use the same runtime as the REST routes (per-backend timeout, retries, circuit breaker) and
  report the same error codes. A present but invalid or expired token is rejected with HTTP 401;
  `requiresAuth` and `roles` give `UNAUTHENTICATED` and `FORBIDDEN` field errors. Regeneration keeps
  edited files, as for the REST targets. Per-endpoint `"graphql": { "field", "type" }` in the config
  (schema updated). Needs Node.js 24.9+ (the generated Jest tests load the ESM-only Apollo Server
  with VM modules). See `docs/GRAPHQL_SUPPORT.md`. Checked in CI with npm, pnpm and Yarn
  (`test/e2e/graphql-checks.js`, `test/runtime/graphql.test.js`).
- Go (experimental): timeouts, retries and circuit breakers. `bffgen generate` writes
  `internal/upstream`, a runtime package using only the standard library, and the routes in
  `main.go` proxy through it: one client per backend with a per-attempt timeout, retries for
  GET/HEAD/OPTIONS, a circuit breaker, header allowlists and JSON errors (504 `UPSTREAM_TIMEOUT`,
  503 `UPSTREAM_UNAVAILABLE`, 503 `CIRCUIT_OPEN` with `Retry-After`, 502 `UPSTREAM_ERROR`), the same
  as the Node.js and Python targets. `bff.config.yaml` takes the per-backend `timeout`, `retries`
  and `circuitBreaker` keys of `bffgen.config.json` (`settings.timeout` and `settings.retries` are
  the defaults), and the server reads `PORT` and `<NAME>_URL`, `<NAME>_TIMEOUT`, ... at start-up.
  Checked in CI with the routing and fault-tolerance part of `test/e2e/checks.js` for Chi, Echo and
  Fiber projects. Go still has no auth, rate limiting or aggregation.

### Changed
- Go projects, on the next `bffgen generate` (see Added):
  - Routes with path parameters work. They were registered as written (`/api/users/:id`), which
    Chi does not match, so they answered 404 and the parameter never reached the backend.
  - Failures are JSON 502/503/504 as above instead of a plain-text `502 Bad Gateway`, and a backend's
    5xx body is no longer passed on.
  - Only `Accept`, `Accept-Language`, `Authorization`, `Content-Type`, `If-Modified-Since` and
    `If-None-Match` are forwarded (cookies and other headers were forwarded before), and only
    `Cache-Control`, `Content-Type`, `ETag`, `Last-Modified` and `Location` are passed back.
  - `settings.timeout` (written by `init` as `30s`) is now used. A `settings.retries: 0` written
    by an older bffgen when saving the config turns retries off; remove it to get the default (2).
  - HEAD requests are answered by the GET routes; the server has read and idle timeouts.
  - `generate` refuses configs that would not compile or start (an unsupported method, a backend
    path parameter not defined by `exposeAs`, a route defined twice) and needs `go.mod`.
  - `requiresAuth` and `roles` are kept in `bff.config.yaml` (also by `convert`), but Go projects do
    not enforce them yet; `generate` lists the endpoints that are not protected.
- `bffgen convert`: backends are written in name order, and the resilience settings, `requiresAuth`
  and `roles` are carried in both directions (YAML → JSON no longer writes fixed `timeout: 30000` and
  `retries: 3`).
- Runtime files of existing Express and Fastify projects are replaced on the next `bffgen generate`,
  keeping your copies as `.bak`: `src/utils/upstream.js` (runtime 4: adds `request()`, which returns
  a backend's answer instead of sending it) and `src/middleware/auth.js` (runtime 3: also exports
  `tokenFrom`). Routes and behaviour are unchanged.
- The old, unused Apollo templates (an unrelated design from earlier versions) are removed.

## [3.14.3] - 2026-12-23

### Changed
- `bffgen init` no longer offers the GraphQL targets. `--lang nodejs-apollo` and `--lang go-graphql`
  generated an almost empty project (`bff.config.yaml` and a README); they now stop with "not
  available yet" and create nothing. An Apollo Server target that reuses the Node.js runtime is
  planned; see `docs/GRAPHQL_SUPPORT.md`, which no longer describes features that were never generated.
- Generated Node.js `.env.example`: removed `ENCRYPTION_KEY`, which no generated code reads.
  `REDIS_URL` is commented out and described correctly: only the optional cache
  (`src/utils/cache-manager.js`, `npm run cache:clear`) uses it; rate limiting is in memory.
- Dependencies of generated projects: `@babel/plugin-transform-modules-commonjs` 8.1.5 (Express,
  Fastify; Jest keeps its own Babel 7), `httpx` 0.29 (FastAPI). `@fastify/cookie` stays on 10: 11 loads
  `cookie` with a dynamic `import()` that Jest cannot run. Checked with the end-to-end suite for
  Express and Fastify (npm, pnpm, Yarn) and FastAPI.
- `docs/QUICK_REFERENCE.md`: environment variables match the generated projects (Go reads none yet).

### Fixed
- `bffgen update-deps` could miss Python updates for up to a day after upgrading from bffgen 3.13:
  version picks cached by 3.13 were ranges, which the planner skipped. The cache key is versioned.
- `bffgen template --help` listed `list`, `show` and `install` twice.
- `bffgen init --help` named templates (`graphql-api`, `auth`, `ecommerce`) that `--template` cannot
  find; it now points to `bffgen template list` and `bffgen template install`.
- The (unused) Apollo `.env` template had `PORT` and `NODE_ENV` on one line.

### Added
- `scripts/sync-readme.js`: the tagline and "What you get" list of the npm package page are copied
  from `README.md`; CI and `scripts/check-release.sh` fail when they differ (`--check`). The npm page
  now has the "What you get" list.

## [3.14.2] - 2026-12-23

### Changed
- `bffgen init` defaults to Node.js (Express): it is now first in the interactive language list and
  option 1 of the `--no-tui` prompt (it was Go). Go is listed as "Go (Chi, experimental)", and the
  Echo and Fiber choices say that they get the Chi server for now. `--lang` is unaffected.
- README: a first screen that says what bffgen generates, a recorded demo (`docs/demo/demo.gif`:
  `bffgen init`, an aggregate in the config, `bffgen generate`, one request combining three backends),
  a three-line `npm create bff` quick start and a feature list; fewer badges. Removed an outdated
  "Example Output" that showed Go output and claimed encrypted JWTs, sessions and CSRF protection, which
  no target implements. The npm README matches.
- npm: `funding` (GitHub Sponsors) in `bffgen` and `create-bff`.

### Fixed
- `bffgen init --no-tui` without `--lang`: choosing any language other than Go failed with
  "open <name>/src/index.js: no such file or directory", because the project folders were created
  before the language was asked. They are now created after it. The Go framework prompt also falls
  back to chi when the saved default framework (`~/.bffgen/bffgen.yaml`) is not a Go framework.

### Added
- `docs/demo/`: the VHS script that records the demo (`vhs docs/demo/demo.tape`) with its sample
  backends, and the repository's social preview image.

## [3.14.1] - 2026-12-23

### Fixed
- Go projects did not compile once they had routes: `init` wrote a placeholder `main.go` and
  `bffgen generate` appended the routes after it, outside any function (the real server went to
  `cmd/server/main.go`, which the instructions never mentioned). `init` and `generate` now write one
  `main.go`, a Chi server with CORS, request logging, panic recovery, `GET /health` and one reverse-proxy
  route per endpoint, between bffgen markers. In existing projects, `bffgen generate` replaces the
  placeholder (keeping `main.go.bak`); a `main.go` without markers is left alone, with an error.
  `cmd/server/main.go` is no longer written.
- `bffgen init` printed setup steps the generated code does not use: Redis for rate limiting and
  `ENCRYPTION_KEY` for every project, and JWT steps for Go. It now prints `JWT_SECRET` guidance for
  Node.js and Python only.
- Python projects were shown the Go next steps (`go mod download`, `go run main.go`); they now get
  venv, `pip install -r requirements.txt` and `uvicorn main:app --reload`.
- `bffgen doctor` no longer warns about `ENCRYPTION_KEY`, `JWT_SECRET` and `REDIS_URL` in Go projects,
  or about a missing `cmd/server/main.go`.

### Changed
- Go support is documented as experimental: the server is Chi for `--framework chi`, `echo` and
  `fiber` alike, with no auth, rate limiting or backend resilience yet. The README no longer claims JWT
  auth, rate limiting and Redis for Go.
- The Go end-to-end test (CI) now builds the project as created by `init` and after a template's routes
  are generated, regenerates idempotently, and checks that a proxy route is registered.

## [3.14.0] - 2026-12-23

### Added
- `npm create bff my-bff` (also `pnpm create bff`, `yarn create bff`): new `create-bff` package that
  runs `bffgen init`, asking for the project name when none is given. The package manager it was run
  with is the project's default.
- `bffgen update-deps --write` updates `internal/registry/versions.yaml` in a bffgen checkout (or
  `--manifest <file>`), keeping its comments. Only updates within the current release line are
  applied: same major (same minor for 0.x) for Node.js; Python keeps the range's upper bound. Major
  updates are listed and applied only with `--major`. `--report <file>` writes the result as Markdown.
- `update-deps` also checks the pnpm and Yarn releases written to generated projects.
- Weekly workflow (`.github/workflows/update-deps.yml`): runs `update-deps --write`, opens a
  `deps/versions-<date>` pull request and runs CI on it, so new versions are installed, linted,
  tested and audited in fresh generated projects before they are merged.

### Changed
- Generated FastAPI projects require newer minimum versions (lower bounds raised to releases at
  least 7 days old, upper bounds unchanged), e.g. FastAPI 0.168.1, Starlette 1.10.0, Uvicorn 0.58.0,
  Pydantic 2.14.4.

### Fixed
- `update-deps` no longer suggests widening deliberately tight Python ranges (`httpx >=0.28,<0.29`
  was suggested as `<1.0.0`), and never suggests a version older than the current pin.
- Release workflow: the smoke test waits up to 30 minutes for npm to show all packages (the v3.13.0
  run gave up after 10 while one platform package took about 13).

## [3.13.0] - 2026-12-23

Generated Node.js BFFs use about a third less CPU per proxied request and up to half less per
aggregate (measured locally against v3.12.0, 100 concurrent requests, 20 ms backends; CPU time per
1,000 requests: Express proxy 165 → 112 ms, aggregate 367 → 212 ms; Fastify proxy 162 → 112 ms,
aggregate 358 → 160 ms). Under the v3.12.0 evaluation load (Docker, 1 CPU per BFF, 1,000 users, 10 runs)
the BFFs' CPU fell 26% (proxy) and 33-35% (aggregate), below a hand-written Express BFF in the same runs.
Run `bffgen generate` in existing projects to get the new HTTP client;
the other two changes are in `src/index.js`, which bffgen does not overwrite.

### Changed
- **HTTP client** (`src/services/httpClient.js`, runtime 2): Node's `http`/`https` modules with one
  keep-alive connection pool per protocol instead of `fetch`. The per-attempt timeout (covering the
  body), retries and error codes (504/503/502) are unchanged. **Behaviour change:** backend redirects
  (3xx) are now passed to the client with their `Location` header instead of being followed, as the
  Python target already did. gzip, deflate and br bodies are decoded.
- **Express rate limiter**: IPv4 and IPv4-mapped client addresses are keyed without parsing them as
  IPv6 (the main per-request cost of express-rate-limit 8); other addresses still go through
  `ipKeyGenerator` (/56 subnets). The keys are the same as the library's default.
- **Fastify security headers**: helmet is built once at startup and applied in an `onRequest` hook,
  instead of `@fastify/helmet`, which rebuilt it on every request. The headers are byte-identical;
  `@fastify/helmet` is replaced by `helmet` 9.0.0 in the dependencies.
- **`bffgen update-deps`** suggests only releases published at least `--min-age` days ago (default 7;
  `0` = newest), skipping pre-releases, deprecated (npm) and yanked (PyPI) versions, never above the
  `latest` tag. Its help and output now say that it reports and changes nothing (versions.yaml is
  built into bffgen); `--dry-run` is accepted but has no effect.

### Added
- **TUI**: `bffgen init` asks for the package manager (npm, pnpm, Yarn) for Express and Fastify
  projects, starting at the one that launched bffgen. Skipped when `--pkg-manager` is given.
- `CITATION.cff`, Zenodo DOI badge and a "Citing bffgen" section in the README.
- e2e checks: backend redirect passed through, gzip-compressed backend body decoded.
- CI: the Go targets (chi, echo, fiber) are now generated, built, vetted and started (`/health`) on
  every pull request, next to the Node.js and Python end-to-end runs.

### Removed
- **`--middleware logger`** and `morgan`: the generated `src/middleware/logger.js` was never loaded
  (every request is already logged by `src/index.js`) and logged all request headers, `Authorization`
  included, in development. The option now prints a notice; `--middleware all` means `validation`
  and `requestId`.

### Fixed
- TUI: Esc returns to the screen actually shown before (from CORS it always went to the Go framework
  screen).
- `update-deps`: versions of scoped npm packages (`@scope/name`) were never cached.
- TUI: typing `q` in the CORS origins field quit `init`; `q` now quits only on the selection screens.
- `init` reported "Go: Not installed" on machines with Go (it ran `go --version`; Go's command is
  `go version`).
- Express error handler: stale `eslint-disable` comment (the only ESLint warning in new projects).

## [3.12.0] - 2026-12-22

Generated Node.js projects move to Express 5 and current majors of their dependencies, serve API docs
from a static OpenAPI document, and have no known vulnerabilities (`npm audit`: 0 for Express and
Fastify). Run `bffgen generate` again after upgrading.

### Changed
- **Express 5** (5.3.0) with express-rate-limit 8, helmet 9. Errors thrown or rejected in async route
  handlers now reach the error handler.
- **Fastify plugins**: @fastify/cors 11, @fastify/helmet 13, @fastify/rate-limit 11, @fastify/env 7,
  fastify-plugin 6, pino 10, pino-pretty 13. @fastify/cookie stays on 10 (11 loads `cookie` with a
  dynamic `import()`, which Jest cannot run without `--experimental-vm-modules`).
- **Both**: dotenv 18 (its startup banner is turned off), ESLint 10, globals 17, nock 15, redis 6.
  Every version is still pinned exactly.
- Generated projects need **Node.js 22.20+ or 24+** (`engines`), as nock 15 and ESLint 10 require.
- **API docs**: `bffgen generate` writes `docs/openapi.json` (the same document as `bffgen generate-docs`,
  with OpenAPI `{param}` paths and declared path parameters) and the app serves it with Swagger UI at
  `/api-docs`, the document at `/api-docs/json`. swagger-jsdoc and the JSDoc scanning are gone (they
  brought the only `npm audit` findings, 3 moderate). The docs are off when `NODE_ENV` is `production`
  or `test`; `API_DOCS=true|false` overrides. `src/config/swagger-config.js` is no longer generated.
- **Express**: `src/index.js` uses `src/middleware/errorHandler.js` for 404s and errors. 4xx errors (e.g.
  invalid JSON, 400) keep their status; 5xx errors are logged, and outside development answered without
  details. A request-log line per request unless `LOG_LEVEL` is `warn`, `error` or `silent`. The
  security headers helmet already sets are no longer set a second time.
- **Fastify**: the rate limiter no longer exempts 127.0.0.1 (which exempted every request behind a local
  proxy) and no longer requires the `ioredis` package, which was not a dependency, when `REDIS_URL` is set.
- `add-route` and `add-template` give new backends the generator's defaults (timeout 10 s, 2 retries)
  instead of 30 s and 3 retries.

### Fixed
- JWT verification (Express and Fastify) no longer tries to parse the HS256 secret as a public key on
  every request: the secret is turned into a key once (`crypto.createSecretKey`). This took about 6% of
  CPU time under load. `src/middleware/auth.js` is runtime v2: `bffgen generate` replaces an older copy
  and keeps it as `src/middleware/auth.js.bak`; if you had edited it, carry your changes over.
- **Express in Docker crashed at startup** (since 3.11.0, which runs the image as the non-root `node`
  user): the Winston logger in `src/utils/logger.js` always created `logs/` in the working directory. It
  now logs to stdout only (JSON, or readable colour lines when `NODE_ENV=development`), honours
  `LOG_LEVEL`, and writes `error.log`/`combined.log` only when `LOG_DIR` is set. Existing projects keep
  their `logger.js`: copy the new one from a fresh `bffgen init`, or remove its two File transports.
- The template registry URL pointed at a `main` branch; the repository uses `master`.

### Internal
- CI builds the Docker image of each generated Node.js project and waits for its health check (this
  found the logger crash above).
- The release smoke test waits until all seven npm packages of the version are visible.

## [3.11.1] - 2026-12-22

Maintenance release: dependency updates, and the first npm release published from CI with
trusted publishing (OIDC, with provenance) instead of by hand.

### Changed
- Building bffgen from source (`go install`) needs **Go 1.26** or later (was 1.24, which no longer gets
  security fixes). With Go's default `GOTOOLCHAIN=auto`, an older Go downloads 1.26 by itself.
- Go dependencies updated: bubbles 1.0.1, bubbletea 1.3.11, lipgloss 1.1.1, fsnotify 1.10.1,
  chi 5.5.0, golang-jwt 5.4.0, go-redis 9.24.1, progressbar 3.19.1, cobra 1.10.2.
- The proxy in `bffgen dev` uses `httputil.ReverseProxy`'s
  `Rewrite` (`Director` is deprecated in Go 1.26). It now sends standard `X-Forwarded-For`,
  `X-Forwarded-Host` and `X-Forwarded-Proto` headers; `X-Forwarded-Host` used to be empty.

### Internal
- CI: golangci-lint v2 (same checks as before), GitHub Actions updates, and the release smoke test's
  `yarn dlx` no longer waits out Yarn's one-day quarantine of new versions.

## [3.11.0] - 2026-12-22

bffgen installs and runs with npm, pnpm and Yarn, and generated Node.js projects can use any of the
three. See [Package managers](README.md#package-managers).

### Added
- **pnpm and Yarn projects**: `init --pkg-manager npm|pnpm|yarn` for Node.js (Express, Fastify). Without
  the flag a project uses the package manager that ran bffgen (`pnpm dlx`, `yarn dlx`, `npx`), else npm.
  The choice sets the package.json `validate` script, `"packageManager"` (pnpm 12.30.1 / Yarn 4.19.0,
  read by corepack), the README and next steps, the Dockerfile and the CI workflow. Yarn projects get
  `.yarnrc.yml` (`nodeLinker: node-modules`) and Yarn's .gitignore entries; pnpm projects get
  `pnpm-workspace.yaml`, whose `allowBuilds` denies the two dependency build scripts they don't need.
  `generate`, `doctor` and `test` print commands for the package manager a project uses
  (`"packageManager"`, else its lockfile).
- `init --skip-install`. Without it, `init` installs the dependencies, asking first in a terminal
  (also under `CI=true`, where Yarn would otherwise refuse to create the new project's `yarn.lock`).
- Request IDs (Express, Fastify, FastAPI): a well-formed `X-Request-ID` (letters, digits, `_.:-`, up to
  128) is kept, anything else is replaced by a UUID. The ID is returned in the response and forwarded to
  backends. Express previously never set one, so aggregate sources got none.

### Changed
- **npm package**: the binary now ships in per-platform optional dependencies (`@bffgen/darwin-arm64`,
  `@bffgen/linux-x64`, …) instead of a postinstall download, so `pnpm add`/`pnpm dlx` (pnpm blocks
  dependency install scripts) and Yarn Plug'n'Play work. Without the platform package (e.g.
  `--omit=optional`) the first run downloads the binary from the GitHub release, verifies it against
  `checksums.txt` and caches it; `BFFGEN_BINARY` points to a binary you provide. `execBffgenSync` in the
  programmatic API no longer goes through a shell; `init()` accepts `pkgManager` and `skipInstall`.
- **Exact dependency versions** in generated Node.js projects (newest release in the same major as
  before, e.g. express 4.22.3, fastify 5.12.10), so a bffgen release always scaffolds the same
  dependency set. `update-deps` writes exact versions.
- **Node.js 22+**: generated projects have `"engines": { "node": ">=22" }`; the generated CI tests on
  Node.js 22 and 24.
- **Dockerfile** (`--include-docker`): `node:24-alpine`; production dependencies installed from the
  lockfile with the project's package manager (`npm ci --omit=dev` replaces the deprecated
  `--only=production`); runs as the image's non-root `node` user (the old `adduser -u 1000` clashed
  with it); health check on `/health` (was `/healthz`, which the app does not serve) with Node's
  `fetch`, so the image needs no curl.
- **CI workflow** (`--include-ci`): current action versions, `permissions: contents: read`, and the
  dependency audit fails the build on high-severity advisories in production dependencies (it was
  `--audit-level=moderate || true`).
- **docker-compose** (`--include-compose`): runs `node --watch` with `src/` mounted, instead of
  `npm run dev` in the production image; the obsolete `version:` key is gone.
- Generated route and aggregate files describe regeneration correctly: `generate` keeps a file once
  you edit it (`--force` regenerates it and saves yours as `.bak`).

### Fixed
- `init` for Node.js no longer writes a stray `bff.config.yaml` (Node.js projects use
  `bffgen.config.json`), and the README it writes names the right config file.
- `init` no longer installs dependencies after you answer "n"; outside a terminal it installs unless
  `--skip-install` is given.
- The next-steps output printed a literal `[bold]cd …[reset]`.
- `generate --help` described Go code only.
- Fastify tests failed under pnpm: Jest's `transformIgnorePatterns` now also matches pnpm's
  `node_modules/.pnpm/` layout.

### Upgrading an existing project
Run `bffgen generate` to refresh the route files and `src/utils/upstream.js` (FastAPI:
`utils/upstream.py`; previous copies are kept as `.bak`). `src/index.js` (FastAPI: `main.py`) is yours:
to get request IDs, copy the request-ID block from a newly generated project. Infra files from
`add-infra` are not rewritten; delete and re-add them to get the new Dockerfile and CI workflow.

## [3.10.0] - 2026-10-24

One JWT authentication module for Express and Fastify, with no known secret and no production
demo login. See [Tokens and JWT_SECRET](docs/NODEJS_ROUTES.md#tokens-and-jwt_secret).

### Changed
- **One auth module**: `src/middleware/auth.js` is now a bffgen runtime file shared by Express and
  Fastify (`authenticate`, `optionalAuth`, `verifyToken`, `signToken`, `demoLoginEnabled`). Generated
  routes, aggregates and `/api/auth/profile` all use it; the inline checks in `src/index.js` are gone.
  Fastify routes use `onRequest: [authenticate]` (`fastify.authenticate` still exists). Express routes
  now also accept the `access_token` cookie that the login route sets, so a login works end to end.
- **No fallback secret**: with `NODE_ENV=production` (FastAPI: `ENVIRONMENT=production`) the server
  refuses to start unless `JWT_SECRET` is set, at least 32 characters (RFC 7518 §3.2) and not one of
  bffgen's placeholders. Elsewhere an unset secret becomes a random per-process one, with a warning.
- **HS256 only**: tokens are verified with `algorithms: ['HS256']` (Node) and a fixed `HS256` (FastAPI;
  `JWT_ALGORITHM` is ignored), so `alg: none` and other algorithms get 401.
- **Demo login gated**: `POST /api/auth/login` (signs a token for any credentials) is not served when
  `NODE_ENV=production`; `AUTH_DEMO_LOGIN=true|false` overrides.
- 401 bodies are `{ error, message, code }` with `code` `UNAUTHENTICATED`, `TOKEN_EXPIRED` or
  `INVALID_TOKEN`; the `Bearer` scheme is matched case-insensitively (RFC 9110 §11.1), FastAPI too.
- Fastify: the unused `@fastify/jwt` dependency and its registration are removed; `COOKIE_SECRET`
  has no fallback (only signed cookies need it); the login cookie's `maxAge` is 24 hours (it was
  given in milliseconds where @fastify/cookie expects seconds).

### Upgrading an existing project
`bffgen generate` replaces `src/middleware/auth.js` (previous copy: `auth.js.bak`) and regenerates
the routes, so every configured route and aggregate gets the new checks. `src/index.js` is yours and
is not changed; `generate` warns while it still has the old auth code. To finish the upgrade there:
1. Add `const { authenticate, signToken, demoLoginEnabled } = require('./middleware/auth');` near the top.
2. Express: delete the `authenticateJWT` function and use `authenticate` on `/api/auth/profile`.
   Fastify: delete the `fastify.decorate('authenticate', ...)` block and the `@fastify/jwt` registration,
   add `fastify.decorate('authenticate', authenticate);`, and use `onRequest: [authenticate]` on the profile route.
3. Wrap the login route in `if (demoLoginEnabled()) { ... }` and sign with `signToken({...})` instead of
   `jwt.sign(..., JWT_SECRET, ...)`.
4. Set a random `JWT_SECRET` (`openssl rand -base64 48`) wherever `NODE_ENV=production`.

## [3.9.1] - 2026-10-23

### Fixed
- `bffgen init --help` and the "invalid language" error listed `nodejs-yoga` (and `--framework yoga`)
  as supported although init has rejected it since 3.1.0. The help text, the error message, the
  `graphql-api`/`mobile-api` template metadata, the config JSON Schema (`framework` enum) and
  docs/GRAPHQL_SUPPORT.md no longer mention it, and the unused `node/yoga` templates are deleted.
  A test now checks that every language the help text lists is accepted, and the other way round.

### Added
- `.github/FUNDING.yml`: a Sponsor button on the repository, linking to GitHub Sponsors.

## [3.9.0] - 2026-10-21

Config-driven aggregation routes for Express, Fastify and FastAPI. See
[Aggregates](docs/NODEJS_ROUTES.md#aggregates).

### Added
- **`"aggregates"`**: each entry is a `GET` route that calls several backends in parallel and
  answers `{ "data": { <as>: … }, "sources": { <as>: "ok" | <error code> } }`. Sources use their
  backend's timeout, retries, circuit breaker and environment overrides, and may carry a query
  string (`/orders?userId=:id`). An optional source that fails leaves its data `null` (partial
  response, `Cache-Control: no-store`); a failed `"required": true` source, or every source
  failing, fails the request like a proxied route (502/503/504, or the source's 4xx passed
  through). `requiresAuth` and `roles` work as on endpoints. Routes are generated into
  `src/routes/aggregates.js` (Python: `routers/aggregates_router.py`), which falls under the same
  regeneration rules as other generated files.
- `config validate`, `generate-docs` (OpenAPI) and the JSON Schema cover aggregates. A backend used
  only by aggregates no longer needs `endpoints`. `convert` to Go warns that aggregates are not
  converted.

### Changed
- The runtime file `src/utils/upstream.js` (Python: `utils/upstream.py`) gains `aggregate()`
  (`bffgen:runtime 2`). `bffgen generate` upgrades it in existing projects and keeps the previous
  copy as `upstream.js.bak`. Runtime files are now versioned one by one, so the other runtime
  files are left alone.

### Fixed
- `ParallelAggregator` (`src/utils/aggregator.js`, new projects): `failFast: true` now rejects with
  the first error (it used to resolve like `failFast: false`), and per-call timeout timers are
  cleared when a call finishes (they used to keep running, holding the process open and
  accumulating under load).

## [3.8.0] - 2026-10-21

Role-based access control for generated routes (Express, Fastify and FastAPI). See
[Authentication and roles](docs/NODEJS_ROUTES.md#authentication-and-roles-rbac).

### Added
- **`"roles"` on endpoints**: `"roles": ["admin", "support"]` requires a valid JWT with at least one
  of the roles; other users get `403 Forbidden` (`INSUFFICIENT_ROLE`; the required roles aren't
  revealed). `roles` implies `requiresAuth`. Roles are read from the `roles` claim (or `role`),
  or from the claim named by `JWT_ROLES_CLAIM`, which also accepts dotted paths such as
  `realm_access.roles`. Generated routes use the new runtime file `src/middleware/authorize.js`
  (Python: `utils/authorize.py`, `require_roles(...)`), which `bffgen generate` adds to existing
  projects. If you already have a file of your own at that path, it is kept; `generate` then
  refuses to generate endpoints with `roles` until you rename it.
- `bffgen config validate` checks `roles`; `generate-docs` adds a 403 response to endpoints with
  roles; `convert` to Go warns that endpoints with `requiresAuth` or `roles` are unprotected in
  the Go project (Go configs have neither).
- **`schemas/bffgen-config.json`**: a JSON Schema for `bffgen.config.json` and
  `bffgen.config.py.json`. New configs reference it in `$schema`, so editors validate and
  autocomplete them.

### Changed
- **Invalid or expired tokens get `401` instead of `403`** in Fastify routes (and in Express's
  `/api/auth/profile`), as RFC 9110 defines them: 401 = not authenticated, 403 = authenticated but
  not allowed. New projects are generated that way. In existing projects that use `roles`,
  `bffgen generate` changes that one line of `src/index.js`, saves the previous copy as
  `src/index.js.bak` and reports it (`--check` lists it as pending); projects without `roles`
  are left alone.
- 401 responses in new Node.js projects include `WWW-Authenticate: Bearer`, which RFC 9110
  requires (FastAPI projects already sent it). `authorize.js` sends it in existing projects too;
  for the other 401s, add `reply.header('WWW-Authenticate', 'Bearer')` (Express:
  `res.set(...)`) before them in `src/index.js` and `src/middleware/auth.js`.

### Fixed
- **Express returned 500 for a token that isn't valid yet** (`nbf` in the future); it now
  returns 401, like any other invalid token. Existing projects: in `src/middleware/auth.js`,
  replace the two `error.name === …` checks with `error instanceof jwt.JsonWebTokenError`.
- **`bffgen config validate` didn't work in Python projects**: it validated them as Go projects
  and failed looking for `bff.config.yaml`. It now checks `bffgen.config.py.json` with the same
  rules as `bffgen generate`.
- New Node.js configs referenced the schema `https://bffgen.dev/schema.json`, a domain that
  doesn't exist; they now reference `schemas/bffgen-config.json` in this repository.

## [3.7.0] - 2026-10-21

Regenerating is now safe: files you edit are kept, `--dry-run` writes nothing, and the same
config always produces the same output. See [Regenerating](docs/NODEJS_ROUTES.md#regenerating).

### Changed
- **`bffgen generate` no longer overwrites files you edited** (Node.js and Python). Generated
  route, controller and service files (Python: routers, services, `routers/__init__.py`) are
  regenerated only if they still have the content bffgen last wrote; edited files are kept and
  reported; emptying a file counts as an edit. `--force` regenerates them too and saves your
  version as `<file>.bak` (`<file>.bak.1`, `.bak.2`, … if earlier backups exist, so none is
  overwritten; runtime-file upgrades do the same). Line endings don't count as edits, so Windows
  checkouts with `core.autocrlf=true` regenerate normally. What bffgen wrote is recorded in
  `.bffgen/generated.json`; commit it. The generated `.gitignore` now ignores `.bffgen/*` except
  that file, and `bffgen generate` fixes the `.bffgen/` line in Python projects made before 3.7.
- **An invalid config writes nothing.** Node.js used to skip the backend with a warning and write
  the rest; it now stops with an error, as Python already did. Every write is planned first, so
  other errors (such as a corrupt `.bffgen/generated.json`) write nothing either. Backend names
  must contain only letters, digits, `-` and `_` (they become file names and `require()` paths)
  and must be unique, also when they differ only in case or in `-` vs `_` (`users`/`Users`,
  `user-service`/`user_service`).
- `bffgen generate --check` exits with status 1 when generated code is out of date, so CI can
  catch a config that wasn't regenerated. That includes an edited file the config now generates
  differently, and (Python) a `main.py` that doesn't register the routers yet.
- Files for a backend removed from the config are reported, not deleted.

### Fixed
- **`--dry-run` and `--check` wrote route, controller and service files** in Node.js projects
  (overwriting custom code). They now write nothing.
- `--force` was ignored in Node.js projects.
- Two backends with the same name registered the same routes twice in `src/index.js`, so Fastify
  projects failed to start.
- "Auto-registered routes in src/index.js" was printed even when `src/index.js` has no
  `bffgen:begin:routes` markers and nothing was registered.

## [3.6.0] - 2026-10-21

Security update. Newly generated projects no longer install dependencies with known
vulnerabilities, and `go install` now gets the current release.

### Security
- **Fastify projects shipped `@fastify/jwt` 9, whose `fast-jwt` dependency has critical
  advisories** (including authentication bypasses). Generated projects now use `@fastify/jwt`
  ^10.2.5 and `@fastify/swagger-ui` ^6.1.2. `npm audit --omit=dev` is clean for fresh Express and
  Fastify projects. Existing projects: `npm install @fastify/jwt@^10.2.5 @fastify/swagger-ui@^6.1.2`.
- **FastAPI projects used `python-jose`**, which is unmaintained and has unfixed advisories (as
  does its `ecdsa` dependency). Generated projects now verify JWTs with **PyJWT**; `passlib`
  (unused) is gone. FastAPI is now `>=0.150` with Starlette `>=1.3.1`, which fixes the Starlette
  advisories. `pip-audit` is clean for fresh projects, dev tools included. Existing projects:
  replace `python-jose[cryptography]` with `pyjwt` in `requirements.txt`, and in
  `middleware/auth.py` and `tests/conftest.py` change `from jose import jwt, JWTError` to
  `import jwt` and `except JWTError` to `except jwt.InvalidTokenError`.
- Generated Go projects pin chi v5.5.0 (chi < 5.3.0 has IP-spoofing advisories in
  `middleware.RealIP`), echo v4.16.0, fiber v2.52.15 and golang-jwt v5.3.1, with `go 1.25.0`.
  bffgen itself now builds with chi v5.3.0.
- Release binaries are built with the newest stable Go instead of Go 1.24, which no longer
  receives security fixes.

### Changed
- **Generated FastAPI projects need Python 3.10+** (3.9 is end-of-life, and patched Starlette needs
  3.10). Dependency ranges were refreshed (pytest 9, pytest-asyncio 1, ruff, black). `pyproject.toml`
  (Poetry) now uses the same versions as `requirements.txt`; it had its own, older ones.
- Generated FastAPI projects get a `ruff.toml` with a fixed rule set, so `ruff check` gives the same
  result on every Ruff release.
- Generated Express and Fastify projects use Jest 30 and Node's built-in `node --watch` for
  `npm run dev` instead of nodemon (one dependency fewer, no advisories). Test-filter scripts use
  Jest 30's `--testPathPatterns`.
- The Go module path is now `github.com/RichGod93/bffgen/v3`, so
  `go install github.com/RichGod93/bffgen/v3/cmd/bffgen@latest` installs the current release (it
  used to install v1.3.0). `bffgen --version` reports the module version for `go install` builds
  instead of `dev`.

### Fixed
- The generated FastAPI `setup.sh` checked for Python 3.9 while saying 3.10 was required.
- `init` no longer writes a throwaway `package.json` with outdated versions before rendering the real one.

### Removed
- Unused Python GraphQL templates (never generated, pinned outdated packages).

### Project
- Releases are now cut by merging a `release/vX.Y.Z` branch: CI checks the branch name and
  version, and the merge tags the release and publishes the binaries (and, once npm trusted
  publishing is enabled, the npm package), then smoke-tests them. See [Releasing](docs/RELEASING.md).
- CI generates Express, Fastify and FastAPI projects on every pull request and runs their lint,
  tests, a dependency audit and the end-to-end checks in `test/e2e/`. It also runs govulncheck.

## [3.5.0] - 2026-10-15

Python (FastAPI) projects now work, and their generated routes match the Express and Fastify
ones: path parameters, query strings, auth, timeouts, retries, a circuit breaker per backend,
and 504/503/502 on backend failure. See [Python/FastAPI Support](docs/PYTHON_SUPPORT.md#what-generated-routes-do).

### Fixed
- **Fresh FastAPI projects crashed at startup**: `.env` contained `DEBUG=true`, which the
  generated settings rejected as an unknown key. `config.py` now ignores unknown `.env` keys.
  Existing projects: add `extra = "ignore"` to the `Config` class in `config.py`
  (`bffgen generate` prints this hint).
- **Generated FastAPI routes could not reach any backend**: the configured `baseUrl` never
  reached the generated service, and `<NAME>_URL` was ignored, so every route returned 500.
- `{id}` in a backend path was sent as Python's built-in `id` function; path parameters are now
  substituted and URL-encoded (`:id` works too). Query strings are forwarded.
- `requiresAuth` was ignored; such routes now require a valid JWT and return 401 otherwise.
- Backend 4xx responses became 500 with the exception text; they are now passed through.
- Regenerating appended the router imports to `main.py` again on every run. Routers are now
  listed in a generated `routers/__init__.py`; older `main.py` files are fixed up in place.
- `main.py` in `async: false` projects called the middleware's `call_next` without `await`.
- `add-template` wrote template services in random order; it now sorts them (Node.js and Python).

### Added
- Per-backend `timeout`, `retries` and `circuitBreaker` settings for Python projects (same
  format as Node.js: times in ms), with `<NAME>_TIMEOUT`, `<NAME>_RETRIES`,
  `<NAME>_CIRCUIT_FAILURE_THRESHOLD` and `<NAME>_CIRCUIT_RESET_TIMEOUT` overrides that can
  also live in `.env`.
- Python runtime files `utils/upstream.py` and `services/http_client.py`; `generate` adds them
  to existing projects and upgrades `utils/circuit_breaker.py`, keeping the old copy as `.bak`.
- Generated service classes with typed methods per endpoint, sharing the routes' client and
  breaker.
- `tests/conftest.py` provides an `auth_headers` fixture with a valid JWT.

### Changed
- Generated FastAPI routes use the full `path` from the config instead of an `/api/<backend>`
  router prefix, and are always async (`project.async` no longer affects them).
- Python configs give times in milliseconds, like Node.js. `generate` rejects `timeout` or
  `resetTimeout` values under 100 ms, which were meant as seconds (`"30s"` also works).
  `circuitBreaker.recoveryTimeout` is accepted as an alias of `resetTimeout`.
- `dependencies.py`: `get_current_user` now returns the JWT payload (it always returned `None`),
  and `require_auth` uses the same JWT check as generated routes.
- `CircuitBreaker` (Python) admits a single trial request when half-open, ignores 4xx errors,
  defaults to a 30 s `timeout`, and raises `CircuitOpenError` (a `CircuitBreakerError`) with
  `retry_after`.

## [3.4.0] - 2026-10-15

Generated Express and Fastify routes are now real proxies: they forward path parameters and
query strings, time out, retry safely, stop calling failing backends, and tell clients what
went wrong. See [Generated Node.js Routes](docs/NODEJS_ROUTES.md).

### Added
- **Timeouts, retries and a circuit breaker per backend** in generated routes. Configure them
  per backend with `timeout`, `retries` and `circuitBreaker` in `bffgen.config.json` (defaults
  10 s, 2 retries, breaker opening after 5 consecutive failures for 30 s), or override them with
  `<NAME>_TIMEOUT`, `<NAME>_RETRIES`, `<NAME>_CIRCUIT_FAILURE_THRESHOLD` and
  `<NAME>_CIRCUIT_RESET_TIMEOUT`. Only `GET`, `HEAD` and `OPTIONS` requests are retried.
- **Gateway status codes for backend failures**: `504` when a backend times out, `503` when it
  is unreachable or its circuit is open (with `Retry-After`), `502` when it returns a 5xx. The
  body is `{ error, message, code, service }`; a backend's 5xx body is no longer passed on.
- `src/utils/upstream.js`, the runtime that generated routes use. `bffgen generate` adds it to
  existing projects and upgrades outdated `httpClient.js` and `circuit-breaker.js` files,
  keeping your previous copies as `.bak`.

### Changed
- In `httpClient.js`, `retries` now means extra attempts (it was total attempts), and the
  default timeout is 10 s (was 30 s). Failures throw `UpstreamError`, and 4xx responses from
  `request()` throw `HttpError` with the backend's status and body.
- In `circuit-breaker.js`, the half-open state admits a single trial request (it admitted every
  request), 4xx errors no longer count as failures, and the default `resetTimeout` is 30 s
  (was 60 s). Open-circuit rejections throw `CircuitOpenError`.
- Generated services report the backend's 4xx status, or 502/503/504, instead of 500.
- Backend environment variable prefixes replace characters other than letters and digits with
  `_` (`user-service` → `USER_SERVICE_URL`). `<NAME>_SERVICE_URL`, which `init` writes to
  `.env.example`, is now honored too.

### Fixed
- **Path parameters were not substituted**: `/api/users/42` called the backend at
  `/users/:id`. Parameters are now substituted and URL-encoded; `{id}` style is accepted too.
- **Query strings were dropped.** They are forwarded unchanged.
- **Backend 4xx responses** such as `404` reached clients with a bffgen error body; they are now
  passed through as is, along with `content-type`, `cache-control`, `etag`, `last-modified` and
  `location` headers.
- Non-JSON and empty (`204`) backend responses made generated routes fail with 500.
- `generate` now reports endpoints whose backend `path` uses a parameter missing from
  `exposeAs`, or whose paths contain characters that would break the generated code.

### Documentation
- README: the version badge now tracks npm, and the `go install` instructions, which installed an
  old v1.x release or failed, are replaced with a note explaining why and how to install instead.
- `docs/REGENERATION_SAFE_SCAFFOLDING.md` now states which Node.js files `generate` overwrites.
- Removed unverified time-savings figures from the docs, and fixed broken documentation links.

## [3.3.0] - 2026-10-11

Generated Express and Fastify projects now pass `npm run lint` and `npm test` out of the box.

### Added
- **ESLint configuration for generated Node.js projects** - `bffgen init` now writes an
  `eslint.config.js` (ESLint 9 flat config, `@eslint/js` recommended rules, Node and Jest globals).
  Previously `npm run lint` failed because no config file existed. `lint` now checks the whole
  project (`eslint .`), including tests.

### Changed
- Generated Express/Fastify projects use **ESLint 9** (was ESLint 8, which is end-of-life).
- Generated Fastify `src/index.js` exports `buildApp()`, which returns a configured Fastify instance;
  the server only starts listening when the file is run directly. Express `src/index.js` likewise only
  calls `listen()` when run directly. This lets tests import the app without binding a port.
- Generated controller/service handler names are now camelCase identifiers derived from the route,
  e.g. `GET /api/users/:id` → `getApiUsersById` (was `getapiusers:id`).

### Fixed
- **Generated dependency versions were empty** - `bffgen init` for Express and Fastify wrote every
  dependency in `package.json` as `""`, so npm installed the latest major versions (e.g. Express 5,
  ESLint 10) instead of the versions in `internal/registry/versions.yaml`. Versions are now loaded
  from the manifest.
- **Python `requirements.txt` was not rendered** - FastAPI projects contained literal
  `{{GetVersion "..."}}` lines, which broke `pip install -r requirements.txt`. It is now rendered
  with the manifest versions.
- `GetVersion` in templates now fails generation when a package is missing from the manifest,
  instead of silently emitting an empty version.
- **Syntax errors in generated controllers and services** - any endpoint with a path parameter
  (e.g. `/users/:id`) produced an invalid method name, so the files could not be loaded.
- **Generated GET/HEAD routes failed with Express 4** - routes forwarded `req.body` (`{}` under
  `express.json()`) on GET requests, and `fetch` rejects GET/HEAD requests with a body. Bodies are now
  only forwarded for methods that accept one.
- **Fastify JWT authentication returned 500** - `src/index.js` requires `jsonwebtoken`, but it was
  missing from the generated `package.json`.
- **Generated Jest setup did not run** - `jest.config.js` referenced the uninstalled
  `jest-watch-typeahead` plugin and misspelled `coverageThreshold`; the Express health test imported
  the app from the wrong path; Fastify's ESM-only `cookie@2` dependency could not be loaded by Jest
  (now transformed via `@babel/plugin-transform-modules-commonjs`).
- **Fastify health tests asserted nothing** - every assertion was commented out. They now exercise
  `/health`, `/ready`, and the 404 handler via `app.inject()`.
- Lint errors in generated utilities (`no-prototype-builtins`, unused import, useless try/catch).

### Security
- `bffgen template install` now passes `--` before the repository URL to `git clone`, so a URL
  beginning with `-` cannot be interpreted as a git option.

### Internal
- CI: upgrade golangci-lint to v1.64.8 (v1.63.4 could not lint a Go 1.24 module, so CI had been
  failing since v3.0.0), pin gosec to v2.29.0, exclude non-compilable `templates/` from gosec, and fix the pre-existing
  lint findings (unchecked errors, dead code, ineffectual assignments).

## [3.2.0] - 2026-01-10

### Added
- **Dynamic Dependency Management System** - Major architectural improvement
  - Central version manifest (`internal/registry/versions.yaml`) - single source of truth for 50+ dependencies
  - NPM registry client for fetching latest package versions from npmjs.org
  - PyPI registry client for Python package versions from pypi.org
  - 24-hour disk cache for fetched versions (`~/.bffgen/cache/versions/`)
  - New `bffgen update-deps` CLI command to update dependency versions
    - `--dry-run` flag to preview updates
    - `--runtime` flag to update specific runtime only
  - Template function `GetVersion` for dynamic version substitution
  - Concurrent package fetching for improved performance

### Changed
- Converted Express templates to use dynamic versions from manifest
- Converted Fastify templates to use dynamic versions from manifest
- Converted Python FastAPI templates to use dynamic versions from manifest
- Template rendering now supports custom function maps
- Dependency versions no longer hardcoded in templates

### Improved
- Eliminated need to rebuild binary for dependency updates
- Reduced maintenance burden - one YAML file instead of multiple templates
- Foundation for automated CI/CD dependency updates
- Faster iteration on dependency changes

### Technical Details
- New packages: `internal/registry/` with manifest loader, NPM client, PyPI client, and caching
- New file: `internal/templates/versions.go` with template helper functions
- Modified: `internal/templates/loader.go` to support `GetVersion` function map
- ~850 lines of new code

## [3.1.0] - 2026-01-10

_Never tagged or published; these changes first shipped in 3.2.0._

### Fixed
- **CI/CD Version Mismatch** - Updated release workflow to use Go 1.24 (matching go.mod)
- **Template Path Errors** - Corrected all Node.js runtime template paths from `nodejs-*` to `node/*`
- **Incomplete GraphQL Support** - Removed nodejs-yoga runtime (incomplete implementation)

### Added
- **Windows ARM64 Support** - Added to both CI/CD builds and NPM package
  - Surface Pro X and other Windows on ARM devices now supported
  - Binary releases include windows-arm64 target
  - NPM installation works on Windows ARM64

###Changed
- **Updated Node.js Version Requirement** - Minimum version now 18.0.0 (from 14.0.0)
  - Aligns with modern LTS versions
  - Drops EOL Node.js 14 support
- **Updated Dependencies to Latest Stable Versions**:
  - **Express**: 4.19.2, Helmet 8.0.0, Winston 3.15.0, dotenv 16.4.5
  - **Fastify**: 5.1.0 (major upgrade), @fastify/* plugins updated to compatible versions
  - **Python**: FastAPI 0.115.0+, Uvicorn 0.30.0+, Pydantic 2.9.0+
- Deprecated hardcoded dependency generation functions in `language_generators.go`
- Updated README to accurately reflect supported runtimes (removed nodejs-yoga mentions)

### Removed
- nodejs-yoga GraphQL runtime support (incomplete, misleading users)
- GRAPHQL_SUPPORT.md (moved to docs/ for clarity)

## [3.0.0] - 2025-12-28

### Added
- **Python/FastAPI Template** - Complete built-in template with async REST aggregation
  - FastAPI framework support with async/await patterns
  - Pydantic models for type-safe request/response validation
  - Parallel request aggregation for optimal performance
  - Auto-generated API documentation (Swagger/ReDoc)
  - Docker containerization support
  - Health check endpoints for Kubernetes
- **Template Management System**
  - Template installer for GitHub-based templates (`bffgen template install <url>`)
  - Template manager with caching and registry support
  - Template update and removal commands
  - Comprehensive template validation
  - Support for community templates via registry
- **Enhanced TUI (Terminal UI)**
  - Interactive template selector with fuzzy search
  - Test type selector with descriptions
  - Progress visualization with animated gradients
  - Enhanced error and message display
- **Watch Mode**
  - Auto-regeneration on configuration changes
  - Smart file watching with debouncing
  - Diff preview before applying changes
  - Automatic rollback on errors
- **Test Generation Improvements**
  - Comprehensive unit test generation
  - Integration test scaffolding
  - Mock generators for all supported languages
  - Test fixtures and helpers

### Changed
- Reorganized template directory structure (flattened `built-in/` to root level)
- Updated template loading logic to support bundled and community templates
- Enhanced scaffolding engine with better variable substitution
- Improved error messages and user feedback

### Fixed
- Template variable syntax consistency across all templates
- Go template variable format ({{PROJECT_NAME}} → consistent usage)
- Scaffolder test compilation errors
- Template loading from nested directories

### Tests
- Added comprehensive test suite for template installer (7 test cases)
- Added comprehensive test suite for scaffolder (7 test cases)
- Total test coverage: 31 tests for template system
- All tests passing ✅

### Documentation
- Added `CONTRIBUTING_TEMPLATES.md` for template creation guide
- Added `GRAPHQL_SUPPORT.md` for GraphQL implementation details
- Added `TEMPLATE_SYSTEM_DESIGN.md` for template system architecture
- Updated `.gitignore` to exclude internal documentation

## [2.2.1] - 2024-12-XX

### Fixed
- Linter errors and warnings
- Code formatting issues
- Pointer dereference warnings in tests

## [2.2.0] - 2024-XX-XX

### Added
- Python FastAPI runtime support (initial)
- Enhanced scaffolding capabilities

## [2.1.0] - 2024-XX-XX

### Added
- Additional runtime support
- Infrastructure improvements

## [2.0.1] - 2024-XX-XX

### Fixed
- Bug fixes and stability improvements

## [2.0.0] - 2024-XX-XX

### Added
- Major version release
- Complete rewrite of core functionality

---

[3.2.0]: https://github.com/RichGod93/bffgen/compare/v3.1.0...v3.2.0
[3.1.0]: https://github.com/RichGod93/bffgen/compare/v3.0.0...v3.1.0
[3.0.0]: https://github.com/RichGod93/bffgen/compare/v2.2.1...v3.0.0
[2.2.1]: https://github.com/RichGod93/bffgen/compare/v2.2.0...v2.2.1
[2.2.0]: https://github.com/RichGod93/bffgen/compare/v2.1.0...v2.2.0
[2.1.0]: https://github.com/RichGod93/bffgen/compare/v2.0.1...v2.1.0
[2.0.1]: https://github.com/RichGod93/bffgen/compare/v2.0.0...v2.0.1
[2.0.0]: https://github.com/RichGod93/bffgen/releases/tag/v2.0.0
