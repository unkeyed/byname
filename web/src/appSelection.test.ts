import assert from "node:assert/strict";
import { test } from "node:test";
import { changeRoute, choiceFidelity, fromServer, modelChoices, modelLabel, pricePerAnswer, same, selectionEstimate, suggestedModel, testable, toInput, validGateway } from "./config/appSelection.ts";

const listed = (...ids: string[]) => ids.map((name) => ({ name, web_search: true }));
const noSearch = (name: string) => ({ name, web_search: false });

test("a developer model with optional search is a stand-in, and a successful test decides the saved label", () => {
  const tool = { fidelity: "model_match", search: "forceable" };
  assert.equal(choiceFidelity(tool, false), "approximation");
  assert.equal(choiceFidelity(tool, true), "model_match");
  assert.equal(choiceFidelity(tool, true, { test_status: "ok", fidelity: "approximation" }), "approximation");
  assert.equal(choiceFidelity(tool, false, { test_status: "", fidelity: "model_match" }), "approximation");
  assert.equal(choiceFidelity({ ...tool, search: "enable_only" }, false), "model_match");
  assert.equal(choiceFidelity({ ...tool, fidelity: "approximation" }, true), "approximation");
});

test("suggest one undated version from the live searchable models, independent of list order", () => {
  const models = [
    ...listed("claude-opus-5", "claude-sonnet-4-5-20250929", "claude-sonnet-4-9", "claude-sonnet-4-10", "claude-sonnet-5-preview"),
    noSearch("claude-sonnet-5"),
  ];
  assert.equal(suggestedModel("claude_code", "treg", models)?.name, "claude-sonnet-4-10");
  assert.equal(suggestedModel("claude_app", "scraper", models.reverse())?.name, "claude-sonnet-4-10");
  assert.equal(suggestedModel("codex_cli", "treg", listed("gpt-5.4", "gpt-5.3-codex", "gpt-5.5-preview"))?.name, "gpt-5.3-codex");
  assert.equal(suggestedModel("codex_cli", "treg", listed("gpt-4o", "gpt-5", "gpt-5-2025-08-07", "o4-mini"))?.name, "gpt-5");
  assert.equal(suggestedModel("gemini_cli", "treg", listed("gemini-2.5-flash", "gemini-2.5-pro", "gemini-2.5-pro-preview-05-06"))?.name, "gemini-2.5-pro");
  assert.equal(suggestedModel("perplexity_app", "treg", listed("sonar-reasoning-pro", "sonar-pro", "sonar"))?.name, "sonar");
  assert.equal(suggestedModel("gemini_cli", "treg", listed("gemini-4-argon"))?.name, "gemini-4-argon");
});

test("avoid guessing when search is unavailable, only previews or snapshots are listed, or the gateway is arbitrary", () => {
  assert.equal(suggestedModel("claude_code", "treg", [noSearch("claude-sonnet-5")]), undefined);
  assert.equal(suggestedModel("claude_code", "treg", listed("claude-sonnet-4-5-20250929")), undefined);
  assert.equal(suggestedModel("claude_code", "treg", listed("claude-sonnet-20250929")), undefined);
  assert.equal(suggestedModel("claude_code", "treg", listed("unrelated-model")), undefined);
  assert.equal(suggestedModel("gemini_cli", "treg", listed("gemini-4-exp-0229")), undefined);
  assert.equal(suggestedModel("codex_cli", "treg", listed("gpt-image-1")), undefined);
  assert.equal(suggestedModel("codex_cli", "treg", listed("gpt-5-2025-08-07")), undefined);
  assert.equal(suggestedModel("gemini_cli", "treg", listed("gemini-2.5-pro-preview-05-06")), undefined);
  assert.equal(suggestedModel("perplexity_app", "treg", listed("sonar-deep-research")), undefined);
  assert.equal(suggestedModel("claude_code", "treg", []), undefined);
  assert.equal(suggestedModel("claude_code", "gateway", listed("claude-sonnet-5")), undefined);
  assert.equal(suggestedModel("chatgpt_app", "provider", [noSearch("text-embedding-3-small"), noSearch("gpt-image-1")]), undefined);
  // Direct providers do not report search support. Their test confirms it.
  assert.equal(suggestedModel("chatgpt_app", "provider", [noSearch("gpt-5.4"), noSearch("text-embedding-3-small")])?.name, "gpt-5.4");
});

test("label familiar model names without rewriting provider IDs or snapshot dates", () => {
  assert.equal(modelLabel("claude-sonnet-4-6"), "Claude Sonnet 4.6");
  assert.equal(modelLabel("gemini-2.5-flash"), "Gemini 2.5 Flash");
  assert.equal(modelLabel("gpt-5.3-codex"), "GPT-5.3 Codex");
  assert.equal(modelLabel("sonar-pro"), "Sonar Pro");
  for (const raw of ["claude-sonnet-4-5-20250929", "foo/model@20261210", "gpt-6.1-sol"]) assert.equal(modelLabel(raw), raw);
});

test("search friendly names and IDs, keeping recommendations and newer releases ahead of snapshots and models without search", () => {
  const models = [...listed("claude-opus-4-8", "claude-opus-5-20261212", "claude-opus-4-10", "claude-opus-5", "claude-sonnet-5"), noSearch("claude-opus-6")];
  const suggestion = suggestedModel("claude_code", "treg", models);
  const names = (q: string) => modelChoices(models, "treg", suggestion, q).map((m) => m.name);
  assert.deepEqual(names(""), ["claude-sonnet-5", "claude-opus-5", "claude-opus-4-10", "claude-opus-4-8", "claude-opus-5-20261212", "claude-opus-6"]);
  assert.deepEqual(names(" OPUS 4. "), ["claude-opus-4-10", "claude-opus-4-8"]);
  assert.deepEqual(names("5-2026"), ["claude-opus-5-20261212"]);
  assert.equal(models[0].name, "claude-opus-4-8");
});

const app = {
  key: "chatgpt_app", enabled: true, route: "treg", endpoint: "chatgpt", base_url: "", takes_model: false, pairs: [],
  routes: [{ route: "treg", takes_model: false, search: "by_app" }, { route: "provider", takes_model: true, search: "forceable" }, { route: "gateway", takes_model: true, search: "by_model" }],
};
const claude = {
  ...app, key: "claude_code", endpoint: "claude", takes_model: true,
  routes: [{ route: "treg", takes_model: true, search: "forceable" }, { route: "scraper", takes_model: true, search: "forceable" }, ...app.routes.slice(1)],
  pairs: [
    { id: 1, model: "claude-sonnet-5", enabled: true, force_web_search: true, paused_reason: "", test_status: "ok" },
    { id: 2, model: "claude-opus-5", enabled: false, force_web_search: false, paused_reason: "", test_status: "ok" },
    { id: 3, model: "retired", enabled: true, force_web_search: true, paused_reason: "left the list", test_status: "" },
  ],
};
const costs = {
  per_answer: [
    { surface: "chatgpt_app", route: "treg", endpoint: "chatgpt", cost_per_answer_usd: 0.004 },
    { surface: "claude_code", route: "treg", endpoint: "claude", cost_per_answer_usd: 0.055 },
  ],
  checks: { check: { questions: 10, samples: 2 }, checks_per_month: 10 },
  other_brands: { has_token: false, find: { on: true, cost_per_answer_usd: 0.003 } },
};

test("editing ignores disabled model history and keeps paused selections visible but out of tests", () => {
  const d = fromServer(claude);
  assert.deepEqual(d.models, [{ model: "claude-sonnet-5", force: true }, { model: "retired", force: true }]);
  assert.deepEqual(testable(claude).map((p) => p.id), [1]);
  assert.equal(same(d, { ...d, models: d.models.toReversed() }), true);
  const keep = { ...d, models: d.models.slice(0, 1) };
  assert.deepEqual(toInput(claude, keep).models, [{ model: "claude-sonnet-5", force_web_search: true }]);
  assert.deepEqual(toInput(claude, { ...d, enabled: false, route: "gateway" }), { enabled: false });
  assert.equal(toInput(app, fromServer({ ...app, pairs: [{ ...claude.pairs[1] }] })).models, undefined);
});

test("the preview counts repeats, brand discovery, and one test per pending active choice", () => {
  const est = selectionEstimate([app, claude], fromServer, costs);
  assert.deepEqual([est.pairs, est.calls, est.paused, est.pending, est.unknown, est.testCost], [2, 40, 1, 1, 0, 0.004]);
  assert.equal(est.brandCost, 0.12);
  assert.equal(est.testAllCost.toFixed(3), "0.059");
  assert.equal(est.checkCost.toFixed(2), "1.30");
  assert.equal(est.monthCost.toFixed(2), "13.00");
  const draft = { ...fromServer(claude), models: [{ model: "claude-sonnet-5", force: false }, { model: "new", force: true }] };
  const second = selectionEstimate([claude], () => draft, { ...costs, checks: { ...costs.checks, checks_per_month: 0 } });
  assert.deepEqual([second.calls, second.pending, second.testCost, second.monthCost], [40, 2, 0.11, 0]);
  const off = selectionEstimate([app, claude], (s) => ({ ...fromServer(s), enabled: false }), costs);
  assert.deepEqual([off.calls, off.pending, off.testCost, off.brandCost], [0, 0, 0, 0]);
});

test("a connection change clears unrelated model IDs and prices without discarding the saved setup", () => {
  const saved = fromServer(claude);
  const scraper = changeRoute(claude, saved, claude.routes[1]);
  assert.deepEqual(scraper.models, saved.models);
  const provider = changeRoute(claude, saved, claude.routes[2]);
  assert.deepEqual(provider.models, []);
  assert.equal(pricePerAnswer(costs, claude, provider), null);
  const est = selectionEstimate([app, claude], (s) => s === app ? fromServer(s) : { ...provider, models: saved.models.slice(0, 1) }, costs);
  assert.deepEqual([est.unknown, est.pendingUnknown, est.pending, est.calls], [1, 1, 2, 40]);
  assert.equal(est.checkCost.toFixed(2), "0.20");
  const restored = changeRoute(claude, provider, claude.routes[0]);
  assert.deepEqual(restored, saved);
  const gateway = { ...app, route: "gateway", base_url: "https://example.org/v1", endpoint: "gateway:example.org" };
  const priced = { per_answer: [{ ...costs.per_answer[0], route: "gateway", endpoint: gateway.endpoint }] };
  assert.equal(pricePerAnswer(priced, gateway, fromServer(gateway)), 0.004);
  assert.equal(pricePerAnswer(priced, gateway, { ...fromServer(gateway), base_url: "https://new.example.org/" }), null);
  assert.equal(validGateway(" https://example.org/api/v1 "), true);
  for (const base of ["https://", "https:///incomplete", "https://a b", "https://example.org?k=1", "file:///example", "https://example.org/a#fragment", "https://user@example.org/v1"]) assert.equal(validGateway(base), false);
});

test("estimates exclude unavailable connections, and brand discovery needs an enabled setting and token", () => {
  const unavailable = { ...app, routes: [{ ...app.routes[0], unavailable_reason: "Not available in this market" }] };
  const missing = selectionEstimate([unavailable], fromServer, costs);
  assert.deepEqual([missing.needsTreg, missing.calls, missing.checkCost, missing.pending], [false, 0, 0, 0]);
  const off = selectionEstimate([app], fromServer, { ...costs, other_brands: { has_token: true, find: { on: false } } });
  assert.equal(off.brandCost, 0);
  const other = { ...app, route: "scraper", routes: [{ ...app.routes[0], route: "scraper" }] };
  const without = selectionEstimate([other], fromServer, costs);
  assert.deepEqual([without.needsTreg, without.unknown, without.calls, without.brandCost], [false, 1, 20, 0]);
  const withToken = selectionEstimate([other], fromServer, { ...costs, other_brands: { ...costs.other_brands, has_token: true } });
  assert.equal(withToken.brandCost, 0.06);
  assert.equal(selectionEstimate([app], fromServer).pendingUnknown, 1);
});

test("new choices keep the same model between Treg and its scraper, but never auto-pick on a direct provider", () => {
  const fresh = { ...claude, enabled: false, pairs: [] };
  const draft = { ...fromServer(fresh), enabled: true, suggest: true };
  const scraper = changeRoute(fresh, draft, fresh.routes[1]);
  assert.equal(scraper.suggest, true);
  const chosen = { ...scraper, models: [{ model: "claude-sonnet-5", force: false }], suggest: false };
  assert.deepEqual(changeRoute(fresh, chosen, fresh.routes[0]).models, chosen.models);
  const provider = changeRoute(fresh, draft, fresh.routes[2]);
  assert.equal(provider.suggest, false);
  assert.equal(same(draft, provider), false);
});
