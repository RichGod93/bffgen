#!/usr/bin/env node
// Keeps the shared blocks of npm/README.md (the npm package page) equal to README.md (GitHub).
// A block is the text between <!-- readme:begin:NAME --> and <!-- readme:end:NAME -->.
//
//   node scripts/sync-readme.js          copy the blocks from README.md into npm/README.md
//   node scripts/sync-readme.js --check  exit 1 if they differ (scripts/check-release.sh, CI)
//
// Shared blocks must not use repository-relative links: npm does not resolve them.
'use strict';

const fs = require('fs');
const path = require('path');

const root = path.join(__dirname, '..');
const sourcePath = path.join(root, 'README.md');
const targetPath = path.join(root, 'npm', 'README.md');
const check = process.argv.includes('--check');

const blockRE = /<!-- readme:begin:([a-z-]+) -->\n([\s\S]*?)<!-- readme:end:\1 -->/g;

function blocks(text) {
  const found = new Map();
  for (const m of text.matchAll(blockRE)) {
    if (found.has(m[1])) throw new Error(`block "${m[1]}" appears twice`);
    found.set(m[1], m[2]);
  }
  return found;
}

// A Markdown link or image whose target is neither absolute nor an in-page anchor
const relativeLinkRE = /\]\((?!https?:\/\/|#|mailto:)([^)]+)\)/;

const source = fs.readFileSync(sourcePath, 'utf8');
const target = fs.readFileSync(targetPath, 'utf8');
const want = blocks(source);
const have = blocks(target);
const problems = [];

if (want.size === 0) problems.push('README.md has no <!-- readme:begin:NAME --> blocks');
for (const [name, body] of want) {
  const rel = body.match(relativeLinkRE);
  if (rel) problems.push(`README.md block "${name}" links to "${rel[1]}", which npm cannot resolve; use an absolute URL`);
  if (!have.has(name)) problems.push(`npm/README.md has no "${name}" block`);
}
for (const name of have.keys()) {
  if (!want.has(name)) problems.push(`npm/README.md block "${name}" is not in README.md`);
}

const synced = target.replace(blockRE, (whole, name) =>
  want.has(name) ? `<!-- readme:begin:${name} -->\n${want.get(name)}<!-- readme:end:${name} -->` : whole);

if (problems.length) {
  for (const p of problems) console.error(`::error::${p}`);
  process.exit(1);
}
if (check) {
  if (synced !== target) {
    const stale = [...want.keys()].filter((n) => want.get(n) !== have.get(n));
    console.error(`::error::npm/README.md is out of date (blocks: ${stale.join(', ')}). Run: node scripts/sync-readme.js`);
    process.exit(1);
  }
  console.log(`npm/README.md matches README.md (${want.size} shared blocks)`);
} else if (synced !== target) {
  fs.writeFileSync(targetPath, synced);
  console.log('npm/README.md updated from README.md');
} else {
  console.log('npm/README.md already matches README.md');
}
