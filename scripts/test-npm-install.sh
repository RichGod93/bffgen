#!/usr/bin/env bash
# Check that the npm packages install and run with npm, pnpm and Yarn 4, before anything is
# published. Builds the six binaries, packs them with scripts/npm-packages.sh, publishes
# everything to a throwaway local registry (Verdaccio) and installs bffgen from it.
#
#   scripts/test-npm-install.sh          # needs go, node >= 22, pnpm; Yarn comes from corepack
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
version="$(node -p 'require(process.argv[1]).version' "$root/npm/package.json")"
work="$(mktemp -d)"
port="${VERDACCIO_PORT:-4873}"
registry="http://127.0.0.1:$port"
cleanup() { [ -n "${verdaccio_pid:-}" ] && kill "$verdaccio_pid" 2>/dev/null; rm -rf "$work"; }
trap cleanup EXIT

echo "== building binaries for v$version"
mkdir -p "$work/dist"
for platform in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  os="${platform%/*}"; arch="${platform#*/}"; ext=""; [ "$os" = windows ] && ext=".exe"
  (cd "$root" && CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath \
    -ldflags="-s -w -X main.version=v$version" -o "$work/dist/bffgen-$os-$arch$ext" ./cmd/bffgen)
done
(cd "$work/dist" && if command -v sha256sum >/dev/null; then sha256sum bffgen-*; else shasum -a 256 bffgen-*; fi > checksums.txt)
"$root/scripts/npm-packages.sh" "$version" "$work/dist" "$work/pkgs" >/dev/null

echo "== starting a local registry on $registry"
mkdir -p "$work/registry"
cat > "$work/registry/config.yaml" <<EOF
storage: ./storage
uplinks:
  npmjs:
    url: https://registry.npmjs.org/
packages:
  '@bffgen/*': { access: \$all, publish: \$all }
  'bffgen': { access: \$all, publish: \$all }
  'create-bff': { access: \$all, publish: \$all }
  '**': { access: \$all, proxy: npmjs }
listen: 127.0.0.1:$port
log: { type: stdout, format: pretty, level: error }
EOF
# Installed and started directly (not via npx), so $verdaccio_pid is the server itself
(cd "$work/registry" && npm install --no-save --no-package-lock verdaccio@6 >/dev/null 2>&1)
(cd "$work/registry" && exec node_modules/.bin/verdaccio --config ./config.yaml >verdaccio.log 2>&1) &
verdaccio_pid=$!
for _ in $(seq 1 60); do curl -fs "$registry/-/ping" >/dev/null 2>&1 && break; sleep 1; done
curl -fs "$registry/-/ping" >/dev/null || { cat "$work/registry/verdaccio.log"; exit 1; }

printf '//127.0.0.1:%s/:_authToken="local-test"\n' "$port" > "$work/npmrc"
for dir in "$work"/pkgs/*/ "$root/npm/" "$root/npm/create-bff/"; do
  (cd "$dir" && npm publish --userconfig "$work/npmrc" --registry "$registry" >/dev/null 2>&1) ||
    { echo "could not publish $dir to the local registry (is port $port already in use?)"; exit 1; }
done

expect="bffgen version v$version"
fail=0
check() { # label command...
  local label="$1"; shift
  local out; out="$("$@" 2>&1 | grep -m1 'bffgen version' || true)"
  if [ "$out" = "$expect" ]; then echo "ok   $label"; else echo "FAIL $label: ${out:-no version output}"; fail=1; fi
}
run() { # command... ; print its output only if it fails
  local log; log="$("$@" 2>&1)" || { echo "FAIL: $*"; echo "$log" | tail -20; fail=1; }
}
project() { mkdir -p "$work/$1" && cd "$work/$1" && echo '{"name":"t","version":"1.0.0","private":true}' > package.json; }

project npm && run npm install "bffgen@$version" --registry "$registry"
check "npm install" ./node_modules/.bin/bffgen --version

project pnpm && run pnpm add "bffgen@$version" --registry "$registry"
check "pnpm add" ./node_modules/.bin/bffgen --version

project yarn
# npmMinimalAgeGate 0: Yarn >= 4.10 quarantines versions published moments ago, as ours were
printf 'npmRegistryServer: "%s"\nunsafeHttpWhitelist: ["127.0.0.1"]\nnpmMinimalAgeGate: 0\n' "$registry" > .yarnrc.yml
export COREPACK_ENABLE_DOWNLOAD_PROMPT=0
run corepack yarn@4 add "bffgen@$version"
check "yarn 4 add (Plug'n'Play)" corepack yarn@4 bffgen --version

cd "$work"
check "npx" npx --yes --registry "$registry" "bffgen@$version" --version
check "pnpm dlx" pnpm --config.registry="$registry" dlx "bffgen@$version" --version

# npm create bff: runs bffgen init in a fresh directory
check "npm create bff --version" npm create --yes --registry "$registry" "bff@$version" -- --version
mkdir -p "$work/create" && cd "$work/create"
# --no-tui still asks on stdin: take every default
run sh -c 'yes "" | head -n 50 | npm create --yes --registry "$1" "bff@$2" -- created --lang nodejs-express --no-tui --skip-install' _ "$registry" "$version"
if [ -f created/bffgen.config.json ] && [ -f created/package.json ]; then echo "ok   npm create bff (project generated)"
else echo "FAIL npm create bff: no project generated"; fail=1; fi

exit "$fail"
