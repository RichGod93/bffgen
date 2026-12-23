#!/usr/bin/env bash
# Tests for the Node.js GraphQL runtime (src/utils/graphql.js, request() in src/utils/upstream.js).
# Generates a project, adds the GraphQL packages and runs test/runtime/graphql.test.js in it.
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
"$bffgen" init app --lang nodejs-express --skip-install </dev/null >init.log 2>&1 || { cat init.log; exit 1; }

# Until the nodejs-apollo target writes it, take the runtime straight from the template
cp "$repo/internal/templates/node/common/graphql-runtime.js.tmpl" app/src/utils/graphql.js

# Pinned version of a package in internal/registry/versions.yaml (first section that has it)
version() { grep -m1 -E "^  \"?$1\"?: " "$repo/internal/registry/versions.yaml" | sed -E 's/.*: "(.*)"/\1/'; }
apollo="$(version '@apollo/server')"
graphql="$(version graphql)"
(cd app && npm install --no-audit --no-fund --loglevel=error >/dev/null &&
  npm install --no-save --no-audit --no-fund --loglevel=error "@apollo/server@$apollo" "graphql@$graphql" >/dev/null)

APP_DIR="$work/app" NODE_ENV=test LOG_LEVEL=error node --test "$here/graphql.test.js"
