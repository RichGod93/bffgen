/**
 * bffgen Programmatic API
 * Use bffgen from JavaScript/TypeScript code
 */

"use strict";

const { execFileSync, spawn } = require("child_process");
const { findBinary, ensureBinary } = require("./binary");

function syncBinary() {
  const binary = findBinary();
  if (!binary) {
    throw new Error("bffgen binary not available yet; call an async function (e.g. exec) once to download it");
  }
  return binary;
}

/**
 * Execute bffgen command synchronously. Arguments are passed to the binary directly, never
 * through a shell, so they need no quoting or escaping.
 * @param {string[]} args - Command arguments
 * @param {Object} options - child_process.execFileSync options
 * @returns {string} - Command output
 */
function execBffgenSync(args, options = {}) {
  return execFileSync(syncBinary(), args, { encoding: "utf8", ...options });
}

/**
 * Execute bffgen command asynchronously
 * @param {string[]} args - Command arguments
 * @param {Object} options - Execution options
 * @returns {Promise<string>} - Command output
 */
async function exec(args, options = {}) {
  const binary = await ensureBinary();
  return new Promise((resolve, reject) => {
    const child = spawn(binary, args, {
      ...options,
      cwd: options.cwd || process.cwd(),
    });

    let stdout = "";
    let stderr = "";

    if (child.stdout) {
      child.stdout.on("data", (data) => {
        stdout += data.toString();
      });
    }

    if (child.stderr) {
      child.stderr.on("data", (data) => {
        stderr += data.toString();
      });
    }

    child.on("error", reject);

    child.on("exit", (code) => {
      if (code !== 0) {
        const error = new Error(`bffgen exited with code ${code}`);
        error.code = code;
        error.stderr = stderr;
        error.stdout = stdout;
        reject(error);
      } else {
        resolve(stdout);
      }
    });
  });
}

/**
 * Initialize a new BFF project
 * @param {Object} options - Project options
 * @param {string} options.name - Project name
 * @param {string} options.lang - Language/runtime (go, nodejs-express, nodejs-fastify)
 * @param {string} options.framework - Framework (chi, echo, fiber, express, fastify)
 * @param {boolean} options.skipTests - Skip test generation
 * @param {boolean} options.skipDocs - Skip documentation generation
 * @param {string} options.pkgManager - Package manager: npm, pnpm or yarn (Node.js); pip or poetry (Python)
 * @param {boolean} options.skipInstall - Do not install dependencies after creating the project
 * @returns {Promise<string>}
 */
async function init(options) {
  const args = ["init", options.name];

  if (options.lang) {
    args.push("--lang", options.lang);
  }

  if (options.framework) {
    args.push("--framework", options.framework);
  }

  if (options.skipTests) {
    args.push("--skip-tests");
  }

  if (options.skipDocs) {
    args.push("--skip-docs");
  }

  if (options.pkgManager) {
    args.push("--pkg-manager", options.pkgManager);
  }

  if (options.skipInstall) {
    args.push("--skip-install");
  }

  return exec(args, { stdio: "inherit" });
}

/**
 * Generate code from configuration
 * @param {Object} options - Generation options
 * @returns {Promise<string>}
 */
async function generate(options = {}) {
  const args = ["generate"];

  if (options.check) {
    args.push("--check");
  }

  if (options.dryRun) {
    args.push("--dry-run");
  }

  return exec(args, { stdio: "inherit" });
}

/**
 * Get bffgen version
 * @returns {string}
 */
function getVersion() {
  try {
    const output = execBffgenSync(["version"]);
    const match = output.match(/bffgen version (v?[\d.]+)/);
    return match ? match[1] : require("../package.json").version;
  } catch (error) {
    return require("../package.json").version;
  }
}

module.exports = {
  exec,
  execSync: execBffgenSync,
  init,
  generate,
  getVersion,
  version: require("../package.json").version,
};
