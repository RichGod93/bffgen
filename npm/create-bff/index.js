#!/usr/bin/env node

/**
 * create-bff: `npm create bff [project-name] [-- bffgen init flags]` runs `bffgen init`.
 *
 *   npm create bff my-bff
 *   pnpm create bff my-bff
 *   yarn create bff my-bff
 *   npm create bff my-bff -- --lang nodejs-fastify --no-tui
 *
 * Without a project name it asks for one. The package manager that ran it (npm, pnpm, Yarn) is
 * passed on in npm_config_user_agent, and bffgen init uses it as the project's default.
 */

"use strict";

const path = require("path");
const readline = require("readline");
const { spawn } = require("child_process");

const DEFAULT_NAME = "my-bff";

function bffgenBin() {
  return require.resolve("bffgen/bin/bffgen.js");
}

function ask(question, fallback) {
  return new Promise((resolve) => {
    const rl = readline.createInterface({ input: process.stdin, output: process.stdout });
    rl.question(`${question} (${fallback}) `, (answer) => {
      rl.close();
      resolve(answer.trim() || fallback);
    });
  });
}

function run(args) {
  const child = spawn(process.execPath, [bffgenBin(), ...args], { stdio: "inherit" });
  for (const signal of ["SIGINT", "SIGTERM", "SIGHUP"]) {
    process.on(signal, () => child.kill(signal));
  }
  child.on("error", (error) => {
    console.error(`create-bff: failed to run bffgen: ${error.message}`);
    process.exit(1);
  });
  child.on("exit", (code, signal) => {
    if (signal) process.kill(process.pid, signal);
    else process.exit(code ?? 0);
  });
}

async function main() {
  const args = process.argv.slice(2);

  if (args.length === 1 && (args[0] === "--version" || args[0] === "-v")) {
    console.log(`create-bff ${require(path.join(__dirname, "package.json")).version}`);
    return run(["--version"]);
  }
  if (args.includes("--help") || args.includes("-h")) {
    console.log("Usage: npm create bff [project-name] [-- bffgen init flags]\n");
    return run(["init", "--help"]);
  }

  // The project name is the first argument that is not a flag. Flags come after it, as in
  // `npm create bff my-bff -- --no-tui`; a name after a flag would be read as its value.
  if (args.length === 0 || args[0].startsWith("-")) {
    if (!process.stdin.isTTY) {
      console.error("create-bff: give a project name, e.g. npm create bff my-bff");
      process.exit(1);
    }
    args.unshift(await ask("Project name:", DEFAULT_NAME));
  }
  run(["init", ...args]);
}

main();
