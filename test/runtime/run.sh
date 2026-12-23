#!/usr/bin/env bash
# Tests for the Node.js GraphQL runtime (src/utils/graphql.js, request() in src/utils/upstream.js).
# Generates an Apollo (nodejs-apollo) project and runs test/runtime/graphql.test.js in it.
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
BFFGEN_PREVIEW_APOLLO=1 "$bffgen" init app --lang nodejs-apollo --skip-install </dev/null >init.log 2>&1 || { cat init.log; exit 1; }
(cd app && npm install --no-audit --no-fund --loglevel=error >/dev/null)

APP_DIR="$work/app" NODE_ENV=test LOG_LEVEL=error node --test "$here/graphql.test.js"
