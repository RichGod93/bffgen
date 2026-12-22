#!/usr/bin/env node

/**
 * bffgen npm wrapper: runs the native bffgen binary for this platform.
 * See lib/binary.js for where the binary comes from.
 */

"use strict";

const { spawn } = require("child_process");
const { ensureBinary } = require("../lib/binary");

async function main() {
  let binary;
  try {
    binary = await ensureBinary();
  } catch (error) {
    console.error(`bffgen: could not find or download the bffgen binary: ${error.message}`);
    console.error("Reinstall without skipping optional dependencies, or install with Go:");
    console.error("  go install github.com/RichGod93/bffgen/v3/cmd/bffgen@latest");
    process.exit(1);
  }

  const child = spawn(binary, process.argv.slice(2), { stdio: "inherit" });

  for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"]) {
    process.on(signal, () => child.kill(signal));
  }
  child.on("error", (error) => {
    console.error(`bffgen: failed to run ${binary}: ${error.message}`);
    process.exit(1);
  });
  child.on("exit", (code, signal) => {
    if (signal) process.kill(process.pid, signal);
    else process.exit(code ?? 0);
  });
}

main();
