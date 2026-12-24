# Design: Go auth, roles and rate limiting (Go parity step G2), v3.16

Status: accepted 2026-12-24, decisions 1–6 as recommended. Delivered (steps 1-3).

## Goal

Generated Go BFFs protect routes the way the Node.js and FastAPI targets do. `requiresAuth` verifies a JWT
(401), `roles` checks the user's roles (403), every route except the health check is rate limited per
client, and requests carry an `X-Request-ID` and the W3C trace headers to the backends. This is step G2 of
the Go parity plan (ROADMAP "Product rollout plan"), after G1 (upstream runtime, v3.15). The Go target
stays "experimental" until G4.

## What the Go target does today (checked 2026-12-24, release/v3.16.0)

- `requiresAuth` and `roles` are parsed from `bff.config.yaml` (`types.Endpoint`) but not enforced.
  `generate` and `convert` print a warning listing the unprotected endpoints.
- There is no rate limiting and no request ID. `X-Request-ID`, `traceparent` and `tracestate` are not
  forwarded (Node.js and FastAPI forward them all as of 3.16).
- CORS is `AllowedOrigins: ["*"]` with `AllowedHeaders: ["*"]`. `init` asks for allowed origins, but
  the Go server ignores the answer (`generateCORSConfig` output is never used).
- The server reads only environment variables: `PORT` and the per-backend `<NAME>_*` from G1. There is
  no `.env` loading.
- `go.mod` from `init` requires `go-chi/chi/v5` and `go-chi/cors`. The G1 runtime (`internal/upstream`)
  uses only the standard library.

## Found while designing: rate limiting in the other targets (checked 2026-12-24)

The planned rate-limit e2e step was tried by hand first: a limit of 2, then requests to a protected route
and to `/health` on the e2e projects of 3.16. Two targets do not behave as the README claims.

| Target | Protected route, no token | `/health` | |
|---|---|---|---|
| Express | 401, 401, **429**, 429, with `RateLimit-*` and `Retry-After: 900` | not limited | as intended |
| Fastify | 401 every time: **never limited** | **limited** (200, 429, 429) | with a valid token: 503, 503, 429 |
| FastAPI | 401 every time: **never limited** | not limited | no 429 at all |

- **FastAPI:** `main.py` creates a slowapi `Limiter` without `default_limits`. There is no
  `SlowAPIMiddleware` and no `@limiter.limit` on any route, so nothing is limited.
  `RATE_LIMIT_PER_MINUTE` and `RATE_LIMIT_ENABLED` are read by `config.py` and never used.
- **Fastify:** the routes' own `onRequest: [authenticate]` hook answers 401 before the request is
  counted, so token guessing and floods without a token are never limited. Meanwhile `/health` is
  limited, so a liveness probe sharing an IP with other clients can get 429 and have the container
  restarted.

These are not Go problems, but G2 adds the check that finds them, and rate limiting is one of the
generated features the thesis relies on. Decision 6 proposes fixing them in this release.

## Behaviour to match (Node.js `auth.js` runtime 3, `authorize.js` runtime 1; FastAPI the same)

- **Token:** from `Authorization: Bearer <token>` (scheme case-insensitive), else from the
  `access_token` cookie. Only HS256 tokens signed with `JWT_SECRET` are accepted, with `exp` and `nbf`
  enforced when present (no leeway).
- **401** with `{ "error": "Unauthorized", "message", "code" }` and a `WWW-Authenticate` challenge (RFC 6750):

| Case | `code` | `WWW-Authenticate` |
|---|---|---|
| no token | `UNAUTHENTICATED` | `Bearer` |
| `exp` in the past | `TOKEN_EXPIRED` | `Bearer error="invalid_token", error_description="The token expired"` |
| bad signature, other algorithm (`none` and HS512 included), malformed, `nbf` in the future | `INVALID_TOKEN` | `Bearer error="invalid_token"` |

- **Roles:** an endpoint with `roles` needs a valid token (roles imply `requiresAuth`, as in Node.js)
  carrying at least one of them. If not, the answer is **403** `{ "error": "Forbidden", "message": "Insufficient role",
  "code": "INSUFFICIENT_ROLE" }`, which does not name the required roles.
  - Roles are read from the `roles` claim, else `role`.
  - `JWT_ROLES_CLAIM` names another claim, either a dotted path into nested claims (`realm_access.roles`)
    or a full name containing dots (`https://example.com/roles`), which is tried first.
  - A claim may be an array of strings or one string separated by spaces or commas.
- **`JWT_SECRET`:**
  - In production it is required, must have at least 32 characters (RFC 7518 §3.2) and must not be one
    of bffgen's placeholders. Otherwise the server does not start.
  - Outside production, an unset secret is replaced by a random one for the process, with a warning.
- **Rate limit:** per client IP, in memory per instance, `RATE_LIMIT` requests (default 100) per
  15 minutes (fixed window, like express-rate-limit's memory store). An IPv4-mapped IPv6 address counts
  as its IPv4 address; other IPv6 addresses are grouped by /56 (express-rate-limit 8).
  - Response headers `RateLimit-Policy`, `RateLimit-Limit`, `RateLimit-Remaining` and `RateLimit-Reset`
    (`standardHeaders: true`, draft 6).
  - Over the limit: **429** with `Retry-After`.
- **Request ID:** an incoming `X-Request-ID` matching `^[\w.:-]{1,128}$` is kept; anything else is
  replaced by a random UUID. The ID is returned in the response and forwarded to backends.

## Design

### Files

| File | Owner |
|---|---|
| `internal/bff/auth.go` | bffgen runtime (`bffgen:runtime 1`): secret, token parsing, `Require(roles...)` |
| `internal/bff/ratelimit.go` | bffgen runtime (`bffgen:runtime 1`): fixed-window limiter middleware |
| `internal/bff/requestid.go` | bffgen runtime (`bffgen:runtime 1`): `RequestID` middleware, `RequestIDFrom(ctx)` |
| `internal/upstream/upstream.go` | runtime 1 → 2: forwards `X-Request-ID` (from the context), `traceparent`, `tracestate` |
| `main.go` | generated between bffgen markers, as today |

- The new package is `internal/bff`, not `internal/middleware`, so it does not clash with Chi's
  `middleware` import in `main.go`.
- Each piece is plain `net/http` middleware (`func(http.Handler) http.Handler`), so it also works with
  Echo when G5 gives Echo a server of its own. Fiber (fasthttp) needs adapters then, as `internal/upstream` does.
- The files are runtime files like G1's: `generate` creates them, upgrades them keeping a `.bak`, and
  leaves alone a file without a marker (`userIfUnmarked`). If such a user file sits where a required
  runtime file belongs, `generate` stops before writing anything.

### Generated main.go

```go
r.Use(bff.RequestID)                          // first: logs and errors carry the ID
r.Use(middleware.Logger)
r.Use(middleware.Recoverer)
r.Use(middleware.GetHead)
r.Use(cors.Handler(cors.Options{AllowedOrigins: bff.CORSOrigins("http://localhost:3000"), ...}))
r.Get("/health", ...)                         // registered before the limiter: never limited

limit := bff.RateLimit(bff.RateLimitOptions{}) // RATE_LIMIT, RATE_LIMIT_WINDOW; RATE_LIMIT=0 turns it off
auth, err := bff.NewAuth()                    // only when an endpoint has requiresAuth or roles
if err != nil {
	log.Fatal(err)                            // e.g. ENVIRONMENT=production without a valid JWT_SECRET
}

r.Group(func(r chi.Router) {
	r.Use(limit)
	r.Get("/api/users", users.Proxy("GET", "/users", param))
	r.With(auth.Require()).Get("/api/users/{id}", users.Proxy("GET", "/users/{id}", param))
	r.With(auth.Require("admin", "support")).Get("/api/admin/users", users.Proxy("GET", "/users", param))
})
```

- Order: rate limit first, then auth, as in Express (the limiter counts rejected requests too).
- `bff.NewAuth` is written only if some endpoint needs it, so a project without protected routes needs
  no `JWT_SECRET`. The JWT module is still a dependency: `internal/bff` is in every project, and
  `go mod tidy` keeps the modules of all its packages. `init` pins it in `go.mod` (v5.4.0, the version
  `TestGoRuntime` tests, `goRuntimeRequires`).
- CORS: `CORS_ORIGINS` (comma-separated) overrides the origins `init` asked for. Those are written into
  `main.go` as the default instead of being dropped.
  - Allowed headers: `Authorization`, `Content-Type`, `Accept` and `X-Request-ID`; `X-Request-ID` is
    exposed.
  - Credentials are allowed, as in the Node.js targets (needed for the `access_token` cookie), but
    never with the origin `*`: browsers refuse that combination, so `*` keeps credentials off.

### Settings (environment)

| Variable | Default | |
|---|---|---|
| `ENVIRONMENT` | — | `production` turns on the `JWT_SECRET` checks (FastAPI's name for the same switch) |
| `JWT_SECRET` | random per process outside production | HS256 key |
| `JWT_ROLES_CLAIM` | `roles`, else `role` | claim holding the roles |
| `RATE_LIMIT` | `100` | requests per window per client; `0` turns rate limiting off |
| `RATE_LIMIT_WINDOW` | `900000` | window in ms (G1 env durations are ms) |
| `CORS_ORIGINS` | the origins given to `init` | comma-separated |

### Not in G2

- A login route: Node.js's demo login accepts any credentials and is off in production. Go BFFs verify
  tokens issued elsewhere.
- Asymmetric keys (RS256, JWKS) and `aud`/`iss` checks: none of the targets has them yet. A
  cross-target item for later.
- Trusting `X-Forwarded-For`: the client IP is the connection's address, as in the Node.js and FastAPI
  targets (none sets `trust proxy`). Behind a reverse proxy, all clients share one bucket. This is
  documented, and a cross-target `TRUST_PROXY` setting is a later item.
- A shared store for several instances (Redis): limits are per instance, as in the other targets.
- Metrics and tracing for Go: after G4.

## Tests

- **Runtime unit tests** (`testdata/go_runtime`, `TestGoRuntime`, with `httptest`):
  - every 401 case above, with its code and challenge: missing token, malformed, expired, `nbf`,
    tampered, HS512 with the same secret, `alg: none`, lower-case `bearer`, the cookie;
  - roles: array, string, `role`, `JWT_ROLES_CLAIM` dotted and full-name, and 403 without the role;
  - the production secret rules;
  - rate limiting: the limit, headers, 429 with `Retry-After`, the window resetting, IPv4-mapped and
    IPv6 /56 keys, `RATE_LIMIT=0`, `/health` not limited;
  - request IDs: kept, replaced, generated, forwarded;
  - trace headers forwarded.
- **Generator tests:**
  - routes wrapped in `auth.Require` with the right roles, and roles implying auth;
  - no `NewAuth` without protected endpoints;
  - `CORS_ORIGINS` default from `init`;
  - deterministic output;
  - the warnings removed from `generate` and `convert`.
- **End to end** (`run.sh go-chi|go-echo|go-fiber`), with `JWT_SECRET=testsecret` in the server's
  environment:
  - turn on the auth, RBAC and request-ID blocks of `checks.js` for `BFF_CHECKS=go` (not the demo login);
  - add "refuses to start" steps for `ENVIRONMENT=production` with no secret, a placeholder secret and
    a short secret.
- **A rate-limit step for every target** (new): start a second server with a low limit, send requests
  without a token past the limit, expect 429 with `Retry-After`, and check `/health` still answers 200.
  Today no e2e check covers rate limiting on any target, although the README claims it. The step uses
  each target's own variable (FastAPI: `RATE_LIMIT_PER_MINUTE`). It fails on Fastify and FastAPI until
  they are fixed (see "Found while designing").

## Delivery

1. Runtime: `internal/bff` (auth, roles, rate limit, request ID), `upstream.go` runtime 2 (request ID and
   trace headers), Go runtime unit tests. One commit.
2. If decision 6 is accepted, rate limiting in the thesis targets, with the new e2e step for Express,
   Fastify, Apollo and FastAPI. One commit.
   - Fastify: count requests before the routes' auth hook, and exempt `/health`.
   - FastAPI: apply `RATE_LIMIT_PER_MINUTE` to every route except `/health`; `RATE_LIMIT_ENABLED=false`
     turns it off.
3. Go generator and checks:
   - `main.go` wiring, the JWT dependency in `init`'s `go.mod`, `CORS_ORIGINS`;
   - remove the "not enforced" warnings;
   - e2e for Go plus the rate-limit step for all targets;
   - docs: README "Go (experimental)", `docs/QUICK_REFERENCE.md`, the Go section of the routes docs,
     and the CHANGELOG.

   One commit.

## Implementation notes (step 1)

- `RequestID` sets the validated ID on the incoming request's `X-Request-Id` header. `internal/upstream`
  forwards that header when it is well formed, so `upstream` does not import `bff` (and the JWT module).
  Projects whose `main.go` does not use the middleware yet forward only well-formed IDs too.
- A client's rate-limit window starts with its first request (express-rate-limit 7+ memory store);
  ended windows are dropped once per window, so memory holds only the clients of the last window.
  `RateLimitOptions.Key` replaces the client key, e.g. with a header set by a trusted proxy.
- `roles` present in the claims wins over `role` even when it is empty or not an array, as in Node.js
  (`user.roles !== undefined ? user.roles : user.role`).
- `Auth.Sign` is exported for tests and login routes of the user's own; `ClaimsFrom` and `UserID` give
  handlers the verified claims.
- `TestGoRuntime` now builds both packages in one temporary module (`go mod tidy` fetches the JWT module),
  with tests in `testdata/go_runtime/<package>/`. Breaking HS256-only parsing or claim validation on
  purpose makes the expired, `nbf` and HS512 cases fail.

## Implementation notes (step 2)

- Fastify: `@fastify/rate-limit` appends its hook to each route's own `onRequest` list (in `onRoute`),
  after `authenticate`. It is now registered with `global: false`, and `fastify.rateLimit()` runs in
  an application-wide `onRequest` hook, which Fastify runs before route hooks. `/health`, `/ready`
  and `/live` are skipped by route URL.
- FastAPI: slowapi's middleware looks route handlers up in `app.routes`, and FastAPI 0.168 keeps the
  routes of `include_router` inside `_IncludedRouter` entries. It found no handler for any generated
  route and treated them all as exempt: turning on `default_limits` with `SlowAPIASGIMiddleware` still
  limited nothing (checked in the e2e project). slowapi 0.1.10 is the latest release, so new projects
  get `utils/rate_limit.py` instead: a pure ASGI middleware of about 100 lines, no dependency, with the
  same semantics and headers as the Go limiter. It is a runtime file (`bffgen:runtime 1`), tested in
  `python_runtime_test.py`. slowapi is no longer installed in new projects.
- The e2e step (`rate_limited` in `run.sh`) starts a second server with a limit of 3 and expects
  three answers that are not 429 (401 without a token; Apollo answers 200 with an `UNAUTHENTICATED`
  error), then 429 with `Retry-After`, and `/health` 200. The main servers get a very high limit,
  as the evaluation harness does (`RATE_LIMIT=1000000000`).

## Implementation notes (step 3)

- CORS origins are stored in `bff.config.yaml` as `settings.corsOrigins` (written by `init` from its
  prompt), so `generate` keeps them; `main.go` parses `CORS_ORIGINS` itself, so the server built by `init`
  (no routes, no runtime yet) has it too. Without the key, `main.go` allows any origin without
  credentials, as before, so regenerating an older project changes nothing for its clients. Origins must
  be `*` or start with `http://` / `https://`.
- The routes, the backends and `r.Use(limit)` are in one `r.Group`; `/health` is registered before it.
  `bff.NewAuth()` and `log.Fatal` are written only when an endpoint has `requiresAuth` or `roles`.
- Role names are validated as for `bffgen.config.json` (`endpointRoles`), duplicates dropped.
- The e2e Go server runs with `JWT_SECRET=testsecret` and `RATE_LIMIT=1000000`; `checks.js` now runs the
  request-ID, auth and RBAC blocks for Go, with the 401 codes (as Node.js); the demo login stays Node-only.

## Decisions for review

1. **JWT library.** Recommended: `github.com/golang-jwt/jwt/v5` (v5.4.0, 2026-11-30), with
   `WithValidMethods(["HS256"])`. Each target then uses its ecosystem's standard library, as Node.js
   uses jsonwebtoken and FastAPI uses PyJWT. Token verification is the code users most need to be right,
   and a vetted parser handles the edge cases: `alg` confusion, `none`, number formats, base64
   padding. The cost is one module dependency. `init` pins it in `go.mod`; `go mod tidy`, which
   `generate` already tells users to run, adds it to existing projects. Alternative: a stdlib-only
   HS256 verifier (about 80 lines) that keeps the runtime dependency-free like G1, at the price of
   hand-written security code.
2. **Rate limiter.** Recommended: bffgen's own fixed-window limiter in `internal/bff/ratelimit.go` (standard library,
   about 100 lines). It gives the same semantics and headers as the Express target and the runtime's JSON
   error shape (`{ "error": "Too Many Requests", "message", "code": "RATE_LIMITED" }`), and it doesn't
   depend on Chi. Alternative: `github.com/go-chi/httprate` (v0.16.1). It is ready-made, but uses a
   sliding window, `X-RateLimit-*` headers and a plain-text 429, and is tied to the Chi org's release
   pace.
3. **Production switch.** Recommended: `ENVIRONMENT=production`, the name FastAPI projects already
   use; Go has no convention like `NODE_ENV`. Alternatives: `GO_ENV` or `APP_ENV`.
4. **Token from the `access_token` cookie as well as the header.** Recommended: yes, as in Node.js and
   FastAPI, so one behaviour and one e2e suite cover all targets. The Go server sets no cookie itself, so
   it only matters where an auth service sets one on the BFF's domain. Alternative: header only. That is
   simpler, but it is a documented difference and the cookie check in `checks.js` would stay off for Go.
5. **Scope of G2.** Recommended: auth, roles and rate limiting, plus request IDs (promised for G2 in the
   G1 design), the trace headers (one line in the allowlist, matching 3.16's Node.js and FastAPI
   change) and `CORS_ORIGINS` (init already asks for origins and drops them). Alternative: auth, roles
   and rate limiting only, with the rest moved to G4.
6. **Fix rate limiting in Fastify and FastAPI now.** Recommended: yes, as delivery step 2, before the Go
   generator step. The README and STATUS claim rate limiting for these targets. Fastify does not count
   unauthenticated requests and does limit `/health`; FastAPI limits nothing. The fix is small and
   template-only, and the new e2e step guards it. Generated projects on 3.16 get it from `init`. Existing
   projects need the change to their own `src/index.js` / `main.py`, which bffgen does not edit, so the
   CHANGELOG shows it. Alternative: record it in ROADMAP and fix it in 3.17. That ships 3.16 with a known
   gap in a security feature the thesis study tests.
