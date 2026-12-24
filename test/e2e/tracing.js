// Tracing checks for a generated BFF (Node.js or FastAPI) created with `bffgen init --tracing`.
// Starts a backend and an OTLP/HTTP receiver, runs the BFF twice (tracing on and off) and checks
// that the W3C trace context reaches the backend and that spans reach the receiver.
//
//   node test/e2e/tracing.js <app-dir> <node|apollo|python>
//
// The app needs a backend "users" with an endpoint GET /api/users/:id -> /users/:id, which Apollo
// projects serve as the Query field getUsers(id), as in fixtures.py (USERS_URL points it at the
// backend started here). Requests carry a JWT signed with the JWT_SECRET the BFF is started with.
// Python apps need app-dir/.venv.
const crypto = require('node:crypto');
const http = require('node:http');
const path = require('node:path');
const { spawn } = require('node:child_process');
const assert = require('node:assert/strict');

const [appDir, kind] = process.argv.slice(2);
if (!appDir || !['node', 'apollo', 'python'].includes(kind)) {
  console.error('usage: node test/e2e/tracing.js <app-dir> <node|apollo|python>');
  process.exit(2);
}

let failures = 0;
async function check(name, fn) {
  try {
    await fn();
    console.log(`PASS  ${name}`);
  } catch (error) {
    failures++;
    console.log(`FAIL  ${name}\n      ${error.message.split('\n').join('\n      ')}`);
  }
}

function listen(server) {
  return new Promise(resolve => server.listen(0, '127.0.0.1', () => resolve(server.address().port)));
}

const backendCalls = [];
const backend = http.createServer((req, res) => {
  backendCalls.push({ url: req.url, traceparent: req.headers.traceparent, tracestate: req.headers.tracestate });
  res.writeHead(200, { 'content-type': 'application/json' });
  res.end(JSON.stringify({ id: req.url.split('/').pop() }));
});

// OTLP/HTTP receiver: Node exports JSON, Python protobuf; bodies are kept raw
const received = [];
const receiver = http.createServer((req, res) => {
  const chunks = [];
  req.on('data', chunk => chunks.push(chunk));
  req.on('end', () => {
    received.push({ path: req.url, type: req.headers['content-type'] || '', body: Buffer.concat(chunks) });
    res.writeHead(200, { 'content-type': req.headers['content-type'] || 'application/json' });
    res.end(req.headers['content-type'] === 'application/x-protobuf' ? '' : '{}');
  });
});

async function startBff(env) {
  const probe = http.createServer();
  const port = await listen(probe);
  await new Promise(resolve => probe.close(resolve));
  const command = kind !== 'python'
    ? [process.execPath, ['src/index.js']]
    : [path.join(appDir, '.venv', 'bin', 'uvicorn'), ['main:app', '--port', String(port), '--log-level', 'warning']];
  const child = spawn(command[0], command[1], {
    cwd: appDir,
    env: {
      ...process.env,
      NODE_ENV: 'production',
      ENVIRONMENT: 'production',
      JWT_SECRET,
      PORT: String(port),
      METRICS_PORT: '0',
      LOG_LEVEL: 'warn',
      OTEL_BSP_SCHEDULE_DELAY: '100',
      ...env
    },
    stdio: ['ignore', 'pipe', 'pipe']
  });
  let output = '';
  child.stdout.on('data', data => { output += data; });
  child.stderr.on('data', data => { output += data; });
  const url = `http://127.0.0.1:${port}`;
  for (let i = 0; i < 100; i++) {
    try {
      if ((await fetch(`${url}/health`)).ok) {
        return { url, child, output: () => output };
      }
    } catch {
      // not listening yet
    }
    if (child.exitCode !== null) {
      break;
    }
    await new Promise(resolve => setTimeout(resolve, 200));
  }
  child.kill();
  throw new Error(`BFF did not start:\n${output}`);
}

async function stopBff(bff) {
  bff.child.kill('SIGTERM');
  await new Promise(resolve => (bff.child.exitCode !== null ? resolve() : bff.child.once('exit', resolve)));
}

const JWT_SECRET = 'tracing-check-secret-that-is-long-enough-for-production';
const b64 = value => Buffer.from(JSON.stringify(value)).toString('base64url');
const unsigned = `${b64({ alg: 'HS256', typ: 'JWT' })}.${b64({ userId: 'u1', sub: 'u1', exp: Math.floor(Date.now() / 1000) + 600 })}`;
const TOKEN = `${unsigned}.${crypto.createHmac('sha256', JWT_SECRET).update(unsigned).digest('base64url')}`;

// Fetch user `id` through the BFF: REST, or the GraphQL field getUsers(id) in Apollo projects
async function getUser(bff, id, extra = {}) {
  const headers = { authorization: `Bearer ${TOKEN}`, ...extra };
  if (kind !== 'apollo') {
    return fetch(`${bff.url}/api/users/${id}`, { headers });
  }
  const res = await fetch(`${bff.url}/graphql`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', ...headers },
    body: JSON.stringify({ query: `{ getUsers(id: "${id}") }` })
  });
  const body = await res.json();
  return { status: body.errors ? 500 : res.status, text: async () => JSON.stringify(body) };
}

const hex = bytes => [...crypto.getRandomValues(new Uint8Array(bytes))].map(b => b.toString(16).padStart(2, '0')).join('');

// Spans of a trace in the received exports: from JSON (Node), or by searching the protobuf
// bytes (Python) for the trace id and attribute names
function receivedTrace(traceId) {
  const spans = [];
  let raw = false;
  for (const { body, type } of received) {
    if (type.includes('json')) {
      const data = JSON.parse(body.toString('utf8'));
      for (const rs of data.resourceSpans || []) {
        const service = (rs.resource.attributes || []).find(a => a.key === 'service.name');
        for (const ss of rs.scopeSpans || []) {
          for (const span of ss.spans || []) {
            if (span.traceId === traceId) {
              const attributes = Object.fromEntries((span.attributes || []).map(a => [a.key, Object.values(a.value)[0]]));
              spans.push({ kind: span.kind, name: span.name, attributes, service: service && service.value.stringValue });
            }
          }
        }
      }
    } else if (body.includes(Buffer.from(traceId, 'hex'))) {
      raw = true;
      spans.push({ raw: body });
    }
  }
  return { spans, raw };
}

async function waitFor(fn, ms = 8000) {
  const end = Date.now() + ms;
  for (;;) {
    const value = fn();
    if (value || Date.now() > end) {
      return value;
    }
    await new Promise(resolve => setTimeout(resolve, 100));
  }
}

(async () => {
  const backendPort = await listen(backend);
  const receiverPort = await listen(receiver);
  const usersUrl = `http://127.0.0.1:${backendPort}`;

  // Tracing on
  let bff = await startBff({ USERS_URL: usersUrl, OTEL_EXPORTER_OTLP_ENDPOINT: `http://127.0.0.1:${receiverPort}` });
  try {
    const traceId = hex(16);
    const parentId = hex(8);
    await check('tracing on: request with traceparent is answered', async () => {
      const res = await getUser(bff, 42, { traceparent: `00-${traceId}-${parentId}-01`, tracestate: 'vendor=1' });
      assert.equal(res.status, 200, await res.text());
    });
    await check('tracing on: the backend gets the same trace with the BFF span as parent', () => {
      const call = backendCalls.at(-1);
      assert.ok(call && call.traceparent, 'no traceparent at the backend');
      const [, gotTrace, gotParent] = call.traceparent.split('-');
      assert.equal(gotTrace, traceId);
      assert.notEqual(gotParent, parentId, 'the parent must be the BFF client span, not the caller');
      assert.equal(call.tracestate, 'vendor=1');
    });
    await check('tracing on: spans reach the OTLP receiver at /v1/traces', async () => {
      const found = await waitFor(() => receivedTrace(traceId).spans.length > 0 && receivedTrace(traceId));
      assert.ok(found, `no spans for trace ${traceId}; exports: ${received.length}\n${bff.output()}`);
      assert.ok(received.every(e => e.path === '/v1/traces'), received.map(e => e.path).join(', '));
      if (found.raw) {
        const body = Buffer.concat(found.spans.map(s => s.raw));
        for (const text of ['bff.backend', 'users', 'bff.attempt', 'service.name']) {
          assert.ok(body.includes(Buffer.from(text)), `protobuf export lacks ${text}`);
        }
        return;
      }
      // JSON: wait until the server span (ended last) has been exported too
      const all = await waitFor(() => {
        const { spans } = receivedTrace(traceId);
        return spans.some(s => s.kind === 2) && spans.some(s => s.kind === 3) && spans;
      });
      assert.ok(all, JSON.stringify(receivedTrace(traceId).spans));
      const client = all.find(s => s.kind === 3 && s.attributes['bff.backend']);
      assert.ok(client, `no client span with bff.backend: ${JSON.stringify(all)}`);
      assert.equal(client.attributes['bff.backend'], 'users');
      assert.equal(Number(client.attributes['bff.attempt']), 1);
      assert.ok(all.every(s => s.service === path.basename(appDir)), `service.name: ${all.map(s => s.service)}`);
    });
    await check('tracing on: a request without traceparent starts a new trace', async () => {
      const before = backendCalls.length;
      assert.equal((await getUser(bff, 7)).status, 200);
      const call = backendCalls[before];
      assert.ok(call && /^00-[0-9a-f]{32}-[0-9a-f]{16}-[0-9a-f]{2}$/.test(call.traceparent || ''), `traceparent: ${call && call.traceparent}`);
    });
    await check('tracing on: health checks are not traced', async () => {
      const count = received.length;
      const id = hex(16);
      await fetch(`${bff.url}/health`, { headers: { traceparent: `00-${id}-${hex(8)}-01` } });
      await new Promise(resolve => setTimeout(resolve, 800));
      assert.equal(receivedTrace(id).spans.length, 0, 'the health check was exported');
      assert.ok(received.length >= count);
    });
  } finally {
    await stopBff(bff);
  }

  // Spans still buffered at shutdown are sent before the process exits
  bff = await startBff({
    USERS_URL: usersUrl,
    OTEL_EXPORTER_OTLP_ENDPOINT: `http://127.0.0.1:${receiverPort}`,
    OTEL_BSP_SCHEDULE_DELAY: '60000'
  });
  const lastTrace = hex(16);
  try {
    assert.equal((await getUser(bff, 5, { traceparent: `00-${lastTrace}-${hex(8)}-01` })).status, 200);
  } finally {
    await stopBff(bff);
  }
  await check('SIGTERM: buffered spans are sent before the BFF exits', async () => {
    const found = await waitFor(() => receivedTrace(lastTrace).spans.length > 0, 3000);
    assert.ok(found, `no spans for trace ${lastTrace} after shutdown\n${bff.output()}`);
  });

  // Tracing off (no endpoint): the caller's trace context is forwarded unchanged
  const exportsBefore = received.length;
  bff = await startBff({ USERS_URL: usersUrl, OTEL_EXPORTER_OTLP_ENDPOINT: '' });
  try {
    await check('tracing off: traceparent and tracestate are forwarded unchanged', async () => {
      const traceparent = `00-${hex(16)}-${hex(8)}-01`;
      const res = await getUser(bff, 9, { traceparent, tracestate: 'vendor=2' });
      assert.equal(res.status, 200);
      const call = backendCalls.at(-1);
      assert.equal(call.traceparent, traceparent);
      assert.equal(call.tracestate, 'vendor=2');
    });
    await check('tracing off: nothing is exported', async () => {
      await new Promise(resolve => setTimeout(resolve, 500));
      assert.equal(received.length, exportsBefore);
    });
  } finally {
    await stopBff(bff);
  }

  backend.close();
  receiver.close();
  console.log(failures ? `${failures} tracing check(s) failed` : 'all tracing checks passed');
  process.exit(failures ? 1 : 0);
})().catch(error => {
  console.error(error);
  process.exit(1);
});
