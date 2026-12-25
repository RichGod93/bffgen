# bffgen

<!-- readme:begin:intro -->
**Generate a Backend-for-Frontend from a config file.** bffgen scaffolds a BFF in **Node.js (Express or
Fastify, or GraphQL with Apollo Server)** or **Python (FastAPI)** that proxies and aggregates your backend
services, with JWT auth and roles, rate limiting, timeouts, retries and circuit breakers already wired in. Edit `bffgen.config.json`,
run `bffgen generate`, and your own code survives regeneration.
<!-- readme:end:intro -->

[![CI](https://github.com/RichGod93/bffgen/actions/workflows/ci.yml/badge.svg)](https://github.com/RichGod93/bffgen/actions/workflows/ci.yml)
[![npm](https://img.shields.io/npm/v/bffgen.svg)](https://www.npmjs.com/package/bffgen)
[![npm downloads](https://img.shields.io/npm/dm/bffgen.svg)](https://www.npmjs.com/package/bffgen)
[![Node](https://img.shields.io/badge/Node-22.20+-green.svg)](https://nodejs.org/)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](LICENSE)
[![DOI](https://zenodo.org/badge/DOI/10.5281/zenodo.25527285.svg)](https://doi.org/10.5281/zenodo.25527285)

![bffgen init, an aggregate in bffgen.config.json, bffgen generate, and one request that combines three backends](docs/demo/demo.gif)

```bash
npm create bff my-bff        # asks for framework, package manager, CORS origins and middleware
cd my-bff && npm run dev     # or pnpm dev / yarn dev
curl localhost:8080/health
```

<!-- readme:begin:features -->
**What you get** (Express and Fastify; FastAPI has the same routing, auth and resilience):

- **Routes from config**: each endpoint in `bffgen.config.json` becomes a proxy route with path
  parameters, query strings and safe headers forwarded.
- **Aggregation**: one endpoint that calls several backends in parallel; optional sources degrade to
  `null` instead of failing the response.
- **Auth**: JWT verification (401) and per-endpoint roles (403).
- **Resilience**: per-backend timeout, retries for idempotent methods, a circuit breaker, and RFC 9110
  errors (504 timeout, 503 unavailable, 502 bad upstream).
- **A project that passes its own checks**: ESLint, Jest tests, Helmet, CORS, rate limiting, health
  check, graceful shutdown; optional Dockerfile and CI workflow.
- **Safe regeneration**: `bffgen generate` keeps files you edited (`--force` to overwrite, with a backup);
  same config, same output.
- **Observability**: Prometheus metrics on a separate port (request latency per route, backend calls,
  circuit breaker state, partial aggregates), and OpenTelemetry tracing with `init --tracing`
  ([details](https://github.com/RichGod93/bffgen/blob/master/docs/OBSERVABILITY.md)).
<!-- readme:end:features -->

Go support is experimental (a Chi proxy server with JWT auth and roles, rate limiting, timeouts, retries,
circuit breakers and aggregation; see [Go (experimental)](#go-experimental)).

---

## ⚡ Quick Start

### Node.js BFF (Express)

```bash
# Install (or use npx bffgen …, or npm create bff as above)
npm install -g bffgen

# Create Express BFF (installs its dependencies; --skip-install to skip)
bffgen init my-express-bff --lang nodejs-express
cd my-express-bff
npm run dev
```

With pnpm or Yarn: `pnpm dlx bffgen init …` / `yarn dlx bffgen init …`, or
`--pkg-manager pnpm|yarn` (see [Package managers](#package-managers)).

Or without installing anything: `npm create bff my-bff` (also `pnpm create bff`, `yarn create bff`)
runs the interactive `bffgen init my-bff`.

### Node.js BFF (Fastify)

```bash
# Create Fastify BFF
bffgen init my-fastify-bff --lang nodejs-fastify --pkg-manager pnpm
cd my-fastify-bff
pnpm dev
```

### GraphQL BFF (Apollo Server)

```bash
# Each endpoint in bffgen.config.json becomes a GraphQL field, each aggregate a nested field (Node.js 24.9+)
bffgen init my-graphql-bff --lang nodejs-apollo
cd my-graphql-bff
npm run dev   # http://localhost:8080/graphql
```

Same auth, roles, timeouts, retries and circuit breaker as the REST targets; see
[GraphQL support](docs/GRAPHQL_SUPPORT.md).

### Python BFF (FastAPI)

```bash
# Create FastAPI BFF
bffgen init my-python-bff --lang python-fastapi
cd my-python-bff
./setup.sh && source venv/bin/activate
uvicorn main:app --reload
```

### Go BFF (experimental)

```bash
# Create a Go BFF: a Chi server with CORS, a health check and proxy routes
bffgen init my-go-bff --lang go --framework chi
cd my-go-bff && go mod tidy && go run .
```

---

## 🛠️ Commands

| Command           | Description                                                     | Go  | Node.js | Python |
| ----------------- | --------------------------------------------------------------- | --- | ------- | ------ |
| `init`            | Scaffold new BFF project (Go/Express/Fastify/Apollo/FastAPI)    | ✅  | ✅      | ✅     |
| `add-route`       | Add backend endpoint interactively                              | ✅  | ✅      | ✅     |
| `add-template`    | Add auth/ecommerce/content templates                            | ✅  | ✅      | ✅     |
| `generate`        | Generate routes, controllers, and services from config          | ✅  | ✅      | ✅     |
| `generate-docs`   | Generate OpenAPI/Swagger documentation                          | -   | ✅      | -      |
| `postman`         | Create Postman collection                                       | ✅  | ✅      | ✅     |
| `dev`             | Run development server (Go/Python, use `npm run dev` for Node.js) | ✅  | -       | ✅     |
| `config`          | Manage global configuration and validation                      | ✅  | ✅      | ✅     |
| `config validate` | Validate project configuration (NEW v2.0)                       | ✅  | ✅      | ✅     |
| `convert`         | Convert config between YAML and JSON (NEW v2.0)                 | ✅  | ✅      | ✅     |
| `add-infra`       | Add infrastructure to existing project (NEW v2.0)               | ✅  | ✅      | ✅     |
| `doctor`          | Check project health and configuration                          | ✅  | ✅      | ✅     |

---

## ✨ Features

### 🌐 **Multi-Runtime Support**

- **Go (experimental)** - Chi proxy server with CORS, a health check, JWT auth and roles, rate limiting, request IDs, timeouts, retries, circuit breakers, aggregation and RFC 9110 errors. Echo and Fiber are accepted but generate the Chi server
- **Node.js Express** - Popular, flexible web framework
- **Node.js Fastify** - Fast, schema-based framework
- **Node.js GraphQL (Apollo Server 6 on Express 5)** - endpoints and aggregates as GraphQL fields, with the same auth and resilience ([details](docs/GRAPHQL_SUPPORT.md))
- **Python FastAPI** - Modern, async Python web framework with automatic API docs
- **Template-Based Generation** - Embedded templates for consistency
- **Auto-Detection** - Commands detect project type automatically
- **Language-Specific Optimization** - Tailored code generation for each runtime

### 🏗️ **Enhanced Backend Architecture Support**

- **Microservices**: Different ports/URLs for each service
- **Monolithic**: Single port/URL for all services
- **Hybrid**: Services on same port with different paths
- **Smart Configuration**: Auto-generates bff.config.yaml or bffgen.config.json
- **Intelligent Defaults**: Smart port numbering and URL suggestions

### 🔒 Security Features

- **JWT Authentication** - Token validation with user context injection (Node.js, Python)
- **Role-Based Access Control** - `"roles": ["admin"]` per endpoint: 403 without one of the roles (Express, Fastify, FastAPI; [details](docs/NODEJS_ROUTES.md#authentication-and-roles-rbac))
- **Rate Limiting** - Per client IP, in memory per instance: Express and Fastify `RATE_LIMIT` requests per 15 minutes (default 100), FastAPI `RATE_LIMIT_PER_MINUTE` (default 60); requests rejected with 401 count, health checks are not limited, 429 with `Retry-After` over the limit
- **Security Headers** - Helmet, CSP, HSTS, XSS protection
- **CORS Configuration** - Restrictive origins, credentials support
- **Request Validation** - Size limits, content-type validation

### 🎨 **Developer Experience**

- **Interactive CLI** - Guided project setup with prompts
- **Template System** - Pre-built templates (auth, ecommerce, content)
- **Code Generation** - Auto-generate routes, controllers, and services
- **Hot Reload** - Development mode with auto-restart (`node --watch` for Node.js)
- **Professional Structure** - `src/` directory, tests, middleware
- **Comprehensive Scripts** - `npm run dev`, `npm test`, `npm run lint`
- **Regeneration-Safe** - Re-run `generate` any time: files you edited are kept, the same config gives byte-identical output
- **Config Validation** - `bffgen config validate` catches errors before generation
- **Smart Tool Detection** - Auto-detects missing tools with install instructions
- **npm, pnpm or Yarn** - Node.js projects use the package manager you run bffgen with (or `--pkg-manager`), and bffgen installs their dependencies after init
- **Dry Run and Check** - `generate --dry-run` lists changes without writing; `--check` fails CI when generated code is stale
- **Progress Indicators** - Visual feedback during multi-step operations
- **Runtime Override** - `--runtime` flag to override automatic detection
- **Auto-Route Registration** - Routes automatically imported in index files
- **Transaction Rollback** - Failed operations rollback automatically
- **Config Converter** - Convert between YAML (Go) and JSON (Node.js) formats
- **Add Infrastructure** - Add CI/CD, Docker, health checks to existing projects

### ✨ **Enhanced Node.js Scaffolding**

- **Controllers & Services** - Auto-generated with separation of concerns
- **Configurable Middleware** - Choose validation, logging, request ID tracking
- **Test Infrastructure** - Jest setup with sample tests and 70% coverage goals
- **API Documentation** - Swagger UI at `/api-docs` for `docs/openapi.json`, the OpenAPI 3.0 document `bffgen generate` writes from the config (off in production unless `API_DOCS=true`)
- **Structured Logging** - Winston (Express) or Pino (Fastify) with file rotation
- **Resilient Routes** - Generated routes (Express, Fastify and FastAPI) forward path params and query strings, with per-backend timeouts, retries for idempotent requests, a circuit breaker, and 502/503/504 on backend failure ([Node.js](docs/NODEJS_ROUTES.md), [Python](docs/PYTHON_SUPPORT.md#what-generated-routes-do))
- **Metrics** - Prometheus metrics on port 9464 (not the public port): request latency per route template, backend calls by outcome, circuit breaker state, aggregate results (Express, Fastify, Apollo, FastAPI; [details](docs/OBSERVABILITY.md))
- **Tracing** - `bffgen init --tracing` adds OpenTelemetry tracing, active once `OTEL_EXPORTER_OTLP_ENDPOINT` is set; every project forwards `traceparent` to its backends ([details](docs/OBSERVABILITY.md#tracing))
- **Aggregation Routes** - `"aggregates"` in the config combine several backends in one `GET` endpoint, called in parallel; an optional backend that fails leaves its data `null` (partial response) instead of failing the request (Express, Fastify, FastAPI and Go; [details](docs/NODEJS_ROUTES.md#aggregates))
- **CLI Flags** - Non-interactive mode with full customization

### 🚀 **Infrastructure Scaffolding (NEW)**

- **CI/CD Pipelines** - GitHub Actions workflows with tests, linting, and Docker builds
- **Production Dockerfile** - Multi-stage, optimized, security-hardened containers
- **Health Checks** - Kubernetes-ready liveness/readiness probes with dependency checking
- **Graceful Shutdown** - Signal handling for zero-downtime deployments
- **Development Environment** - Docker Compose with Redis and all services
- **Opt-In Features** - Choose what you need with simple CLI flags
- **Cross-Runtime** - Works for both Go and Node.js projects

### ⏱️ Performance (Node.js, v3.13.0)

v3.13.0 made the generated Express and Fastify BFFs cheaper to run. Generated projects reach backends over
keep-alive `http`/`https` connections instead of `fetch`, Express rate-limit keys are cheaper to compute, and Fastify
security headers are built once instead of per request. Measured under the same load as the v3.12.0 evaluation
(Docker, 1 CPU / 512 MB per BFF, 1,000 users with 1 s think time, backends with 20 ms latency, 10 runs):

| Scenario | Express CPU | Fastify CPU |
|---|---:|---:|
| Proxy one backend call | −26% vs v3.12.0 | −26% vs v3.12.0 |
| Aggregate three backends | −33% vs v3.12.0 | −35% vs v3.12.0 |

In the same runs, the generated BFFs used less CPU than a hand-written Express BFF given the same features, and
typical (median-run) latency was at or below it. 0% errors throughout. One machine (Apple M1, Colima), so read
these as relative numbers. An equivalence test of latency against the hand-written BFF was inconclusive because
the host was noisy. See the [CHANGELOG](CHANGELOG.md#3130---2026-12-23) for details.

---

## 📦 Installation

### npm (Recommended for Node.js & Python Developers)

```bash
# Install globally
npm install -g bffgen

# Or run it without installing
npx bffgen init my-project --lang nodejs-express
pnpm dlx bffgen init my-project --lang nodejs-express
yarn dlx bffgen init my-project --lang nodejs-express

# Create FastAPI BFF
npx bffgen init my-python-bff --lang python-fastapi
```

The binary comes in a per-platform optional dependency (`@bffgen/<os>-<arch>`), so no install
script runs; this works with npm, pnpm (which blocks dependency install scripts) and Yarn, including
Plug'n'Play.

### Package managers

Node.js projects use the package manager that ran bffgen (`npx`, `pnpm dlx`, `yarn dlx`), else npm;
`--pkg-manager npm|pnpm|yarn` chooses one, and the interactive `bffgen init` asks (starting at that default). bffgen then installs the dependencies (`--skip-install`
to skip) and writes its commands into the package.json scripts, README, Dockerfile and CI workflow.

| | npm | pnpm | Yarn 4 |
|---|---|---|---|
| Lockfile | `package-lock.json` | `pnpm-lock.yaml` | `yarn.lock` |
| CI install | `npm ci` | `pnpm install --frozen-lockfile` | `yarn install --immutable` |
| Docker install | `npm ci --omit=dev` | `pnpm install --frozen-lockfile --prod` | `yarn workspaces focus --all --production` |
| Extra files | | `pnpm-workspace.yaml` (`allowBuilds`) | `.yarnrc.yml` (`nodeLinker: node-modules`) |

pnpm and Yarn projects pin the release in package.json `"packageManager"` (read by corepack:
`corepack enable` on Node.js 22/24). Dependency versions are exact, so a given bffgen release always
scaffolds the same dependency set. Generated projects need Node.js 22.20 or later (or 24+).

### Go Install

```bash
go install github.com/RichGod93/bffgen/v3/cmd/bffgen@latest
```

Requires Go 1.26+. Prebuilt binaries (with `checksums.txt`) are on
[GitHub Releases](https://github.com/RichGod93/bffgen/releases/latest).

### From Source

```bash
git clone https://github.com/RichGod93/bffgen
cd bffgen && make build
sudo mv bffgen /usr/local/bin/
```

---

## 🚀 Usage Examples

### Initialize Project with Backend Architecture

```bash
bffgen init my-bff
✔ Which framework? (chi/echo/fiber) [chi]: fiber
✔ Frontend URLs (comma-separated) [localhost:3000,localhost:3001]: localhost:5173
✔ What's your backend architecture?
  1) Microservices (different ports/URLs)
  2) Monolithic (single port/URL)
  3) Hybrid (some services on same port)
✔ Select option (1-3) [1]: 2
✔ Backend base URL (e.g., 'http://localhost:3000/api'): http://localhost:3000/api
✔ Configure routes now or later?
  1) Define manually
  2) Use a template
  3) Skip for now
✔ Select option (1-3) [3]: 3
```

### Example: Microservices Architecture

```bash
bffgen init my-microservices-bff
✔ Which framework? (chi/echo/fiber) [chi]: chi
✔ Frontend URLs (comma-separated) [localhost:3000,localhost:3001]: localhost:5173
✔ What's your backend architecture?
  1) Microservices (different ports/URLs)
  2) Monolithic (single port/URL)
  3) Hybrid (some services on same port)
✔ Select option (1-3) [1]: 1
🔧 Configuring Microservices Backend
✔ Service name (e.g., 'users', 'products', 'orders'): users
✔ Base URL for users (e.g., 'http://localhost:4000/api'): http://localhost:4000/api
✅ Added users service on http://localhost:4000/api
✔ Service name (e.g., 'users', 'products', 'orders'): products
✔ Base URL for products (e.g., 'http://localhost:4000/api'): http://localhost:5000/api
✅ Added products service on http://localhost:5000/api
✔ Service name (e.g., 'users', 'products', 'orders'):
✔ Configure routes now or later?
  1) Define manually
  2) Use a template
  3) Skip for now
✔ Select option (1-3): 3

✅ BFF project 'my-microservices-bff' initialized successfully!

📋 Backend Configuration Summary:
   Architecture: Microservices
   - users: http://localhost:4000/api
   - products: http://localhost:5000/api

🔧 Setup Instructions:
   1. Start your microservices on the configured ports:
      - users: http://localhost:4000/api
      - products: http://localhost:5000/api
   2. Run the BFF server:
      cd my-microservices-bff
      go run main.go
   3. Test the endpoints:
      curl http://localhost:8080/health

📁 Navigate to the project: cd my-microservices-bff
🚀 Start development server: go run main.go
```

### Working with Templates (Optional Routes)

```bash
# Add routes using templates
bffgen add-template auth
# 📁 Template added: internal/templates/auth.yaml

# Add manual routes
bffgen add-route
# ✔ Service name: payments
# ✔ Endpoint path: /api/payments
# ✔ HTTP method [GET]:

# Generate routes in main.go when ready
bffgen generate
# ✅ Code generation completed!
# 📁 Updated: main.go (with proxy routes)
```

### Run Development Server

```bash
# Your project structure is ready! No generation needed.
ls -la my-microservices-bff/
# bff.config.yaml  go.mod  main.go  README.md  internal/

# Start your backend services first
# Users API: http://localhost:4000/api
# Products API: http://localhost:5000/api

# Then run the BFF server
cd my-microservices-bff
go run main.go
# 🚀 BFF server starting on :8080
```

### Create Postman Collection

```bash
bffgen postman
# 📮 Generating Postman collection from bff.config.yaml
# ✅ Postman collection generated successfully!
# 📁 Created file: bff-postman-collection.json
```

### Infrastructure Scaffolding

Generate production-ready infrastructure with opt-in flags:

```bash
# Generate everything (CI/CD, Docker, health checks, docker-compose)
bffgen init my-prod-bff --lang go --include-all-infra

# Selective generation
bffgen init my-api --lang nodejs-express --include-ci --include-docker

# Just health checks and graceful shutdown
bffgen init my-service --lang nodejs-fastify --include-health

# Add infrastructure to existing project (NEW v2.0)
cd existing-project
bffgen add-infra --ci --docker --compose
```

**Available Flags:**

- `--include-ci` - GitHub Actions CI/CD workflow
- `--include-docker` - Production Dockerfile and .dockerignore
- `--include-health` - Health check endpoints and graceful shutdown
- `--include-compose` - Development docker-compose.yml
- `--include-all-infra` - All infrastructure features

**Generated Files:**

```text
my-prod-bff/
├── .github/workflows/ci.yml      # CI/CD pipeline
├── Dockerfile                     # Production container
├── .dockerignore                  # Docker ignore rules
├── docker-compose.yml             # Dev environment
├── internal/                      # Go
│   ├── health/health.go          # Health checks
│   └── shutdown/graceful.go      # Graceful shutdown
└── src/utils/                     # Node.js
    ├── health.js                 # Health checks
    └── graceful-shutdown.js      # Graceful shutdown
```

**Quick Start:**

```bash
# Start development environment
docker-compose up

# Build production image
docker build -t my-bff:latest .

# Run with health checks
docker run -p 8080:8080 my-bff:latest
curl http://localhost:8080/healthz  # Liveness probe
curl http://localhost:8080/health   # Readiness probe
```

📖 **Detailed Guide:** [Infrastructure Documentation](docs/INFRASTRUCTURE.md)

---

## ⚙️ Configuration

bffgen saves your preferences in `~/.bffgen/bffgen.yaml` for re-runs:

### View Configuration

```bash
bffgen config show
```

### Set Defaults

```bash
bffgen config set framework fiber
bffgen config set cors_origins localhost:5173,myapp.com
bffgen config set jwt_secret my-super-secret-key
bffgen config set redis_url redis://localhost:6379
bffgen config set port 3000
bffgen config set route_option 2
```

### Reset Configuration

```bash
bffgen config reset
```

**Configuration File Location:** `~/.bffgen/bffgen.yaml`

---

## 🧪 Go (experimental)

`bffgen init --lang go` writes `main.go`, a [Chi](https://github.com/go-chi/chi) server with CORS, request
logging, panic recovery and `GET /health`. `bffgen add-route` / `add-template` add endpoints to
`bff.config.yaml`, and `bffgen generate` rewrites the server between its `// bffgen:begin` / `// bffgen:end`
markers with one proxy route per endpoint. It also writes the bffgen runtime the routes use:
`internal/upstream` (standard library only) and `internal/bff` (JWT auth with
[golang-jwt](https://github.com/golang-jwt/jwt), rate limiting, request IDs). It behaves like the Node.js
runtime:

- path parameters (`:id` or `{id}`) and the query string are forwarded; only `Accept`, `Accept-Language`,
  `Authorization`, `If-Modified-Since`, `If-None-Match`, `X-Request-ID`, `traceparent`, `tracestate` (and
  `Content-Type` with a body) go to the backend, and only `Cache-Control`, `Content-Type`, `ETag`,
  `Last-Modified`, `Location` come back
- `requiresAuth: true` needs an HS256 token signed with `JWT_SECRET` (Bearer header or `access_token`
  cookie): 401 `UNAUTHENTICATED`, `TOKEN_EXPIRED` or `INVALID_TOKEN` with `WWW-Authenticate`; `roles`
  need one of the roles (claim `roles`, else `role`; `JWT_ROLES_CLAIM` picks another): 403
  `INSUFFICIENT_ROLE`. With `ENVIRONMENT=production` the server refuses to start without a random
  `JWT_SECRET` of at least 32 characters
- every route except `/health` is rate limited per client IP: `RATE_LIMIT` requests (default 100) per
  `RATE_LIMIT_WINDOW` ms (default 15 minutes), `RateLimit-*` headers, 429 with `Retry-After`;
  `RATE_LIMIT=0` turns it off
- `X-Request-ID` is kept when well formed, otherwise generated, returned and forwarded
- `aggregates` (same keys as in `bffgen.config.json`; `backend` names a service) become `GET` routes
  that call their sources in parallel and answer `{data, sources}`: an optional source that fails
  leaves its data `null` (sent with `Cache-Control: no-store`), a failed required source fails the
  request as a proxied route would ([details](docs/NODEJS_ROUTES.md#aggregates))
- one client per backend with a per-attempt timeout, retries for GET/HEAD/OPTIONS and a circuit breaker
- backend answers below 500 are passed through; failures are JSON errors: 504 `UPSTREAM_TIMEOUT`,
  503 `UPSTREAM_UNAVAILABLE`, 503 `CIRCUIT_OPEN` (with `Retry-After`), 502 `UPSTREAM_ERROR` (backend body hidden)

```yaml
services:
  users:
    baseUrl: http://localhost:4001/api
    timeout: 2s              # per attempt: a duration or ms (default: settings.timeout, else 10s)
    retries: 1               # default: settings.retries, else 2
    circuitBreaker: { enabled: true, failureThreshold: 3, resetTimeout: 5s }   # default 5 / 30s
    endpoints:
      - { name: getUser, path: /users/:id, method: GET, exposeAs: /api/users/:id }
      - { name: deleteUser, path: /users/:id, method: DELETE, exposeAs: /api/users/:id, roles: [admin] }
  orders:
    baseUrl: http://localhost:4002/api   # used only by the aggregate: no endpoints needed
aggregates:
  - name: dashboard
    exposeAs: /api/dashboard/:id
    requiresAuth: true
    sources:
      - { backend: users, path: /users/:id, as: user, required: true }
      - { backend: orders, path: "/orders?userId=:id", as: orders }
settings:
  port: 8080
  timeout: 10s
  corsOrigins: ["http://localhost:3000"]   # written by init; CORS_ORIGINS overrides; unset: any origin
```

Environment variables override the config when the server starts: `PORT`, `CORS_ORIGINS`, `JWT_SECRET`,
`ENVIRONMENT`, `JWT_ROLES_CLAIM`, `RATE_LIMIT`, `RATE_LIMIT_WINDOW`, and per backend `<NAME>_URL`,
`<NAME>_TIMEOUT` (ms), `<NAME>_RETRIES`, `<NAME>_CIRCUIT_FAILURE_THRESHOLD`, `<NAME>_CIRCUIT_RESET_TIMEOUT` (ms),
where `<NAME>` is the backend name in upper case (`user-service` → `USER_SERVICE`). A newer bffgen
replaces `internal/upstream` and `internal/bff` on `generate` and keeps the previous copies as `.bak`.
Go servers read the environment only (no `.env` file).

Not implemented for Go yet: metrics and tracing, and generated tests (the Node.js and Python targets
have them). `bffgen add-aggregator` is deprecated: it writes `aggregators.json`, which `generate`
never read; use `aggregates` instead. `--framework echo` and `--framework fiber` are
accepted but generate the same Chi server. Projects created before 3.14.1 had a placeholder `main.go`
that `generate` broke; `bffgen generate` replaces it (keeping `main.go.bak`).

---

## 🔐 JWT Authentication (Node.js, Python, Go)

Generated Node.js and Python projects verify HS256 bearer tokens signed with `JWT_SECRET` (in `.env`).
Set it to a random value of at least 32 characters, e.g. `openssl rand -base64 48`; in production
(`NODE_ENV=production`; FastAPI and Go: `ENVIRONMENT=production`) the server refuses to start with a missing,
placeholder or short secret. Go servers read `JWT_SECRET` from the environment.
Endpoints with `"requiresAuth": true` answer 401 without a valid token, and 403 when `"roles"` are set and the
token has none of them.

```bash
curl -H "Authorization: Bearer <your-jwt-token>" http://localhost:8080/api/protected
```

---

## 📂 Project Structure

### Go Project (experimental)

```text
my-go-bff/
├── main.go                 # Chi server and proxy routes (between bffgen markers)
├── internal/upstream/      # bffgen runtime: timeouts, retries, circuit breaker, aggregates (written by generate)
├── internal/bff/           # bffgen runtime: JWT auth and roles, rate limiting, request IDs
├── bff.config.yaml         # Service configuration
├── go.mod                  # Dependencies
└── README.md               # Project docs
```

### Node.js Project (Express/Fastify)

```text
my-node-bff/
├── src/
│   ├── index.js            # Main server file
│   ├── controllers/        # 🆕 Auto-generated business logic
│   ├── services/           # 🆕 Auto-generated HTTP clients
│   ├── middleware/         # 🆕 Configurable middleware
│   ├── routes/             # Generated route files
│   ├── config/             # 🆕 API docs (Swagger UI) setup
│   └── utils/              # 🆕 Logger utility
├── tests/                  # 🆕 Jest test infrastructure
│   ├── unit/               # Unit tests
│   ├── integration/        # Integration tests
│   └── setup.js            # Test helpers
├── docs/                   # 🆕 API documentation
│   └── openapi.yaml
├── jest.config.js          # 🆕 Jest configuration
├── bffgen.config.json      # BFF configuration
├── package.json            # Dependencies & scripts
├── .env.example            # Environment template
├── .gitignore              # Git ignore
└── README.md               # Project docs
```

---

## 🚀 Node.js Usage Guide

### Express Workflow (Enhanced)

```bash
# 1. Initialize Express project with full features
bffgen init my-express-bff --lang nodejs-express --middleware all

# 2. Navigate to project
cd my-express-bff

# 3. Add a template (auth, ecommerce, or content)
bffgen add-template ecommerce

# 4. Generate routes, controllers, and services
bffgen generate

# 5. Generate API documentation
bffgen generate-docs

# 6. Install dependencies
npm install

# 7. Start development server
npm run dev

# 8. Test endpoints
curl http://localhost:8080/health
curl http://localhost:8080/api/products

# 9. View API documentation
open http://localhost:8080/api-docs

# 10. Run tests
npm test
```

### Fastify Workflow

```bash
# 1. Initialize Fastify project
bffgen init my-fastify-bff --lang nodejs-fastify

# 2. Navigate to project
cd my-fastify-bff

# 3. Add auth template
bffgen add-template auth

# 4. Generate routes
bffgen generate

# 5. Install dependencies
npm install

# 6. Start development server
npm run dev

# 7. Test auth endpoints (the demo login accepts any credentials and is off in production)
curl http://localhost:8080/health
curl -X POST http://localhost:8080/api/auth/login \
  -H "Content-Type: application/json" \
  -d '{"email":"user@example.com","password":"password123"}'
```

### Available npm Scripts

| Script               | Description                        |
| -------------------- | ---------------------------------- |
| `npm start`          | Start production server            |
| `npm run dev`        | Start development server (`node --watch`) |
| `npm run dev:watch`  | Watch mode with file watching      |
| `npm test`           | Run tests with coverage            |
| `npm run test:watch` | Watch mode for TDD                 |
| `npm run lint`       | Check code with ESLint             |
| `npm run lint:fix`   | Auto-fix linting issues            |
| `npm run format`     | Format code with Prettier          |
| `npm run validate`   | Run lint + format + tests          |

### Templates for Node.js

All templates work with both Go and Node.js projects:

| Template    | Services               | Endpoints | Description                               |
| ----------- | ---------------------- | --------- | ----------------------------------------- |
| `auth`      | auth                   | 5         | Login, register, refresh, logout, profile |
| `ecommerce` | products, orders, cart | 13        | Full e-commerce backend                   |
| `content`   | posts, comments, likes | 12        | Content management system                 |

**Usage:**

```bash
bffgen add-template auth       # Adds auth endpoints to config
bffgen generate                # Generates route files
```

### Environment Configuration

Node.js projects use `.env.example` as a template:

```bash
# Copy and configure
cp .env.example .env

# Edit with your values
vim .env
```

**Key Variables:**

- `NODE_ENV` - Environment (development/production)
- `PORT` - Server port (default: 8080)
- `JWT_SECRET` - HS256 secret for JWT tokens; with `NODE_ENV=production` the server won't start without a random one of 32+ characters ([details](docs/NODEJS_ROUTES.md#tokens-and-jwt_secret))
- `AUTH_DEMO_LOGIN` - Serve the demo `/api/auth/login` (accepts any credentials); default: everywhere except production
- `CORS_ORIGINS` - Allowed CORS origins
- `*_URL` - Backend service URLs
- `*_TIMEOUT`, `*_RETRIES`, `*_CIRCUIT_*` - Per-backend resilience overrides ([details](docs/NODEJS_ROUTES.md#environment-overrides))

---

## 🎯 Enhanced Features Deep Dive

### Controllers & Services Architecture

```javascript
// Thin route layer
router.get('/api/users', authenticate, controller.getUsers);

// Controller focuses on business logic
async getUsers(req, res, next) {
  const users = await this.service.getUsers();
  const enriched = this.enrichUserData(users);
  res.json(enriched);
}

// Service handles HTTP communication
async getUsers() {
  return this.client.get('/users');
}
```

### CLI Flags Reference

```bash
# Full-featured setup
bffgen init my-bff \
  --lang nodejs-express \
  --middleware all \
  --controller-type both

# Minimal setup
bffgen init my-bff \
  --lang nodejs-fastify \
  --middleware none \
  --skip-tests \
  --skip-docs

# Custom middleware
bffgen init my-bff \
  --lang nodejs-express \
  --middleware validation,requestId
```

### Generated Files Summary

**During `init`:**

- Main server (`src/index.js`)
- HTTP client (`src/services/httpClient.js`)
- Logger utility (`src/utils/logger.js`)
- API docs setup (`src/config/swagger-setup.js`), serving `docs/openapi.json`
- Jest config (`jest.config.js`, `tests/setup.js`)
- Sample test (`tests/integration/health.test.js`)

**During `generate`:**

- Routes (`src/routes/{service}.js`), see [Generated Node.js Routes](docs/NODEJS_ROUTES.md)
- Controllers (`src/controllers/{service}.controller.js`)
- Services (`src/services/{service}.service.js`)

**During `generate-docs`:**

- OpenAPI spec (`docs/openapi.yaml`)

### v2.0 Workflow Enhancements (NEW)

```bash
# Validate configuration before generation
bffgen config validate

# Preview changes before applying
bffgen generate --dry-run

# Also regenerate files you edited (your versions are kept as .bak)
bffgen generate --force

# Convert config formats
bffgen convert config --from yaml --to json

# Override runtime detection
bffgen --runtime nodejs-express generate

# Add infrastructure to existing project
bffgen add-infra --all
```

**Key Improvements:**

- Routes auto-register in `src/index.js` (no manual imports needed)
- JWT auth is fully implemented (no TODO comments)
- Generation is idempotent (safe to run multiple times)
- Failed operations automatically rollback
- Real `httputil.ReverseProxy` for Go (no more "not implemented" stubs)

### Quick Links

- 📖 [Enhanced Scaffolding Guide](docs/ENHANCED_SCAFFOLDING.md)
- 🚀 [Infrastructure Scaffolding](docs/INFRASTRUCTURE.md)
- 📋 [Quick Reference](docs/QUICK_REFERENCE.md)
- 🛡️ [Generated Node.js Routes](docs/NODEJS_ROUTES.md)
- 🧩 [Node.js Aggregation](docs/NODEJS_AGGREGATION.md)
- 🆕 [v2.0 Features & Migration](docs/V2_MIGRATION.md)

---

## 🤝 Contributing

1. Fork the repository
2. Create feature branch (`git checkout -b feature/amazing-feature`)
3. Commit changes (`git commit -m 'Add amazing feature'`)
4. Push to branch (`git push origin feature/amazing-feature`)
5. Open Pull Request

---

## 📖 Citing bffgen

bffgen is archived on Zenodo: [10.5281/zenodo.25527285](https://doi.org/10.5281/zenodo.25527285)
(all versions). Version 3.12.0, the one evaluated in the author's MSc thesis, is
[10.5281/zenodo.25527286](https://doi.org/10.5281/zenodo.25527286) (git tag `thesis-freeze`).
GitHub's "Cite this repository" button uses [CITATION.cff](CITATION.cff).

## 📄 License

MIT License - see [LICENSE](LICENSE) file for details.

---

## 🙏 Acknowledgments

- [Chi Router](https://github.com/go-chi/chi) - Lightweight HTTP router
- [Cobra](https://github.com/spf13/cobra) - CLI framework
- [JWT](https://github.com/golang-jwt/jwt) - JSON Web Tokens
- [Winston](https://github.com/winstonjs/winston) - Express logging
- [Pino](https://github.com/pinojs/pino) - Fastify logging
- [Jest](https://jestjs.io/) - Testing framework
- [Swagger](https://swagger.io/) - API documentation
- Inspired by [Backend-for-Frontend pattern](https://martinfowler.com/articles/bff.html) by Martin Fowler
