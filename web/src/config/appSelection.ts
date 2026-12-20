import type { Costs, Fidelity, ModelOption, Pair, Route, RouteOption, Surface, SurfaceInput } from "../api";

/** The editable selection. Only a newly enabled app may start with a suggested model. */
export interface Draft {
  enabled: boolean;
  route: Route;
  base_url: string;
  models: { model: string; force: boolean }[];
  suggest?: boolean;
}

export const fromServer = (s: Surface): Draft => ({
  enabled: s.enabled,
  route: s.route,
  base_url: s.base_url,
  // The API also returns disabled models for historical results.
  models: s.pairs.filter((p) => p.enabled && p.model).map((p) => ({ model: p.model, force: p.force_web_search })),
});

export const optionFor = (s: Surface, route: Route): RouteOption =>
  s.routes.find((r) => r.route === route) ?? { route: s.route, credential: s.credential, provider: "", fidelity: s.fidelity, takes_model: s.takes_model, search: s.search };

export function same(a: Draft, b: Draft) {
  if (a.enabled !== b.enabled) return false;
  if (!a.enabled) return true;
  if (a.route !== b.route || a.base_url.trim() !== b.base_url.trim() || a.models.length !== b.models.length) return false;
  return a.models.every((m) => b.models.some((n) => m.model === n.model && m.force === n.force));
}

export const hasSearchInfo = (route: Route) => route === "treg" || route === "scraper";

export function changeRoute(s: Surface, d: Draft, option: RouteOption): Draft {
  // Treg and the scraping provider use the same pinned endpoint. Other routes
  // have different catalogs. Don't carry an unrelated ID into the new list.
  const keep = hasSearchInfo(d.route) && hasSearchInfo(option.route);
  if (option.route === s.route && (s.pairs.length || !keep)) return { ...fromServer(s), enabled: d.enabled };
  return { enabled: d.enabled, route: option.route, base_url: "", models: keep ? d.models : [], suggest: keep && d.suggest };
}

export function toInput(s: Surface, d: Draft): SurfaceInput {
  // Disabling an app keeps its saved connection and models for next time.
  if (!d.enabled) return { enabled: false };
  const opt = optionFor(s, d.route);
  return {
    enabled: true,
    route: d.route !== s.route ? d.route : undefined,
    base_url: d.route === "gateway" ? d.base_url.trim() : undefined,
    models: opt.takes_model ? d.models.map((m) => ({ model: m.model, force_web_search: opt.search === "forceable" ? m.force : undefined })) : undefined,
  };
}

export function validGateway(value: string) {
  try {
    const raw = value.trim();
    const url = new URL(raw);
    return /^https?:\/\/[^/\s?#][^\s?#]*$/i.test(raw) && !!url.host && !url.username && !url.password;
  } catch {
    return false;
  }
}

export const testable = (s: Surface) => s.enabled ? s.pairs.filter((p) => p.enabled && !p.paused_reason) : [];

/** A developer tool can only match when web search is required on routes
 * that support forcing it. A successful test supplies the actual label. */
export function choiceFidelity(option: RouteOption, force: boolean, saved?: Pair): Fidelity {
  if (saved?.test_status === "ok") return saved.fidelity;
  if (option.fidelity === "model_match" && option.search === "forceable" && !force) return "approximation";
  return option.fidelity;
}

// Versions, never a pinned ID. Prefer an undated general release over a
// snapshot, preview, research model, or an unrelated entry in a provider list.
const sonnet = /^claude-sonnet-\d{1,2}(?:[.-]\d{1,2})?$/;
const gpt = /^gpt-\d{1,2}(?:\.\d{1,2})?o?$/;
const gemini = /^gemini-\d{1,2}(?:\.\d{1,2})?-pro$/;
const flash = /^gemini-\d{1,2}(?:\.\d{1,2})?-flash$/;
const versionOrder = new Intl.Collator("en", { numeric: true, sensitivity: "base" });
const snapshotOrPreview = /preview|experiment|\bexp\b|beta|\d{4}/i;
const families: Record<string, RegExp[]> = {
  claude_code: [sonnet],
  claude_app: [sonnet],
  codex_cli: [/^gpt-\d{1,2}(?:\.\d{1,2})?-codex$/, gpt],
  chatgpt_app: [gpt],
  copilot: [gpt],
  bing_ai_mode: [gpt],
  gemini_cli: [gemini, flash],
  gemini_app: [flash, gemini],
  google_ai_mode: [flash, gemini],
  google_ai_overview: [flash, gemini],
  perplexity_app: [/^sonar$/, /^sonar-pro$/],
};

/** A starting point, never a claim about which model a buyer uses. */
export function suggestedModel(key: string, route: Route, list: ModelOption[]): ModelOption | undefined {
  if (route === "gateway") return;
  const candidates = list.filter((m) => !hasSearchInfo(route) || m.web_search);
  for (const pattern of families[key] ?? []) {
    const matches = candidates.filter((m) => pattern.test(m.name));
    if (matches.length) return matches.sort((a, b) => versionOrder.compare(b.name, a.name))[0];
  }
  // A dedicated model endpoint can have just one searchable choice.
  if (!hasSearchInfo(route) || candidates.length !== 1) return;
  const only = candidates[0];
  const prefix = key === "gemini_cli" ? "gemini-" : key === "codex_cli" ? "gpt-" : key === "claude_app" || key === "claude_code" ? "claude-" : null;
  if (prefix && only.name.startsWith(prefix) && !snapshotOrPreview.test(only.name) && !/research|reasoning|image|audio|embedding/i.test(only.name)) return only;
}

/** Catalogs can arrive in any order. Keep the suggested model first, then
 * regular releases before previews and dated versions, highest version first
 * within a family. Checking a row should never reorder the list. */
export function modelChoices(list: ModelOption[], route: Route, suggested: ModelOption | undefined, query: string) {
  const term = query.trim().toLowerCase();
  const rank = (m: ModelOption) => {
    if (m.name === suggested?.name) return 0;
    if (hasSearchInfo(route) && !m.web_search) return 3;
    return snapshotOrPreview.test(m.name) ? 2 : 1;
  };
  return list.filter((m) => !term || m.name.toLowerCase().includes(term) || modelLabel(m.name).toLowerCase().includes(term))
    .sort((a, b) => rank(a) - rank(b) || versionOrder.compare(b.name, a.name));
}

export function pricePerAnswer(costs: Costs | undefined, s: Surface, d: Draft) {
  // The costs API prices saved endpoints only. A different route or gateway
  // may have a completely different price.
  const row = costs?.per_answer.find((a) => a.surface === s.key);
  if (!row || d.route !== row.route || d.base_url.trim() !== s.base_url || row.endpoint !== s.endpoint) return null;
  return row.cost_per_answer_usd;
}

/** Price the unsaved choices the same way as Estimate in internal/config.
 * Tests only ask once, skip already passing pairs, and do no brand discovery. */
export function selectionEstimate(surfaces: Surface[], draftOf: (s: Surface) => Draft, costs?: Costs) {
  let pairs = 0, pending = 0, paused = 0, unknown = 0, pendingUnknown = 0;
  let perQuestion = 0, testCost = 0;
  let needsTreg = false;
  for (const s of surfaces) {
    const d = draftOf(s);
    if (!d.enabled) continue;
    const connection = optionFor(s, d.route);
    if (connection.unavailable_reason) continue;
    if (d.route === "treg") needsTreg = true;
    const price = pricePerAnswer(costs, s, d);
    const savedRoute = d.route === s.route && d.base_url.trim() === s.base_url;
    const choices = connection.takes_model ? d.models : [{ model: "", force: false }];
    for (const m of choices) {
      const saved = savedRoute ? s.pairs.find((p) => p.model === m.model) : undefined;
      if (saved?.paused_reason) {
        paused++;
        continue;
      }
      pairs++;
      if (price == null) unknown++;
      else perQuestion += price;
      if (saved?.test_status === "ok" && saved.force_web_search === m.force) continue;
      pending++;
      if (price == null) pendingUnknown++;
      else testCost += price;
    }
  }
  const check = costs?.checks.check;
  const multiplier = (check?.questions ?? 0) * (check?.samples ?? 1);
  const calls = pairs * multiplier;
  // Before the token is saved, include what will run once it's connected.
  const find = costs?.other_brands.find;
  const brandCost = find?.on && (costs?.other_brands.has_token || needsTreg) ? calls * find.cost_per_answer_usd : 0;
  const checkCost = perQuestion * multiplier + brandCost;
  const monthCost = checkCost * (costs?.checks.checks_per_month ?? 0);
  return { pairs, pending, paused, unknown, pendingUnknown, needsTreg, calls, checkCost, monthCost, brandCost, testCost, testAllCost: perQuestion };
}

export type SelectionEstimate = ReturnType<typeof selectionEstimate>;

/** Keep exact IDs for unfamiliar names and snapshots. */
export function modelLabel(id: string) {
  const title = (s: string) => s[0].toUpperCase() + s.slice(1);
  const claude = /^claude-(sonnet|haiku|opus)-(\d+)(?:[.-](\d{1,2}))?$/.exec(id);
  if (claude) return "Claude " + title(claude[1]) + " " + [claude[2], claude[3]].filter(Boolean).join(".");
  const google = /^gemini-(\d+(?:\.\d+)?)-(flash|pro)$/.exec(id);
  if (google) return "Gemini " + google[1] + " " + title(google[2]);
  if (/^gpt-\d+(?:\.\d+)?o?(?:-codex|-mini|-nano)?$/.test(id)) return id.replace("gpt-", "GPT-").replace("-codex", " Codex").replace("-mini", " mini").replace("-nano", " nano");
  if (/^sonar(-pro)?$/.test(id)) return id.split("-").map(title).join(" ");
  return id;
}
