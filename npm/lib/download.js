/**
 * Fallback download of the bffgen binary from the GitHub release of an exact version.
 *
 * Used only when the per-platform package is missing. The binary must match the SHA-256 in the
 * release's checksums.txt; if the checksums cannot be fetched or do not match, nothing is
 * written and the download fails.
 */

"use strict";

const crypto = require("crypto");
const fs = require("fs");
const https = require("https");
const path = require("path");
const { getBinaryName } = require("./platform");

const RELEASES = "https://github.com/RichGod93/bffgen/releases/download";
const MAX_REDIRECTS = 5;

function get(url, redirects = 0) {
  return new Promise((resolve, reject) => {
    if (!url.startsWith("https://")) {
      reject(new Error(`refusing non-HTTPS URL ${url}`));
      return;
    }
    const req = https.get(url, { timeout: 60000, headers: { "User-Agent": "bffgen-npm" } }, (res) => {
      if ([301, 302, 303, 307, 308].includes(res.statusCode) && res.headers.location) {
        res.resume();
        if (redirects >= MAX_REDIRECTS) {
          reject(new Error(`too many redirects for ${url}`));
          return;
        }
        resolve(get(new URL(res.headers.location, url).toString(), redirects + 1));
        return;
      }
      if (res.statusCode !== 200) {
        res.resume();
        reject(new Error(`HTTP ${res.statusCode} for ${url}`));
        return;
      }
      const chunks = [];
      res.on("data", (c) => chunks.push(c));
      res.on("end", () => resolve(Buffer.concat(chunks)));
      res.on("error", reject);
    });
    req.on("timeout", () => req.destroy(new Error(`timed out fetching ${url}`)));
    req.on("error", reject);
  });
}

function expectedChecksum(checksumsText, assetName) {
  for (const line of checksumsText.split("\n")) {
    const [sum, name] = line.trim().split(/\s+/);
    if (name === assetName && /^[0-9a-f]{64}$/.test(sum)) return sum;
  }
  return null;
}

async function download(version, target) {
  const asset = getBinaryName();
  const base = `${RELEASES}/v${version}`;
  const [binary, checksums] = await Promise.all([get(`${base}/${asset}`), get(`${base}/checksums.txt`)]);

  const expected = expectedChecksum(checksums.toString("utf8"), asset);
  if (!expected) throw new Error(`checksums.txt of v${version} has no entry for ${asset}`);
  const actual = crypto.createHash("sha256").update(binary).digest("hex");
  if (actual !== expected) {
    throw new Error(`checksum mismatch for ${asset}: expected ${expected}, got ${actual}`);
  }

  fs.mkdirSync(path.dirname(target), { recursive: true });
  const tmp = `${target}.${process.pid}.tmp`;
  fs.writeFileSync(tmp, binary, { mode: 0o755 });
  fs.renameSync(tmp, target); // atomic, so a concurrent run never sees a half-written binary
}

module.exports = { download, expectedChecksum };
