import assert from "node:assert/strict";
import { test } from "node:test";
import { platforms, snippet, tokenPlaceholder, trend } from "./pages/crawlers/model.ts";

const url = "https://byname.example.com/e/northwind/ingest/crawlers";
const pattern = "Google-CloudVertexBot|ChatGPT-User|GPTBot";

test("every platform's snippet carries the ingest URL", () => {
  assert.deepEqual(platforms.map((p) => p.id).sort(), ["cloudflare-logpush", "cloudflare-worker", "drain", "express", "netlify", "nextjs", "vector", "vercel"]);
  for (const p of platforms) {
    const s = snippet(p.id, { url, pattern, token: "byn_crawl_abc" });
    assert.ok(s.code.includes(url), `${p.id} has no ingest URL`);
    assert.ok(s.steps.length > 0, `${p.id} has no steps`);
  }
});

test("the drains that take only a URL get the token in it", () => {
  for (const id of ["drain", "vercel", "netlify", "cloudflare-logpush"] as const) {
    assert.ok(snippet(id, { url, pattern, token: "byn_crawl_abc" }).code.includes(`${url}?token=byn_crawl_abc`), id);
    assert.ok(snippet(id, { url, pattern }).code.includes(`${url}?token=${tokenPlaceholder}`), `${id} without the token`);
  }
});

test("code snippets filter with the server's pattern and read the token from the environment", () => {
  for (const id of ["cloudflare-worker", "vector", "nextjs", "express"] as const) {
    const s = snippet(id, { url, pattern, token: "byn_crawl_abc" });
    assert.ok(s.code.includes(pattern), `${id} lacks the pattern`);
    assert.ok(!s.code.includes("byn_crawl_abc"), `${id} writes the token into code`);
    assert.ok(s.code.includes("BYNAME_CRAWLER_TOKEN"), `${id} does not read the token`);
  }
});

test("the Vector filter matches case-insensitively and gzips", () => {
  const s = snippet("vector", { url, pattern });
  assert.ok(s.code.includes(`r'(?i)${pattern}'`));
  assert.ok(s.code.includes(`compression = "gzip"`));
});

test("trend compares with the period before", () => {
  assert.equal(trend(0, 0), null);
  assert.equal(trend(5, 0), "new");
  assert.equal(trend(15, 10), "+50%");
  assert.equal(trend(5, 10), "-50%");
});
