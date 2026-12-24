# bffgen

<!-- readme:begin:intro -->
**Generate a Backend-for-Frontend from a config file.** bffgen scaffolds a BFF in **Node.js (Express or
Fastify, or GraphQL with Apollo Server)** or **Python (FastAPI)** that proxies and aggregates your backend
services, with JWT auth and roles, rate limiting, timeouts, retries and circuit breakers already wired in. Edit `bffgen.config.json`,
run `bffgen generate`, and your own code survives regeneration.
<!-- readme:end:intro -->

[![npm version](https://img.shields.io/npm/v/bffgen.svg)](https://www.npmjs.com/package/bffgen)
[![Monthly downloads](https://img.shields.io/npm/dm/bffgen.svg)](https://npm-stat.com/charts.html?package=bffgen)
[![Total downloads](https://img.shields.io/npm/dt/bffgen.svg?label=total%20downloads)](https://npm-stat.com/charts.html?package=bffgen)
[![CI](https://github.com/RichGod93/bffgen/actions/workflows/ci.yml/badge.svg)](https://github.com/RichGod93/bffgen/actions/workflows/ci.yml)
[![License](https://img.shields.io/badge/License-MIT-green.svg)](https://github.com/RichGod93/bffgen/blob/master/LICENSE)
[![DOI](https://zenodo.org/badge/DOI/10.5281/zenodo.25527285.svg)](https://doi.org/10.5281/zenodo.25527285)

![bffgen init, an aggregate in bffgen.config.json, bffgen generate, and one request that combines three backends](https://raw.githubusercontent.com/RichGod93/bffgen/master/docs/demo/demo.gif)

## Quick start

```bash
# Interactive: asks for language, framework, package manager, CORS and middleware
npm create bff my-bff                              # or pnpm create bff / yarn create bff

# Node.js (Express or Fastify), with npm, pnpm or Yarn
npx bffgen init my-bff --lang nodejs-express      # or --lang nodejs-fastify
cd my-bff && npm run dev

pnpm dlx bffgen init my-bff --lang nodejs-fastify  # a pnpm project: cd my-bff && pnpm dev
yarn dlx bffgen init my-bff --lang nodejs-express  # a Yarn 4 project: cd my-bff && yarn dev

# Python (FastAPI, Python 3.10+)
npx bffgen init my-bff --lang python-fastapi
cd my-bff && ./setup.sh && source venv/bin/activate && uvicorn main:app --reload

# Go (experimental: a Chi proxy server)
npx bffgen init my-bff --lang go --framework chi
cd my-bff && go mod tidy && go run .
```

Or install it globally (`npm install -g bffgen`, `pnpm add -g bffgen`), then run `bffgen init …`.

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

Go support is experimental (a Chi proxy server with JWT auth and roles, rate limiting, timeouts, retries
and circuit breakers; no aggregation yet).

## Package managers

A new Node.js project uses the package manager that ran bffgen (`pnpm dlx`, `yarn dlx`, `npx`), or
the one given with `--pkg-manager npm|pnpm|yarn`; the interactive `bffgen init` asks. bffgen installs the dependencies after `init`
(`--skip-install` to skip) and writes the scripts, README, Dockerfile and CI workflow for it.
pnpm and Yarn projects pin the release in package.json `"packageManager"`, which corepack reads;
Yarn projects are Yarn 4 with `nodeLinker: node-modules`. Dependencies are pinned to exact versions.

## Generating routes

List your backends in the project config (`bffgen.config.json` for Node.js,
`bffgen.config.py.json` for Python, `bff.config.yaml` for Go) and run `bffgen generate`:

```json
{
  "backends": [
    {
      "name": "users",
      "baseUrl": "http://localhost:4001/api",
      "timeout": 5000,
      "retries": 2,
      "endpoints": [
        { "name": "getUser", "method": "GET", "path": "/users/:id", "exposeAs": "/api/users/:id", "requiresAuth": true }
      ]
    }
  ]
}
```

Generated Express, Fastify and FastAPI routes:

- forward path parameters, query strings and safe headers to the backend
- use a per-backend timeout, retries for `GET`/`HEAD`/`OPTIONS`, and a circuit breaker
- require a valid JWT (`"requiresAuth": true`, else **401**) and, with `"roles": ["admin"]`, one of
  the listed roles (else **403**); roles come from the token's `roles` claim or one you name in
  `JWT_ROLES_CLAIM`
- answer **504** when a backend times out, **503** when it is unreachable or its circuit is open
  (with `Retry-After` while the circuit is open), and **502** when it returns a 5xx; backend 4xx
  responses are passed through

`"aggregates"` combine several backends in one `GET` endpoint. The sources are called in
parallel, and the response has each one's data and status; an optional source that fails leaves
its data `null` instead of failing the request:

```json
"aggregates": [
  {
    "exposeAs": "/api/dashboard/:id",
    "sources": [
      { "backend": "users", "path": "/users/:id", "as": "user", "required": true },
      { "backend": "orders", "path": "/orders?userId=:id", "as": "orders" }
    ]
  }
]
```

Re-running `bffgen generate` is safe: files you edited are kept (`--force` regenerates them and
saves your version as `<file>.bak`), the same config always gives the same output, `--dry-run`
writes nothing, and `--check` exits 1 in CI when generated code is out of date.
See [Generated routes](https://github.com/RichGod93/bffgen/blob/master/docs/NODEJS_ROUTES.md).

## What a new Node.js project includes

- JWT authentication middleware, rate limiting, CORS and Helmet security headers
- `/health` endpoint and graceful shutdown
- Backend calls with per-backend timeout, retries (idempotent methods), circuit breaker and RFC 9110
  error codes (504/503/502), over keep-alive connections
- Logging: Pino (JSON) for Fastify; for Express one line per request, plus a Winston logger in `src/utils/logger.js`
- Swagger UI at `/api-docs` for `docs/openapi.json`, which `bffgen generate` writes from the config (off in production unless `API_DOCS=true`)
- ESLint 10 and Jest set up: a fresh project passes `lint` and `test` with npm, pnpm and Yarn
- Node.js 22.20+ or 24+ (`engines`); production Dockerfile on `node:24-alpine`, running as a non-root user
- Request IDs: a well-formed `X-Request-ID` is kept (otherwise generated), returned and forwarded to backends
- Dependencies with no known production vulnerabilities at release time (`npm audit --omit=dev`)
- Aggregation routes from config: `"aggregates"` combine several backends in one `GET` endpoint,
  called in parallel, with partial responses when an optional backend fails
  ([Aggregates](https://github.com/RichGod93/bffgen/blob/master/docs/NODEJS_ROUTES.md#aggregates))
- A parallel aggregation helper (`src/utils/aggregator.js`) and an example aggregator controller
  for aggregation with your own logic

## Commands

| Command | Description |
|---|---|
| `bffgen init <name>` | Create a project (`--lang nodejs-express \| nodejs-fastify \| python-fastapi \| go`) |
| `bffgen generate` | Generate routes, controllers and services from the config (`--dry-run`, `--check`, `--force`) |
| `bffgen add-route` | Add a backend endpoint interactively |
| `bffgen add-template` | Add a predefined template (auth, ecommerce, content, mobile-api, gateway) |
| `bffgen add-infra` | Add CI, Docker, docker-compose or health-check files to a project |
| `bffgen config validate` | Check the project config |
| `bffgen convert` | Convert a config between YAML and JSON |
| `bffgen generate-docs` | Generate OpenAPI documentation from the config |
| `bffgen postman` | Generate a Postman collection |
| `bffgen doctor` | Diagnose common project problems |
| `bffgen version` | Print the version |

Run `bffgen <command> --help` for all options.

## Programmatic API

```javascript
const bffgen = require("bffgen");

await bffgen.init({ name: "my-bff", lang: "nodejs-express" });
await bffgen.generate({ dryRun: true }); // or { check: true }
console.log(bffgen.getVersion());
```

## Installation details

The `bffgen` binary for your platform comes in an optional dependency, `@bffgen/<os>-<arch>`
(for example `@bffgen/linux-x64`), which npm, pnpm and Yarn install without running any install
script. Supported: macOS, Linux and Windows, each on x64 and arm64.

If that package is missing (for example after `--omit=optional` or `--no-optional`), the first run
downloads the binary from the matching [GitHub release](https://github.com/RichGod93/bffgen/releases),
checks its SHA-256 against the release's `checksums.txt`, and caches it. `BFFGEN_BINARY=/path/to/bffgen`
uses a binary you provide. Or install with Go: `go install github.com/RichGod93/bffgen/v3/cmd/bffgen@latest`.

## Citing bffgen

bffgen is archived on Zenodo: [10.5281/zenodo.25527285](https://doi.org/10.5281/zenodo.25527285)
(all versions; see [CITATION.cff](https://github.com/RichGod93/bffgen/blob/master/CITATION.cff)).

## Links

- [Documentation and full README](https://github.com/RichGod93/bffgen#readme)
- [Changelog](https://github.com/RichGod93/bffgen/blob/master/CHANGELOG.md)
- [Python (FastAPI) guide](https://github.com/RichGod93/bffgen/blob/master/docs/PYTHON_SUPPORT.md)
- [Aggregation guide](https://github.com/RichGod93/bffgen/blob/master/docs/NODEJS_AGGREGATION.md)
- [Issues](https://github.com/RichGod93/bffgen/issues)

MIT License
