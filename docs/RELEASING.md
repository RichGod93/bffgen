# Releasing bffgen

Branches are named after the release they will become, and merging that branch is the release.

```
release/v3.6.0  ──PR──▶  master  ──▶  tag v3.6.0 + GitHub release (binaries) + npm bffgen@3.6.0
```

## Branch naming

| Branch | Purpose |
|---|---|
| `master` | Released code only. Every merge into it is a release. |
| `release/vX.Y.Z` | All work for the next release, `X.Y.Z` being the version it will publish. One branch per release. It may be kept after merging (the tag `vX.Y.Z` marks the released commit, and nothing in the release reads old branches) or deleted. |
| `dependabot/*` | Automated dependency PRs. Exempt from the naming check; they ship with the next release. |
| `deps/versions-<date>` | Weekly update of the versions pinned for generated projects (`update-deps.yml`). Exempt from the naming check; they ship with the next release. |

Pick the version with [Semantic Versioning](https://semver.org/): a **patch** (`3.5.1`) for fixes,
including dependency and security updates in generated projects; a **minor** (`3.6.0`) for new
features; a **major** (`4.0.0`) only for breaking changes to `bffgen.config.json` or the CLI.

Contributors: open your pull request against the current `release/v*` branch. If none exists,
open it against `master` and a maintainer will retarget it.

## Cutting a release

```bash
scripts/release.sh 3.6.0          # creates release/v3.6.0 from origin/master and sets the version
# ...commit the work, write the CHANGELOG.md section...
scripts/check-release.sh          # the same check CI runs on the PR
git push -u origin release/v3.6.0
gh pr create --base master --title "Release v3.6.0"
```

`scripts/release.sh` sets the version in every place it lives:

- `npm/package.json` (`version`, and the six `@bffgen/<os>-<arch>` `optionalDependencies`)
- `internal/registry/versions.yaml` (`metadata.version`, `metadata.bffgen_version`, `metadata.last_updated`)
- `CHANGELOG.md` (renames `## [Unreleased]`, or adds a `## [X.Y.Z] - date` section to fill in)

CI (`.github/workflows/ci.yml`) then checks the pull request:

- **release-branch**: the branch is `release/vX.Y.Z`; the version is the same in all three files;
  the CHANGELOG section exists; tag `vX.Y.Z` does not exist yet; `X.Y.Z` is newer than the latest release.
- **test**: Go tests (race detector) on the minimum and newest Go, gofmt, golangci-lint, gosec, govulncheck.
- **generated-projects**: for Express and Fastify (each with npm, pnpm and Yarn) and FastAPI,
  `test/e2e/run.sh` generates a project, lints it, runs its own tests, audits its production
  dependencies (high severity and up; `pip-audit` for FastAPI) and runs the HTTP and fault-tolerance
  checks in `test/e2e/checks.js` against mock backends. `PKG_MANAGER=pnpm test/e2e/run.sh …` runs it locally.
- **npm-package**: `scripts/test-npm-install.sh` builds the npm packages, publishes them to a throwaway
  local registry (Verdaccio) and checks that `npm install`, `pnpm add`, Yarn 4 (Plug'n'Play), `npx` and
  `pnpm dlx` all get a working `bffgen`.

## What merging does

`.github/workflows/release.yml` runs on every push to `master`. It reads the version from
`npm/package.json` and does whatever is still missing for it, so a push without a version bump is a no-op:

1. **github-release**: tests, builds six binaries (linux/darwin/windows × amd64/arm64) with the newest
   stable Go, writes `checksums.txt`, tags `vX.Y.Z` (annotated) at the merge commit, creates a draft
   release with the notes from `scripts/release-notes.sh` (the CHANGELOG section plus install
   instructions), uploads the assets, then publishes the release.
2. **npm-publish** (if trusted publishing is enabled, see below): `scripts/npm-publish.sh X.Y.Z` with
   `--provenance`. It downloads the release binaries, verifies them against `checksums.txt`, builds
   one package per platform (`@bffgen/darwin-arm64`, `@bffgen/linux-x64`, … with `scripts/npm-packages.sh`),
   publishes those, then `bffgen` itself, whose `optionalDependencies` name them at the same exact
   version. Packages already on npm are skipped, so a re-run finishes a partial publish. Otherwise
   **npm-manual** puts the publish command in the run summary.
3. **smoke**: on Linux, macOS and Windows, `npx bffgen@X.Y.Z --version` (plus `pnpm dlx` and
   `yarn dlx`) and
   `go install github.com/RichGod93/bffgen/v3/cmd/bffgen@vX.Y.Z` must report `vX.Y.Z`. After a manual
   npm publish, re-run the workflow (*Actions → Release → Run workflow*) to run it.

If a run fails part-way, fix the cause and re-run it (or run the workflow by hand). Finished steps
are skipped. Tags and releases are never deleted, moved or recreated; a broken release is fixed by
releasing the next patch version.

## One-time setup

- **npm organisation `bffgen`** (once, before the first 3.11+ publish): the platform packages are
  `@bffgen/*`, so the scope must exist. On npmjs.com: *Add organization* → `bffgen` (free plan; public
  packages only).
- **First publish of the platform packages is by hand** (`scripts/npm-publish.sh X.Y.Z`, see below):
  npm only offers trusted publishing for packages that already exist.
- **`create-bff`** (`npm create bff`, package in `npm/create-bff/`): the first publish is by hand, from
  the release tag, after `bffgen` of that version is on npm: `git switch --detach vX.Y.Z && (cd npm/create-bff
  && npm publish --access public)`. Then add it to trusted publishing like the others (below). Until it
  exists on npm, the release workflow skips it.
- **npm trusted publishing** (optional; until it's set up, publish by hand): on npmjs.com, for
  `bffgen`, `create-bff` **and each of the six `@bffgen/*` packages**, open *Settings* → *Trusted publishing* →
  GitHub Actions, repository `RichGod93/bffgen`, workflow `release.yml`. Then set the repository variable
  `NPM_TRUSTED_PUBLISHING` to `true` (*Settings → Secrets and variables → Actions → Variables*).
  The workflow never uses a long-lived npm token. While the variable is unset, the run summary
  shows the manual publish commands.
- **GitHub** (optional): *Settings → General → Automatically delete head branches* deletes merged
  release branches. bffgen keeps them (off); either works.
- **GitHub**: enable *Settings → Actions → General → Workflow permissions → Allow GitHub Actions to
  create and approve pull requests*, so the weekly `update-deps.yml` can open its pull request. Without
  it the workflow pushes the `deps/versions-<date>` branch and links it in the run summary.

## npm README

`npm/README.md` is the npm package page. Its tagline and "What you get" list are copies of the
blocks between `<!-- readme:begin:NAME -->` and `<!-- readme:end:NAME -->` in `README.md`: edit them
in `README.md`, then run `node scripts/sync-readme.js`. CI and `scripts/check-release.sh` run it with
`--check`. Shared blocks must use absolute links, because npm does not resolve repository paths.

## README demo

`docs/demo/demo.gif` is recorded from `docs/demo/demo.tape` with [VHS](https://github.com/charmbracelet/vhs)
(`brew install vhs`), using the bffgen of the checkout. Re-record it on the release branch when the
output of `init` or `generate` changes: `vhs docs/demo/demo.tape` (port 8080 and 4001-4003 free).
`docs/demo/social-preview.png` is the repository's social preview (Settings → General → Social preview).

## Dependency versions of generated projects

`internal/registry/versions.yaml` pins every dependency of generated projects (exact versions for
Node.js, ranges for Python). Every Monday `update-deps.yml` runs `bffgen update-deps --write`, which
raises them to the newest releases at least 7 days old, within each release line: same major (same
minor for 0.x) for Node.js, same upper bound for Python. CI then runs on the branch: the generated-projects
jobs install, lint, test and audit fresh projects with the new versions. Major updates are listed in
the pull request but not applied; upgrade them by hand on a release branch (`bffgen update-deps --write
--major` applies them all) and check the templates. Run the same locally from a checkout:

```bash
go run ./cmd/bffgen update-deps            # report only
go run ./cmd/bffgen update-deps --write    # update versions.yaml
```

## Publishing to npm by hand

Until trusted publishing is enabled (or if the npm job fails), the GitHub release is still complete.
Publish from a checkout of the tag:

```bash
git switch --detach vX.Y.Z
npm login                                 # once; needs publish rights on bffgen and the @bffgen scope
scripts/npm-publish.sh X.Y.Z              # 7 packages: the six @bffgen/* first, then bffgen; 2FA prompts
npm view bffgen dist-tags.latest          # may take a minute or two to update
```

`scripts/npm-publish.sh` needs `gh` (signed in) to download the release assets. Never publish
`npm/` alone: its `optionalDependencies` must already be on npm at the same version.
