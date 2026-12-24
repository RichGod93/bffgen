// Tests for the Node.js GraphQL runtime: src/utils/graphql.js and request() in src/utils/upstream.js,
// run inside a generated project (APP_DIR) through Apollo Server. run.sh prepares the project.
const test = require('node:test');
const assert = require('node:assert/strict');
const http = require('node:http');
const path = require('node:path');
const { createRequire } = require('node:module');

const appDir = path.resolve(process.env.APP_DIR || 'app');
const appRequire = createRequire(path.join(appDir, 'package.json'));
const { ApolloServer } = appRequire('@apollo/server');
const { createUpstream, request } = appRequire('./src/utils/upstream');
const { JSONScalar, createContext, endpointResolver, aggregateResolver } = appRequire('./src/utils/graphql');
const { signToken } = appRequire('./src/middleware/auth');
const express = appRequire('express');
const jwt = appRequire('jsonwebtoken');
const { expressMiddleware } = appRequire('@as-integrations/express5');

let calls = 0;
const backend = http.createServer((req, res) => {
  calls++;
  const url = new URL(req.url, 'http://backend');
  const json = (status, body) => {
    res.writeHead(status, { 'content-type': 'application/json' });
    res.end(JSON.stringify(body));
  };
  let body = '';
  req.on('data', chunk => { body += chunk; });
  req.on('end', () => {
    if (url.pathname === '/slow') {
      setTimeout(() => json(200, { late: true }), 500);
    } else if (url.pathname === '/boom') {
      res.writeHead(500, { 'content-type': 'text/plain' });
      res.end('stack trace with secrets');
    } else if (url.pathname === '/users/404') {
      json(404, { error: 'no such user' });
    } else if (url.pathname === '/text') {
      res.writeHead(200, { 'content-type': 'text/plain' });
      res.end('hello');
    } else if (url.pathname === '/moved') {
      res.writeHead(302, { location: '/elsewhere' });
      res.end();
    } else if (url.pathname === '/empty') {
      res.writeHead(204);
      res.end();
    } else if (req.method === 'POST' && url.pathname === '/users') {
      json(201, { created: JSON.parse(body), contentType: req.headers['content-type'] });
    } else if (url.pathname.startsWith('/users/')) {
      json(200, {
        id: decodeURIComponent(url.pathname.slice('/users/'.length)),
        query: url.search,
        auth: req.headers.authorization || null,
        requestId: req.headers['x-request-id'] || null,
        accept: req.headers.accept,
        ifNoneMatch: req.headers['if-none-match'] || null
      });
    } else {
      json(404, { error: 'unknown route' });
    }
  });
});

const typeDefs = `#graphql
  scalar JSON
  type Query {
    user(id: ID!, query: JSON): JSON
    missing: JSON
    slow: JSON
    boom: JSON
    down: JSON
    text: JSON
    empty: JSON
    echo(value: JSON): JSON
    moved: JSON
    me: JSON
    admin: JSON
    whoami: JSON
    dashboard(id: ID!): Dashboard
    degraded(id: ID!): Dashboard
    broken(id: ID!): Dashboard
    allDown: Dashboard
    privateDash(id: ID!): Dashboard
  }
  type Dashboard {
    user: JSON
    orders: JSON
    extra: JSON
    sources: JSON!
  }
  type Mutation {
    createUser(input: JSON): JSON
  }
`;

let server;
let base;
let breakerUpstream;
const token = signToken({ sub: 'u1', roles: ['user'] });
const adminToken = signToken({ sub: 'a1', roles: ['admin'] });
const req = { headers: { authorization: `Bearer ${token}`, 'x-request-id': 'req-1', 'if-none-match': '"abc"' } };
const run = async (query, variables, request = req) => {
  const response = await server.executeOperation({ query, variables }, { contextValue: createContext(request) });
  assert.equal(response.body.kind, 'single');
  return response.body.singleResult;
};
let httpServer;
let graphqlURL;
const post = (body, headers = {}) => fetch(graphqlURL, {
  method: 'POST',
  headers: { 'content-type': 'application/json', ...headers },
  body: JSON.stringify(body)
});
const codeOf = result => result.errors && result.errors[0].extensions.code;

test.before(async () => {
  await new Promise(resolve => backend.listen(0, '127.0.0.1', resolve));
  base = `http://127.0.0.1:${backend.address().port}`;
  const users = createUpstream('users', {
    envKey: 'TEST_USERS', baseURL: base, timeout: 200, retries: 0,
    circuitBreaker: { enabled: false }
  });
  const down = createUpstream('down', {
    envKey: 'TEST_DOWN', baseURL: 'http://127.0.0.1:9', timeout: 200, retries: 0,
    circuitBreaker: { enabled: false }
  });
  breakerUpstream = createUpstream('flaky', {
    envKey: 'TEST_FLAKY', baseURL: base, timeout: 200, retries: 0,
    circuitBreaker: { enabled: true, failureThreshold: 1, resetTimeout: 60000 }
  });
  server = new ApolloServer({
    typeDefs,
    resolvers: {
      JSON: JSONScalar,
      Query: {
        user: endpointResolver(users, { method: 'GET', path: '/users/:id' }, { params: ['id'] }),
        missing: endpointResolver(users, { method: 'GET', path: '/users/404' }),
        slow: endpointResolver(users, { method: 'GET', path: '/slow' }),
        boom: endpointResolver(breakerUpstream, { method: 'GET', path: '/boom' }),
        down: endpointResolver(down, { method: 'GET', path: '/anything' }),
        text: endpointResolver(users, { method: 'GET', path: '/text' }),
        empty: endpointResolver(users, { method: 'GET', path: '/empty' }),
        echo: (parent, args) => args.value,
        moved: endpointResolver(users, { method: 'GET', path: '/moved' }),
        me: endpointResolver(users, { method: 'GET', path: '/users/me' }, { auth: true }),
        admin: endpointResolver(users, { method: 'GET', path: '/users/admin' }, { roles: ['admin'] }),
        whoami: (parent, args, context) => context.userId,
        dashboard: aggregateResolver([
          { as: 'user', upstream: users, path: '/users/:id', required: true },
          { as: 'orders', upstream: users, path: '/users/orders?for=:id', required: false },
          { as: 'extra', upstream: users, path: '/text', required: false }
        ], { params: ['id'] }),
        degraded: aggregateResolver([
          { as: 'user', upstream: users, path: '/users/:id', required: true },
          { as: 'orders', upstream: down, path: '/orders', required: false },
          { as: 'extra', upstream: users, path: '/users/404', required: false }
        ], { params: ['id'] }),
        broken: aggregateResolver([
          { as: 'user', upstream: users, path: '/users/404', required: true },
          { as: 'orders', upstream: users, path: '/users/:id', required: false }
        ], { params: ['id'] }),
        allDown: aggregateResolver([
          { as: 'user', upstream: down, path: '/a', required: false },
          { as: 'orders', upstream: down, path: '/b', required: false }
        ]),
        privateDash: aggregateResolver([
          { as: 'user', upstream: users, path: '/users/:id', required: true }
        ], { params: ['id'], roles: ['admin'] })
      },
      Mutation: {
        createUser: endpointResolver(users, { method: 'POST', path: '/users' })
      }
    }
  });
  await server.start();

  const app = express();
  app.use(express.json());
  app.use('/graphql', expressMiddleware(server, { context: async ({ req: request }) => createContext(request) }));
  await new Promise(resolve => { httpServer = app.listen(0, '127.0.0.1', resolve); });
  graphqlURL = `http://127.0.0.1:${httpServer.address().port}/graphql`;
});


test.after(async () => {
  await new Promise(resolve => httpServer.close(resolve));
  await server.stop();
  await new Promise(resolve => backend.close(resolve));
});

test('path param, query object and forwarded headers', async () => {
  const result = await run('{ user(id: "a b", query: {limit: 5, tag: ["x", "y"], skip: null}) }');
  assert.equal(result.errors, undefined);
  assert.deepEqual(result.data.user, {
    id: 'a b', query: '?limit=5&tag=x&tag=y', auth: `Bearer ${token}`, requestId: 'req-1',
    accept: 'application/json', ifNoneMatch: null
  });
});

test('identical GET calls in one request are made once', async () => {
  const before = calls;
  const result = await run('{ a: user(id: "1") b: user(id: "1") c: user(id: "2") }');
  assert.equal(result.errors, undefined);
  assert.equal(result.data.a.id, '1');
  assert.equal(result.data.b.id, '1');
  assert.equal(calls - before, 2);
});

test('mutation sends input as JSON', async () => {
  const result = await run('mutation($input: JSON) { createUser(input: $input) }', { input: { name: 'Ada' } });
  assert.equal(result.errors, undefined);
  assert.deepEqual(result.data.createUser, { created: { name: 'Ada' }, contentType: 'application/json' });
});

test('JSON literals and variables', async () => {
  const result = await run('{ echo(value: {a: [1, 2.5, true, null, "x"], b: SOME_ENUM}) }');
  assert.equal(result.errors, undefined);
  assert.deepEqual(result.data.echo, { a: [1, 2.5, true, null, 'x'], b: 'SOME_ENUM' });
  const viaVariable = await run('query($v: JSON) { echo(value: $v) }', { v: { nested: { list: [1] } } });
  assert.deepEqual(viaVariable.data.echo, { nested: { list: [1] } });
});

test('text and empty bodies', async () => {
  const result = await run('{ text empty }');
  assert.equal(result.errors, undefined);
  assert.equal(result.data.text, 'hello');
  assert.equal(result.data.empty, null);
});

test('backend 4xx: UPSTREAM_CLIENT_ERROR with status and body, other fields unaffected', async () => {
  const result = await run('{ missing user(id: "7") }');
  assert.equal(result.data.missing, null);
  assert.equal(result.data.user.id, '7');
  assert.equal(result.errors.length, 1);
  assert.deepEqual(result.errors[0].path, ['missing']);
  const { code, service, upstreamStatus, upstreamBody } = result.errors[0].extensions;
  assert.deepEqual({ code, service, upstreamStatus, upstreamBody },
    { code: 'UPSTREAM_CLIENT_ERROR', service: 'users', upstreamStatus: 404, upstreamBody: { error: 'no such user' } });
});

test('timeout: UPSTREAM_TIMEOUT', async () => {
  const result = await run('{ slow }');
  assert.equal(result.data.slow, null);
  assert.equal(codeOf(result), 'UPSTREAM_TIMEOUT');
  assert.equal(result.errors[0].extensions.service, 'users');
});

test('unreachable: UPSTREAM_UNAVAILABLE', async () => {
  const result = await run('{ down }');
  assert.equal(result.data.down, null);
  assert.equal(codeOf(result), 'UPSTREAM_UNAVAILABLE');
});

test('5xx: UPSTREAM_ERROR without the backend body, then CIRCUIT_OPEN with retryAfter', async () => {
  const first = await run('{ boom }');
  assert.equal(codeOf(first), 'UPSTREAM_ERROR');
  assert.ok(!JSON.stringify(first).includes('secrets'), 'backend 5xx body must not reach the client');
  const second = await run('{ boom }');
  assert.equal(codeOf(second), 'CIRCUIT_OPEN');
  assert.equal(second.errors[0].extensions.service, 'flaky');
  assert.ok(second.errors[0].extensions.retryAfter >= 1);
});

test('request(): resolves below 500, rejects with the runtime errors', async () => {
  const users = createUpstream('users');
  const ok = await request(users, { method: 'get', path: '/users/:id' }, { params: { id: '9' }, query: { a: 1 } });
  assert.equal(ok.status, 200);
  assert.equal(ok.data.query, '?a=1');
  const notFound = await request(users, { method: 'GET', path: '/users/404' });
  assert.deepEqual(notFound, { status: 404, data: { error: 'no such user' } });
  await assert.rejects(request(users, { method: 'GET', path: '/slow' }), { code: 'UPSTREAM_TIMEOUT' });
  await assert.rejects(request(users, { method: 'GET', path: '/users/:id' }), /Missing path parameter "id"/);
  await assert.rejects(request(users, { method: 'GET', path: '/x' }, { query: { a: { b: 1 } } }), TypeError);
});

test('no token: public fields resolve, protected fields are UNAUTHENTICATED', async () => {
  const result = await run('{ user(id: "1") me admin whoami }', undefined, { headers: {} });
  assert.equal(result.data.user.id, '1');
  assert.equal(result.data.me, null);
  assert.equal(result.data.admin, null);
  assert.equal(result.data.whoami, null);
  const codes = Object.fromEntries(result.errors.map(e => [e.path[0], e.extensions.code]));
  assert.deepEqual(codes, { me: 'UNAUTHENTICATED', admin: 'UNAUTHENTICATED' });
});

test('valid token: requiresAuth fields resolve, roles are checked', async () => {
  const user = await run('{ me admin whoami }');
  assert.equal(user.data.me.id, 'me');
  assert.equal(user.data.whoami, 'u1');
  assert.equal(user.data.admin, null);
  assert.equal(codeOf(user), 'FORBIDDEN');
  assert.doesNotMatch(user.errors[0].message, /admin/, 'the required roles are not revealed');

  const admin = await run('{ admin }', undefined, { headers: { authorization: `Bearer ${adminToken}` } });
  assert.equal(admin.errors, undefined);
  assert.equal(admin.data.admin.id, 'admin');
});

test('HTTP: a tampered token is rejected with 401 for the whole request', async () => {
  const tampered = token.slice(0, -2) + (token.endsWith('AA') ? 'BB' : 'AA');
  const response = await post({ query: '{ user(id: "1") }' }, { authorization: `Bearer ${tampered}` });
  assert.equal(response.status, 401);
  assert.equal(response.headers.get('www-authenticate'), 'Bearer error="invalid_token"');
  const body = await response.json();
  assert.equal(body.data, undefined);
  assert.equal(body.errors[0].extensions.code, 'INVALID_TOKEN');
  assert.equal(body.errors[0].extensions.http, undefined, 'the http extension is not sent');
});

test('HTTP: an expired token is rejected with 401 TOKEN_EXPIRED', async () => {
  const expired = signToken({ sub: 'u1' }, { expiresIn: -60 });
  const response = await post({ query: '{ user(id: "1") }' }, { authorization: `Bearer ${expired}` });
  assert.equal(response.status, 401);
  assert.match(response.headers.get('www-authenticate'), /error_description="The token expired"/);
  assert.equal((await response.json()).errors[0].extensions.code, 'TOKEN_EXPIRED');
});

test('HTTP: a token signed with another secret or algorithm is rejected', async () => {
  const other = jwt.sign({ sub: 'u1' }, 'another-secret-that-is-long-enough-1234567890');
  const none = jwt.sign({ sub: 'u1' }, null, { algorithm: 'none' });
  for (const bad of [other, none, 'not-a-jwt']) {
    const response = await post({ query: '{ user(id: "1") }' }, { authorization: `Bearer ${bad}` });
    assert.equal(response.status, 401, bad);
  }
});

test('HTTP: no token is 200 with field errors; a valid token is 200', async () => {
  const anonymous = await post({ query: '{ me }' });
  assert.equal(anonymous.status, 200);
  assert.equal((await anonymous.json()).errors[0].extensions.code, 'UNAUTHENTICATED');
  const ok = await post({ query: '{ me }' }, { authorization: `Bearer ${token}` });
  assert.equal(ok.status, 200);
  assert.equal((await ok.json()).data.me.id, 'me');
});

test('aggregate: sources in parallel, path params also in the query string', async () => {
  const result = await run('{ dashboard(id: "7") { user orders extra sources } }');
  assert.equal(result.errors, undefined);
  assert.equal(result.data.dashboard.user.id, '7');
  assert.equal(result.data.dashboard.orders.id, 'orders');
  assert.equal(result.data.dashboard.orders.query, '?for=7');
  assert.equal(result.data.dashboard.extra, 'hello');
  assert.deepEqual(result.data.dashboard.sources, { user: 'ok', orders: 'ok', extra: 'ok' });
});

test('aggregate: failing optional sources are null with errors at their path', async () => {
  const result = await run('{ degraded(id: "7") { user orders extra sources } }');
  assert.equal(result.data.degraded.user.id, '7');
  assert.equal(result.data.degraded.orders, null);
  assert.equal(result.data.degraded.extra, null);
  assert.deepEqual(result.data.degraded.sources, { user: 'ok', orders: 'UPSTREAM_UNAVAILABLE', extra: 'UPSTREAM_CLIENT_ERROR' });
  const byPath = Object.fromEntries(result.errors.map(e => [e.path.join('.'), e.extensions]));
  assert.equal(byPath['degraded.orders'].code, 'UPSTREAM_UNAVAILABLE');
  assert.equal(byPath['degraded.extra'].code, 'UPSTREAM_CLIENT_ERROR');
  assert.equal(byPath['degraded.extra'].upstreamStatus, 404);
});

test('aggregate: a source that is not selected still reports in sources', async () => {
  const result = await run('{ degraded(id: "7") { user sources } }');
  assert.equal(result.errors, undefined, 'errors of unselected sources are not reported');
  assert.equal(result.data.degraded.sources.orders, 'UPSTREAM_UNAVAILABLE');
});

test('aggregate: a failing required source nulls the aggregate with its error', async () => {
  const result = await run('{ broken(id: "7") { user orders sources } whoami }');
  assert.equal(result.data.broken, null);
  assert.equal(result.data.whoami, 'u1');
  assert.deepEqual(result.errors.map(e => [e.path.join('.'), e.extensions.code]), [['broken', 'UPSTREAM_CLIENT_ERROR']]);
});

test('aggregate: every source failing nulls the aggregate', async () => {
  const result = await run('{ allDown { user sources } }');
  assert.equal(result.data.allDown, null);
  assert.equal(codeOf(result), 'UPSTREAM_UNAVAILABLE');
});

test('aggregate: auth and roles', async () => {
  const anonymous = await run('{ privateDash(id: "1") { user } }', undefined, { headers: {} });
  assert.equal(codeOf(anonymous), 'UNAUTHENTICATED');
  const user = await run('{ privateDash(id: "1") { user } }');
  assert.equal(codeOf(user), 'FORBIDDEN');
  const admin = await run('{ privateDash(id: "1") { user } }', undefined, { headers: { authorization: `Bearer ${adminToken}` } });
  assert.equal(admin.data.privateDash.user.id, '1');
});

test('aggregate and endpoint fields share identical GET calls', async () => {
  const before = calls;
  const result = await run('{ user(id: "5") dashboard(id: "5") { user } }');
  assert.equal(result.errors, undefined);
  assert.equal(calls - before, 3, 'users/5 once, plus the orders and extra sources');
});

test('backend redirect: UPSTREAM_ERROR with upstreamStatus, not followed', async () => {
  const result = await run('{ moved }');
  assert.equal(result.data.moved, null);
  assert.equal(codeOf(result), 'UPSTREAM_ERROR');
  assert.equal(result.errors[0].extensions.upstreamStatus, 302);
});
