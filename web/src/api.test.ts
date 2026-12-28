import assert from "node:assert/strict";
import { test } from "node:test";
import { ApiError, api, retryRead, syncEntity } from "./api.ts";

type Sent = { url: string; method: string; answer: () => void };

function fakeBrowser(path: string) {
  const sent: Sent[] = [];
  const loc = { pathname: path };
  Object.assign(globalThis, {
    location: loc,
    fetch: (url: string, init: RequestInit) =>
      new Promise<Response>((resolve, reject) => {
        init.signal?.addEventListener("abort", () => reject(init.signal!.reason));
        sent.push({ url, method: init.method ?? "GET", answer: () => resolve(new Response("{}", { status: 200 })) });
      }),
  });
  const go = (to: string) => {
    loc.pathname = to;
    syncEntity();
  };
  return { sent, go };
}

test("answer details skip the raw provider response", async () => {
  const { sent } = fakeBrowser("/e/a/results");
  const answer = api.answer(42);
  assert.equal(sent[0].url, "/e/a/v1/answers/42?include_raw=false");
  sent[0].answer();
  await answer;
});

const settled = (p: Promise<unknown>) =>
  Promise.race([p.then(() => "resolved", (e: unknown) => e), new Promise((r) => setTimeout(() => r("still running"), 100))]);

test("leaving an entity ends its requests, and the next request goes to the entity entered", async () => {
  const { sent, go } = fakeBrowser("/e/a/settings");
  const inA = api.settings.get();
  const shared = api.me.get();
  assert.equal(sent[0].url, "/e/a/v1/settings");

  go("/e/b/settings");
  const ended = await settled(inA);
  assert.ok(ended instanceof Error && ended.name === "AbortError", `a request in a after leaving it: ${String(ended)}`);

  const inB = api.settings.get();
  assert.equal(sent.at(-1)!.url, "/e/b/v1/settings");
  sent.at(-1)!.answer();
  assert.equal(await settled(inB), "resolved");

  sent[1].answer();
  assert.equal(await settled(shared), "resolved", "a request every entity shares outlives the switch");
});

test("a save that reads, then writes, stops when the entity is left in between", async () => {
  const { sent, go } = fakeBrowser("/e/a/settings");
  const save = (async () => {
    const current = await api.settings.get();
    return api.settings.put(current as never);
  })();
  go("/e/b/settings");
  assert.notEqual(await settled(save), "still running");
  assert.deepEqual(
    sent.map((s) => `${s.method} ${s.url}`),
    ["GET /e/a/v1/settings"],
    "nothing is written to b, or to a",
  );
});

test("Back to an entity left before opens it afresh", async () => {
  const { sent, go } = fakeBrowser("/e/a/settings");
  go("/e/b/settings");
  go("/e/a/settings");
  const again = api.settings.get();
  assert.equal(sent.at(-1)!.url, "/e/a/v1/settings");
  sent.at(-1)!.answer();
  assert.equal(await settled(again), "resolved");
});

test("abandoning a report cancels its request without leaving the entity", async () => {
  const { sent } = fakeBrowser("/e/a/ai/sources");
  const controller = new AbortController();
  const abandoned = api.sources({}, controller.signal);
  const current = api.sources({ model: "new" });
  controller.abort();
  await assert.rejects(abandoned, { name: "AbortError" });
  sent[1].answer();
  assert.equal(await settled(current), "resolved");
});

test("stalled reads end without retrying, and a write keeps its own deadline", async (t) => {
  const { sent } = fakeBrowser("/e/a/settings");
  const timeout = new AbortController();
  const timer = t.mock.method(AbortSignal, "timeout", () => timeout.signal);
  const read = api.me.get();
  const write = api.settings.put({} as never);
  timeout.abort(new DOMException("Timed out", "TimeoutError"));
  const error = await settled(read);
  assert.ok(error instanceof DOMException && error.name === "TimeoutError");
  assert.equal(retryRead(0, error), false);
  assert.equal(timer.mock.callCount(), 1);
  sent[1].answer();
  assert.equal(await settled(write), "resolved");
});

test("a busy service gets one retry and an abandoned read gets none", () => {
  assert.equal(retryRead(0, new ApiError(503, "busy")), true);
  assert.equal(retryRead(1, new ApiError(503, "busy")), false);
  assert.equal(retryRead(0, new ApiError(401, "sign in")), false);
  assert.equal(retryRead(0, new DOMException("Canceled", "AbortError")), false);
});

test("a server failure carries its request ID through to the UI", async () => {
  fakeBrowser("/e/a/");
  globalThis.fetch = async () => Response.json({ error: "Busy", request_id: "1234567890abcdef" }, { status: 503 });
  await assert.rejects(api.settings.get(), { status: 503, message: "Busy", requestID: "1234567890abcdef" });
  globalThis.fetch = async () => new Response("", { status: 502, headers: { "X-Request-ID": "abcdef1234567890" } });
  await assert.rejects(api.settings.get(), { status: 502, requestID: "abcdef1234567890" });
});

test("the bell asks only for a count and notification lists still request cards", async () => {
  const { sent, go } = fakeBrowser("/e/demo/notifications/");
  go("/e/demo/notifications/");
  const requests = [api.alerts.count(), api.alerts.list({ limit: 100 }), api.alerts.list({ unread: true, limit: 100 })];
  assert.deepEqual(sent.map((s) => s.url), [
    "/e/demo/v1/alerts?count_only=true",
    "/e/demo/v1/alerts?limit=100",
    "/e/demo/v1/alerts?unread=true&limit=100",
  ]);
  for (const request of sent) request.answer();
  await Promise.all(requests);
});
