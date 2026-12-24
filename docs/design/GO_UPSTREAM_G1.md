# Design: Go upstream runtime (Go parity step G1), v3.15

Status: accepted 2026-12-24 (all four decisions as recommended). Delivered (steps 1-3).

## Goal

Generated Go BFFs proxy routes with the same behaviour as the Node.js targets: configuration from
`bff.config.yaml` overridable by environment variables, one HTTP client per backend with a timeout,
retries for idempotent requests and a circuit breaker, and RFC 9110 errors. This is step G1 of the Go
parity plan (ROADMAP "Product rollout plan"); auth, rate limiting (G2), aggregation (G3), regeneration
safety and generated tests (G4) and real Echo/Fiber servers (G5) follow in later releases. The Go target
stays "experimental" until G4.

## What the Go target does today (checked 2026-12-23, 3.14.3 + release/v3.15.0)

- `main.go` is the whole server, between bffgen markers: Chi, CORS, `/health`, and one route per
  endpoint calling `createProxyHandler(baseURL, backendPath)` (`httputil.ReverseProxy`).
- **Path parameters do not work.** Routes are registered as written (`/api/users/:id`), but Chi
  parameters are `{id}`, so `GET /api/users/42` is 404; the backend path is not filled in either.
- No timeout (a hanging backend holds the request forever), no retries, no circuit breaker; every
  proxy error is a plain-text `502 Bad Gateway`. Backend 5xx bodies are passed to the client.
- All request headers are forwarded (cookies included); all response headers are passed back.
- Base URLs are hard-coded in `main.go`; the port comes from `settings.port`. No environment
  variables are read. `settings.timeout` and `settings.retries` are written by init but unused.
- Routes follow the YAML map, so their order in `main.go` is not specified.

## Design

### Files

| File | Owner |
|---|---|
| `main.go` | generated between bffgen markers, as today (server, routes, one upstream per backend) |
| `internal/upstream/upstream.go` | bffgen runtime (`bffgen:runtime 1`): config, client, retries, errors, proxy |
| `internal/upstream/breaker.go` | bffgen runtime (`bffgen:runtime 1`): circuit breaker |

The runtime files work like the Node.js ones: `bffgen generate` writes them if missing and replaces
them, keeping a `.bak`, when bffgen ships a newer runtime version; a file without a marker is the
user's and is left alone. They use only the standard library (no new module dependencies).

### Generated routes

```go
users := upstream.New("users", upstream.Options{
	EnvKey: "USERS", BaseURL: "http://localhost:4001/api",
	Timeout: 2 * time.Second, Retries: 1,
	Breaker: upstream.BreakerOptions{Enabled: true, FailureThreshold: 3, ResetTimeout: 5 * time.Second},
})
// GET /api/users/:id -> GET /users/:id
r.Get("/api/users/{id}", users.Proxy("GET", "/users/{id}", chi.URLParam))
```

- Path parameters in `exposeAs` and `path` may be written `:id` or `{id}` (as in the Node.js config)
  and are registered in Chi's `{id}` form. Values are URL-encoded into the backend path. The same
  validation as the Node.js generator applies (URL path characters only; every backend parameter
  must be defined by `exposeAs`).
- `Proxy` takes the router's parameter function, so the runtime does not depend on Chi (G5: Echo,
  Fiber).
- Backends and endpoints are written in a fixed order (backends by name, endpoints in config order),
  so the same config gives a byte-identical `main.go`.
- One upstream per backend, shared by its routes (one connection pool and one breaker per backend).

### Configuration

`bff.config.yaml` stays the Go config format. Per backend, the same keys as `bffgen.config.json`:

```yaml
services:
  users:
    baseUrl: http://localhost:4001/api
    timeout: 2s              # per attempt; a duration or a number of ms (default 10s)
    retries: 1               # extra attempts for GET, HEAD, OPTIONS (default 2)
    circuitBreaker:          # default: enabled, 5 failures, 30s
      enabled: true
      failureThreshold: 3
      resetTimeout: 5s
    endpoints: [...]
settings:
  port: 8080
  timeout: 10s               # default for backends without their own (written by init, now used)
  retries: 2
```

Environment variables override the config at start-up, with the Node.js names: `PORT`, and per
backend `<KEY>_URL`, `<KEY>_TIMEOUT` (ms), `<KEY>_RETRIES`, `<KEY>_CIRCUIT_FAILURE_THRESHOLD`,
`<KEY>_CIRCUIT_RESET_TIMEOUT` (ms), where `<KEY>` is the backend name in upper case with other
characters as `_` (`user-service` → `USER_SERVICE`). `bffgen convert` carries the new keys both ways.

### Behaviour (same as `src/utils/upstream.js` and `httpClient.js`)

- Request: method, query string forwarded verbatim; body forwarded except for GET and HEAD. Request
  headers forwarded: `accept`, `accept-language`, `authorization`, `content-type`,
  `if-modified-since`, `if-none-match`; nothing else (no cookies, no hop-by-hop headers).
- Response: status and body below 500 passed through (4xx with its body; 3xx not followed). Response
  headers passed back: `cache-control`, `content-type`, `etag`, `last-modified`, `location`.
  Compressed bodies are decoded (Go's transport asks for gzip and decodes it, since the client's
  `accept-encoding` is not forwarded).
- Each attempt has its own timeout, covering the body as well as the headers. GET, HEAD and OPTIONS
  are retried after a timeout, a connection failure or a 5xx, with backoff 100 ms × 2ⁿ.
- Circuit breaker per backend: `failureThreshold` consecutive failures (timeouts, connection
  failures, 5xx; not 4xx) open it; after `resetTimeout` one trial request is let through, which
  closes it on success or reopens it.
- Errors, as JSON `{ "error", "message", "code", "service" }`:

| Failure | Status | `code` |
|---|---|---|
| no response within the timeout | 504 | `UPSTREAM_TIMEOUT` |
| backend unreachable | 503 | `UPSTREAM_UNAVAILABLE` |
| circuit open | 503 + `Retry-After` (seconds) | `CIRCUIT_OPEN` |
| backend 5xx (its body is not passed on) | 502 | `UPSTREAM_ERROR` |

- The server gets read/write timeouts (`http.Server` with `ReadHeaderTimeout`) instead of
  `http.ListenAndServe`, and logs one line per failed backend call.

### Not in G1

JWT auth and roles, rate limiting, request IDs (G2); aggregates (G3); the hash manifest for
regeneration, golangci-lint and generated tests (G4); Echo and Fiber servers (G5). `requiresAuth` and
`roles` in a Go config are still ignored; `generate` prints a warning naming them until G2.

## Tests

- Go unit tests for the runtime (`cmd/bffgen/commands/testdata/go_runtime/`, run by `TestGoRuntime`): the runtime files are copied into a temporary
  module and tested with `httptest` backends: params and query, header allowlists, body rules,
  timeout, retries (idempotent only), each error code, breaker open/half-open/closed, Retry-After,
  gzip, redirects, env overrides. Run in CI.
- Generator tests: route rendering (`{id}` registration, parameter validation), defaults and
  overrides, deterministic output, runtime marker and `.bak` replacement, `convert` round trip.
- `test/e2e/run.sh go-chi|go-echo|go-fiber`: after the current build checks, start `mock.js` and run
  the routing and fault-tolerance part of `checks.js` (`BFF_CHECKS=go`: no auth, RBAC or aggregate
  checks until G2/G3) with a Go config from `fixtures.py`.

## Implementation notes (steps 1-2)

- HEAD requests are answered by GET routes through Chi's `middleware.GetHead` (as Express does); the
  runtime keeps them HEAD upstream.
- Chi (and Echo) return parameter values still escaped when the request path has escapes Go would not
  write itself (`r.URL.RawPath` set, e.g. `%2F`); `upstream.PathParam(chi.URLParam)` unescapes them so
  each value is encoded once (found by the e2e "encoded slash" check).
- Request bodies over 5 MiB (the Express limit) are answered with 413.
- `settings.retries`, when present (including 0), is the default for backends without `retries`.
- `generate` refuses configs that would not start or compile: unsupported methods, a backend parameter
  not defined by `exposeAs`, parameter names other than letters/digits/_, a route defined twice (Chi
  panics on that), a `baseUrl` without http(s)://, two backends mapping to the same Go variable.
- `main.go` is gofmt-formatted, ends with a newline, and needs `go.mod` (for the import path of
  `internal/upstream`) once there are routes.
- `convert` writes backends in name order; JSON → YAML uses the Node.js defaults (10s, 2 retries) in
  `settings`, and keeps `requiresAuth` and `roles` (with a warning that Go does not enforce them yet).

## Decisions for review

1. Keep `bff.config.yaml` for Go and add the Node.js per-backend keys (rather than moving Go to
   `bffgen.config.json` now). Recommended: a format change is a separate decision with `convert`,
   docs and migration; the keys are the same, so a later switch stays mechanical.
2. Runtime as a package in the project (`internal/upstream`), versioned like the Node.js runtime.
   Recommended over a published Go module: no extra dependency, and users can read and step through it.
3. Standard library only (own breaker, no `sony/gobreaker` or `failsafe-go`). Recommended: about 80
   lines, same semantics as the Node.js breaker, nothing to keep up to date.
4. Fix the path parameter bug in G1 (a behaviour change for existing Go projects: routes that never
   matched start working). Recommended; noted in the CHANGELOG.

## Delivery (on release/v3.15.0, after review)

1. Runtime package + its unit tests.
2. Config keys, env overrides, `convert`; generator renders routes on the runtime (params fixed,
   deterministic).
3. e2e Go checks + CI; docs (README Go section, QUICK_REFERENCE, CHANGELOG).
