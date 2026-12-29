import { useEffect, useLayoutEffect, useRef, type ReactNode } from "react";
import type { PromptRow, QuestionRow, Series } from "../../api";
import { AppMark, appMarks } from "../../config/AppSummary";
import { fidelityInfo, useLabels } from "../../lines";
import { useSurfaces } from "../../queries";
import { Button, cx, Icon, reportBody, ScrollX, scrollArea, useMedia } from "../../ui";
import { useView } from "../../view";
import { AnswerPicker, AnswerView } from "./AnswerView";
import { NamedOf } from "./QuestionsTable";
import { inspectAnswer, rankLabel } from "./rankings";
import { LeftOutBadge } from "./Scoring";

type Props = {
  rows: PromptRow[];
  columns: Series[];
  details: Map<number, QuestionRow>;
  stale: boolean;
  children: ReactNode;
};

/** inspect names one saved answer from this check. Only read it when it
 * belongs to a visible row. Opening full history still uses the shared drawer. */
export function QuestionRanks({ rows, columns, details, stale, children }: Props) {
  const view = useView();
  const labels = useLabels(useSurfaces().data);
  const beside = useMedia("(min-width: 70rem)");
  const list = useRef<HTMLDivElement>(null);
  const panel = useRef<HTMLElement>(null);
  const trigger = useRef<HTMLElement | null>(null);
  const id = Number(view.get("inspect"));
  const selection = stale ? undefined : inspectAnswer(rows, details, id);
  const { row, cell, index = -1, column = -1, previous, next } = selection ?? {};
  const selected = columns[column];
  const covered = !!row && !beside;
  const show = (answer: number) => {
    const active = document.activeElement;
    if (active instanceof HTMLElement && list.current?.contains(active)) trigger.current = active;
    view.set({ inspect: answer }, { push: !row });
  };
  const close = () => view.set({ inspect: null });
  const history = (q: number, qa?: number) => view.set({ q, qa: qa ?? null, qv: null }, { push: true });
  // Several surfaces share a logo, including AI Mode and AI Overviews.
  // Give those columns a visible name even on devices without hover.
  const marks = columns.map((c) => appMarks[c.pair.surface]);
  const appNames = columns.map((c) => labels.surfaceTitle(c.pair.surface).replace(/ app$/, ""));
  const captions = columns.map(({ pair }, i) => {
    if (marks[i] && marks.indexOf(marks[i]) === marks.lastIndexOf(marks[i])) return "";
    return pair.model || appNames[i];
  });
  const label = (i: number) => `${labels.line(columns[i].pair)} · ${fidelityInfo[columns[i].fidelity].label}`;

  useLayoutEffect(() => {
    if (row) {
      list.current?.querySelector('[aria-current="true"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
      const active = document.activeElement;
      if (!panel.current?.contains(active) && (covered || active === trigger.current)) {
        panel.current?.focus({ preventScroll: true });
      }
    } else if (trigger.current) {
      if (document.activeElement === document.body) trigger.current.focus({ preventScroll: true });
      trigger.current = null;
    }
  }, [row?.question.id, covered, id]);

  useLayoutEffect(() => {
    panel.current?.scrollTo(0, 0);
  }, [id]);

  useEffect(() => {
    if (!row) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !e.defaultPrevented && !document.querySelector("dialog[open], :popover-open") && !(e.target instanceof HTMLInputElement)) close();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  });

  return (
    <div className="relative flex min-h-0 flex-1">
      <div ref={list} inert={covered} className={cx(reportBody, "min-w-0", covered && "invisible", stale && "opacity-60")}>
        <div className="report-width">
          {children}
          {columns.length > 0 && (
            <div inert={stale} aria-busy={stale} className="overflow-hidden rounded-surface border border-line">
              <ScrollX label="Question rankings">
                <table className="w-full bg-surface text-sm">
                  <thead className="border-b border-line bg-header text-xs text-muted">
                    <tr>
                      <th scope="col" className="sticky left-0 z-[1] min-w-[6.75rem] bg-header px-2 py-3 text-left font-medium min-[360px]:min-w-36 min-[360px]:px-3 md:min-w-64 md:px-4">Buyer’s question</th>
                      {columns.map((c, i) => (
                        <th key={i} scope="col" title={label(i)} className="w-11 min-w-11 bg-header px-1 py-3 font-medium md:w-[8.5%] md:min-w-16">
                          <span className="flex flex-col items-center gap-1">
                            <AppMark app={{ key: c.pair.surface }} />
                            <span className="sr-only">{label(i)}</span>
                            {captions[i] && <span className="min-w-16 max-w-32 text-2xs [overflow-wrap:anywhere]">{captions[i]}</span>}
                            {c.fidelity !== "app" && <span className="text-2xs font-normal text-warn">{c.fidelity === "approximation" ? "Stand-in" : "Model"}</span>}
                          </span>
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-line">
                    {rows.map(({ question: q }) => {
                      const cells = details.get(q.id)?.cells;
                      const first = cells?.find(Boolean);
                      const active = row?.question.id === q.id;
                      return (
                        <tr key={q.id} aria-current={active || undefined} className="group">
                          <th scope="row" data-sticky className={cx("sticky left-0 z-[1] text-left font-[475]", active ? "bg-accent-soft text-accent shadow-[inset_3px_0_var(--accent)]" : "bg-surface group-hover:bg-header")}>
                            <button type="button" onClick={() => first ? show(first.answer_id) : history(q.id)} className="block min-h-14 w-full px-2 py-3 text-left min-[360px]:px-3 [overflow-wrap:anywhere] hover:text-accent focus-visible:-outline-offset-2 md:min-h-[3.75rem] md:px-4">
                              {q.text} <LeftOutBadge question={q} />
                            </button>
                          </th>
                          {columns.map((_, i) => {
                            const c = cells?.[i];
                            return (
                              <td key={i} className={cx("text-center", active ? "bg-accent-soft" : "group-hover:bg-header")}>
                                {!c ? <span title="Not asked" className="text-faint">·</span> : (
                                  <button type="button" aria-pressed={c === cell} title={`${label(i)} · ${rankLabel(c)}`} aria-label={`${q.text} · ${label(i)} · ${rankLabel(c)}`}
                                    onClick={() => show(c.answer_id)} className="flex min-h-12 w-full flex-col items-center justify-center gap-0.5 rounded-control hover:bg-subtle focus-visible:-outline-offset-2">
                                    <span className={cx("min-w-8 rounded-inner px-1.5 py-0.5 text-xs font-medium tabular-nums",
                                      c.status === "failed" ? "text-danger" : c.mentioned ? active ? "bg-surface text-accent" : "bg-accent-soft text-accent" : "text-faint",
                                      c === cell && "ring-1 ring-accent/40")}>
                                      {rankLabel(c) === "Not named" ? "–" : rankLabel(c)}
                                    </span>
                                    <NamedOf c={c} />
                                  </button>
                                )}
                              </td>
                            );
                          })}
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </ScrollX>
              {!rows.length && <p className="px-4 py-8 text-center text-sm text-muted">No question matches these filters.</p>}
            </div>
          )}
          {columns.length > 0 && <p className="mt-3 text-xs text-faint"># is your position in the answer. A dash means you weren’t named. A dot means the app wasn’t asked.</p>}
        </div>
      </div>
      {row && cell && selected && (
        <aside ref={panel} tabIndex={-1} aria-label="Question details" className={cx(scrollArea, "bg-sidebar px-5 pb-8 outline-none md:px-7", beside ? "w-[clamp(25rem,31vw,35rem)] shrink-0 border-l border-line" : "absolute inset-0")}>
          <div className="mx-auto max-w-xl">
            <div className="sticky top-0 z-[1] -mx-2 flex items-center bg-sidebar pt-2 pb-1 md:pt-6 md:pb-4">
              <span className="ml-2 mr-auto font-mono text-2xs tracking-widest text-faint uppercase">Question &nbsp;/&nbsp; {String(index + 1).padStart(2, "0")}</span>
              <Button icon variant="ghost" aria-label="Previous question" disabled={!previous} onClick={() => previous && show(previous)}><Icon name="left" /></Button>
              <Button icon variant="ghost" aria-label="Next question" disabled={!next} onClick={() => next && show(next)}><Icon name="right" /></Button>
              <Button icon variant="ghost" aria-label="Close question" onClick={close}><Icon name="x" className="size-[18px]" /></Button>
            </div>
            <h2 aria-live="polite" className="text-2xl leading-tight font-semibold tracking-[-0.035em] [overflow-wrap:anywhere]">{row.question.text}</h2>
            <p className="mt-2 text-sm text-muted">Named in <strong className="font-semibold text-fg">{row.named} of {row.answered}</strong> {row.cells.some((c) => c && c.answered > 1) ? "app and model pairs" : "answers"}</p>
            <div role="group" aria-label="Saved answers" className="mt-6 mb-4 flex flex-wrap gap-1 rounded-control border border-line bg-subtle p-1">
              {row.cells.map((c, i) => c && (
                <button key={i} type="button" title={label(i)} aria-label={label(i)} aria-pressed={i === column} onClick={() => show(c.answer_id)}
                  className={cx("flex min-h-11 min-w-11 flex-1 items-center justify-center gap-1.5 rounded-inner px-2 text-xs font-medium md:min-h-8", i === column ? "min-w-fit bg-surface shadow-raised ring-1 ring-line" : "opacity-60 hover:opacity-100")}>
                  <AppMark app={{ key: columns[i].pair.surface }} />
                  {(i === column || captions[i]) && <span className="max-w-36 truncate">{captions[i] || appNames[i]}</span>}
                </button>
              ))}
            </div>
            {(selected.pair.model || selected.fidelity !== "app") && <p className="mb-2 text-xs text-muted [overflow-wrap:anywhere]">{label(column)}</p>}
            {cell.answer_ids.length > 1 && (
              <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-muted">
                <AnswerPicker ids={cell.answer_ids} selected={id} onPick={show} />
                <NamedOf c={cell} />
              </div>
            )}
            <AnswerView id={id} preview />
            <div className="mt-6 flex flex-wrap items-center gap-2 border-t border-line pt-4">
              <Button onClick={() => history(row.question.id, id)} size="sm">History and actions <Icon name="right" /></Button>
              <LeftOutBadge question={row.question} />
            </div>
          </div>
        </aside>
      )}
    </div>
  );
}
