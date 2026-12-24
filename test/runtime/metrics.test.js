// Tests for the Node.js metrics runtime: src/utils/metrics.js and the calls to it in upstream.js,
// httpClient.js and circuit-breaker.js, run inside a generated project (APP_DIR). run.sh prepares it.
const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const http = require('node:http');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');
const { createRequire } = require('node:module');

const appDir = path.resolve(process.env.APP_DIR || 'app');
const appRequire = createRequire(path.join(appDir, 'package.json'));
const metrics = appRequire('./src/utils/metrics');
const { createUpstream, request, aggregate } = appRequire('./src/utils/upstream');
const express = appRequire('express');

const backend = http.createServer((req, res) => {
  const json = (status, body) => {
    res.writeHead(status, { 'content-type': 'application/json' });
    res.end(JSON.stringify(body));
  };
  if (req.url === '/boom') {
    json(500, { error: 'boom' });
  } else if (req.url === '/missing') {
    json(404, { error: 'missing' });
  } else if (req.url === '/slow') {
    setTimeout(() => json(200, { late: true }), 300);
  } else {
    json(200, { ok: true, path: req.url });
  }
});

let base;
let closedPort;

test.before(async () => {
  await new Promise(resolve => backend.listen(0, '127.0.0.1', resolve));
  base = `http://127.0.0.1:${backend.address().port}`;
  // A port nothing listens on: take one and release it
  const probe = http.createServer();
  await new Promise(resolve => probe.listen(0, '127.0.0.1', resolve));
  closedPort = probe.address().port;
  await new Promise(resolve => probe.close(resolve));
});

test.after(() => backend.close());

function upstream(name, options = {}) {
  return createUpstream(name, {
    envKey: name.toUpperCase().replace(/\W/g, '_'),
    baseURL: base,
    timeout: 1000,
    retries: 0,
    circuitBreaker: { enabled: true, failureThreshold: 5, resetTimeout: 60000 },
    ...options
  });
}

// Value of a sample: metric name (with _count/_sum/_bucket suffix for histograms) and exact labels
async function sample(metricName, labels) {
  const all = await metrics.registry.getMetricsAsJSON();
  const family = all.find(m => metricName === m.name || metricName.startsWith(`${m.name}_`));
  if (!family) {
    return undefined;
  }
  const value = family.values.find(v => (v.metricName || family.name) === metricName &&
    Object.keys(labels).length === Object.keys(v.labels).filter(k => k !== 'le').length &&
    Object.entries(labels).every(([k, val]) => String(v.labels[k]) === String(val)));
  return value && value.value;
}

test('metrics are on when prom-client is installed', () => {
  assert.equal(metrics.enabled, true);
  assert.ok(metrics.registry);
});

test('successful and 4xx backend calls are counted and timed', async () => {
  const users = upstream('m-users');
  assert.equal((await request(users, { method: 'GET', path: '/users/1' })).status, 200);
  assert.equal((await request(users, { method: 'GET', path: '/missing' })).status, 404);

  assert.equal(await sample('bffgen_upstream_requests_total', { bff_backend: 'm-users', outcome: 'ok' }), 1);
  assert.equal(await sample('bffgen_upstream_requests_total', { bff_backend: 'm-users', outcome: 'client_error' }), 1);
  const ok = { bff_backend: 'm-users', http_request_method: 'GET', http_response_status_code: 200, error_type: '' };
  assert.equal(await sample('http_client_request_duration_seconds_count', ok), 1);
  assert.ok(await sample('http_client_request_duration_seconds_sum', ok) > 0);
  const notFound = { ...ok, http_response_status_code: 404 };
  assert.equal(await sample('http_client_request_duration_seconds_count', notFound), 1);
  assert.equal(await sample('bffgen_circuit_breaker_state', { bff_backend: 'm-users', state: 'closed' }), 1);
  assert.equal(await sample('bffgen_circuit_breaker_state', { bff_backend: 'm-users', state: 'open' }), 0);
});

test('every attempt of a retried call is timed; the call is counted once', async () => {
  const flaky = upstream('m-flaky', { retries: 2 });
  await assert.rejects(request(flaky, { method: 'GET', path: '/boom' }), { code: 'UPSTREAM_ERROR' });

  const attempt = { bff_backend: 'm-flaky', http_request_method: 'GET', http_response_status_code: 500, error_type: 'UPSTREAM_ERROR' };
  assert.equal(await sample('http_client_request_duration_seconds_count', attempt), 3);
  assert.equal(await sample('bffgen_upstream_requests_total', { bff_backend: 'm-flaky', outcome: 'UPSTREAM_ERROR' }), 1);
});

test('timeouts are recorded without a status code', async () => {
  const slow = upstream('m-slow', { timeout: 50 });
  await assert.rejects(request(slow, { method: 'GET', path: '/slow' }), { code: 'UPSTREAM_TIMEOUT' });

  const attempt = { bff_backend: 'm-slow', http_request_method: 'GET', http_response_status_code: '', error_type: 'UPSTREAM_TIMEOUT' };
  assert.equal(await sample('http_client_request_duration_seconds_count', attempt), 1);
  assert.equal(await sample('bffgen_upstream_requests_total', { bff_backend: 'm-slow', outcome: 'UPSTREAM_TIMEOUT' }), 1);
});

test('an unreachable backend opens its circuit; rejected calls count as CIRCUIT_OPEN', async () => {
  const down = upstream('m-down', {
    baseURL: `http://127.0.0.1:${closedPort}`,
    circuitBreaker: { enabled: true, failureThreshold: 2, resetTimeout: 60000 }
  });
  for (let i = 0; i < 2; i++) {
    await assert.rejects(request(down, { method: 'GET', path: '/x' }), { code: 'UPSTREAM_UNAVAILABLE' });
  }
  await assert.rejects(request(down, { method: 'GET', path: '/x' }), { code: 'CIRCUIT_OPEN' });

  assert.equal(await sample('bffgen_upstream_requests_total', { bff_backend: 'm-down', outcome: 'UPSTREAM_UNAVAILABLE' }), 2);
  assert.equal(await sample('bffgen_upstream_requests_total', { bff_backend: 'm-down', outcome: 'CIRCUIT_OPEN' }), 1);
  assert.equal(await sample('bffgen_circuit_breaker_state', { bff_backend: 'm-down', state: 'open' }), 1);
  assert.equal(await sample('bffgen_circuit_breaker_state', { bff_backend: 'm-down', state: 'closed' }), 0);
  // The rejected call never reached the backend
  const attempt = { bff_backend: 'm-down', http_request_method: 'GET', http_response_status_code: '', error_type: 'UPSTREAM_UNAVAILABLE' };
  assert.equal(await sample('http_client_request_duration_seconds_count', attempt), 2);
});

test('a backend without a circuit breaker has no breaker state', async () => {
  const plain = upstream('m-plain', { circuitBreaker: { enabled: false } });
  await request(plain, { method: 'GET', path: '/ok' });
  assert.equal(await sample('bffgen_circuit_breaker_state', { bff_backend: 'm-plain', state: 'closed' }), undefined);
});

test('server requests are recorded by route template; aggregates by result', async (t) => {
  const a = upstream('m-agg-a');
  const b = upstream('m-agg-b');
  const app = express();
  app.use(metrics.expressMiddleware());
  const router = express.Router();
  router.get('/api/items/:id', (req, res) => res.json({ id: req.params.id }));
  router.get('/api/dash/:id', (req, res, next) => aggregate(req, res, [
    { as: 'a', upstream: a, path: '/a/:id', required: true },
    { as: 'b', upstream: b, path: req.query.fail ? '/boom' : '/b/:id', required: req.query.fail === 'required' }
  ]).catch(next));
  app.use(router);
  app.use('/mounted', (req, res) => res.send('mounted'));
  const server = app.listen(0, '127.0.0.1');
  await new Promise(resolve => server.once('listening', resolve));
  t.after(() => server.close());
  const url = `http://127.0.0.1:${server.address().port}`;

  assert.equal((await fetch(`${url}/api/items/42`)).status, 200);
  assert.equal((await fetch(`${url}/api/items/43`)).status, 200);
  assert.equal((await fetch(`${url}/nowhere/1`)).status, 404);
  assert.equal((await fetch(`${url}/mounted/deep`)).status, 200);
  assert.equal((await fetch(`${url}/api/dash/1`)).status, 200);
  assert.equal((await fetch(`${url}/api/dash/1?fail=optional`)).status, 200);
  assert.equal((await fetch(`${url}/api/dash/1?fail=required`)).status, 502);

  const route = (r, code) => ({ http_request_method: 'GET', http_route: r, http_response_status_code: code });
  assert.equal(await sample('http_server_request_duration_seconds_count', route('/api/items/:id', 200)), 2);
  assert.equal(await sample('http_server_request_duration_seconds_count', route('', 404)), 1);
  assert.equal(await sample('http_server_request_duration_seconds_count', route('/mounted', 200)), 1);
  assert.equal(await sample('http_server_request_duration_seconds_count', route('/api/dash/:id', 502)), 1);
  const text = await metrics.registry.metrics();
  assert.doesNotMatch(text, /\/api\/items\/42/, 'raw paths must not become labels');

  assert.equal(await sample('bffgen_aggregate_responses_total', { aggregate: '/api/dash/:id', result: 'complete' }), 1);
  assert.equal(await sample('bffgen_aggregate_responses_total', { aggregate: '/api/dash/:id', result: 'partial' }), 1);
  assert.equal(await sample('bffgen_aggregate_responses_total', { aggregate: '/api/dash/:id', result: 'failed' }), 1);
});

test('GraphQL aggregates are counted by field', async () => {
  const { aggregateResolver } = appRequire('./src/utils/graphql');
  const a = upstream('m-gql');
  const context = { user: null, userId: null, headers: {}, calls: new Map() };
  const info = { parentType: { name: 'Query' }, fieldName: 'dash' };
  const resolve = (failing, required) => aggregateResolver([
    { as: 'a', upstream: a, path: '/a/:id', required: true },
    { as: 'b', upstream: a, path: failing ? '/boom' : '/b/:id', required }
  ], { params: ['id'] })(null, { id: '1' }, context, info);

  await resolve(false, false);
  await resolve(true, false);
  await assert.rejects(resolve(true, true));
  for (const result of ['complete', 'partial', 'failed']) {
    assert.equal(await sample('bffgen_aggregate_responses_total', { aggregate: 'Query.dash', result }), 1, result);
  }
});

test('unknown methods are reported as _OTHER', async (t) => {
  const app = express();
  app.use(metrics.expressMiddleware());
  app.use((req, res) => res.status(405).end());
  const server = app.listen(0, '127.0.0.1');
  await new Promise(resolve => server.once('listening', resolve));
  t.after(() => server.close());
  await new Promise((resolve, reject) => {
    const req = http.request({ host: '127.0.0.1', port: server.address().port, method: 'PURGE', path: '/x' }, res => {
      res.resume();
      res.on('end', resolve);
    });
    req.on('error', reject);
    req.end();
  });
  assert.equal(await sample('http_server_request_duration_seconds_count',
    { http_request_method: '_OTHER', http_route: '', http_response_status_code: 405 }), 1);
});

test('startServer serves the registry on its own port', async (t) => {
  process.env.METRICS_PORT = '0';
  process.env.METRICS_HOST = '127.0.0.1';
  const server = metrics.startServer();
  t.after(() => {
    server.close();
    delete process.env.METRICS_PORT;
    delete process.env.METRICS_HOST;
  });
  await new Promise(resolve => (server.listening ? resolve() : server.once('listening', resolve)));
  const url = `http://127.0.0.1:${server.address().port}`;

  const res = await fetch(`${url}/metrics`);
  assert.equal(res.status, 200);
  assert.match(res.headers.get('content-type'), /^text\/plain; version=0\.0\.4/);
  const text = await res.text();
  assert.match(text, /^# TYPE http_server_request_duration_seconds histogram$/m);
  assert.match(text, /^# TYPE bffgen_upstream_requests_total counter$/m);
  assert.match(text, /^process_cpu_user_seconds_total /m, 'default process metrics are collected');
  assert.match(text, /^nodejs_eventloop_lag_seconds /m);
  assert.equal((await fetch(`${url}/`)).status, 404);
  assert.equal((await fetch(`${url}/metrics`, { method: 'POST' })).status, 404);
});

test('METRICS_ENABLED=false turns metrics off', () => {
  const out = execFileSync(process.execPath, ['-e', `
    const m = require(${JSON.stringify(path.join(appDir, 'src/utils/metrics.js'))});
    console.log(JSON.stringify({ enabled: m.enabled, registry: m.registry, server: m.startServer() }));
  `], { env: { ...process.env, METRICS_ENABLED: 'false' } });
  assert.deepEqual(JSON.parse(out), { enabled: false, registry: null, server: null });
});

test('without prom-client every function is a no-op', () => {
  // A copy outside the project, where prom-client cannot be found
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), 'bffgen-metrics-'));
  try {
    fs.copyFileSync(path.join(appDir, 'src/utils/metrics.js'), path.join(dir, 'metrics.js'));
    fs.writeFileSync(path.join(dir, 'logger.js'), 'module.exports = { info() {}, warn() {}, error() {}, debug() {} };\n');
    const out = execFileSync(process.execPath, ['-e', `
      const m = require(${JSON.stringify(path.join(dir, 'metrics.js'))});
      let nextCalled = false;
      m.expressMiddleware()({}, {}, () => { nextCalled = true; });
      m.fastifyHook({ addHook() { throw new Error('hook added'); } });
      m.recordAttempt('b', 'GET', 200, '', process.hrtime.bigint());
      m.recordCall('b', 'ok');
      m.recordBreakerState('b', 'OPEN');
      m.recordAggregate({}, 'complete');
      console.log(JSON.stringify({ enabled: m.enabled, client: m.client, nextCalled, server: m.startServer() }));
    `], { cwd: dir, env: { ...process.env, NODE_PATH: '' } });
    assert.deepEqual(JSON.parse(out), { enabled: false, client: null, nextCalled: true, server: null });
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
});
