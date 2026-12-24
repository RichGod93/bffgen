import { readJobResult, readJobStatusChecked, requestJobChecked } from "./first-job/client.mjs";

function titles(rows, field) {
  if (!Array.isArray(rows) || !rows.length || rows.length > 100) {
    throw new Error("Use 1–100 stories from each source.");
  }
  return rows.map(row => {
    const title = row[field];
    if (typeof title !== "string" || !title.trim() || title.length > 160) {
      throw new Error("Use nonblank headlines of at most 160 characters.");
    }
    return title;
  });
}

// One private editorial desk. Only mount behind its access check.
// Supply saved responses from the two headline routes, never a live feed on retry.
export function mountOverlap(app, edition, { nytimes, guardian }) {
  if (typeof edition !== "string" || !/^[a-z0-9-]{1,40}$/.test(edition)) throw new Error("Invalid edition.");
  const path = "/api/news/overlap/" + edition;
  const id = "overlap-" + edition;
  const input = Buffer.from(JSON.stringify({
    nytimes: titles(nytimes.results, "title"),
    guardian: titles(guardian.response.results, "webTitle"),
  }));

  const route = lookup => async (req, res, next) => {
    res.set("Cache-Control", "private, no-store");
    try {
      const saved = await lookup(id, input);
      if (!saved.ok) {
        if (saved.outcome === "conflict") return res.status(409).json({ status: "conflict" });
        return res.status(503).json({ status: "unknown" });
      }
      if (saved.receipt.status === "pending") {
        if (req.method === "POST") res.status(202).location(path);
        return res.json({ status: "pending" });
      }
      const result = await readJobResult(saved.receipt);
      if (!result.ok) return res.status(503).json({ status: "unknown" });
      res.json({ status: "ready", closest: result.value });
    } catch (error) {
      next(error);
    }
  };

  app.post(path, route(requestJobChecked));
  app.get(path, route(readJobStatusChecked));
}
