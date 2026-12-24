// Metrics checks for a generated BFF, run by run.sh after checks.js / graphql-checks.js, so the
// metrics show the traffic those checks sent (failures, an open circuit, partial aggregates).
//
//   node test/e2e/metrics-checks.js <bff-url> <metrics-url> <node|apollo|python>
const [bffUrl, metricsUrl, kind] = process.argv.slice(2);
if (!bffUrl || !metricsUrl || !['node', 'apollo', 'python'].includes(kind)) {
  console.error('usage: node test/e2e/metrics-checks.js <bff-url> <metrics-url> <node|apollo|python>');
  process.exit(2);
}

let failures = 0;
function check(name, ok, detail = '') {
  console.log(`${ok ? 'PASS' : 'FAIL'}  metrics: ${name}`);
  if (!ok) {
    failures++;
    if (detail) {
      console.log(`      ${String(detail).slice(0, 1500).split('\n').join('\n      ')}`);
    }
  }
}

// Prometheus text format -> [{ name, labels, value }]
function parse(text) {
  const samples = [];
  for (const line of text.split('\n')) {
    const m = /^([a-zA-Z_:][\w:]*)(?:\{(.*)\})? (\S+)/.exec(line);
    if (!m) {
      continue;
    }
    const labels = {};
    for (const [, key, value] of (m[2] || '').matchAll(/(\w+)="((?:[^"\\]|\\.)*)"/g)) {
      labels[key] = value.replace(/\\(.)/g, '$1');
    }
    samples.push({ name: m[1], labels, value: Number(m[3]) });
  }
  return samples;
}

(async () => {
  const res = await fetch(metricsUrl);
  const text = await res.text();
  check('metrics port answers 200 in the Prometheus text format',
    res.status === 200 && /^text\/plain; version=0\.0\.4/.test(res.headers.get('content-type') || ''),
    `${res.status} ${res.headers.get('content-type')}`);
  const samples = parse(text);
  const find = (name, labels = {}) => samples.filter(s => s.name === name &&
    Object.entries(labels).every(([k, v]) => s.labels[k] === String(v)));
  const sum = (name, labels) => find(name, labels).reduce((total, s) => total + s.value, 0);

  const publicMetrics = await fetch(`${bffUrl}/metrics`);
  check('not served on the public port', publicMetrics.status === 404, `GET ${bffUrl}/metrics -> ${publicMetrics.status}`);

  // Server requests, by route template
  const routes = new Set(find('http_server_request_duration_seconds_count').map(s => s.labels.http_route));
  if (kind === 'apollo') {
    check('server requests: /graphql is one route', routes.has('/graphql'), [...routes].join(', '));
  } else {
    const template = kind === 'python' ? '/api/users/{id}' : '/api/users/:id';
    check(`server requests by route template (${template})`, sum('http_server_request_duration_seconds_count', { http_route: template }) > 0,
      [...routes].join(', '));
    check('server requests: 401s recorded', sum('http_server_request_duration_seconds_count', { http_response_status_code: 401 }) > 0);
    const raw = [...routes].filter(r => /\/api\/users\/[^:{]/.test(r));
    check('no raw paths as labels', raw.length === 0, raw.join(', '));
  }
  check('process or runtime metrics collected',
    samples.some(s => /^(process_|nodejs_|python_)/.test(s.name)), samples.map(s => s.name).slice(0, 10).join(', '));

  // Backend calls
  const outcomes = new Set(find('bffgen_upstream_requests_total').filter(s => s.value > 0).map(s => s.labels.outcome));
  for (const outcome of ['ok', 'client_error', 'UPSTREAM_TIMEOUT', 'UPSTREAM_UNAVAILABLE', 'UPSTREAM_ERROR', 'CIRCUIT_OPEN']) {
    check(`backend outcome ${outcome} counted`, outcomes.has(outcome), [...outcomes].join(', '));
  }
  check('backend calls labelled by backend',
    ['users', 'orders', 'products', 'inventory'].every(b => sum('bffgen_upstream_requests_total', { bff_backend: b }) > 0),
    [...new Set(find('bffgen_upstream_requests_total').map(s => s.labels.bff_backend))].join(', '));
  const attempts = sum('http_client_request_duration_seconds_count', { bff_backend: 'users' });
  check('backend attempts timed (retries included)', attempts >= sum('bffgen_upstream_requests_total', { bff_backend: 'users' }) -
    sum('bffgen_upstream_requests_total', { bff_backend: 'users', outcome: 'CIRCUIT_OPEN' }), `attempts=${attempts}`);
  check('timed-out attempts have error_type UPSTREAM_TIMEOUT and no status',
    find('http_client_request_duration_seconds_count', { error_type: 'UPSTREAM_TIMEOUT', http_response_status_code: '' }).some(s => s.value > 0));

  // Circuit breakers: one state per backend; the unreachable backend's circuit is open
  const states = backend => find('bffgen_circuit_breaker_state', { bff_backend: backend });
  check('breaker state: exactly one state per backend',
    ['users', 'orders', 'products', 'inventory'].every(b => states(b).length === 3 && states(b).filter(s => s.value === 1).length === 1),
    JSON.stringify(find('bffgen_circuit_breaker_state')));
  check('breaker state: the unreachable backend is open', sum('bffgen_circuit_breaker_state', { bff_backend: 'inventory', state: 'open' }) === 1,
    JSON.stringify(states('inventory')));

  // Aggregates
  const aggregate = kind === 'apollo' ? name => `Query.${name}` : name => `/api/${name}/${kind === 'python' ? '{id}' : ':id'}`;
  check('aggregate: complete responses counted', sum('bffgen_aggregate_responses_total', { aggregate: aggregate('dashboard'), result: 'complete' }) > 0,
    JSON.stringify(find('bffgen_aggregate_responses_total')));
  check('aggregate: partial responses counted', sum('bffgen_aggregate_responses_total', { aggregate: aggregate('degraded'), result: 'partial' }) > 0);
  check('aggregate: failed responses counted', sum('bffgen_aggregate_responses_total', { result: 'failed' }) > 0);

  console.log(failures ? `${failures} metrics check(s) failed` : 'all metrics checks passed');
  process.exit(failures ? 1 : 0);
})().catch(error => {
  console.error(error);
  process.exit(1);
});
