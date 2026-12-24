#!/usr/bin/env bash
# Tests for the Node.js GraphQL runtime (src/utils/graphql.js, request() in src/utils/upstream.js)
# and the metrics runtime (src/utils/metrics.js). Generates an Apollo (nodejs-apollo) project, which
# has the Express runtime too, and runs test/runtime/*.test.js in it.
#
# usage: test/runtime/run.sh <workdir>
# BFFGEN  CLI to use (default: bffgen on PATH)
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "$here/../.." && pwd)"
work="${1:?usage: test/runtime/run.sh <workdir>}"
bffgen="${BFFGEN:-bffgen}"

mkdir -p "$work"
cd "$work"
rm -rf app
"$bffgen" init app --lang nodejs-apollo --skip-install </dev/null >init.log 2>&1 || { cat init.log; exit 1; }
(cd app && npm install --no-audit --no-fund --loglevel=error >/dev/null)

APP_DIR="$work/app" NODE_ENV=test LOG_LEVEL=error node --test "$here/graphql.test.js" "$here/metrics.test.js"
