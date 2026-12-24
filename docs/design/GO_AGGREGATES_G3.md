# Design: Go aggregation with partial degradation (Go parity step G3), v3.17

Status: accepted 2026-12-24, decisions 1–5 as recommended. Delivered (steps 1-3).

## Goal

Generated Go BFFs serve the config-driven aggregates that the Node.js (Express, Fastify, Apollo) and
FastAPI targets have served since 3.9: one GET route that calls several backends in parallel and answers
with their combined responses. An optional source that fails leaves its data `null` (partial degradation);
a required source that fails, or every source failing, fails the whole aggregate. This is step G3 of the
Go parity plan (ROADMAP "Product rollout plan"), after G1 (upstream runtime, v3.15) and G2 (auth, roles,
rate limiting, v3.16). The Go target stays "experimental" until G4.

## What the Go target does today (checked 2026-12-24, release/v3.17.0)

- `bff.config.yaml` (`types.BFFConfig`) has `services` and `settings` only. An `aggregates` key is
  ignored by the YAML parser.
- `goBackends` skips services without endpoints, so a backend used only by aggregates would get no
  `upstream.New(...)`.
- `bffgen convert` (JSON → YAML) drops `aggregates` with the warning "Go projects define aggregators
  differently (see 'bffgen add-aggregator')".
- **Found while designing:** `bffgen add-aggregator` (Go projects only; it requires `bff.config.yaml`)
  writes `aggregators.json` and prints "Run 'bffgen generate' to update your Go code with aggregator
  routes". Nothing reads `aggregators.json`: `generate` produces no aggregator routes, and the
  `internal/aggregators` package it writes with is used by nothing else. The command has done nothing
  useful in any release checked. The README and docs do not mention it.
- The e2e suite writes the Go config without aggregates, and `checks.js` skips its aggregate block for
  `BFF_CHECKS=go`.

## Behaviour to match (Node.js `upstream.js` runtime 5 `aggregate()`; FastAPI the same)

Config (`bffgen.config.json`, validated by `parseAggregates` in `cmd/bffgen/commands/aggregates.go`):

```json
"aggregates": [
  { "name": "dashboard", "exposeAs": "/api/dashboard/:id", "requiresAuth": true, "roles": ["user"],
    "sources": [
      { "backend": "users",  "path": "/users/:id",         "as": "user", "required": true },
      { "backend": "orders", "path": "/orders?userId=:id", "as": "orders" } ] }
]
```

- GET only (HEAD answered by the GET route, without a body). `requiresAuth` and `roles` as for endpoints.
- Sources run in parallel, each through its backend's client: per-attempt timeout, retries, circuit
  breaker. So the aggregate takes as long as its slowest source, bounded by that source's timeout × attempts.
- Each source is a GET with the forwarded request headers, minus the conditional ones
  (`If-None-Match`, `If-Modified-Since`), and with `Accept: application/json`. Path parameters come from the
  aggregate's path. The client's query string is not forwarded; a source path may carry its own query.
- A source succeeds with a status below 400. Its data is the parsed JSON body (JSON content type), the
  text otherwise, and `null` for an empty body or a 204. A JSON content type with an invalid body is
  `UPSTREAM_ERROR`.
- 200 response: `{"data": {"<as>": <data or null>}, "sources": {"<as>": "ok" | "<code>"}}`, keys in
  config order. `<code>` is the failure code (`UPSTREAM_TIMEOUT`, `UPSTREAM_UNAVAILABLE`,
  `CIRCUIT_OPEN`, `UPSTREAM_ERROR`), or `UPSTREAM_CLIENT_ERROR` for a 4xx answer. A partial response
  is sent with `Cache-Control: no-store`.
- Failure: when a required source fails, or every source fails, the first such source in config order
  decides the response, exactly as a proxied route would answer. That is 502/503/504 with the JSON error
  body (and `Retry-After` for an open circuit), or the backend's 4xx passed through.

## Design

### Config (`bff.config.yaml`)

A top-level `aggregates` list with the same keys as `bffgen.config.json`. `backend` is a key of
`services`:

```yaml
aggregates:
  - name: dashboard
    exposeAs: /api/dashboard/:id        # or /api/dashboard/{id}
    requiresAuth: true
    sources:
      - { backend: users, path: /users/:id, as: user, required: true }
      - { backend: orders, path: /orders?userId=:id, as: orders }
```

`types.BFFConfig` gains `Aggregates []Aggregate` (typed, so `convert` can write it). `generate`
validates it with the existing `parseAggregates`, by giving it the config in the JSON shape (services as
a `backends` list with their endpoints). The rules and error messages are then the same as for
Node.js: a configured backend, unique `as` keys, source parameters defined by `exposeAs`, GET only, and
no clash with another aggregate or a GET endpoint. Go adds one check: parameter names must be valid Go
route parameters (`goParamName`), as for endpoints.

### Runtime: `internal/upstream/aggregate.go` (new file, `bffgen:runtime 1`)

```go
// Source is one backend call of an aggregate.
type Source struct {
    As       string    // key in the response
    Upstream *Upstream
    Path     string    // backend path with {name} parameters; may end in a query string
    Required bool
}

// Aggregate returns a handler that calls sources in parallel and answers as described above.
func Aggregate(sources []Source, param func(r *http.Request, name string) string) http.HandlerFunc
```

- One goroutine per source, `sync.WaitGroup`, `Upstream.Send` with `r.Context()`. If the client goes
  away, every call is cancelled and nothing is written (as `Proxy`).
- The body is written with ordered keys (config order). `encoding/json` sorts map keys, so the
  response is built from `json.RawMessage` parts.
- Failures are logged as `Proxy` logs them: open circuit at debug, others at warn.
- `upstream.go` (runtime 2) stays as it is, so existing projects get a new file and no `.bak`.

### Generated main.go

Inside the rate-limited group, after the endpoint routes, in config order:

```go
	// GET /api/dashboard/{id} (dashboard)
	r.With(auth.Require()).Get("/api/dashboard/{id}", upstream.Aggregate([]upstream.Source{
		{As: "user", Upstream: users, Path: "/users/{id}", Required: true},
		{As: "orders", Upstream: orders, Path: "/orders?userId={id}"},
	}, param))
```

Backends used only by aggregates get their `upstream.New(...)` like the others (sorted by name). The
`middleware.GetHead` already in `main.go` answers HEAD with the GET route; `net/http` drops the body.

### convert

- JSON → YAML carries `aggregates` over (the warning goes).
- YAML → JSON writes them back.
- `exposeAs` and `path` are copied as written. Both formats accept `:id` and `{id}`.

## Not in G3

- Metrics for aggregates: Go has no metrics yet (OBSERVABILITY.md, "not for Go").
- Generated Go tests (G4).
- A command that adds an aggregate to the config (ROADMAP: `bffgen add-aggregate`, all targets).

## Tests

- **Runtime unit tests** (`testdata/go_runtime/upstream/aggregate_test.go`, `httptest` backends, `-race`):
  - complete answer in config order;
  - optional source failing (timeout, unreachable, open circuit, 5xx, 4xx, invalid JSON) → null plus
    the code, `no-store`;
  - required source failing → the proxy answer (status, body, `Retry-After`; 4xx passed through with its
    headers);
  - all failing → first source decides;
  - text and empty bodies;
  - conditional headers stripped and `Accept` set; client query not forwarded; path parameters escaped;
  - parallelism: two 200 ms sources take under 400 ms;
  - client cancel → no write.
- **Generator tests:**
  - YAML parsing;
  - validation errors (reused messages plus the Go parameter check);
  - an aggregate-only backend gets `upstream.New`;
  - `auth.Require` with roles;
  - output deterministic;
  - convert round trip with aggregates.
- **e2e:** `fixtures.py` writes the same four aggregates into the Go config (an "inventory" backend
  already exists with endpoints). `checks.js` runs its aggregate block for Go (16 checks: 3 sources,
  partial degradation, failure codes, `no-store`, time bound, 404 passthrough, 5xx → 502 without leaking,
  all failing → 503, RBAC). For Go, every check in `checks.js` then runs except the Node.js demo login.

## Delivery

One commit per step, with a go-ahead between steps:

1. **Runtime:** `aggregate.go` and its unit tests; registered in `goRuntimeFiles`.
2. **Generator:**
   - `aggregates` in `types.BFFConfig`;
   - validation through `parseAggregates`;
   - main.go routes;
   - aggregate-only backends;
   - convert both ways;
   - generator tests.
3. **e2e, docs and `add-aggregator`:**
   - fixtures and checks for Go;
   - README Go section, QUICK_REFERENCE, the aggregation docs, CHANGELOG;
   - `add-aggregator` per decision 5.

## Decisions for review

1. **Config:** a top-level `aggregates` in `bff.config.yaml` with the same keys as
   `bffgen.config.json`, validated by the same code. *Recommended*: one schema across targets, and
   `convert` stays lossless. The alternative, a Go-specific shape such as aggregates under `services`,
   gains nothing.
2. **Runtime placement:** a new runtime file `internal/upstream/aggregate.go` in the same package.
   *Recommended*: `upstream.go` is not touched, so upgrading projects get one new file and no `.bak`.
   The alternative is to fold it into `upstream.go` (runtime 3).
3. **Response:** byte-for-byte the Node.js/FastAPI format, including keys in config order and
   `UPSTREAM_CLIENT_ERROR` for an optional source's 4xx. *Recommended*: clients and the e2e checks then
   don't depend on the BFF's language.
4. **convert:** carries `aggregates` both ways in G3. *Recommended*: the project rule is that config
   changes update `convert`, and dropping aggregates was only acceptable while Go had none.
5. **`add-aggregator`**, which writes an `aggregators.json` that nothing reads:
   - (a) *Recommended:* deprecate it in 3.17. It keeps its current behaviour but prints that
     `aggregators.json` is not used by `generate` and points to `aggregates` in the config. It is
     removed in a later minor release, and its help text says so.
   - (b) Remove it now: cleaner, but a command that disappears in a minor release can break scripts.
   - (c) Rewrite it to append an entry to `aggregates`: that is the future `add-aggregate` for all
     targets, and it widens G3.

## Implementation notes (step 1)

- In a source path's query string, parameter values are escaped as query values
  (`url.QueryEscape`, with spaces as `%20`), so a value such as `a&b=c` cannot add parameters. The
  path part uses `BuildPath` as `Proxy` does.
- JSON bodies are compacted (`json.Compact`) and embedded as they are. Text bodies and keys are
  encoded without HTML escaping, so `<`, `>` and `&` come out as Node.js writes them.
- A mutation check (no failure decision for required sources, no `no-store`, path escaping in the
  query) makes the unit tests fail as expected.

## Implementation notes (steps 2 and 3)

- `goAggregates` hands `parseAggregates` the config in the JSON shape (`goConfigForAggregates`), so
  Node.js and Go give the same error messages, prefixed `aggregates: `.
- Aggregate routes come after the endpoint routes in the rate-limited group, separated by blank lines.
- `add-aggregator` uses cobra's `Deprecated` field: a notice on every run, hidden from `--help`; its
  closing message no longer claims that `generate` adds routes.
- A 3.16 Go project regenerated with 3.17 gets `internal/upstream/aggregate.go` and no `.bak`; it builds,
  vets, and `generate --check` is clean.
