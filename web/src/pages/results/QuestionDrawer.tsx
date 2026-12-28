import { useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Link } from "react-router";
import { api, type Answer, type BrandEntry, type HistoryPoint, type HistorySeries } from "../../api";
import { BrandMark } from "../../brandmark";
import { fidelityInfo, firstCheckShown, lineKey, shortDay, shortUrl, useLabels } from "../../lines";
import { money } from "../../money";
import { keys, useBrands, useSettings, useSurfaces } from "../../queries";
import { Markdown } from "../../markdown";
import { Badge, Button, CopyButton, cx, ErrorNote, Icon, LoadBoundary, Pending, scrollArea, ScrollX, selectClass, useModal, useWide } from "../../ui";
import { useFilter, useView } from "../../view";
import { AgentPromptButton } from "./AgentPrompt";
import { MarkedPages, MarkHandled, useMarkedPages } from "./Handled";
import { PageMark } from "./Missed";
import { NamedOf } from "./QuestionsTable";
import { Segmented } from "./Header";
import { CountAnyway, LeftOutBadge, leftOutWhy } from "./Scoring";

/** The question view: open wherever ?q= names a question, with ?qa= naming the answer shown. */
export function QuestionDrawer() {
  const view = useView();
  const q = Number(view.get("q")) || 0;
  const ref = useModal(q > 0);
  const close = () => view.set({ q: null, qa: null, qv: null, qbefore: null, qafter: null });
  const compare = view.get("qv") === "compare";
  return (
    <dialog
      ref={ref}
      onClose={close}
      onClick={(e) => e.target === ref.current && close()}
      aria-label="Question"
      data-drawer
      className={cx("m-0 ml-auto h-dvh max-h-none w-full border-0 border-l border-line bg-bg p-0 text-fg shadow-floating", compare ? "max-w-5xl" : "max-w-3xl")}
    >
      {q > 0 && (
        <LoadBoundary key={q} className="h-full">
          {compare ? <AnswerComparison onClose={close} /> : <Body question={q} onClose={close} />}
        </LoadBoundary>
      )}
    </dialog>
  );
}

function AnswerComparison({ onClose }: { onClose: () => void }) {
  const view = useView();
  const labels = useLabels(useSurfaces().data);
  const before = Number(view.get("qbefore"));
  const after = Number(view.get("qafter"));
  const first = useQuery({ queryKey: keys.answer(before), queryFn: () => api.answer(before), enabled: before > 0 });
  const last = useQuery({ queryKey: keys.answer(after), queryFn: () => api.answer(after), enabled: after > 0 });
  const answer = last.data ?? first.data;
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-start justify-between gap-3 border-b border-line bg-surface px-5 py-4">
        <div>
          <p className="text-xs font-medium text-muted">{answer ? labels.line(answer.pair) : "Check comparison"}</p>
          <h2 className="mt-1 text-lg font-semibold">{answer?.question.text ?? "Compare answers"}</h2>
        </div>
        <Button variant="ghost" size="sm" onClick={onClose} aria-label="Close" icon><Icon name="x" /></Button>
      </div>
      <div className={cx("grid min-h-0 flex-1 content-start gap-4 p-4 md:grid-cols-2 md:p-5", scrollArea)}>
        {[{ label: "Before", id: before, check: view.get("before"), data: first.data }, { label: "After", id: after, check: view.get("after"), data: last.data }].map(({ label, id, check, data }) => (
          <section key={label} className="min-w-0 rounded-surface border border-line bg-surface p-4">
            <h3 className="mb-3 border-b border-line pb-2 text-sm font-semibold">{label}{data ? ` · Check #${data.run_id}` : check ? ` · Check #${check}` : ""}{data && <span className="ml-2 font-normal text-muted">{shortDay(data.answered_at)}</span>}</h3>
            {id > 0 ? <AnswerView id={id} comparing /> : <p className="text-sm text-muted">No answer for this check.</p>}
          </section>
        ))}
      </div>
    </div>
  );
}

function Mark({ point, onClick, selected }: { point: HistoryPoint | undefined; onClick?: () => void; selected?: boolean }) {
  let body: ReactNode;
  let title: string;
  if (!point)
    return (
      <span className="block px-1.5 text-center text-xs text-faint" title="Not asked in this check">
        ·
      </span>
    );
  if (point.status === "failed") [body, title] = [<span className="text-faint">Failed</span>, "The call failed"];
  else if (point.status === "no_answer") [body, title] = [<span className="text-faint">No answer</span>, "This AI app showed no AI answer"];
  else if (point.mentioned) [body, title] = [<span className="font-semibold text-success">#{point.position ?? "?"}</span>, `Named you at #${point.position}`];
  else if (point.cited) [body, title] = [<span className="text-info">Linked</span>, "Linked to your site without naming you"];
  else [body, title] = [<span className="text-faint">—</span>, "Did not name you"];
  if (point.answered > 1) title += `. ${point.named} of ${point.answered} answers named you`;
  if (!onClick)
    return (
      <span title={title} className="rounded-inner px-1.5 py-0.5 text-xs tabular-nums">
        {body}
      </span>
    );
  return (
    <button type="button" onClick={onClick} title={`${title}. Show this answer.`} className={cx("w-full rounded-inner px-1.5 py-3.5 text-center md:py-0.5 text-xs whitespace-nowrap tabular-nums hover:bg-subtle-strong", selected && "bg-subtle-strong ring-1 ring-line-hover")}>
      {body}
    </button>
  );
}

function Body({ question, onClose }: { question: number; onClose: () => void }) {
  const view = useView();
  const { filter } = useFilter();
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const qa = Number(view.get("qa")) || 0;
  // A linked answer may come from a check or an app outside the current view.
  const since = qa ? undefined : filter.since;
  const history = useQuery({ queryKey: keys.history(question, since), queryFn: () => api.history(question, since) });
  const marked = useMarkedPages(question);
  const wide = useWide();
  const [all, setAll] = useState(false);

  if (history.isPending) return <Pending />;
  if (history.isError)
    return (
      <div className="space-y-3 p-4">
        <ErrorNote error={history.error} />
        <Button onClick={onClose}>Close</Button>
      </div>
    );
  const exact = qa ? history.data.series.find((s) => s.points.some((p) => p.answer_ids.includes(qa))) : undefined;
  const series = history.data.series.filter((s) => s === exact || ((!filter.surface || s.pair.surface === filter.surface) && (!filter.model || s.pair.model === filter.model)));
  const runs = [...new Map(series.flatMap((s) => s.points.map((p) => [p.run_id, p.run_started_at] as const))).entries()].sort((a, b) => a[0] - b[0]);
  const raw = view.get("qv") === "raw";
  const selSeries = qa ? exact : series[0];
  const selPoint = selSeries?.points.find((p) => p.answer_ids.includes(qa)) ?? selSeries?.points[selSeries.points.length - 1];
  const selAnswer = selPoint?.answer_ids.includes(qa) ? qa : selPoint?.answer_id;
  // Both lists of checks start at the same one, and always reach the selected check.
  const from = firstCheckShown(runs.map(([id]) => id), selPoint?.run_id);
  const start = all ? 0 : from;
  const shown = runs.filter(([id]) => id >= start);
  const pointsByRun = new Map(series.map((s) => [s, new Map(s.points.map((p) => [p.run_id, p]))]));
  const showAll = from > 0 && (
    <div className="border-t border-line px-1 py-1">
      <Button size="sm" variant="ghost" onClick={() => setAll(!all)}>
        {all ? "Show fewer checks" : `Show all ${runs.length} checks`}
      </Button>
    </div>
  );
  const pick = (answer: number, patch: { qv?: string | null } = {}) => view.set({ qa: answer, ...patch });

  return (
    <div className="flex h-full flex-col">
      <div className={cx("flex max-h-[40dvh] shrink-0 items-start gap-3 border-b border-line bg-surface px-4 pt-3 md:px-5 md:py-4", scrollArea)}>
        <div className="min-w-0 flex-1">
          <div className="text-xs text-muted">{history.data.question.group || "Question"}</div>
          <h2 className="mt-1 text-lg leading-snug font-semibold tracking-tight [overflow-wrap:anywhere]">{history.data.question.text}</h2>
          <details open={wide || undefined} className="group/actions">
            <summary className="inline-flex min-h-11 cursor-pointer list-none items-center gap-1 text-xs font-medium text-accent md:hidden">
              Question actions <Icon name="down" className="size-3.5 group-open/actions:rotate-180" />
            </summary>
            <div className="mt-2 flex flex-wrap items-center gap-2">
              {selPoint && <AgentPromptButton question={selPoint.question_id} run={selPoint.run_id} filter={filter} />}
              <MarkHandled question={question} marked={marked.length > 0} />
            </div>
          </details>
          {marked.length > 0 && (
            <div className="mt-2">
              <MarkedPages pages={marked} />
            </div>
          )}
          {!history.data.question.counts_in_scores && (
            <div className="mt-2 space-y-1 text-xs text-muted">
              <p className="flex flex-wrap items-center gap-2">
                <LeftOutBadge question={history.data.question} />
                {leftOutWhy}
              </p>
              <CountAnyway question={history.data.question} />
            </div>
          )}
        </div>
        <Button variant="ghost" size="sm" onClick={onClose} aria-label="Close" icon>
          <Icon name="x" />
        </Button>
      </div>
      {selSeries && selPoint && (
        <div className="grid shrink-0 grid-cols-2 items-center gap-2 border-b border-line bg-surface px-4 py-2.5 md:flex md:flex-wrap md:px-5">
          <select
            aria-label="AI app and model"
            className={cx(selectClass, "w-full text-sm md:w-auto md:min-w-36 md:flex-1")}
            value={lineKey(selSeries)}
            onChange={(e) => {
              const s = series.find((x) => lineKey(x) === e.target.value)!;
              pick((s.points.find((p) => p.run_id === selPoint.run_id) ?? s.points[s.points.length - 1]).answer_id);
            }}
          >
            {series.map((s) => (
              <option key={lineKey(s)} value={lineKey(s)}>
                {labels.line(s.pair)}{(wide || s.fidelity === "approximation") && ` (${fidelityInfo[s.fidelity].label})`}
              </option>
            ))}
          </select>
          <select aria-label="Check" className={cx(selectClass, "w-full text-sm md:w-auto")} value={selPoint.answer_id} onChange={(e) => pick(Number(e.target.value))}>
            {[...selSeries.points].reverse().map((p) => <option key={p.answer_id} value={p.answer_id}>{wide && "Check "}#{p.run_id} · {shortDay(p.run_started_at)}</option>)}
          </select>
          {selPoint.answer_ids.length > 1 && (
            <Segmented
              compact
              label="Answer"
              value={String(selAnswer)}
              options={selPoint.answer_ids.map((id, i) => ({ id: String(id), label: `Answer ${i + 1}` }))}
              onChange={(v) => pick(Number(v))}
            />
          )}
          <Segmented compact={selPoint.answer_ids.length > 1} className="col-span-full max-md:[&_label]:flex-1" label="View" value={raw ? "raw" : "analysis"} options={[{ id: "analysis", label: "Summary" }, { id: "raw", label: "Full answer" }]} onChange={(v) => view.set({ qv: v === "raw" ? "raw" : null })} />
        </div>
      )}
      <div key={raw || (qa && !exact) ? `answer-${qa || selAnswer}` : "analysis"} className={cx("min-h-0 flex-1 space-y-6 p-4 md:p-5", scrollArea)}>
        {qa && !exact ? <AnswerView id={qa} /> : !selSeries || !selPoint ? (
          <p className="text-sm text-muted">No answers to this question in this range.</p>
        ) : raw ? (
          <AnswerView id={selAnswer!} />
        ) : (
          <>
            <Analysis series={selSeries} point={selPoint} answerID={selAnswer!} label={labels.line(selSeries.pair)} onRaw={() => view.set({ qv: "raw" })} />

            <section>
              <h3 className="mb-2 text-sm font-semibold">Check history · {labels.line(selSeries.pair)}</h3>
              <div className="rounded-surface border border-line bg-surface">
                <ol className="divide-y divide-line">
                  {selSeries.points.filter((p) => p.run_id >= start).reverse().map((p) => (
                    <li key={p.answer_id}>
                      <button
                        type="button"
                        onClick={() => pick(p.answer_id, { qv: "raw" })}
                        title="Read this check's full answer"
                        className={cx("flex w-full items-start gap-3 px-3 py-3.5 text-left hover:bg-subtle md:py-2", p.answer_id === selPoint.answer_id && "bg-subtle")}
                      >
                        <span className="w-24 shrink-0 text-xs text-muted">
                          #{p.run_id} · {shortDay(p.run_started_at)}
                        </span>
                        <span className="min-w-0 flex-1 text-xs">{p.summary || "No change"}</span>
                        <NamedOf c={p} />
                        <Mark point={p} />
                      </button>
                    </li>
                  ))}
                </ol>
                {showAll}
              </div>
            </section>

            <section>
              <h3 className="mb-2 text-sm font-semibold">Your position per check</h3>
              <div className="overflow-hidden rounded-surface border border-line bg-surface">
                <ScrollX key={start} label="positions per check" startAtEnd>
                  <table className="w-full min-w-max text-sm">
                    <thead className="border-b border-line text-xs text-muted">
                      <tr>
                        <th scope="col" className="sticky left-0 z-[1] bg-surface px-3 py-2 text-left font-medium shadow-[inset_-1px_0_0_var(--line)]">
                          AI app and model
                        </th>
                        {shown.map(([id, at]) => (
                          <th key={id} scope="col" className="w-12 min-w-12 px-1 py-2 text-center font-medium" title={`Check #${id}, ${shortDay(at)}`}>
                            #{id}
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-line">
                      {series.map((s) => (
                        <tr key={lineKey(s)}>
                          <th data-sticky scope="row" className="sticky left-0 z-[1] w-40 max-w-40 bg-surface px-3 py-1.5 text-left text-xs leading-tight font-medium shadow-[inset_-1px_0_0_var(--line)] sm:w-56 sm:max-w-56">
                            <span className="block">{labels.surfaceTitle(s.pair.surface)}</span>
                            {(s.pair.model || s.fidelity === "approximation") && (
                              <span className="block font-normal text-muted [overflow-wrap:anywhere]">
                                {s.pair.model}
                                {s.fidelity === "approximation" && <span className="text-warn">{s.pair.model && " · "}stand-in</span>}
                              </span>
                            )}
                          </th>
                          {shown.map(([id]) => {
                            const p = pointsByRun.get(s)!.get(id);
                            return (
                              <td key={id} className="px-0.5 py-1">
                                <Mark point={p} selected={p?.answer_id === selPoint.answer_id} onClick={p && (() => pick(p.answer_id))} />
                              </td>
                            );
                          })}
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </ScrollX>
                {showAll}
              </div>
              <p className="mt-1.5 text-xs text-faint">
                <span className="font-semibold text-success">#2</span> named you, as the 2nd brand. <span className="text-info">Linked</span> linked to your site without naming you. — did not name you. · not asked. Pick a mark to
                see that answer.
              </p>
            </section>

            <section>
              <h3 className="mb-2 text-sm font-semibold">Each AI app</h3>
              <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                {series.map((s) => (
                  <SeriesSummary key={lineKey(s)} s={s} label={labels.line(s.pair)} />
                ))}
              </ul>
            </section>
          </>
        )}
      </div>
    </div>
  );
}

/** The selected AI app's answer in one check: where you stood, who was named instead, and what it linked to. */
function Analysis({ series: s, point, answerID, label, onRaw }: { series: HistorySeries; point: HistoryPoint; answerID: number; label: string; onRaw: () => void }) {
  const answer = useQuery({ queryKey: keys.answer(answerID), queryFn: () => api.answer(answerID), placeholderData: (prev) => prev });
  const competitors = answer.data?.mentions.filter((m) => m.kind === "competitor") ?? [];
  return (
    <section className="space-y-4">
      <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
        <div className="rounded-surface border border-line bg-surface px-3 py-2">
          <div className="text-xs text-muted">Named you</div>
          <div className="text-lg font-semibold tabular-nums">
            {s.named} <span className="text-sm font-normal text-muted">of {s.answered} checks</span>
          </div>
        </div>
        <div className="rounded-surface border border-line bg-surface px-3 py-2">
          <div className="text-xs text-muted">Position in check #{point.run_id}</div>
          <div className="text-lg font-semibold tabular-nums">{point.position ? `#${point.position}` : point.status === "ok" && point.cited ? "Linked" : "–"}</div>
          {point.answered > 1 && (
            <div className="text-xs text-muted tabular-nums">
              Named you in {point.named} of {point.answered} answers
            </div>
          )}
        </div>
        <div className="col-span-2 rounded-surface border border-line bg-surface px-3 py-2 max-sm:flex max-sm:items-center max-sm:justify-between sm:col-span-1">
          <div className="text-xs text-muted">Best position</div>
          <div className="text-lg font-semibold tabular-nums">{s.best_position ? `#${s.best_position}` : "–"}</div>
        </div>
      </div>
      <p className="flex flex-wrap items-center gap-2 text-xs text-muted">
        <Badge tone={s.fidelity === "approximation" ? "warn" : "outline"}>{fidelityInfo[s.fidelity].label}</Badge>
        {label}, check #{point.run_id}, {shortDay(point.run_started_at)}.
        <button type="button" onClick={onRaw} className="inline-flex h-11 items-center font-medium text-fg hover:underline md:h-auto">
          Read the answer
        </button>
      </p>
      {answer.isPending ? (
        <Pending />
      ) : answer.isError ? (
        <ErrorNote error={answer.error} />
      ) : answer.data.status !== "ok" ? (
        <p className="text-sm text-muted">{answer.data.status === "failed" ? `The call failed: ${answer.data.error || "no reason given"}.` : "This AI app showed no AI answer for this question."}</p>
      ) : (
        <>
          <div>
            <h3 className="mb-2 text-sm font-semibold">{answer.data.mentioned ? "Brands named alongside you" : "Brands mentioned instead"}</h3>
            {competitors.length === 0 ? (
              <p className="text-sm text-muted">No competitor was named.</p>
            ) : (
              <ul className="flex flex-wrap gap-1.5">
                {competitors.map((m) => (
                  <li key={m.brand_id}>
                    <Badge tone="outline">
                      {m.position && <span className="text-faint tabular-nums">#{m.position}</span>}
                      {m.name}
                    </Badge>
                  </li>
                ))}
              </ul>
            )}
          </div>
          {answer.data.others.length > 0 && (
            <div>
              <h3 className="text-sm font-semibold">Other brands it named</h3>
              <p className="mb-2 text-xs text-muted">
                You don't track these, so they count in no score.{" "}
                <Link to="/ai/competitors#also-named" className="inline-flex h-11 items-center font-medium text-fg hover:underline md:h-auto">
                  Track one
                </Link>
              </p>
              <ul className="flex flex-wrap gap-1.5">
                {answer.data.others.map((o) => (
                  <li key={o.brand_id} className="inline-flex h-6 items-center gap-1.5 rounded-control border border-dashed border-line-strong pr-1.5 pl-1 text-xs text-muted">
                    <BrandMark id={o.brand_id} name={o.name} size={14} />
                    {o.name}
                  </li>
                ))}
              </ul>
            </div>
          )}
          <div>
            <h3 className="mb-2 text-sm font-semibold">Pages it linked to</h3>
            {answer.data.citations.length === 0 ? (
              <p className="text-sm text-muted">This answer linked to no pages.</p>
            ) : (
              <ol className="divide-y divide-line rounded-surface border border-line bg-surface text-xs">
                {answer.data.citations.map((c, i) => (
                  <li key={i} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
                    <span className="flex min-w-0 flex-[1_1_16rem] items-center gap-2">
                      <span className="text-faint tabular-nums">{i + 1}</span>
                      <a href={c.url} target="_blank" rel="noreferrer noopener" className={cx("min-w-0 truncate py-3.5 hover:underline md:py-0", c.is_self && "font-semibold")} title={c.url}>
                        {c.url.replace(/^https?:\/\/(www\.)?/, "")}
                      </a>
                      {c.is_self && <Badge tone="info">Yours</Badge>}
                    </span>
                    <span className="flex min-w-0 flex-wrap items-center gap-1 pl-5 sm:ml-auto sm:justify-end sm:pl-0">
                      <PageMark check={c.page} />
                      {c.page?.competitors.map((b) => (
                        <Badge key={b} tone="outline">
                          {b}
                        </Badge>
                      ))}
                    </span>
                  </li>
                ))}
              </ol>
            )}
          </div>
        </>
      )}
    </section>
  );
}

function SeriesSummary({ s, label }: { s: HistorySeries; label: string }) {
  const latest = s.points[s.points.length - 1];
  return (
    <li className="min-w-0 rounded-surface border border-line bg-surface px-3 py-2">
      <div className="flex flex-wrap items-start justify-between gap-x-2 gap-y-1">
        <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">{label}</span>
        <Badge tone={s.fidelity === "approximation" ? "warn" : "outline"}>{fidelityInfo[s.fidelity].label}</Badge>
      </div>
      <p className="mt-1 text-xs text-muted">
        Named you in {s.named} of {s.answered} {s.answered === 1 ? "check" : "checks"}
        {s.best_position ? `, best position #${s.best_position}` : ""}. Linked to your site in {s.cited}.
      </p>
      <p className="text-xs text-faint">Latest: {latest.summary || (latest.mentioned ? `named at #${latest.position}` : "not named")}</p>
    </li>
  );
}

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** How the answer text marks you, a competitor, and a brand you don't track. */
const markClass = {
  self: "bg-you font-semibold text-you-fg",
  competitor: "bg-subtle-strong text-fg",
  other: "bg-transparent text-fg underline decoration-dashed decoration-line-strong underline-offset-2",
};

function AnswerView({ id, comparing }: { id: number; comparing?: boolean }) {
  const answer = useQuery({ queryKey: keys.answer(id), queryFn: () => api.answer(id) });
  const brands = useBrands();
  const settings = useSettings();
  if (answer.isPending) return <Pending />;
  if (answer.isError) return <ErrorNote error={answer.error} />;
  const a: Answer = answer.data;
  const names = new Map<string, "self" | "competitor" | "other">();
  const add = (b: Pick<BrandEntry, "name" | "aliases">, kind: "self" | "competitor" | "other") => [b.name, ...(b.aliases ?? [])].filter(Boolean).forEach((n) => names.set(n, kind));
  for (const o of a.others) add({ name: o.name, aliases: [] }, "other");
  for (const b of brands.data ?? []) if (b.kind === "competitor") add(b, "competitor");
  for (const b of brands.data ?? []) if (b.kind === "self") add(b, "self");
  if (settings.data) add(settings.data.brand, "self");
  const pattern = [...names.keys()].sort((x, y) => y.length - x.length).map(escape).join("|");
  const brandRe = pattern ? new RegExp(`\\b(${pattern})\\b`, "g") : null;
  const mark = (text: string) =>
    brandRe
      ? text.split(brandRe).map((p, i) =>
          i % 2 === 1 ? (
            <mark key={i} className={cx("rounded-inner px-0.5", markClass[names.get(p) ?? "other"])}>
              {p}
            </mark>
          ) : (
            p
          ),
        )
      : text;

  return (
    <div className="min-w-0 rounded-surface border border-line bg-surface shadow-raised">
      {!comparing && <h3 className="sr-only">Full answer</h3>}
      <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-3 text-xs text-muted">
        {a.mentioned ? <Badge tone="success">Named you{a.position != null && ` at #${a.position}`}</Badge> : <Badge>Not named</Badge>}
        {a.cited && <Badge tone="info">Linked to your site</Badge>}
        {a.reported_model && <span className="[overflow-wrap:anywhere]">Model {a.reported_model}</span>}
        <span>{a.cost_usd == null ? <span className="text-warn">No price reported</span> : money(a.cost_usd)}</span>
        <span className="ml-auto flex items-center gap-2">
          <mark className="rounded-inner bg-you px-1 font-semibold text-you-fg">You</mark>
          <mark className="rounded-inner bg-subtle-strong px-1 text-fg">Competitor</mark>
          {a.others.length > 0 && <mark className={cx("rounded-inner px-1", markClass.other)}>Not tracked</mark>}
        </span>
      </div>
      {a.status === "failed" ? (
        <p className="px-3 py-3 text-sm text-danger">The call failed: {a.error || "no reason given"}.</p>
      ) : a.status === "no_answer" ? (
        <p className="px-3 py-3 text-sm text-muted">This AI app showed no AI answer for this question.</p>
      ) : (
        <div className={cx("p-4 text-base leading-relaxed [overflow-wrap:anywhere] md:p-5", comparing && "md:max-h-[55dvh]", comparing && scrollArea)}>
          <Markdown text={a.text} mark={mark} />
        </div>
      )}
      {a.citations.length > 0 && (
        <div className="border-t border-line px-4 py-3">
          <h4 className="mb-1 text-xs font-semibold">Links</h4>
          <ol className="divide-y divide-line text-xs">
            {a.citations.map((c, i) => (
              <li key={i} className="flex items-center gap-2">
                <span className="text-faint tabular-nums">{i + 1}</span>
                <a href={c.url} target="_blank" rel="noreferrer noopener" title={c.url} className={cx("inline-flex min-h-11 min-w-0 items-center gap-1.5 py-1.5 text-accent underline-offset-2 hover:underline md:min-h-8", c.is_self && "font-semibold")}>
                  <span className="line-clamp-2 [overflow-wrap:anywhere]">{shortUrl(c.url)}</span>
                  <Icon name="external" className="size-3" />
                </a>
                {c.is_self && <Badge tone="info">Yours</Badge>}
              </li>
            ))}
          </ol>
        </div>
      )}
      {a.fan_out && a.fan_out.length > 0 && (
        <div className="border-t border-line px-4 py-3 text-xs [overflow-wrap:anywhere]">
          <span className="text-muted">The AI searched Google for </span>
          {a.fan_out.map((f, i) => (
            <span key={i}>
              {i > 0 && ", "}“{f}”
            </span>
          ))}
        </div>
      )}
      {a.status === "ok" && a.text && (
        <div className="flex items-center justify-end rounded-b-surface border-t border-line bg-header px-2 py-1">
          <CopyButton text={a.text} label="Copy answer" />
        </div>
      )}
    </div>
  );
}
