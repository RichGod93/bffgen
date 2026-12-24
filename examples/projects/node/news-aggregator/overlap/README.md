# Compare saved headlines after a restart

Which two headlines have the closest wording? For short lists, compare them inline.
At 100 titles per feed, checking all 10,000 pairs can tie up the Express event loop.
This optional example saves one edition locally and runs the comparison in a separate Node process.

In Bash or Zsh, start in `news-aggregator/` with Node 24.24+ on 24.x or 26.15.1+ on 26.x and npm 11.
Review [the check](check.mjs), [routes](routes.mjs) and [calculation](match.mjs)
first. It uses synthetic headlines and temporary loopback servers. The local
Primitive worker saves the titles and result on your disk. You don't need
API keys or a worker account. Stop if a command fails. Use a fresh directory
for each run.

```sh
umask 077
demo=$(mktemp -d "${TMPDIR:-/tmp}/news-overlap.XXXXXXXX") &&
cp overlap/check.mjs overlap/routes.mjs overlap/match.mjs "$demo/" &&
cd "$demo" &&
npm install --prefix . --workspaces=false --ignore-scripts --no-save --package-lock=false --no-audit --no-fund express@4.22.3 @primitivesystemsdev/first-worker@0.16.0 &&
node node_modules/.bin/primitive-first-worker --init --from ./match.mjs#closestHeadlines
```

Review the generated `first-job/` files. From that same private directory, run the check once.

```sh
node first-job/worker.mjs check-module &&
node check.mjs
```

POST returns 202 and a status URL. The server exits. A fresh GET still sees `pending`.
The check runs `work-next --id overlap-morning` once and starts Express again.
Expect `{ nytimes: 1, guardian: 0, edits: 1 }`. The second NY Times title and the first
Guardian title differ by one character. The check compares wording. Two
headlines about different events can still look alike.

To adapt [the routes](routes.mjs), mount `mountOverlap(app, edition, { nytimes, guardian })`
behind your own access check for one editorial team. Keep a fixed snapshot of the
[NY Times](../src/routes/nytimes.js) and [Guardian](../src/routes/guardian.js) headline responses
in the original order. Supply 1–100 titles per feed, up to 160 UTF-16 code units each.
After a lost reply, GET `/api/news/overlap/<edition>` with the same server snapshot.
A 503 leaves the save uncertain. A 409 means the saved input or calculation differs.
Choose a new edition for new titles. Keep the app and worker on one host with private
persistent storage. In your app, run the worker separately.
