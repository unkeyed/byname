import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { api, type BrandStanding, type Competitors as Data } from "../../api";
import { BrandMark } from "../../brandmark";
import { Donut, type Segment } from "../../charts";
import { lineKey, pct, shortDay, useLabels } from "../../lines";
import { keys, useAnsweredRuns, useBrands, useSettings, useSurfaces } from "../../queries";
import { Badge, Card, CardHeader, cx, EmptyState, ErrorNote, Pending, reportBody, ScrollX, useLoading } from "../../ui";
import { useFilter, useView } from "../../view";
import { useOpenEngine } from "./EngineDrawer";
import { AlsoNamed } from "./AlsoNamed";
import { AnalyticsActions } from "./AnalyticsActions";
import { CompetitorChange } from "./CompetitorChange";
import { ViewHeader } from "./Header";

export function Competitors() {
  const view = useView();
  const settings = useSettings();
  const runs = useAnsweredRuns();
  const { filter, by, ready } = useFilter();
  const comp = useQuery({ queryKey: keys.competitors(filter, by), queryFn: ({ signal }) => api.metrics.competitors(filter, by, signal), enabled: ready });
  const brand = settings.data?.brand.name || "you";
  const comparison = Number(view.get("competitor"));
  useLoading(settings.isPending);

  let body;
  if (!ready || comp.isPending || runs.isPending) body = <Pending />;
  else if (runs.isError) body = <ErrorNote error={runs.error} retry={runs.refetch} />;
  else if (comp.isError) body = <ErrorNote error={comp.error} retry={comp.refetch} />;
  else if (!runs.data?.length)
    body = (
      <EmptyState icon="users" title="No checks yet">
        Once a check has run, this shows who gets named instead of {brand}, and where.
      </EmptyState>
    );
  else
    body = (
      <div className={cx("space-y-4", comp.isPlaceholderData && "opacity-60")}>
        {comparison > 0 && <CompetitorChange id={comparison} before={runs.data.find((r) => r.id === Number(view.get("before")))} after={runs.data.find((r) => r.id === Number(view.get("after")))} />}
        <ShareOfMentions data={comp.data} scope={`${filter.since ? `Since ${filter.since}` : "All time"} · ${filter.surface ?? "All apps"} · ${filter.model ?? "All models"}`} updating={comp.isPlaceholderData} />
        <Heatmap data={comp.data} />
        <WhereYouLose run={runs.data[0].id} date={runs.data[0].started_at ?? runs.data[0].queued_at} surface={filter.surface} model={filter.model} />
        <AlsoNamed filter={filter} />
      </div>
    );
  return (
    <>
      <ViewHeader title="Competitors" grouping />
      <div className={reportBody}>
        <div className="report-width">{body}</div>
      </div>
    </>
  );
}

/** Your brand is drawn in ink, as everywhere; competitors keep their hue in brand table order whatever their rank. */
function useBrandColor() {
  const brands = useBrands();
  const competitors = (brands.data ?? []).filter((b) => b.kind === "competitor").sort((a, b) => a.id - b.id);
  const slot = new Map(competitors.map((b, i) => [b.id, i + 1]));
  return (b: BrandStanding) => {
    if (b.kind === "self") return "var(--you)";
    const s = slot.get(b.brand_id);
    return s && s <= 8 ? `var(--series-${s})` : "var(--faint)";
  };
}

function ShareOfMentions({ data, scope, updating }: { data: Data; scope: string; updating: boolean }) {
  const color = useBrandColor();
  const self = data.brands.find((b) => b.kind === "self");
  const named = data.brands.filter((b) => b.mentions > 0);
  const top = named.slice(0, 5);
  if (self && self.mentions > 0 && !top.includes(self)) top.push(self);
  const rest = named.filter((b) => !top.includes(b)).reduce((s, b) => s + b.mentions, 0);
  const segments: Segment[] = [...top.map((b) => ({ key: String(b.brand_id), label: `${b.name}: ${pct(b.share)}`, value: b.mentions, color: color(b) })), ...(rest ? [{ key: "other", label: `Other brands: ${pct(rest / data.mentions)}`, value: rest, color: "var(--line-hover)" }] : [])];
  return (
    <Card>
      <CardHeader compactActions
        title="Share of mentions"
        description={`${data.mentions.toLocaleString()} mentions across ${data.runs} ${data.runs === 1 ? "check" : "checks"}. Includes your brand and competitors. Excludes technologies.`}
      >
        <AnalyticsActions page="competitors" scope={scope} csv={!updating ? {
          headers: ["Brand", "Type", "Rank", "Mentions", "Share", "Checks"],
          rows: data.brands.map((b) => [b.name, b.kind, b.rank || null, b.mentions, b.share, data.runs]),
        } : undefined} />
      </CardHeader>
      <div className="flex flex-col items-center gap-5 px-3 pb-4 sm:flex-row sm:gap-8 sm:px-5">
        <Donut segments={segments} label={`Share of mentions: ${segments.map((s) => s.label).join(", ")}`}>
          <div>
            {self?.rank ? (
              <>
                <div className="text-xs text-muted">Your rank</div>
                <div className="text-2xl font-semibold">#{self.rank}</div>
                <div className="text-xs text-muted">of {data.brands_named}</div>
              </>
            ) : (
              <div className="max-w-24 text-xs text-muted">{data.answered ? "You were not named" : "No scored answers"}</div>
            )}
          </div>
        </Donut>
        <table className="w-full text-sm max-sm:text-xs">
          <thead className="text-xs text-muted">
            <tr>
              <th className="py-1 pr-2 text-left font-medium">Rank</th>
              <th className="py-1 text-left font-medium">Brand</th>
              <th className="py-1 text-right font-medium">Mentions</th>
              <th className="py-1 pl-3 text-right font-medium">Share</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-line">
            {[...data.brands].sort((a, b) => (a.rank || Infinity) - (b.rank || Infinity) || a.name.localeCompare(b.name)).map((b) => (
              <tr key={b.brand_id} className={b.kind === "self" ? "font-semibold" : undefined}>
                <td className="py-1.5 text-muted tabular-nums">{b.rank ? `#${b.rank}` : "–"}</td>
                <td className="py-2 pr-2">
                  <span className="flex flex-wrap items-center gap-1.5 sm:gap-2">
                    <span className="size-2.5 shrink-0 rounded-[3px]" style={{ background: top.includes(b) ? color(b) : "var(--line-hover)" }} aria-hidden="true" />
                    <span className="hidden sm:inline-flex"><BrandMark id={b.brand_id} name={b.name} /></span>
                    <span className="min-w-0 [overflow-wrap:anywhere]">{b.name}</span>
                    {b.kind === "self" && <Badge>You</Badge>}
                  </span>
                </td>
                <td className="py-1.5 text-right tabular-nums">{b.mentions}</td>
                <td className="py-1.5 text-right tabular-nums">{pct(b.share)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

/**
 * You first, then by name, so changing the date range never reorders the
 * rows under the reader; the rank is its own column.
 */
/** A rate's step on the sequential ramp in index.css; 0 stays off the ramp so "never named" reads as empty. */
const heatStep = (rate: number) => Math.min(12, Math.max(0, Math.round(rate * 12)));

function Heatmap({ data }: { data: Data }) {
  const openEngine = useOpenEngine();
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const [hover, setHover] = useState<string | null>(null);
  // You first, then by name, so changing the date range never reorders the rows under the reader. The ranking is in Share of mentions above.
  const rows = data.brands
    .filter((b) => b.mentions > 0 || b.kind === "self")
    .slice(0, 12)
    .sort((a, b) => Number(b.kind === "self") - Number(a.kind === "self") || a.name.localeCompare(b.name));
  if (data.columns.length === 0) return null;
  return (
    <Card>
      <CardHeader title="Named by each AI app" description="The percentage of each app’s answers that named a brand. Tap or focus a cell for the count, or select an app to explore its answers." />
      <div className="px-4 pb-4">
        <ScrollX label="brands by AI app">
          <table className="w-full table-fixed border-separate border-spacing-0.5 text-xs" style={{ minWidth: `calc(7.5rem + ${data.columns.length} * 5.5rem)` }}>
            <colgroup>
              <col className="w-30 md:w-44" />
              {data.columns.map((c) => (
                <col key={lineKey(c)} />
              ))}
            </colgroup>
            <thead>
              <tr>
                <th scope="col" className="sticky left-0 z-[1] bg-surface text-left font-medium text-muted">Brand</th>
                {data.columns.map((c) => (
                  <th key={lineKey(c)} scope="col" className="px-0.5 pb-1 text-left align-bottom font-medium text-muted">
                    <button type="button" onClick={() => openEngine(c)} title={`${c.models.length ? `${c.models.join(", ")}. ` : ""}Open ${labels.line(c.pair, c.models)}`} className="block min-h-11 w-full rounded-control px-1 py-0.5 text-left hover:bg-subtle">
                      <span className="line-clamp-2 text-fg underline decoration-line-hover underline-offset-2">{labels.surfaceTitle(c.pair.surface)}</span>
                      <span className={cx("block truncate empty:hidden", c.fidelity === "approximation" ? "text-warn" : "font-normal")}>
                        {c.pair.model || (c.models.length > 1 ? `${c.models.length} models` : c.fidelity === "approximation" ? "Stand-in" : "")}
                      </span>
                    </button>
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rows.map((b) => (
                <tr key={b.brand_id}>
                  <th data-sticky scope="row" className={cx("sticky left-0 z-[1] bg-surface pr-2 text-left", b.kind === "self" ? "font-semibold" : "font-normal text-muted")} title={b.name}>
                    <span className="flex min-w-0 items-center gap-1.5">
                      <BrandMark id={b.brand_id} name={b.name} size={16} />
                      <span className="truncate">
                        {b.name}
                        {b.kind === "self" && " (you)"}
                      </span>
                    </span>
                  </th>
                  {data.columns.map((c) => {
                    const cell = c.cells.find((x) => x.brand_id === b.brand_id);
                    const rate = cell?.rate ?? 0;
                    const step = heatStep(rate);
                    const k = `${b.brand_id}|${lineKey(c)}`;
                    const tip = `${b.name} on ${labels.line(c.pair, c.models)}: named in ${cell?.named ?? 0} of ${c.answered} answers`;
                    return (
                      <td key={k} className="relative p-0">
                        <div
                          tabIndex={0}
                          aria-label={tip}
                          onPointerEnter={() => setHover(k)}
                          onPointerLeave={() => setHover(null)}
                          onFocus={() => setHover(k)}
                          onBlur={() => setHover(null)}
                          className={cx("grid h-11 place-items-center rounded-inner md:h-9 font-medium tabular-nums outline-none focus-visible:ring-2 focus-visible:ring-ring", hover === k && "ring-2 ring-fg")}
                          style={rate > 0 ? { background: `var(--heat-${step})`, color: `var(--heat-ink-${step})` } : { background: "var(--subtle)" }}
                        >
                          {rate > 0 ? pct(rate) : <span className="text-faint">0</span>}
                        </div>
                        {hover === k && (
                          <div role="status" className="pointer-events-none absolute bottom-full left-1/2 z-10 mb-1 w-max max-w-56 -translate-x-1/2 rounded-surface bg-surface px-2.5 py-1.5 text-xs shadow-floating">
                            <span className="font-semibold">
                              {cell?.named ?? 0} of {c.answered}
                            </span>{" "}
                            <span className="text-muted">
                              answers on {labels.line(c.pair, c.models)} named {b.name}
                            </span>
                          </div>
                        )}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
        <HeatKey />
      </div>
    </Card>
  );
}

function HeatKey() {
  return (
    <div className="mt-2 flex items-center gap-2 text-xs text-faint" aria-hidden="true">
      0%
      <span className="flex h-2 w-32 overflow-hidden rounded-full">
        {Array.from({ length: 13 }, (_, i) => (
          <span key={i} className="flex-1" style={{ background: `var(--heat-${i})` }} />
        ))}
      </span>
      100%
    </div>
  );
}

function WhereYouLose({ run, date, surface, model }: { run: number; date: string; surface?: string; model?: string }) {
  const view = useView();
  const labels = useLabels(useSurfaces().data);
  const scope = { surface, model };
  const gaps = useQuery({ queryKey: keys.gaps(run, scope), queryFn: ({ signal }) => api.gaps(run, scope, signal) });
  if (gaps.isPending) return <Pending />;
  if (gaps.isError) return <ErrorNote error={gaps.error} retry={gaps.refetch} />;
  const losses = gaps.data.gaps.filter((g) => g.named_on_miss.length > 0);
  const scopeLabel = [surface ? labels.surfaceTitle(surface) : "All AI apps", model].filter(Boolean).join(" · ");
  return (
    <Card>
      <CardHeader title="Where you lose · Latest check" description={`Check #${gaps.data.run_id} · ${shortDay(date)} · ${scopeLabel}. Questions where a competitor appeared instead of you.`} />
      {losses.length === 0 ? (
        <p className="px-4 pb-6 text-sm text-muted">{gaps.data.answered ? "No answer in the latest check named a competitor without naming you." : "The latest check has no scored answers for this selection."}</p>
      ) : (
        <ul className="divide-y divide-line border-t border-line">
          {losses.map((g) => (
            <li key={g.question.id}>
              <button type="button" onClick={() => view.set({ q: g.question.id, qa: g.pairs.find((p) => !p.named && p.missed_answer_id)?.missed_answer_id ?? null, qv: null }, { push: true })} className="flex w-full flex-col gap-1.5 px-4 py-3 text-left hover:bg-subtle sm:flex-row sm:items-center sm:gap-4">
                <span className="min-w-0 flex-1">
                  <span className="block font-medium">{g.question.text}</span>
                  <span className="block text-xs text-faint">{g.question.group}</span>
                </span>
                <span className="shrink-0 text-xs text-muted tabular-nums">
                  Not named in {g.engines - g.named} of {g.engines} app/model combinations
                </span>
                <span className="flex shrink-0 flex-wrap gap-1">
                  {g.named_on_miss.map((n) => (
                    <Badge key={n} tone="outline">
                      {n}
                    </Badge>
                  ))}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
