#!/usr/bin/env bash
# Publish bffgen X.Y.Z to npm: the six @bffgen/<os>-<arch> packages, bffgen itself, then
# create-bff (`npm create bff`), which depends on bffgen.
#
#   scripts/npm-publish.sh 3.11.0               # from a checkout of tag v3.11.0
#   NPM_PUBLISH_FLAGS=--provenance scripts/npm-publish.sh 3.11.0   # in CI
#
# The binaries are downloaded from the GitHub release v3.11.0 (which must be published) and
# checked against its checksums.txt. Packages already on npm are skipped, so a failed run can be
# repeated. bffgen comes after the platform packages (its optional dependencies), create-bff after bffgen.
set -euo pipefail

die() { echo "error: $*" >&2; exit 1; }

version="${1:-}"; version="${version#v}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "usage: $0 X.Y.Z"
root="$(cd "$(dirname "$0")/.." && pwd)"
[ "$(node -p 'require(process.argv[1]).version' "$root/npm/package.json")" = "$version" ] ||
  die "npm/package.json is not at $version; check out tag v$version"

work="$(mktemp -d)"; trap 'rm -rf "$work"' EXIT
gh release download "v$version" --repo RichGod93/bffgen --dir "$work/dist" --pattern 'bffgen-*' --pattern checksums.txt
"$root/scripts/npm-packages.sh" "$version" "$work/dist" "$work/pkgs"

publish() { # dir name
  if npm view "$2@$version" version >/dev/null 2>&1; then
    echo "$2@$version is already on npm"
  else
    # shellcheck disable=SC2086
    (cd "$1" && npm publish --access public ${NPM_PUBLISH_FLAGS:-})
  fi
}

for dir in "$work"/pkgs/*/; do
  publish "$dir" "@bffgen/$(basename "$dir")"
done
publish "$root/npm" bffgen

# npm only offers trusted publishing for packages that exist, so create-bff's first publish is by
# hand (docs/RELEASING.md); until then CI skips it
if [ -n "${CI:-}" ] && ! npm view create-bff name >/dev/null 2>&1; then
  echo "::notice::create-bff is not on npm yet; publish it once by hand (docs/RELEASING.md, One-time setup)"
else
  publish "$root/npm/create-bff" create-bff
fi
