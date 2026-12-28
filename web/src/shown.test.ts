import assert from "node:assert/strict";
import { test } from "node:test";
import { first, shown, step } from "./pages/results/shown.ts";

test("showing more reaches every brand, and says how many each click adds", () => {
  for (const total of [first + 1, first + step, first + step + 1, 600, 3000]) {
    let s = shown(total, first);
    assert.deepEqual([s.count, s.fewer], [first, false]);
    for (let clicks = 1; s.more > 0; clicks++) {
      const next = shown(total, s.count + step);
      assert.equal(next.count, s.count + s.more);
      assert.ok(next.count - s.count <= step);
      assert.equal(next.count, Math.min(total, first + clicks * step));
      s = next;
    }
    assert.deepEqual([s.count, s.fewer], [total, true]);
  }
});

test("a list short enough to start with offers neither button", () => {
  for (const total of [0, 1, first]) assert.deepEqual(shown(total, first), { count: total, more: 0, fewer: false });
});

test("a list that changes length under the reader keeps the count they asked for", () => {
  const limit = first + 2 * step;
  // Tracking or hiding a brand takes one out, and the next one moves up.
  assert.deepEqual(shown(599, limit), { count: limit, more: step, fewer: true });
  // A shorter date range lists what it has, and going back lists as many as before.
  assert.deepEqual(shown(30, limit), { count: 30, more: 0, fewer: true });
  assert.deepEqual(shown(5, limit), { count: 5, more: 0, fewer: false });
  assert.equal(shown(600, limit).count, limit);
});
