# GraphQL in bffgen: status and plan

**bffgen does not generate GraphQL servers yet.** Up to v3.14.2, `bffgen init` offered
`--lang nodejs-apollo` (Apollo Server) and `--lang go-graphql` (gqlgen). Both produced an almost empty
project (`bff.config.yaml` and a README), and an earlier version of this page described features
that were never generated. From v3.14.3 both values stop with "not available yet" instead.

The REST targets are complete: Node.js (Express, Fastify) and Python (FastAPI) generate routing, JWT
auth and roles, timeouts, retries, circuit breakers and config-driven aggregation. See the
[README](../README.md).

## Planned: Apollo Server target (Node.js)

A GraphQL BFF is mostly a front for REST services: the frontend asks for the fields it needs and the
BFF combines several backends behind one query. The planned `nodejs-apollo` target reuses the
generated Node.js runtime (`src/utils/upstream.js`) instead of a separate implementation:

- one query field per endpoint in `bffgen.config.json`, resolved by the upstream runtime with the
  backend's timeout, retries and circuit breaker
- aggregates as nested resolvers, with per-request batching so a backend is not called twice
- the verified JWT user in the request context and endpoint `roles` enforced per field
- upstream errors mapped to GraphQL errors with the same meaning as the REST targets
  (timeout, unavailable, bad upstream, passed-through 4xx)
- a schema generated from the config with JSON scalars at first, which you can replace with your own
  SDL file; regeneration keeps files you edited, as for the REST targets
- the same bar as Express and Fastify: ESLint with zero errors, its own Jest tests, the end-to-end
  suite, and identical output for the same config

## Later: gqlgen target (Go)

A Go GraphQL target follows once the Go target has the features of the Node.js targets (auth, roles,
rate limiting, timeouts, retries, circuit breaker, aggregation). Until then it would be a GraphQL
front without them.

Progress is tracked in the [CHANGELOG](../CHANGELOG.md).
