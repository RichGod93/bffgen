/**
 * Map this machine to the bffgen release asset and per-platform npm package.
 */

"use strict";

// Node's platform/arch -> Go's GOOS-GOARCH, as used in the GitHub release asset names
const GO_PLATFORM = {
  "darwin-x64": "darwin-amd64",
  "darwin-arm64": "darwin-arm64",
  "linux-x64": "linux-amd64",
  "linux-arm64": "linux-arm64",
  "win32-x64": "windows-amd64",
  "win32-arm64": "windows-arm64",
};

const SUPPORTED_PLATFORMS = Object.keys(GO_PLATFORM);

function nodePlatform() {
  return `${process.platform}-${process.arch}`;
}

function checkSupported() {
  if (!GO_PLATFORM[nodePlatform()]) {
    throw new Error(
      `Unsupported platform: ${nodePlatform()}\n` +
        `Supported platforms: ${SUPPORTED_PLATFORMS.join(", ")}\n` +
        "Install from https://github.com/RichGod93/bffgen/releases or with " +
        "go install github.com/RichGod93/bffgen/v3/cmd/bffgen@latest"
    );
  }
}

/** The per-platform npm package that carries the binary, e.g. @bffgen/darwin-arm64. */
function platformPackage() {
  checkSupported();
  return `@bffgen/${nodePlatform()}`;
}

/** The GitHub release asset name, e.g. bffgen-darwin-arm64 or bffgen-windows-amd64.exe. */
function getBinaryName() {
  checkSupported();
  return `bffgen-${GO_PLATFORM[nodePlatform()]}${process.platform === "win32" ? ".exe" : ""}`;
}

function isSupported() {
  return Boolean(GO_PLATFORM[nodePlatform()]);
}

module.exports = { GO_PLATFORM, SUPPORTED_PLATFORMS, platformPackage, getBinaryName, isSupported };
