# Metrics and tracing

Generated Express, Fastify, Apollo and FastAPI BFFs record Prometheus metrics out of the box, and can
send OpenTelemetry traces when they are created with `bffgen init --tracing`. Go projects have
neither yet.

The design and the decisions behind it are in [design/OBSERVABILITY.md](design/OBSERVABILITY.md).

## Metrics

Every new Node.js and FastAPI project serves Prometheus metrics on a port of its own, **9464**, at
`/metrics`. The public port (`PORT`, 8080) does not serve them: route and backend names are not
for the internet, and a separate port needs no auth, rate-limit or CORS exceptions. Publish 9464
only to your Prometheus, never to the internet.

```bash
npm run dev
curl -s localhost:9464/metrics | grep bffgen_
```

### What is recorded

| Metric | Type | Labels |
|---|---|---|
| `http_server_request_duration_seconds` | histogram | `http_request_method`, `http_route`, `http_response_status_code` |
| `http_client_request_duration_seconds` | histogram, one sample per attempt (retries included) | `bff_backend`, `http_request_method`, `http_response_status_code`, `error_type` |
| `bffgen_upstream_requests_total` | counter, one per backend call (after retries) | `bff_backend`, `outcome` |
| `bffgen_circuit_breaker_state` | gauge: 1 for the current state, 0 for the others | `bff_backend`, `state` (`closed`, `open`, `half_open`) |
| `bffgen_aggregate_responses_total` | counter | `aggregate`, `result` (`complete`, `partial`, `failed`) |

Plus the process and runtime metrics of the client library (Node.js: `process_*`, `nodejs_*`;
Python: `python_*`, and `process_*` on Linux).

- The two histograms are the OpenTelemetry HTTP semantic conventions `http.server.request.duration`
  and `http.client.request.duration`, in seconds, with the recommended buckets (5 ms to 10 s), so
  dashboards and alerts written for other services work.
- `http_route` is the route template (`/api/users/:id`, FastAPI `/api/users/{id}`, Apollo
  `/graphql`), never the requested path, so the number of series stays bounded. Requests that match
  no route have `http_route=""`; methods outside the standard set are `_OTHER`.
- `outcome` is `ok`, `client_error` (a 4xx from the backend, passed through) or the failure code the
  BFF answers with: `UPSTREAM_TIMEOUT`, `UPSTREAM_UNAVAILABLE`, `UPSTREAM_ERROR`, `CIRCUIT_OPEN`.
  `error_type` is the same code for a failed attempt, and empty for a successful one; a timed-out or
  unreachable attempt has no status code.
- `aggregate` is the aggregate's route template; in Apollo projects it is the GraphQL field, such as
  `Query.dashboard`. `partial` means an optional source failed and its data is `null`.

Some queries:

```promql
# p95 latency per route
histogram_quantile(0.95, sum by (le, http_route) (rate(http_server_request_duration_seconds_bucket[5m])))
# share of backend calls that failed, per backend
sum by (bff_backend) (rate(bffgen_upstream_requests_total{outcome!~"ok|client_error"}[5m]))
  / sum by (bff_backend) (rate(bffgen_upstream_requests_total[5m]))
# backends whose circuit is open
bffgen_circuit_breaker_state{state="open"} == 1
# partial aggregate responses
sum by (aggregate) (rate(bffgen_aggregate_responses_total{result="partial"}[5m]))
```

### Settings

| Variable | Default | |
|---|---|---|
| `METRICS_ENABLED` | `true` | `false` turns metrics off: nothing is recorded and the port is not opened |
| `METRICS_PORT` | `9464` | `0` picks a free port (the generated tests do this) |
| `METRICS_HOST` | all interfaces | e.g. `127.0.0.1` to serve a sidecar only |
| `METRICS_PATH` | `/metrics` | |

If the port cannot be opened (for example, it is in use), the error is logged and the BFF keeps
serving without metrics.

Prometheus scrape configuration, for a BFF reachable as `bff`:

```yaml
scrape_configs:
  - job_name: bff
    static_configs:
      - targets: ["bff:9464"]
```

In docker-compose, give the BFF `expose: ["9464"]` (reachable by the other containers) rather than
`ports:` (published on the host). In Kubernetes, name the container port (`metrics: 9464`) and point
a ServiceMonitor or the `prometheus.io/port` annotation at it.

**FastAPI:** the metrics server is a thread in the application process, so run one process per
container (uvicorn without `--workers`); with several workers each would count only its own
requests. prometheus-client's multiprocess mode is not set up.

### Your own metrics

Register them on the same registry, and they are served with the others:

```js
// Node.js
const { client, registry } = require('./utils/metrics');
const orders = new client.Counter({ name: 'orders_placed_total', help: 'Orders placed', registers: [registry] });
```

```python
# FastAPI
from prometheus_client import Counter
from utils import metrics
orders = Counter("orders_placed", "Orders placed", registry=metrics.registry)
```

`registry` is `null` (Python: `None`) when metrics are off or the client library is missing, so
check `metrics.enabled` (Python: `metrics.ENABLED`) first if you support `METRICS_ENABLED=false`.

### Projects created before 3.16

`bffgen generate` upgrades the runtime files (your previous copies are kept as `.bak`) and adds
`src/utils/metrics.js` (FastAPI: `utils/metrics.py`). They record metrics once the client library is
installed, and `generate` prints the steps. bffgen does not edit `package.json`, `src/index.js`,
`requirements.txt` or `main.py`, so turning metrics on takes two changes:

**Express and Apollo**

```bash
npm install prom-client@15.1.3
```

```js
// src/index.js
const metrics = require('./utils/metrics');
// right after `const app = express();`, before the other middleware:
app.use(metrics.expressMiddleware());
// after `const server = app.listen(...)`:
const metricsServer = metrics.startServer();
// in the SIGTERM handler:
metricsServer?.close();
```

**Fastify**

```js
// src/index.js
const metrics = require('./utils/metrics');
// in buildApp(), right after `const fastify = Fastify({ ... });`:
metrics.fastifyHook(fastify);
// in start(), after buildApp():
const metricsServer = metrics.startServer();
fastify.addHook('onClose', (instance, done) => (metricsServer ? metricsServer.close(() => done()) : done()));
```

**FastAPI**: add `prometheus-client>=0.27.0,<1.0.0` to `requirements.txt` and install it, then in
`main.py`:

```python
from utils import metrics

@asynccontextmanager
async def lifespan(app: FastAPI):
    metrics_server = metrics.start_server()
    yield
    metrics.stop_server(metrics_server)
    await close_upstreams()

# after the other app.add_middleware(...) calls, so it is the outermost middleware:
app.add_middleware(metrics.MetricsMiddleware)
```

If the project already has a file of its own at `src/utils/metrics.js` (or `utils/metrics.py`),
`generate` stops before writing anything: the runtime needs that path. Rename your file and run it
again.

## Tracing

```bash
bffgen init my-bff --lang nodejs-express --tracing   # also nodejs-fastify, nodejs-apollo, python-fastapi
```

`--tracing` adds the OpenTelemetry SDK and a tracing file that is yours to change (bffgen does not
touch it again): `src/tracing.js`, which `src/index.js` requires on its first line, or `tracing.py`,
which `main.py` sets up. Without the flag, projects install none of these packages.

Tracing stays off until an OTLP endpoint is configured, so the same build runs with or without a
collector:

| Variable | |
|---|---|
| `OTEL_EXPORTER_OTLP_ENDPOINT` | e.g. `http://otel-collector:4318`; traces go to `<endpoint>/v1/traces` |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | full URL for traces only; overrides the one above |
| `OTEL_SERVICE_NAME` | defaults to the project name |
| `OTEL_SDK_DISABLED=true` | turns tracing off even with an endpoint |

The SDK reads the other standard variables too, such as `OTEL_TRACES_SAMPLER` and
`OTEL_TRACES_SAMPLER_ARG`, `OTEL_EXPORTER_OTLP_HEADERS` and `OTEL_RESOURCE_ATTRIBUTES`. Spans are
sent with OTLP over HTTP (port 4318): JSON from Node.js, protobuf from Python.
`OTEL_EXPORTER_OTLP_PROTOCOL` is not read; change the exporter in the tracing file if you need gRPC.

To try it locally with Jaeger:

```bash
docker run --rm -p 16686:16686 -p 4318:4318 jaegertracing/jaeger:latest
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 npm run dev
# send some requests, then open http://localhost:16686
```

### What a trace contains

- A server span for each request (`/health`, `/ready` and `/live` are not traced), with child spans
  for the framework's middleware and handler (Express and Fastify instrumentations).
- A client span for each attempt of a backend call, with the attributes `bff.backend` (the backend's
  name) and `bff.attempt` (1, 2, ... with retries). A failed attempt has the error status and an
  exception event; the outcome codes are in the metrics.
- The W3C `traceparent` header on each backend call, so the backend's spans join the same trace.
- Spans still buffered at shutdown are sent before the process exits (SIGTERM).

### Trace headers are forwarded in every project

`traceparent` and `tracestate` are in the forwarded request headers of every project, with or
without `--tracing`. A trace started before the BFF (at a gateway or in the browser) therefore
reaches the backends. With tracing on, the BFF's own client span becomes the backend's parent.

### Adding tracing to an existing project

**Node.js:** install the packages, add the tracing file and require it first.

```bash
npm install @opentelemetry/api@1.10.0 @opentelemetry/sdk-node@0.303.0 \
  @opentelemetry/exporter-trace-otlp-http@0.303.0 @opentelemetry/instrumentation-http@0.303.0 \
  @opentelemetry/instrumentation-express@0.75.0   # Fastify: @fastify/otel@1.0.3 instead
```

Copy `src/tracing.js` from a project created with `bffgen init <name> --lang <same> --tracing
--skip-install`, then in `src/index.js`:

```js
// first line, before anything else is required:
const { shutdownTracing } = require('./tracing');
// in the SIGTERM handler, once the server has closed (Express):
shutdownTracing().finally(() => process.exit(0));
// Fastify, after `await fastify.close()`:
await shutdownTracing();
```

The runtime files of 3.16 already pass the backend and attempt to the instrumentation; with older
runtime files, run `bffgen generate` first.

**FastAPI:** add these to `requirements.txt` and install them, copy `tracing.py` from a project
created with `--tracing`, and call it from `main.py`.

```text
opentelemetry-sdk>=1.46.2,<1.47.0
opentelemetry-exporter-otlp-proto-http>=1.46.2,<1.47.0
opentelemetry-instrumentation-fastapi>=0.67b2,<0.68
opentelemetry-instrumentation-httpx>=0.67b2,<0.68
```

```python
from tracing import setup_tracing, shutdown_tracing

# right after `app = FastAPI(...)`:
setup_tracing(app)
# in lifespan, after yield:
shutdown_tracing()
```

The SDK and the instrumentations are one release train (they pin the same semantic conventions), so
upgrade them together.

## Overhead

Recording metrics adds work to every request. To measure what it costs in your setup, run the same
load test with `METRICS_ENABLED=false` and with the default, and compare. Tracing costs more than
metrics when it is on; use a sampler (`OTEL_TRACES_SAMPLER=parentbased_traceidratio`,
`OTEL_TRACES_SAMPLER_ARG=0.1`) under high load.

## How this is tested

- Runtime unit tests: `test/runtime/metrics.test.js` (Node.js) and the `MetricsTest` cases in
  `cmd/bffgen/commands/testdata/python_runtime_test.py` check every metric and label for successful,
  4xx, timed-out, unreachable, 5xx and circuit-open calls, retries and aggregates, and that metrics
  do nothing without the client library or with `METRICS_ENABLED=false`.
- End to end, in CI: `test/e2e/metrics-checks.js` scrapes the metrics port of each generated project
  after the HTTP and fault-tolerance checks; `test/e2e/tracing.js` runs a project created with
  `--tracing` against an OTLP receiver and checks propagation, export, shutdown and tracing off.
