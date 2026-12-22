#!/usr/bin/env bash
# Build the per-platform npm packages (@bffgen/<os>-<arch>) from release binaries.
#
#   scripts/npm-packages.sh 3.11.0 dist/ npm-dist/
#
# dist/ must hold the release assets (bffgen-<goos>-<goarch>[.exe] and checksums.txt). Each binary
# is checked against checksums.txt, then copied into <out>/<os>-<arch>/bin/ with a package.json
# whose "os" and "cpu" fields make npm, pnpm and Yarn install only the matching package.
set -euo pipefail

die() { echo "error: $*" >&2; exit 1; }

version="${1:-}"; dist="${2:-}"; out="${3:-}"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] && [ -d "$dist" ] && [ -n "$out" ] || die "usage: $0 X.Y.Z DIST_DIR OUT_DIR"
root="$(cd "$(dirname "$0")/.." && pwd)"
[ -f "$dist/checksums.txt" ] || die "$dist/checksums.txt is missing"

sha256() { if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1; }

rm -rf "$out"
# node os-arch : go asset
for pair in darwin-arm64:darwin-arm64 darwin-x64:darwin-amd64 linux-arm64:linux-arm64 \
            linux-x64:linux-amd64 win32-arm64:windows-arm64 win32-x64:windows-amd64; do
  plat="${pair%%:*}"; goplat="${pair#*:}"
  os="${plat%-*}"; cpu="${plat#*-}"
  ext=""; [ "$os" = win32 ] && ext=".exe"
  asset="bffgen-$goplat$ext"
  [ -f "$dist/$asset" ] || die "$dist/$asset is missing"

  want="$(awk -v a="$asset" '$2 == a || $2 == "*"a { print $1 }' "$dist/checksums.txt")"
  [ -n "$want" ] || die "checksums.txt has no entry for $asset"
  [ "$(sha256 "$dist/$asset")" = "$want" ] || die "checksum mismatch for $asset"

  dir="$out/$plat"
  mkdir -p "$dir/bin"
  cp "$dist/$asset" "$dir/bin/bffgen$ext"
  chmod 755 "$dir/bin/bffgen$ext"
  cp "$root/LICENSE" "$dir/LICENSE"
  cat > "$dir/README.md" <<EOF
# @bffgen/$plat

The \`bffgen\` binary for $os ($cpu). Install [\`bffgen\`](https://www.npmjs.com/package/bffgen) instead;
it depends on this package and runs the binary.
EOF
  # preferUnplugged: Yarn PnP keeps packages zipped, and a binary inside a zip cannot be executed
  node -e '
    const [name, version, os, cpu] = process.argv.slice(1);
    const pkg = {
      name, version,
      description: `The bffgen binary for ${os}-${cpu}`,
      repository: { type: "git", url: "git+https://github.com/RichGod93/bffgen.git", directory: "npm" },
      homepage: "https://github.com/RichGod93/bffgen#readme",
      license: "MIT",
      os: [os], cpu: [cpu],
      files: ["bin", "README.md", "LICENSE"],
      preferUnplugged: true,
    };
    process.stdout.write(JSON.stringify(pkg, null, 2) + "\n");
  ' "@bffgen/$plat" "$version" "$os" "$cpu" > "$dir/package.json"
  echo "built $dir"
done
