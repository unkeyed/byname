import assert from "node:assert/strict";
import { test } from "node:test";
import cases from "../../internal/notify/changes.json" with { type: "json" };
import { changeLine, normalRange, rangeLabel } from "./lines.ts";

test("changeLine matches the cases shared with internal/notify", () => {
  assert.ok(cases.length > 0, "changes.json has no cases");
  for (const c of cases) assert.equal(changeLine(c.previous_run_id, c.gained, c.lost, c.moved), c.text, JSON.stringify(c));
});

test("normalRange needs at least 3 earlier checks and uses at most the latest 5", () => {
  assert.equal(normalRange([0.4, null, 0.5]), null);
  assert.deepEqual(normalRange([0.2, null, 0.4, 0.6]), { low: 0.2, high: 0.6, checks: 3 });
  assert.deepEqual(normalRange([0.05, 0.99, 0.3, 0.4, 0.5, 0.45, 0.35]), { low: 0.3, high: 0.5, checks: 5 });
  assert.equal(rangeLabel({ low: 0.31, high: 0.56, checks: 5 }), "31 to 56%");
  assert.equal(rangeLabel({ low: 0.501, high: 0.504, checks: 3 }), "50%");
});
