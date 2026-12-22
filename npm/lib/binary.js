/**
 * Locate the bffgen binary for this machine.
 *
 * The binary ships in a per-platform package (@bffgen/<os>-<arch>) that npm, pnpm and Yarn
 * install as an optional dependency, so no install script is needed. Lookup order:
 *
 *   1. BFFGEN_BINARY, if set (a custom or locally built binary)
 *   2. the per-platform package
 *   3. a binary downloaded on first use into the user cache, from the GitHub release of this
 *      exact version, verified against its checksums.txt (for installs that skipped optional
 *      dependencies, e.g. --no-optional or --omit=optional)
 */

"use strict";

const fs = require("fs");
const os = require("os");
const path = require("path");
const { platformPackage, getBinaryName } = require("./platform");

const VERSION = require("../package.json").version;

function exeName() {
  return process.platform === "win32" ? "bffgen.exe" : "bffgen";
}

function fromEnv() {
  const p = process.env.BFFGEN_BINARY;
  if (!p) return null;
  if (!fs.existsSync(p)) throw new Error(`BFFGEN_BINARY is set to ${p}, which does not exist`);
  return p;
}

function fromPlatformPackage() {
  const pkg = platformPackage();
  try {
    return require.resolve(`${pkg}/bin/${exeName()}`);
  } catch {
    return null;
  }
}

function cacheDir() {
  if (process.env.BFFGEN_CACHE_DIR) return process.env.BFFGEN_CACHE_DIR;
  if (process.platform === "win32") {
    return path.join(process.env.LOCALAPPDATA || path.join(os.homedir(), "AppData", "Local"), "bffgen", "Cache");
  }
  if (process.platform === "darwin") return path.join(os.homedir(), "Library", "Caches", "bffgen");
  return path.join(process.env.XDG_CACHE_HOME || path.join(os.homedir(), ".cache"), "bffgen");
}

function cachedBinaryPath() {
  return path.join(cacheDir(), `v${VERSION}`, getBinaryName());
}

/** Path of the binary if one is available without downloading, else null. */
function findBinary() {
  return fromEnv() || fromPlatformPackage() || (fs.existsSync(cachedBinaryPath()) ? cachedBinaryPath() : null);
}

/** Path of the binary, downloading it into the cache if nothing else is available. */
async function ensureBinary() {
  const found = findBinary();
  if (found) return found;
  const { download } = require("./download");
  const target = cachedBinaryPath();
  process.stderr.write(
    `bffgen: ${platformPackage()} is not installed (optional dependencies were skipped); ` +
      `downloading the v${VERSION} binary once into ${path.dirname(target)}\n`
  );
  await download(VERSION, target);
  return target;
}

module.exports = { findBinary, ensureBinary, cachedBinaryPath, VERSION };
