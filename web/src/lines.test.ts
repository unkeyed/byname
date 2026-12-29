import assert from "node:assert/strict";
import { test } from "node:test";
import cases from "../../internal/notify/changes.json" with { type: "json" };
import { axisLabels, changeLine, firstCheckShown, normalRange, rangeLabel } from "./lines.ts";

test("changeLine matches the cases shared with internal/notify", () => {
  assert.ok(cases.length > 0, "changes.json has no cases");
  for (const c of cases) assert.equal(changeLine(c.previous_run_id, c.gained, c.lost, c.moved), c.text, JSON.stringify(c));
});

test("normalRange needs at least 3 earlier checks and uses at most the latest 5", () => {
  assert.equal(normalRange([0.4, null, 0.5]), null);
  assert.deepEqual(normalRange([0.2, null, 0.4, 0.6]), { low: 0.2, high: 0.6, checks: 3 });
  assert.deepEqual(normalRange([0.05, 0.99, 0.3, 0.4, 0.5, 0.45, 0.35]), { low: 0.3, high: 0.5, checks: 5 });
  assert.equal(rangeLabel({ low: 0.031, high: 0.034, checks: 4 }), "3.1 to 3.4%");
  assert.equal(rangeLabel({ low: 0.31, high: 0.56, checks: 5 }), "31 to 56%");
  assert.equal(rangeLabel({ low: 0.501, high: 0.504, checks: 3 }), "50%");
});

test("axisLabels never puts a label right before the last one", () => {
  // With every 4 over 28 days, 24 would sit 3 from the last day, 27, so it goes.
  assert.deepEqual([...axisLabels(28, 3)], [0, 3, 6, 9, 12, 15, 18, 21, 24, 27]);
  assert.deepEqual([...axisLabels(28, 4)], [0, 4, 8, 12, 16, 20, 27]);
  assert.deepEqual([...axisLabels(29, 4)], [0, 4, 8, 12, 16, 20, 24, 28]);
  assert.deepEqual([...axisLabels(1, 1)], [0]);
  assert.deepEqual([...axisLabels(2, 1)], [0, 1]);
  assert.deepEqual([...axisLabels(0, 1)], []);
});

test("firstCheckShown keeps a month of checks and the selected one", () => {
  const runs = Array.from({ length: 365 }, (_, i) => i + 1);
  assert.equal(firstCheckShown(runs), 335);
  assert.equal(firstCheckShown(runs, 365), 335);
  assert.equal(firstCheckShown(runs, 100), 100);
  // Nothing is left out, so there is nothing to ask for.
  assert.equal(firstCheckShown(runs, 1), 0);
  assert.equal(firstCheckShown(runs.slice(0, 31)), 0);
  assert.equal(firstCheckShown(runs.slice(0, 32)), 2);
  assert.equal(firstCheckShown([7]), 0);
  assert.equal(firstCheckShown([]), 0);
});
