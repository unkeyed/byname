import assert from "node:assert/strict";
import { test } from "node:test";
import { api, syncEntity } from "./api.ts";
import { sinceDay } from "./format.ts";
import { splitTopics, topicError } from "./pages/social/topics.ts";

test("seven days includes today in the instance calendar through DST", () => {
  const now = new Date("2026-03-10T01:00:00Z");
  assert.equal(sinceDay(7, "America/New_York", now), "2026-03-03");
  assert.equal(sinceDay(7, "Asia/Tokyo", now), "2026-03-04");
});

test("topics preserve spelling, deduplicate, and support multiline phrases and Unicode", () => {
  const topics = splitTopics("  API   keys, C++, api KEYS\n rate limiting\r\n API  keys,認証, C++ ,, ");
  assert.deepEqual(topics, ["API keys", "C++", "rate limiting", "認証"]);
  assert.equal(topicError(topics), "");
  assert.equal(topicError([]), "");
  assert.equal(topicError(["𐐀".repeat(80)]), "");
  for (const invalid of [["a"], ["---"], ["a".repeat(81)], Array.from({ length: 41 }, (_, i) => `topic ${i}`)]) {
    assert.ok(topicError(invalid), `should reject ${invalid}`);
  }
});

test("social views, draft previews and decisions stay with the active entity", async () => {
  const location = { pathname: "/e/acme/social" };
  const calls: Array<{ path: string; method?: string; body: unknown; signal: AbortSignal }> = [];
  Object.assign(globalThis, {
    location,
    fetch: async (path: string, init: RequestInit) => {
      calls.push({ path, method: init.method, body: init.body && JSON.parse(String(init.body)), signal: init.signal! });
      if (path.endsWith("/matching/preview") || path.endsWith("/matching")) {
        return new Promise<Response>((_, reject) => init.signal!.addEventListener("abort", () => reject(init.signal!.reason), { once: true }));
      }
      return new Response("{}");
    },
  });
  await api.social.mentions({ status: "possible", search: "@a+b & C++", network: "x", sort: "engagement", limit: 25, offset: 25 });
  const url = new URL(calls[0].path, "https://example.org");
  assert.equal(url.pathname, "/e/acme/v1/social/mentions");
  assert.deepEqual(Object.fromEntries(url.searchParams), {
    status: "possible", search: "@a+b & C++", network: "x", sort: "engagement", limit: "25", offset: "25",
  });
  const controller = new AbortController();
  const draft = { mode: "custom" as const, topics: ["C++"] };
  const preview = api.social.previewMatching(draft, controller.signal);
  controller.abort();
  await assert.rejects(preview, { name: "AbortError" });
  assert.ok(!calls[0].signal.aborted);
  const update = api.social.putMatching(draft);
  location.pathname = "/e/other/social";
  syncEntity();
  await assert.rejects(update, { name: "AbortError" });
  const reviews = [{ id: 4, decision: "auto" as const }, { id: 8, decision: "keep" as const }];
  await api.social.review(reviews);
  assert.deepEqual(calls.slice(1).map(({ path, method, body }) => [path, method, body]), [
    ["/e/acme/v1/social/matching/preview", "POST", draft],
    ["/e/acme/v1/social/matching", "PUT", draft],
    ["/e/other/v1/social/mentions/review", "PUT", { reviews }],
  ]);
});
