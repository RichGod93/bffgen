# Design: Apollo Server target (`nodejs-apollo`), v3.15

Status: implemented on release/v3.15.0 (steps 1-6, 2026-12-23); `bffgen init` offers `nodejs-apollo`.
User documentation: [docs/GRAPHQL_SUPPORT.md](../GRAPHQL_SUPPORT.md). Where the implementation
differs from the text below, "Found while implementing" and the user documentation are current.

## Goal

`bffgen init my-bff --lang nodejs-apollo` followed by `bffgen generate` produces a GraphQL BFF over
the REST backends in `bffgen.config.json`, with the same guarantees as the Express and Fastify
targets: JWT auth and roles, per-backend timeout, retries and circuit breaker, aggregation with partial
degradation, safe regeneration, deterministic output, ESLint with zero errors and passing Jest tests.

Out of scope for v3.15: subscriptions, federation, `@defer`/`@stream`, persisted queries, generated
TypeScript types, GraphQL backends (backends stay REST).

## Facts this design rests on (checked 2026-12-23)

- Apollo Server 6.0.0 requires Node.js >= 22.18 (bffgen projects require 22.20) and `graphql` ^17.1.
- Express 5 integration: `@as-integrations/express5` 2.0.0, peer `@apollo/server` ^6. The Fastify
  integration (`@as-integrations/fastify` 3.1.0) supports Apollo Server 4 and 5 only, so the target
  is hosted on **Express 5**. A Fastify host can follow when the integration supports v6.
- The generated Node runtime already separates calling a backend from answering HTTP:
  `Upstream.send()` returns `{ status, headers, body }` through the circuit breaker, and
  `callSource()` / `parseBody()` turn that into data or an error. GraphQL resolvers reuse this.
- `src/middleware/auth.js` exports `verifyToken` (and reads the token like the REST targets);
  `src/middleware/authorize.js` exports `hasAnyRole`.

## Generated project

Same base as the Express target (Helmet, CORS, rate limiting, health and readiness checks, graceful
shutdown, logger, ESLint 9 flat config, Jest), plus:

```
src/index.js                          Express app (the Express target's, rendered with GraphQL on);
                                      mounts src/graphql/server.js at /graphql
src/graphql/server.js                 yours: Apollo Server setup; created once
src/graphql/schema.generated.graphql  generated from the config
src/graphql/resolvers.generated.js    generated from the config
src/graphql/schema.graphql            yours: extra types and fields; created once, never overwritten
src/graphql/resolvers.js              yours: resolvers for schema.graphql; created once
src/utils/upstream.js                 shared runtime (bumped to runtime 4, see below)
src/utils/graphql.js                  managed runtime: JSON scalar, field resolvers, error mapping
```

Regeneration uses the existing hash manifest (`.bffgen/generated.json`): generated files are updated
until you edit them, `--force` regenerates with a `.bak`. Your two files are created only if absent.
Apollo's landing page and introspection are on outside production and off when `NODE_ENV=production`;
Apollo's CSRF prevention stays on (its default).

## Found while implementing

- Apollo Server 6 is ESM-only (`"type": "module"`). Node loads it from CommonJS with `require()`,
  but Jest only does so with VM modules on Node 24.9+. Apollo projects therefore run Jest as
  `node --experimental-vm-modules --disable-warning=ExperimentalWarning node_modules/jest/bin/jest.js`
  and declare `"engines": { "node": ">=24.9.0" }` (Express and Fastify projects keep 22.20+).
- Apollo must be started before `expressMiddleware()` is created, while `src/index.js` exports the
  app synchronously for tests: `server.js` starts it once and `/graphql` requests wait for that.
- Apollo Sandbox (GET /graphql outside production) loads from Apollo's CDN, so that page alone is
  served without the Content-Security-Policy; all other responses keep it.
- pnpm fails installs on dependency build scripts it has not been told about: Apollo projects deny
  `@apollo/protobufjs` (its postinstall only prepares its CLI) instead of `@scarf/scarf` (Swagger).
- A backend redirect cannot be passed to a GraphQL client: it is `UPSTREAM_ERROR` with
  `upstreamStatus`, not data.
- `versions.yaml`: the `nodejs-apollo` section lists only the GraphQL packages and is merged with
  the Express section, so shared pins cannot drift. `@apollo/server` is 6.0.0: 6.0.1 is less than
  7 days old.

## Schema from the config

| Config | GraphQL |
|---|---|
| `GET` endpoint | field on `Query` |
| `POST`/`PUT`/`PATCH`/`DELETE` endpoint | field on `Mutation` |
| endpoint `name` (`list_users`) | field name in camelCase (`listUsers`); without a name, method + path (`DELETE /users/:id` → `deleteUsersById`) |
| path params (`/users/:id`) | required arguments (`id: ID!`) |
| query string | optional argument `query: JSON` (object of strings, forwarded as the query string) |
| request body (mutations) | optional argument `input: JSON` |
| response | `JSON` scalar by default; `"graphql": { "type": "User" }` on an endpoint uses a type you define in `schema.graphql` (`[User]` for lists) |
| aggregate | field on `Query`, named after the aggregate, returning a generated object type with one field per source plus `sources` |

- Field names must be unique across backends; `bffgen generate` fails with a message naming both
  endpoints instead of renaming silently. A per-endpoint `"graphql": { "field": "..." }` resolves it.
- Every generated field is nullable, so one failing backend does not null the whole response;
  `graphql.type` accepts `T`, `[T]` or `[T!]`, where `T` is a built-in scalar, `JSON`, or a type
  declared in `src/graphql/schema.graphql`.
- `HEAD` and `OPTIONS` endpoints cannot be fields (generate fails). Path parameters named `query`
  or `input` are refused, as are names GraphQL does not allow.
- `exposeAs` is not used: the GraphQL API has one URL, `/graphql`.
- Aggregates keep `exposeAs` (it declares their parameters, and the same config works for the REST
  targets). Field name: the aggregate `name` in camelCase, or `graphql.field`; without a name,
  method + path. The type is `<Field>Aggregate`; a clash with a type in `schema.graphql` fails.
  Each source's `as` must be a GraphQL name and not `sources`.
- The `JSON` scalar is implemented in `src/utils/graphql.js` (no extra dependency).
- Example: backend `users` with `GET /users/:id` (`get_user`) and aggregate `dashboard`
  (`/api/dashboard/:id`, sources `user`, `orders`) generate

```graphql
type Query {
  getUser(id: ID!, query: JSON): JSON
  dashboard(id: ID!): DashboardAggregate
}
type DashboardAggregate {
  user: JSON
  orders: JSON
  sources: JSON
}
```

## Resolvers and the upstream runtime

- `upstream.js` gains `request(upstream, { method, path }, { params, query, body, headers })`, which
  returns parsed data or throws the runtime's errors. `proxy()` and `aggregate()` stay unchanged for
  the REST targets (runtime marker bumps 3 → 4; existing projects get the new file with a `.bak`).
- Each endpoint field resolver calls `request()` with the field's arguments and the forwarded headers
  of the GraphQL request (Authorization, X-Request-ID, the same safe headers as the REST targets).
- Per-request de-duplication: identical backend calls within one GraphQL operation (same backend,
  method, path, query) share one promise, held in the context. This is de-duplication, not batching:
  the config does not describe batch endpoints.
- Aggregates resolve all sources in parallel (`aggregateResolver()` in `src/utils/graphql.js`, through
  `request()`, so source calls share the per-request de-duplication with endpoint fields); a required
  source that fails, or every source failing, makes the aggregate field null with that error; an
  optional source that fails is null with its error at `[aggregate, source]`, and `sources` reports
  `"ok"` or its code. The failed source is returned as an `Error` value, which graphql-js turns into
  a field error, so no per-type resolvers are generated. Errors of sources the query does not
  select are not reported (`sources` still shows them).

## Errors

GraphQL over HTTP answers 200 with `data` and `errors`. Each error carries `extensions.code` and
`extensions.service`, matching the REST targets' codes:

| Cause | REST target | GraphQL `extensions.code` |
|---|---|---|
| backend timeout | 504 | `UPSTREAM_TIMEOUT` |
| backend unreachable | 503 | `UPSTREAM_UNAVAILABLE` |
| circuit open | 503 + Retry-After | `CIRCUIT_OPEN` (+ `retryAfter` seconds) |
| backend 5xx / invalid JSON | 502 | `UPSTREAM_ERROR` |
| backend 4xx | passed through | `UPSTREAM_CLIENT_ERROR` (+ `upstreamStatus`, parsed `upstreamBody`) |
| no token on a protected field | 401 | `UNAUTHENTICATED` |
| missing role | 403 | `FORBIDDEN` |

Auth:
- The context reads the token like the REST targets. **A token that is present but invalid or expired
  rejects the whole request with HTTP 401** (`INVALID_TOKEN` / `TOKEN_EXPIRED`), so a tampered token is
  never treated as anonymous.
- No token: public fields resolve; fields from endpoints with `requiresAuth` return `UNAUTHENTICATED`
  errors (HTTP 200, field null).
- Endpoint `roles`: `FORBIDDEN` field errors, checked with `hasAnyRole`; the message does not name the
  required roles. Fields list their requirement in the schema description (visible only where
  introspection is on, i.e. outside production).
- Implemented in `createContext()` and `checkAccess()` in `src/utils/graphql.js`. The 401 is a
  `GraphQLError` thrown by the context function with `extensions.http` (status and
  `www-authenticate`); Apollo leaves `http` out of the response body. `auth.js` (runtime 3) exports
  `tokenFrom` so GraphQL and REST read tokens the same way.

Backend error bodies (5xx) are never passed to the client; stack traces are only included outside
production (Apollo's default).

## bffgen changes

- `init --lang nodejs-apollo`: Express base + Apollo files; `package.json` adds `@apollo/server` 6,
  `@as-integrations/express5`, `graphql` 17. The old `internal/templates/node/apollo/*` templates
  (unused, unrelated design) are replaced.
- `generate`: renders the two generated GraphQL files instead of `src/routes/*`; field-name collisions
  and unknown `graphql.type` names fail with a clear message.
- Config: `project.runtime: "nodejs-apollo"`, optional per-endpoint `graphql: { field, type }`;
  JSON schema (`schemas/bffgen-config.json`) and docs updated.
- `versions.yaml`: the `nodejs-apollo` section is rebuilt from the Express section plus the Apollo
  packages (this takes the six held-back Apollo majors).
- `init` menu and README list the target again only when the criteria below pass.

## Tests and acceptance criteria

- Unit tests (Go): schema and resolver rendering, naming, collisions, determinism (same config,
  byte-identical output).
- Generated project: `npm run lint` with zero errors; its own Jest tests (schema loads, a query
  against a mocked backend, auth errors) pass.
- `test/e2e/run.sh nodejs-apollo` and a CI matrix entry (npm, pnpm, Yarn), against the e2e mock
  backends: query with path param and query string; mutation with body; forwarded Authorization and
  X-Request-ID; missing token → `UNAUTHENTICATED`; tampered and expired token → HTTP 401; missing role →
  `FORBIDDEN`; timeout, 5xx, unreachable, circuit open → the codes above; aggregate over three backends
  with an optional source down → partial data; regeneration keeps an edited file; second `generate`
  changes nothing; production disables introspection.

## Decisions for review

1. Host on Express 5 (Fastify integration lacks Apollo Server 6). Recommended.
2. Field names: endpoint name in camelCase, collisions fail with a message, `graphql.field` overrides.
3. Invalid or expired token: HTTP 401 for the whole request; missing token: field-level errors.
4. Response types: `JSON` by default, opt-in named types via `graphql.type` and your `schema.graphql`.

## Delivery steps (one commit each, all on release/v3.15.0)

1. Runtime: `request()` in upstream.js (runtime 4) + `src/utils/graphql.js`, with unit tests.
2. `init` templates for the Apollo project; `versions.yaml` section.
3. `generate`: schema and resolvers from endpoints; naming rules; determinism tests.
4. Auth, roles and error mapping.
5. Aggregates.
6. e2e target + CI matrix; docs (README, GRAPHQL_SUPPORT.md, schema); re-enable in `init`.
