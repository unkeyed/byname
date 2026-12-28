import type { Fidelity, PairRef, Series, Surface } from "./api";

export const fidelityInfo: Record<Fidelity, { label: string; detail: string }> = {
  app: { label: "Real app answer", detail: "Collected directly from the app or search page. Personalized answers may differ." },
  model_match: { label: "Same model, not the full tool", detail: "Byname asks the model with web search, without the coding tool’s own instructions." },
  approximation: { label: "Stand-in (not the real app)", detail: "The closest model Byname can ask. The real app may answer differently, so it is charted apart." },
};

/** A line's identity: its pair, or its surface when the line combines a surface's models. */
export const lineKey = (s: Series) => `${s.pair.id ? `p${s.pair.id}` : s.pair.surface}|${s.endpoint}|${s.fidelity}`;

/** Colour follows the line's surface or pair, in setup order, so a filter never repaints the lines that remain. */
export function palette(surfaces: Surface[] | undefined) {
  const used = (surfaces ?? []).filter((s) => s.pairs.length > 0);
  const surfaceSlot = new Map(used.map((s, i) => [s.key, i]));
  const pairSlot = new Map(used.flatMap((s) => s.pairs).map((p, i) => [p.id, i]));
  return (pair: PairRef) => {
    const slot = pair.id ? pairSlot.get(pair.id) : surfaceSlot.get(pair.surface);
    // Eight hues tell lines apart reliably; past that a line goes grey and leans on its label.
    return slot !== undefined && slot < 8 ? `var(--series-${slot + 1})` : "var(--faint)";
  };
}

export function useLabels(surfaces: Surface[] | undefined) {
  const titles = new Map((surfaces ?? []).map((s) => [s.key, s.title]));
  const surfaceTitle = (key: string) => titles.get(key) ?? key;
  return {
    surfaceTitle,
    /** "Claude Code · claude-sonnet-4-5", "Claude Code · 2 models" for a combined line, or "ChatGPT app". */
    line: (pair: PairRef, models: string[] = []) => {
      const model = pair.model || (models.length === 1 ? models[0] : models.length > 1 ? `${models.length} models` : "");
      return model ? `${surfaceTitle(pair.surface)} · ${model}` : surfaceTitle(pair.surface);
    },
  };
}

const pctFmt = new Intl.NumberFormat(undefined, { style: "percent", maximumFractionDigits: 0 });
const pct1Fmt = new Intl.NumberFormat(undefined, { style: "percent", maximumFractionDigits: 1 });
export const pct = (v: number | null | undefined) => (v == null ? "–" : v > 0 && v < 0.1 ? pct1Fmt.format(v) : pctFmt.format(v));

/** How often chance alone gives a move as large, from its p-value, as notifications say it: "about 62 times in 100". */
export function chance(p: number): string {
  const n = Math.round(p * 100);
  if (p < 0.01) return "less than 1 time in 100";
  if (n === 1) return "about 1 time in 100";
  if (n >= 100) return "almost every time";
  return `about ${n} times in 100`;
}

const dayFmt = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric" });
export const shortDay = (iso: string) => dayFmt.format(new Date(iso));

/** A page's address without its scheme, www. or trailing slash, such as northwind.example/blog/x. */
export const shortUrl = (u: string) => u.replace(/^https?:\/\/(www\.)?/, "").replace(/\/$/, "");

/** Names joined as a sentence does: "a", "a and b", "a, b and c". */
export const andList = (xs: string[]) => (xs.length <= 1 ? xs.join("") : `${xs.slice(0, -1).join(", ")} and ${xs[xs.length - 1]}`);

/**
 * How many AI apps started naming you on a question, stopped or moved your
 * position since the previous check, as the Check completed notification
 * says it. Each count is of questions on one AI app and model, never of
 * answers. internal/notify/changes.json pins it to the Go wording.
 */
export function changeLine(previousRunID: number, gained: number, lost: number, moved: number): string {
  const parts: string[] = [];
  for (const [n, what] of [
    [gained, "started naming you"],
    [lost, "stopped naming you"],
    [moved, "moved your position"],
  ] as const) {
    if (n === 0) continue;
    parts.push(parts.length === 0 ? `${n} ${n === 1 ? "AI app" : "AI apps"} ${what} on a question` : `${n} ${what} on one`);
  }
  if (parts.length === 0) return `No AI app started or stopped naming you on a question since check #${previousRunID}.`;
  return `Since check #${previousRunID}, ${andList(parts)}.`;
}

/** At least this many earlier checks make a normal range, and at most this many count. */
export const normalRangeMin = 3;
const normalRangeMax = 5;

export type NormalBand = { low: number; high: number; checks: number };

/** The spread of a metric over the most recent earlier checks (oldest first), when enough exist to call it normal. */
export function normalRange(earlier: (number | null)[]): NormalBand | null {
  const xs = earlier.filter((v): v is number => v != null).slice(-normalRangeMax);
  if (xs.length < normalRangeMin) return null;
  return { low: Math.min(...xs), high: Math.max(...xs), checks: xs.length };
}

export const rangeLabel = (b: NormalBand) =>
  Math.round(b.low * 100) === Math.round(b.high * 100) ? pct(b.low) : `${Math.round(b.low * 100)} to ${pct(b.high)}`;

/** Which of count x positions get a label: every every-th one and the last, minus any regular one closer than every to the last, whose label would overlap it. */
export function axisLabels(count: number, every: number): Set<number> {
  const last = count - 1;
  const shown = new Set<number>();
  for (let i = 0; i < last; i += every) if (last - i >= every) shown.add(i);
  if (count > 0) shown.add(last);
  return shown;
}

/** A month of daily checks, so the default range always shows in full. */
const latestChecks = 31;

/** The oldest check of runs (oldest first) to show before being asked for the rest: the latest ones, back to the selected one. 0 when that is all of them. */
export function firstCheckShown(runs: number[], selected = Infinity): number {
  const first = Math.min(runs.at(-latestChecks) ?? 0, selected);
  return first <= runs[0] ? 0 : first;
}
