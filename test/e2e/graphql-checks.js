// GraphQL checks for an Apollo (nodejs-apollo) project against mock.js: the GraphQL counterpart of
// checks.js. Needs a project generated with the sample backends from fixtures.py, running with
// JWT_SECRET=testsecret. run.sh does all of that.
// usage: node graphql-checks.js <bff-base-url>
const crypto = require('crypto');
const [base = 'http://localhost:8181'] = process.argv.slice(2);
const b64 = obj => Buffer.from(JSON.stringify(obj)).toString('base64url');
const signWith = (alg, hash, claims = {}) => {
  const unsigned = `${b64({ alg, typ: 'JWT' })}.${b64({ userId: 'u1', sub: 'u1', exp: Math.floor(Date.now() / 1000) + 600, ...claims })}`;
  return `${unsigned}.${hash ? crypto.createHmac(hash, 'testsecret').update(unsigned).digest('base64url') : ''}`;
};
const sign = claims => signWith('HS256', 'sha256', claims);
const token = sign({ role: 'user' });
const bearer = t => ({ authorization: `Bearer ${t}` });

let failed = 0;
const check = (name, ok, detail = '') => {
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${ok ? '' : `  -> ${detail}`}`);
  if (!ok) failed++;
};
// POST a GraphQL query; headers default to a valid user token
const gql = async (query, headers = bearer(token), variables) => {
  const started = Date.now();
  const res = await fetch(`${base}/graphql`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', ...headers },
    body: JSON.stringify({ query, variables })
  });
  const text = await res.text();
  let body = null;
  try { body = JSON.parse(text); } catch { body = text; }
  return { status: res.status, headers: res.headers, body, ms: Date.now() - started };
};
const show = r => JSON.stringify({ status: r.status, body: r.body }).slice(0, 600);
const data = r => (r.body && r.body.data) || {};
const errorAt = (r, path) => ((r.body && r.body.errors) || []).find(e => e.path && e.path.join('.') === path);
const codeAt = (r, path) => { const e = errorAt(r, path); return e && e.extensions.code; };

(async () => {
  let r = await gql('{ status }');
  check('status query', r.status === 200 && data(r).status === 'ok', show(r));

  // Endpoints: arguments, forwarding
  r = await gql('{ getUsers(id: "42", query: {limit: 5, tag: ["a", "b"]}) }', { ...bearer(token), 'x-request-id': 'trace-1' });
  const user = data(r).getUsers || {};
  check('path param and query argument reach the backend', user.url === '/api/users/42?limit=5&tag=a&tag=b', show(r));
  check('authorization and x-request-id forwarded', user.auth === true && user.requestId === 'trace-1', show(r));
  check('x-request-id returned to the caller', r.headers.get('x-request-id') === 'trace-1', r.headers.get('x-request-id'));
  r = await gql('{ getUsers(id: "a b?c/d") }');
  check('path param value encoded', (data(r).getUsers || {}).url === '/api/users/a%20b%3Fc%2Fd', show(r));
  r = await gql('query Item($o: ID!, $i: ID!) { getItem(orderId: $o, itemId: $i) }', bearer(token), { o: '7', i: '9' });
  check('two path params, from variables', (data(r).getItem || {}).url === '/api/orders/7/items/9', show(r));
  r = await gql('mutation { createUser(input: {name: "x"}) }');
  const created = data(r).createUser || {};
  check('mutation sends input as the JSON body', created.method === 'POST' && created.body === '{"name":"x"}', show(r));
  r = await gql('{ getUsers(id: "gzipped") }');
  check('gzip-compressed backend body decoded', (data(r).getUsers || {}).compressed === true, show(r));
  r = await gql('{ getUsers(id: "empty") }');
  check('backend 204 -> null without an error', r.status === 200 && data(r).getUsers === null && !r.body.errors, show(r));

  // Authentication
  r = await gql('{ getUsers(id: "42") }', {});
  check('missing token: 200, field null, UNAUTHENTICATED', r.status === 200 && data(r).getUsers === null && codeAt(r, 'getUsers') === 'UNAUTHENTICATED', show(r));
  r = await gql('{ status getUsers(id: "42") }', {});
  check('missing token: public fields still resolve', data(r).status === 'ok', show(r));
  const [head, , sig] = token.split('.');
  r = await gql('{ status }', bearer(`${head}.${b64({ userId: 'u1', sub: 'u1', role: 'admin', exp: Math.floor(Date.now() / 1000) + 600 })}.${sig}`));
  check('tampered token -> HTTP 401 INVALID_TOKEN for the whole request', r.status === 401 && r.body.errors[0].extensions.code === 'INVALID_TOKEN' && r.body.data === undefined, show(r));
  check('401 has a WWW-Authenticate: Bearer challenge', /^Bearer\b/.test(r.headers.get('www-authenticate') || ''), r.headers.get('www-authenticate'));
  r = await gql('{ status }', bearer(sign({ exp: Math.floor(Date.now() / 1000) - 60 })));
  check('expired token -> 401 TOKEN_EXPIRED', r.status === 401 && r.body.errors[0].extensions.code === 'TOKEN_EXPIRED', show(r));
  r = await gql('{ status }', bearer(sign({ nbf: Math.floor(Date.now() / 1000) + 600 })));
  check('not-yet-valid token (nbf) -> 401', r.status === 401, show(r));
  r = await gql('{ status }', bearer(signWith('HS512', 'sha512')));
  check('token signed with another algorithm -> 401', r.status === 401, show(r));
  r = await gql('{ status }', bearer(signWith('none', null)));
  check('unsigned token (alg none) -> 401', r.status === 401, show(r));
  r = await gql('{ getUsers(id: "42") }', { authorization: `bearer ${token}` });
  check('auth scheme is case-insensitive', (data(r).getUsers || {}).auth === true, show(r));
  r = await gql('{ getUsers(id: "42") }', { cookie: `access_token=${token}` });
  check('token in the access_token cookie accepted', !!data(r).getUsers, show(r));

  // Roles: adminListUsers needs "admin" or "support"
  r = await gql('{ adminListUsers }');
  check('roles: token without the role -> FORBIDDEN', data(r).adminListUsers === null && codeAt(r, 'adminListUsers') === 'FORBIDDEN', show(r));
  check('roles: the error does not reveal the required roles', !JSON.stringify(r.body.errors || '').includes('support'), show(r));
  r = await gql('{ adminListUsers }', bearer(sign({ roles: ['support'] })));
  check('roles: token with one of the roles -> data', !!data(r).adminListUsers && !r.body.errors, show(r));

  // Backend failures: field errors with the REST codes
  r = await gql('{ getUsers(id: "missing") }');
  const missing = errorAt(r, 'getUsers');
  check('backend 404 -> UPSTREAM_CLIENT_ERROR with status and body', missing && missing.extensions.code === 'UPSTREAM_CLIENT_ERROR' &&
    missing.extensions.upstreamStatus === 404 && missing.extensions.upstreamBody.error === 'not found', show(r));
  r = await gql('{ getUsers(id: "moved") }');
  check('backend redirect -> UPSTREAM_ERROR, not followed', codeAt(r, 'getUsers') === 'UPSTREAM_ERROR' && errorAt(r, 'getUsers').extensions.upstreamStatus === 302, show(r));
  r = await gql('{ getUsers(id: "fail") }');
  check('backend 5xx -> UPSTREAM_ERROR', codeAt(r, 'getUsers') === 'UPSTREAM_ERROR' && errorAt(r, 'getUsers').extensions.service === 'users', show(r));
  check('backend 5xx body not leaked', !JSON.stringify(r.body).includes('db.js'), show(r));
  r = await gql('{ getProducts(id: "slow") }');
  check('timeout -> UPSTREAM_TIMEOUT', codeAt(r, 'getProducts') === 'UPSTREAM_TIMEOUT', show(r));
  check('timeout bounded by timeout x attempts (2 x 2000 ms)', r.ms < 5000, `${r.ms} ms`);
  r = await gql('{ listInventory getUsers(id: "42") }');
  check('unreachable -> UPSTREAM_UNAVAILABLE', codeAt(r, 'listInventory') === 'UPSTREAM_UNAVAILABLE', show(r));
  check('one failing field does not fail the others', !!data(r).getUsers && r.status === 200, show(r));
  // failureThreshold is 3; one failure above, two more open the breaker
  await gql('{ listInventory }');
  await gql('{ listInventory }');
  r = await gql('{ listInventory }');
  const open = errorAt(r, 'listInventory');
  check('breaker open -> CIRCUIT_OPEN with retryAfter', open && open.extensions.code === 'CIRCUIT_OPEN' && open.extensions.retryAfter > 0, show(r));
  check('open breaker fails fast', r.ms < 100, `${r.ms} ms`);

  // Aggregates (after the breaker checks, as in checks.js)
  r = await gql('{ dashboard(id: "42") { user orders products sources } }');
  const dash = data(r).dashboard || {};
  check('aggregate: 3 backends combined', (dash.user || {}).url === '/api/users/42' && (dash.orders || {}).url === '/api/orders?userId=42' &&
    (dash.products || {}).service === 'products' && !r.body.errors, show(r));
  check('aggregate: every source ok', JSON.stringify(dash.sources) === '{"user":"ok","orders":"ok","products":"ok"}', show(r));
  check('aggregate: authorization forwarded to sources', (dash.user || {}).auth === true, show(r));
  r = await gql('{ dashboard(id: "42") { user } }', {});
  check('aggregate: missing token -> UNAUTHENTICATED', data(r).dashboard === null && codeAt(r, 'dashboard') === 'UNAUTHENTICATED', show(r));
  r = await gql('{ degraded(id: "42") { user slow inventory sources } }');
  const degraded = data(r).degraded || {};
  check('aggregate: optional sources failing -> partial data', (degraded.user || {}).url === '/api/users/42' && degraded.slow === null && degraded.inventory === null, show(r));
  check('aggregate: errors at the failed sources', codeAt(r, 'degraded.slow') === 'UPSTREAM_TIMEOUT' &&
    ['UPSTREAM_UNAVAILABLE', 'CIRCUIT_OPEN'].includes(codeAt(r, 'degraded.inventory')), show(r));
  check('aggregate: failures reported in sources', (degraded.sources || {}).user === 'ok' && degraded.sources.slow === 'UPSTREAM_TIMEOUT', show(r));
  check('aggregate: bounded by the slowest source timeout (2 x 2000 ms)', r.ms < 5000, `${r.ms} ms`);
  r = await gql('{ dashboard(id: "missing") { user sources } }');
  check('aggregate: required source 404 -> null with UPSTREAM_CLIENT_ERROR', data(r).dashboard === null && codeAt(r, 'dashboard') === 'UPSTREAM_CLIENT_ERROR', show(r));
  r = await gql('{ dashboard(id: "fail") { user } }');
  check('aggregate: required source 5xx -> UPSTREAM_ERROR, body not leaked', codeAt(r, 'dashboard') === 'UPSTREAM_ERROR' && !JSON.stringify(r.body).includes('db.js'), show(r));
  r = await gql('{ getApiBroken { first second sources } }');
  check('aggregate: every source failing -> null', data(r).getApiBroken === null && ['UPSTREAM_UNAVAILABLE', 'CIRCUIT_OPEN'].includes(codeAt(r, 'getApiBroken')), show(r));
  r = await gql('{ adminDashboard { users sources } }');
  check('aggregate roles: token without the role -> FORBIDDEN', codeAt(r, 'adminDashboard') === 'FORBIDDEN', show(r));
  r = await gql('{ adminDashboard { users sources } }', bearer(sign({ roles: ['admin'] })));
  check('aggregate roles: token with the role -> data', (data(r).adminDashboard || {}).sources && data(r).adminDashboard.sources.users === 'ok', show(r));

  // GraphQL over HTTP
  r = await gql('{ noSuchField }');
  check('unknown field -> 400 GRAPHQL_VALIDATION_FAILED', r.status === 400 && r.body.errors[0].extensions.code === 'GRAPHQL_VALIDATION_FAILED', show(r));
  const get = await fetch(`${base}/graphql?query=${encodeURIComponent('{ status }')}`);
  check('GET without a preflight header refused (CSRF prevention)', get.status === 400, String(get.status));
  r = await gql('{ __schema { queryType { name } } }');
  check('introspection outside production', (data(r).__schema || {}).queryType && data(r).__schema.queryType.name === 'Query', show(r));
  check('security headers on /graphql (Helmet)', r.headers.get('x-content-type-options') === 'nosniff', r.headers.get('x-content-type-options'));

  console.log(failed ? `\n${failed} check(s) failed` : '\nall checks passed');
  process.exit(failed ? 1 : 0);
})();
