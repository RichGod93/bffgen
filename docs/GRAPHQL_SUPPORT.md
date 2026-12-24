# GraphQL BFFs with Apollo Server (`nodejs-apollo`)

From v3.15.0, `bffgen init --lang nodejs-apollo` creates a GraphQL BFF: Apollo Server 6 on Express 5,
generated from the same `bffgen.config.json` as the REST targets. Each backend endpoint becomes a
GraphQL field, each aggregate a field with one sub-field per source. Fields call the backends through
the same runtime as the Express and Fastify routes, so they get the same per-backend timeouts,
retries, circuit breaker, JWT auth and roles.

A Go GraphQL target (gqlgen) is not available: it follows once the Go target has the features of the
Node.js targets (see the [CHANGELOG](../CHANGELOG.md) and the roadmap in the README).

## Requirements

- Node.js 24.9 or newer. Apollo Server 6 needs 22.18+; the generated tests need 24.9+, because
  Apollo Server 6 is published only as ES modules and Jest loads those from CommonJS tests only with
  `--experimental-vm-modules` on 24.9+. The `test` scripts pass that flag for you.
- npm, pnpm or Yarn 4 (`--pkg-manager`), as for the other Node.js targets.

## Quick start

```bash
bffgen init my-graphql-bff --lang nodejs-apollo
cd my-graphql-bff
# add backends and endpoints to bffgen.config.json (or bffgen add-route), then:
bffgen generate
npm run dev        # http://localhost:8080/graphql (Apollo Sandbox outside production)
```

## The project

Same base as the Express target: Helmet, CORS, rate limiting (also on `/graphql`), `/health` and
`/ready`, JWT auth, request IDs, logging, graceful shutdown, ESLint 9 and Jest. No Swagger UI and no
REST route files: the API is `/graphql`.

| File | Owner |
|---|---|
| `src/graphql/schema.generated.graphql` | generated from the config; `bffgen generate` keeps it current until you edit it |
| `src/graphql/resolvers.generated.js` | generated, as above |
| `src/graphql/schema.graphql` | yours: your own types and fields (created once) |
| `src/graphql/resolvers.js` | yours: resolvers for them (created once) |
| `src/graphql/server.js` | yours: Apollo Server setup (created once) |
| `src/utils/graphql.js`, `src/utils/upstream.js`, `src/middleware/auth.js`, `authorize.js` | bffgen runtime; replaced when bffgen ships a newer version, keeping your copy as `.bak` |

Regeneration works as for the REST targets: `bffgen generate` updates the generated files until you
edit one (see `.bffgen/generated.json`); then your version is kept. `--force` regenerates and saves
yours as `.bak`; `--dry-run` and `--check` write nothing. The same config always gives the same files.

In production (`NODE_ENV=production`) introspection and the Apollo Sandbox page are off, and errors
carry no stack traces.

## Schema from the config

| Config | GraphQL |
|---|---|
| `GET` endpoint | field on `Query` |
| `POST`, `PUT`, `PATCH`, `DELETE` endpoint | field on `Mutation` |
| endpoint `name` (`list_users`) | field name in camelCase (`listUsers`); without a name, method and path (`DELETE /users/:id` → `deleteUsersById`) |
| path parameters (`/users/:id`) | required arguments (`id: ID!`) |
| query string | optional argument `query: JSON`, an object sent as the query string (arrays repeat the key) |
| request body | optional argument `input: JSON` on mutations, sent as the JSON body |
| response | `JSON` by default |
| aggregate | `Query` field returning `<Field>Aggregate`, with one field per source plus `sources` |

`exposeAs` is not used for endpoints (the API has one URL). Aggregates keep `exposeAs`: it declares
their parameters, and the same config works for the REST targets. `HEAD` and `OPTIONS` endpoints
cannot be fields.

Example: a `users` backend with `GET /users/:id` named `get_user`, and an aggregate `dashboard` with
sources `user` and `orders`:

```graphql
type Query {
  status: String!
  getUser(id: ID!, query: JSON): JSON
  dashboard(id: ID!): DashboardAggregate
}

type DashboardAggregate {
  user: JSON
  orders: JSON
  sources: JSON!
}
```

```graphql
query {
  getUser(id: "42", query: { fields: "name" })
  dashboard(id: "42") { user orders sources }
}
```

### Per-endpoint settings

```json
{
  "name": "list_orders", "method": "GET", "path": "/orders",
  "graphql": { "field": "orders", "type": "[Order!]" }
}
```

- `field`: the field name. Two endpoints (or aggregates) that would get the same name make
  `bffgen generate` fail with a message naming both; set `field` on one of them.
- `type`: `JSON` (default), `String`, `Int`, `Float`, `Boolean`, `ID`, or a type you declare in
  `src/graphql/schema.graphql`; as `T`, `[T]` or `[T!]`. Fields stay nullable, so one failing backend
  does not null the whole response. An undeclared type makes `generate` fail.
- Aggregates accept `"graphql": { "field": "..." }`; their type is always generated.

## Authentication and roles

Tokens are read and verified as for the REST targets (`Authorization: Bearer`, else the
`access_token` cookie; HS256 with `JWT_SECRET`).

| Request | Result |
|---|---|
| token present but invalid, expired, not yet valid or signed differently | HTTP 401 for the whole request, `WWW-Authenticate`, code `INVALID_TOKEN` or `TOKEN_EXPIRED` |
| no token, field from an endpoint with `requiresAuth` or `roles` | HTTP 200, field `null`, error `UNAUTHENTICATED` |
| valid token without one of the endpoint's `roles` | field `null`, error `FORBIDDEN` (the required roles are not named) |
| no token, public field | resolves |

Your own resolvers get the verified token payload as `context.user` (and `context.userId`); see the
comment in `src/graphql/resolvers.js`.

## Errors

A failing backend call makes its field `null` and adds an error with `extensions.code` (the same
codes as the REST targets) and `extensions.service`. Other fields still resolve.

| Backend | Code | REST equivalent |
|---|---|---|
| no response within the timeout | `UPSTREAM_TIMEOUT` | 504 |
| unreachable | `UPSTREAM_UNAVAILABLE` | 503 |
| circuit breaker open | `CIRCUIT_OPEN`, `retryAfter` in seconds | 503 + Retry-After |
| 5xx or invalid JSON | `UPSTREAM_ERROR` (the backend's body is not passed on) | 502 |
| redirect (3xx) | `UPSTREAM_ERROR` with `upstreamStatus` (not followed) | passed through |
| 4xx | `UPSTREAM_CLIENT_ERROR` with `upstreamStatus` and the parsed `upstreamBody` | passed through |

Within one GraphQL request, identical `GET` calls (same backend, path and query) are made once.

## Aggregates

Sources are called in parallel, as for the REST aggregate routes:

- an optional source that fails is `null`, with its error at its path (e.g. `dashboard.orders`); the
  other sources are returned, and `sources` reports `"ok"` or the error code for each one
- a required source that fails (`"required": true`), or every source failing, makes the aggregate
  field `null` with that source's error

## How it is tested

Each release runs, in CI with npm, pnpm and Yarn: ESLint (zero errors) and the generated project's
own Jest tests; the end-to-end checks in `test/e2e/graphql-checks.js` against mock backends (the cases
in the tables above, an aggregate over three backends with failing optional sources, regeneration
keeping an edited file, and introspection off in production); and the runtime tests in
`test/runtime/graphql.test.js`.
