#!/usr/bin/env bash
# End-to-end check of a freshly generated BFF: init + sample backends (fixtures.py) + generate,
# then lint, the project's own tests, a dependency audit, and the HTTP checks in checks.js
# against the mock backends in mock.js.
#
#   test/e2e/run.sh <nodejs-express|nodejs-fastify|nodejs-apollo|python-fastapi|go-chi|go-echo|go-fiber> <workdir>
#
# Go targets (experimental; the server is Chi for every framework) check that the project builds as
# created by init and after a template's routes are generated, then run checks.js
# (BFF_CHECKS=go: all of it except the Node.js demo login) against the e2e backends. Apollo projects (nodejs-apollo) get the GraphQL counterparts in graphql-checks.js
# and need Node.js 24.9+.
#
# BFFGEN   CLI to test (default: bffgen on PATH)
# PYTHON   interpreter for the FastAPI virtualenv (default: python3)
# AUDIT=0  skip npm audit / pip-audit (they need network access to the advisory databases)
# PKG_MANAGER  npm (default), pnpm or yarn, for the Node.js targets (init --pkg-manager)
# TRACING=1    Node.js and FastAPI: create the project with --tracing and run tracing.js as well
#
# Node.js and FastAPI BFFs also get metrics-checks.js, against their metrics port, after the HTTP checks.
set -uo pipefail

lang="${1:?usage: $0 <lang> <workdir>}"
work="${2:?usage: $0 <lang> <workdir>}"
here="$(cd "$(dirname "$0")" && pwd)"
bffgen="${BFFGEN:-bffgen}"
python="${PYTHON:-python3}"
port="${PORT:-8181}"
status=0

# step <name> <command...>: run quietly, print PASS/FAIL, show the output on failure
step() {
  local name="$1"; shift
  if "$@" >"$work/step.log" 2>&1; then
    echo "PASS  $name"
  else
    echo "FAIL  $name"; tail -n 40 "$work/step.log" | sed 's/^/      /'; status=1
  fi
}

# production_login_404: a production server with a real secret doesn't serve the demo login
production_login_404() {
  local p=$((port + 1)) pid code=000
  PORT=$p METRICS_PORT=0 NODE_ENV=production JWT_SECRET=0123456789abcdef0123456789abcdef01234567 node src/index.js & pid=$!
  for _ in $(seq 100); do curl -fs "localhost:$p/health" >/dev/null && break; sleep 0.2; done
  code=$(curl -s -o /dev/null -w '%{http_code}' -X POST -H 'content-type: application/json' \
    -d '{"email":"dev@example.com","password":"secret12"}' "localhost:$p/api/auth/login")
  kill $pid 2>/dev/null; wait $pid 2>/dev/null
  echo "login status: $code"; [ "$code" = 404 ]
}

# production_introspection_off: a production Apollo server refuses introspection and serves no Sandbox
production_introspection_off() {
  local p=$((port + 2)) pid code=000 sandbox=000
  PORT=$p METRICS_PORT=0 NODE_ENV=production JWT_SECRET=0123456789abcdef0123456789abcdef01234567 node src/index.js & pid=$!
  for _ in $(seq 100); do curl -fs "localhost:$p/health" >/dev/null && break; sleep 0.2; done
  code=$(curl -s -o "$work/introspection.json" -w '%{http_code}' -X POST -H 'content-type: application/json' \
    -d '{"query":"{ __schema { queryType { name } } }"}' "localhost:$p/graphql")
  sandbox=$(curl -s -o /dev/null -w '%{http_code}' -H 'accept: text/html' "localhost:$p/graphql")
  kill $pid 2>/dev/null; wait $pid 2>/dev/null
  echo "introspection status: $code, landing page status: $sandbox"; cat "$work/introspection.json"
  [ "$code" = 400 ] && grep -q "introspection is not allowed" "$work/introspection.json" && [ "$sandbox" != 200 ]
}

# go_production_refuses <JWT_SECRET> <message>: the Go server stops at start-up with message when
# ENVIRONMENT=production and JWT_SECRET is the given value
go_production_refuses() {
  local p=$((port + 5)) pid
  ENVIRONMENT=production JWT_SECRET="$1" PORT=$p "$work/server" >"$work/production.log" 2>&1 & pid=$!
  for _ in $(seq 50); do kill -0 $pid 2>/dev/null || break; sleep 0.1; done
  if kill -0 $pid 2>/dev/null; then
    kill $pid; wait $pid 2>/dev/null; echo "still running"; return 1
  fi
  cat "$work/production.log"; grep -q "$2" "$work/production.log"
}

# rate_limited <env...> -- <command...>: a server started with a limit of 3 (the env given) answers
# requests without a token with 429 and Retry-After once over the limit, counting the 401s before
# it; its health check still answers 200
rate_limited() {
  local p=$((port + 4)) pid codes="" code retry health env=()
  while [ "$1" != -- ]; do env+=("$1"); shift; done; shift
  env PORT=$p METRICS_PORT=0 JWT_SECRET=testsecret "${env[@]}" "$@" --port "$p" >"$work/ratelimit.log" 2>&1 & pid=$!
  for _ in $(seq 100); do curl -fs "localhost:$p/health" >/dev/null && break; sleep 0.2; done
  for _ in 1 2 3 4; do
    if [ "${kind:-}" = apollo ]; then
      code=$(curl -s -o /dev/null -D "$work/ratelimit.headers" -w '%{http_code}' -X POST -H 'content-type: application/json' \
        -d '{"query":"{ getUsers(id: \"42\") }"}' "localhost:$p/graphql")
    else
      code=$(curl -s -o /dev/null -D "$work/ratelimit.headers" -w '%{http_code}' "localhost:$p/api/users/42")
    fi
    codes="$codes $code"
  done
  retry=$(tr -d '\r' <"$work/ratelimit.headers" | sed -n 's/^[Rr]etry-[Aa]fter: *//p')
  health=$(curl -s -o /dev/null -w '%{http_code}' "localhost:$p/health")
  kill $pid 2>/dev/null; wait $pid 2>/dev/null
  echo "statuses:$codes; Retry-After: $retry; health: $health"
  # shellcheck disable=SC2086 # split the statuses into $1..$4
  set -- $codes
  [ "$1" != 429 ] && [ "$2" != 429 ] && [ "$3" != 429 ] && [ "$4" = 429 ] && [ -n "$retry" ] && [ "$health" = 200 ]
}

# edited_generated_file_kept: an edited generated file survives `bffgen generate`
edited_generated_file_kept() {
  local file=src/graphql/resolvers.generated.js
  echo "// edited by the e2e test" >>"$file"
  "$bffgen" generate && grep -q "edited by the e2e test" "$file" && "$bffgen" generate --check
}

mkdir -p "$work" && work="$(cd "$work" && pwd)"
rm -rf "$work/app"
pm="${PKG_MANAGER:-npm}"
init_flags=()
init_lang="$lang"
case "$lang" in
  nodejs-*) init_flags=(--pkg-manager "$pm" --skip-install) ;;
  go-*) init_lang=go; init_flags=(--framework "${lang#go-}") ;;
esac
tracing="${TRACING:-0}"
case "$lang" in
  nodejs-*|python-fastapi) [ "$tracing" = 1 ] && init_flags+=(--tracing) ;;
  *) tracing=0 ;;
esac
metrics_port=$((port + 3))
# Node.js package manager commands; Yarn 4 runs through corepack (the release in "packageManager")
yarn=(yarn); command -v corepack >/dev/null && yarn=(corepack yarn)
export COREPACK_ENABLE_DOWNLOAD_PROMPT=0
case "$pm" in
  npm)  install=(npm install --no-audit --no-fund); run=(npm run); exec_=(npx); lockfile=package-lock.json
        audit=(npm audit --omit=dev --audit-level=high) ;;
  pnpm) install=(pnpm install); run=(pnpm run); exec_=(pnpm exec); lockfile=pnpm-lock.yaml
        audit=(pnpm audit --prod --audit-level high) ;;
  # a new project has no yarn.lock yet; Yarn makes installs immutable in CI, which forbids creating it
  yarn) install=(env YARN_ENABLE_IMMUTABLE_INSTALLS=false "${yarn[@]}" install); run=("${yarn[@]}" run); exec_=("${yarn[@]}" run); lockfile=yarn.lock
        audit=("${yarn[@]}" npm audit --environment production --severity high) ;;
  *) echo "unknown PKG_MANAGER $pm"; exit 2 ;;
esac
(cd "$work" && yes "" | head -n 50 | "$bffgen" init app --lang "$init_lang" --no-tui ${init_flags[@]+"${init_flags[@]}"} >"$work/init.log" 2>&1)
[ -d "$work/app" ] || { echo "FAIL  bffgen init"; cat "$work/init.log"; exit 1; }
cd "$work/app" || exit 1

case "$lang" in
  nodejs-express|nodejs-fastify)
    python3 -I "$here/fixtures.py" node bffgen.config.json
    step "bffgen generate" "$bffgen" generate
    step "bffgen generate --check (idempotent)" "$bffgen" generate --check
    step "$pm install" "${install[@]}"
    step "$pm wrote $lockfile" test -f "$lockfile"
    step "$pm run lint" "${run[@]}" lint
    step "$pm test" "${exec_[@]}" jest --silent
    [ "${AUDIT:-1}" = 0 ] || step "$pm audit (production deps, high+)" "${audit[@]}"
    # src/middleware/auth.js runs its JWT_SECRET checks when src/index.js is loaded
    step "production: refuses to start without JWT_SECRET" sh -c 'NODE_ENV=production JWT_SECRET= node -e "require(\"./src/index\")" 2>&1 | grep "JWT_SECRET must be set"'
    step "production: refuses the .env.example placeholder secret" sh -c 'NODE_ENV=production JWT_SECRET=$(sed -n "s/^JWT_SECRET=//p" .env.example) node -e "require(\"./src/index\")" 2>&1 | grep "JWT_SECRET is a bffgen placeholder"'
    step "production: refuses a short JWT_SECRET" sh -c 'NODE_ENV=production JWT_SECRET=short node -e "require(\"./src/index\")" 2>&1 | grep "JWT_SECRET must be at least 32"'
    step "production: no demo login (404)" production_login_404
    kind=node
    step "rate limit: 429 once over the limit, 401s counted, health not limited" rate_limited RATE_LIMIT=3 NODE_ENV=test -- node src/index.js
    start=(env PORT="$port" METRICS_PORT="$metrics_port" RATE_LIMIT=1000000 JWT_SECRET=testsecret NODE_ENV=test node src/index.js)
    export BFF_CHECKS=node
    ;;
  nodejs-apollo)
    python3 -I "$here/fixtures.py" node bffgen.config.json
    step "bffgen generate" "$bffgen" generate
    step "bffgen generate --check (idempotent)" "$bffgen" generate --check
    step "no REST route files" sh -c '! test -e src/routes'
    step "$pm install" "${install[@]}"
    step "$pm wrote $lockfile" test -f "$lockfile"
    step "$pm run lint" "${run[@]}" lint
    # the test script runs Jest with VM modules (Apollo Server is ESM-only)
    step "$pm test" "${run[@]}" test
    [ "${AUDIT:-1}" = 0 ] || step "$pm audit (production deps, high+)" "${audit[@]}"
    step "production: refuses to start without JWT_SECRET" sh -c 'NODE_ENV=production JWT_SECRET= node -e "require(\"./src/index\")" 2>&1 | grep "JWT_SECRET must be set"'
    step "production: no demo login (404)" production_login_404
    step "production: introspection and Sandbox off" production_introspection_off
    step "regeneration keeps an edited generated file" edited_generated_file_kept
    kind=apollo
    step "rate limit: 429 once over the limit, health not limited" rate_limited RATE_LIMIT=3 NODE_ENV=test -- node src/index.js
    start=(env PORT="$port" METRICS_PORT="$metrics_port" RATE_LIMIT=1000000 JWT_SECRET=testsecret NODE_ENV=test node src/index.js)
    checks=graphql-checks.js
    ;;
  python-fastapi)
    python3 -I "$here/fixtures.py" python bffgen.config.py.json
    step "bffgen generate" "$bffgen" generate
    step "bffgen generate --check (idempotent)" "$bffgen" generate --check
    step "pip install" sh -c "'$python' -m venv .venv && .venv/bin/pip install -q --upgrade pip && .venv/bin/pip install -q -r requirements.txt"
    step "ruff check" .venv/bin/ruff check .
    step "pytest" .venv/bin/pytest -q -p no:cacheprovider --no-cov
    if [ "${AUDIT:-1}" != 0 ]; then
      step "pip-audit" sh -c "'$python' -m venv '$work/audit-venv' && '$work/audit-venv/bin/pip' install -q pip-audit &&
        PIPAPI_PYTHON_LOCATION=.venv/bin/python '$work/audit-venv/bin/pip-audit' --progress-spinner off"
    fi
    step "production: refuses to start without JWT_SECRET" sh -c 'ENVIRONMENT=production JWT_SECRET= .venv/bin/python -c "import config" 2>&1 | grep "JWT_SECRET must be set"'
    step "production: refuses the .env placeholder secret" sh -c 'ENVIRONMENT=production .venv/bin/python -c "import config" 2>&1 | grep "JWT_SECRET is a bffgen placeholder"'
    kind=python
    step "rate limit: 429 once over the limit, 401s counted, health not limited" rate_limited RATE_LIMIT_PER_MINUTE=3 -- .venv/bin/uvicorn main:app --log-level warning
    start=(env METRICS_PORT="$metrics_port" RATE_LIMIT_PER_MINUTE=1000000 JWT_SECRET=testsecret .venv/bin/uvicorn main:app --port "$port" --log-level warning)
    export NO_ENCODED_SLASH=1 # Starlette decodes %2F before routing
    ;;
  go-chi|go-echo|go-fiber)
    step "go mod tidy" go mod tidy
    step "builds as created by init" go build -o "$work/server" .
    step "bffgen add-template auth" sh -c 'yes "" | head -n 20 | "$1" add-template auth' _ "$bffgen"
    step "bffgen generate" "$bffgen" generate
    step "bffgen generate again (one marked block)" sh -c '"$1" generate && [ "$(grep -c "bffgen:begin" main.go)" = 1 ]' _ "$bffgen"
    step "go mod tidy" go mod tidy
    step "go build (with routes)" go build -o "$work/server" .
    step "go vet" go vet ./...
    # the e2e backends (fixtures.py) replace the template's: routing and fault-tolerance checks
    python3 -I "$here/fixtures.py" go bff.config.yaml
    step "bffgen generate (e2e backends)" "$bffgen" generate
    step "bffgen generate --check (idempotent)" "$bffgen" generate --check
    step "runtime written (internal/upstream)" sh -c 'grep -q "bffgen:runtime" internal/upstream/upstream.go && grep -q "bffgen:runtime" internal/upstream/breaker.go && grep -q "bffgen:runtime" internal/upstream/aggregate.go'
    step "go build (e2e backends)" go build -o "$work/server" .
    step "go vet (e2e backends)" go vet ./...
    step "gofmt clean" sh -c '[ -z "$(gofmt -l .)" ]'
    step "routes with requiresAuth/roles use internal/bff" sh -c 'grep -q "auth.Require(\"admin\", \"support\")" main.go && grep -q "bff.RateLimit" main.go'
    step "production: refuses to start without JWT_SECRET" go_production_refuses "" "JWT_SECRET must be set"
    step "production: refuses a bffgen placeholder secret" go_production_refuses change-this-secret-in-production-use-at-least-32-characters "JWT_SECRET is a bffgen placeholder"
    step "production: refuses a short JWT_SECRET" go_production_refuses short "JWT_SECRET must be at least 32"
    step "rate limit: 429 once over the limit, 401s counted, health not limited" rate_limited RATE_LIMIT=3 -- "$work/server"
    start=(env PORT="$port" JWT_SECRET=testsecret RATE_LIMIT=1000000 "$work/server")
    export BFF_CHECKS=go
    ;;
  *) echo "unsupported language: $lang" >&2; exit 2 ;;
esac

node "$here/mock.js" & mock=$!
"${start[@]}" >"$work/server.log" 2>&1 & server=$!
trap 'kill $mock $server 2>/dev/null' EXIT
for _ in $(seq 100); do curl -fs "localhost:$port/health" >/dev/null && break; sleep 0.2; done
node "$here/${checks:-checks.js}" "http://localhost:$port" || { status=1; echo "--- server log"; tail -n 40 "$work/server.log"; }
if [ -n "${kind:-}" ]; then
  node "$here/metrics-checks.js" "http://localhost:$port" "http://localhost:$metrics_port/metrics" "$kind" || status=1
fi
if [ "$tracing" = 1 ]; then
  node "$here/tracing.js" "$work/app" "$kind" || status=1
fi
exit $status
