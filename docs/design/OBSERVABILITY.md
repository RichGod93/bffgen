# Design: metrics and tracing for generated BFFs, v3.16

Status: accepted 2026-12-24, decisions 1–6 as recommended below. Steps 1 (Node metrics) and 2 (Python metrics) are implemented.

## Goal

A generated Express, Fastify, Apollo or FastAPI BFF can be operated without extra code: Prometheus
metrics for incoming requests, backend calls, circuit breakers and aggregates, and OpenTelemetry
traces that follow a request from the client through the BFF to each backend. Names follow the
OpenTelemetry HTTP semantic conventions, so dashboards and alerts written for other services work.
Go gets this after G4 (it is behind on auth and aggregation first); G2 (Go auth and rate limiting)
is the other half of v3.16 and has its own design.

## What generated projects do today (checked 2026-12-24, 3.15.0)

- `/health` and `/ready` (fixed JSON), request IDs (`X-Request-ID`, forwarded to backends), and one
  log line per request (Fastify's JSON logger; a plain-text line in Express; FastAPI's logging
  middleware). No metrics, no tracing.
- `bffgen.config.json` from `init` has `features.monitoring: { "health", "ready", "metrics": "/metrics" }`.
  Nothing reads it and nothing serves `/metrics`; the schema does not define it. It is a claim the
  generated code does not keep.
- The upstream runtime (`upstream.js`, `httpClient.js`, `circuit-breaker.js`; Python `upstream.py`
  and friends) already knows everything worth measuring: backend name, attempt, outcome code,
  breaker transitions, aggregate source results.
- `traceparent`/`tracestate` are not in the request header allowlist, so an incoming trace context
  is dropped before it reaches the backends.

## Design

### Metrics

Libraries: `prom-client` 15 (Node; no OpenTelemetry needed for metrics, small, stable) and
`prometheus_client` 0.27 (Python). Prometheus text format, scraped from `/metrics`; the Python
server also answers OpenMetrics when the scraper's `Accept` header asks for it (the library's
own negotiation). Python's metrics server is a thread in the application process, so it needs
one process per container (uvicorn without `--workers`); multiprocess mode is not supported.
Python process metrics (`process_*`) exist on Linux only (prometheus_client reads `/proc`).

| Metric | Type | Labels |
|---|---|---|
| `http_server_request_duration_seconds` | histogram | `http_request_method`, `http_route`, `http_response_status_code` |
| `http_client_request_duration_seconds` | histogram, one sample per attempt | `bff_backend`, `http_request_method`, `http_response_status_code`, `error_type` |
| `bffgen_upstream_requests_total` | counter, one per call (after retries) | `bff_backend`, `outcome` (`ok`, `client_error`, `UPSTREAM_TIMEOUT`, `UPSTREAM_UNAVAILABLE`, `UPSTREAM_ERROR`, `CIRCUIT_OPEN`) |
| `bffgen_circuit_breaker_state` | gauge, 1 for the current state | `bff_backend`, `state` (`closed`, `open`, `half_open`) |
| `bffgen_aggregate_responses_total` | counter | `aggregate`, `result` (`complete`, `partial`, `failed`) |
| process and runtime metrics | | prom-client `collectDefaultMetrics`; Python's default collectors |

- The first two are `http.server.request.duration` and `http.client.request.duration` from the
  OpenTelemetry semantic conventions (stable), named as the OpenTelemetry Prometheus exporter
  would name them, with the recommended buckets 0.005 … 10 s.
- `http_route` is the route template (`/api/users/:id`, `/graphql`), never the raw path, so the
  number of series stays bounded; requests that match no route get `http_route=""`.
  `error_type` is the outcome code for failed attempts (`UPSTREAM_TIMEOUT`, …), else empty.
- The runtime records through `src/utils/metrics.js` (Python `utils/metrics.py`), a new runtime file.
  If `prom-client` is not installed it does nothing, so upgraded runtime files never break a project
  that has not opted in (see decision 4).
- Settings by environment variable: `METRICS_ENABLED` (default `true`), `METRICS_PORT` (default
  `9464`, see decision 2), `METRICS_HOST` (default: all interfaces), `METRICS_PATH` (default `/metrics`).
- `http_request_method` is `_OTHER` for methods outside the standard set, as the conventions
  prescribe. In Express, middleware mounted at a path that answers without a route (for example
  `app.use('/graphql', …)`, or the rate limiter's 429 at `/api`) reports that mount path.
- A file of the user's at `src/utils/metrics.js` (no runtime marker) stops `generate` before
  anything is written, because `upstream.js` and `httpClient.js` require bffgen's copy.

### Tracing

- Node: `src/tracing.js`, loaded before the app (`node --require ./src/tracing.js src/index.js` in
  the `start` and `dev` scripts, because instrumentation must patch `http` before it is required).
  It starts the OpenTelemetry Node SDK (`@opentelemetry/sdk-node` 0.303) with the `http` and
  `express` instrumentations (Fastify: `@fastify/otel`, which replaces the deprecated
  `@opentelemetry/instrumentation-fastify`) and an OTLP exporter. Node 22.20+, which generated
  projects already require.
- Python: `tracing.py`, called from `main.py`: the OpenTelemetry SDK with the FastAPI and httpx
  instrumentations and an OTLP exporter.
- Off unless `OTEL_EXPORTER_OTLP_ENDPOINT` (or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`) is set; all
  standard `OTEL_*` variables work (`OTEL_SERVICE_NAME` defaults to the project name,
  `OTEL_TRACES_SAMPLER`, `OTEL_EXPORTER_OTLP_PROTOCOL`, …).
- One server span per request, one client span per backend attempt (from the `http`/httpx
  instrumentation, since the runtime's HTTP client uses them), with W3C `traceparent` injected
  into each backend call. The runtime adds `bff.backend` and the attempt number to the client span,
  and the outcome code when it fails.
- `traceparent` and `tracestate` join the forwarded request headers in every case, so a trace
  started at a gateway reaches the backends even when the BFF itself does not trace.

### Apollo

Same as Express (Apollo projects are Express projects): `/graphql` is one `http_route`; backend
calls from resolvers are measured and traced like REST routes. Per-operation metrics are left out
(operation names are client-chosen and unbounded).

### Not in v3.16

Go (after G4), logs over OTLP, OpenTelemetry metrics export (Prometheus scraping only), exemplars,
per-GraphQL-operation metrics, a Grafana dashboard (maybe as a docs example later).

## Tests

- Runtime unit tests (Node `test/runtime`, Python `TestPythonRuntime`): each metric is recorded with
  the right labels for ok, 4xx, timeout, unreachable, 5xx, open circuit, retries, aggregates complete
  and partial; `metrics.js` is a no-op without `prom-client`.
- e2e (`test/e2e/checks.js`, all Node and Python targets): after the existing checks, scrape the
  metrics port and check route templates (no raw `/api/users/42`), status codes, backend outcomes,
  breaker state `open` for the unreachable backend, `partial` for the degraded aggregate.
  A tracing run: start the BFF with `OTEL_EXPORTER_OTLP_ENDPOINT` pointing at a small OTLP/HTTP
  receiver in `mock.js`; send a request with a `traceparent`; check the backend got the same trace id
  with a new parent span id, and the receiver got spans for it.
- Generated projects still pass lint, their own tests and `npm audit` / `pip-audit` with the new
  dependencies.

## Decisions (accepted 2026-12-24 as recommended)

1. **Metrics on by default** in new projects (`METRICS_ENABLED=false` turns them off), rather than an
   `init` flag. Recommended: metrics are what operators expect from a production BFF, `prom-client`
   is small (2 dependencies: `tdigest`, `@opentelemetry/api`), and an opt-in flag would mean most
   projects never get them.
2. **Metrics on their own port**, `METRICS_PORT` 9464 (the OpenTelemetry Prometheus exporter's
   default), not `/metrics` on the public port. Recommended: route and backend names are not for the
   internet, and a separate port needs no auth, rate-limit exemption or CORS rules. Kubernetes and
   docker-compose scrape it like any other port. Alternative: same port, with an optional
   `METRICS_TOKEN`.
3. **Tracing as an `init` option** (`--tracing`, and a question in the interactive `init`), off by
   default; when included it stays inactive until `OTEL_EXPORTER_OTLP_ENDPOINT` is set. Recommended:
   the OpenTelemetry SDK adds about 20 packages to every install and audit, which projects without a
   collector do not need. `traceparent`/`tracestate` are forwarded either way.
4. **Existing projects are not edited.** `bffgen generate` upgrades the runtime files (with `.bak`,
   as usual) so they record metrics when `prom-client` is present, and prints the two steps to turn
   metrics on (install the package, add two lines to `src/index.js`); docs show the same for tracing.
   Recommended: `package.json` and `src/index.js` are the user's files.
5. **Remove `features.monitoring`** from the `bffgen.config.json` that `init` writes; metrics and
   tracing are configured by environment variables (12-factor, the same in Docker and Kubernetes).
   Recommended: it is unused today, and per-deployment settings do not belong in the generated config.
6. **Thesis benchmark**: the generated BFFs keep their default (metrics on, tracing absent), and the
   overhead is measured once with `METRICS_ENABLED=false` and reported. Your call, since it changes
   what the H3 comparison measures; the alternative is benchmarking with metrics off.

## Delivery (on release/v3.16.0, after review)

1. Node metrics: `metrics.js`, runtime hooks, Express/Fastify/Apollo middleware and metrics server,
   `prom-client` pin, runtime tests.
2. Python metrics: the same for FastAPI.
3. Tracing for Node and Python (`--tracing`), header forwarding, OTLP receiver in `mock.js`.
4. e2e checks for all targets, CI, docs (README, QUICK_REFERENCE, a new `docs/OBSERVABILITY.md`), CHANGELOG.

Then G2 (Go JWT, roles, rate limiting) with its own short design.
