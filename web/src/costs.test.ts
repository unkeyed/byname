import assert from "node:assert/strict";
import { test } from "node:test";
import cases from "../../internal/config/monthcap.json" with { type: "json" };
import { defaultMonthCap, missingEstimate } from "./config/costs.ts";

test("a missing estimate is distinct from a known price of zero", () => {
  const check = { questions: 1, pairs: 2, unknown_pairs: 0, known_usd: 0 };
  assert.match(missingEstimate({ ...check, questions: 0 })!, /questions/);
  assert.match(missingEstimate({ ...check, pairs: 0 })!, /AI app/);
  assert.match(missingEstimate({ ...check, unknown_pairs: 2 })!, /unavailable/);
  assert.equal(missingEstimate({ ...check, unknown_pairs: 1 }), null);
  assert.equal(missingEstimate(check), null);
});

test("defaultMonthCap matches the cases shared with internal/config", () => {
  assert.ok(cases.length > 0, "monthcap.json has no cases");
  for (const c of cases) assert.equal(defaultMonthCap(c.month_usd), c.cap_usd, `defaultMonthCap(${c.month_usd})`);
});
