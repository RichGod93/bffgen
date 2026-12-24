import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { once } from "node:events";
import express from "express";
import { mountOverlap } from "./routes.mjs";

const path = "/api/news/overlap/morning";
const id = "overlap-morning";
const method = process.argv[2];

if (method) {
  const app = express();
  mountOverlap(app, "morning", {
    nytimes: { results: [{ title: "Harbor lights" }, { title: "New rail link" }] },
    guardian: { response: { results: [
      { webTitle: process.argv[3] || "New rail links" },
      { webTitle: "Festival opens" },
    ] } },
  });
  const server = app.listen(0, "127.0.0.1");
  try {
    await once(server, "listening");
    const url = "http://127.0.0.1:" + server.address().port + path;
    const response = await fetch(url, { method, redirect: "error" });
    const location = response.headers.get("location");
    console.log(JSON.stringify({ code: response.status, location, body: await response.json() }));
  } finally {
    server.close();
  }
} else {
  // A fresh Express process for every request, with the worker stopped between them.
  const run = (...args) => JSON.parse(execFileSync(process.execPath, args, { cwd: import.meta.dirname, timeout: 15000 }));
  const worker = (...args) => run("first-job/worker.mjs", ...args);
  const request = (...args) => run("check.mjs", ...args);
  assert.equal(request("GET").code, 503); // No confirmed receipt yet.
  const saved = request("POST");
  assert.deepEqual(saved, { code: 202, location: path, body: { status: "pending" } });
  assert.deepEqual(request("GET").body, { status: "pending" });
  assert.deepEqual(request("POST"), saved);
  assert.equal(request("POST", "Revised title").code, 409);
  assert.deepEqual(worker("pending").ids, [id]);
  assert.equal(worker("work-next", "--id", id).status, "succeeded");
  const answer = request("GET");
  assert.equal(answer.code, 200);
  assert.deepEqual(answer.body, { status: "ready", closest: { nytimes: 1, guardian: 0, edits: 1 } });
  assert.equal(request("GET", "Revised title").code, 409);
  assert.deepEqual(worker("pending").ids, []);
  console.log(saved, answer);
}
