import assert from "node:assert/strict";
import { test } from "node:test";
import { filterChanges } from "./pages/changes/filter.ts";

const merged = { url: "/docs", pr_title: "New guide", pr_number: 42, notes: "", verdict: "improved" } as const;
const manual = { url: "/pricing", pr_title: "", pr_number: 0, notes: "Annual plans", verdict: null, interim: { outcome: "improved" } } as const;
const changes = [merged, manual];

test("find a site change by page, pull request or note", () => {
  for (const query of [" /DOCS ", "new guide", "42", "#42"]) assert.deepEqual(filterChanges(changes, query, ""), [merged]);
  assert.deepEqual(filterChanges(changes, "annual", ""), [manual]);
  assert.deepEqual(filterChanges(changes, "#0", ""), []);
  assert.deepEqual(filterChanges(changes, " ", ""), changes);
});

test("the result filter combines with search and waits for a final verdict", () => {
  assert.deepEqual(filterChanges(changes, "", "pending"), [manual]);
  assert.deepEqual(filterChanges(changes, "", "improved"), [merged]);
  assert.deepEqual(filterChanges(changes, "pricing", "improved"), []);
});
