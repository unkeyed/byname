import { useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { api, type Cell, type Outcome, type QuestionRow, type ResultsFilter, type Run, type Series } from "../../api";
import { fidelityInfo, shortDay, useLabels } from "../../lines";
import { keys, useSurfaces } from "../../queries";
import { Badge, Button, cx, Dialog, DialogBody, ErrorNote, Icon, inputClass, Pending, RowButton, ScrollX, selectClass, useWide } from "../../ui";
import { runTime, useView } from "../../view";
import { CountAnyway, LeftOutBadge } from "./Scoring";

/** Status marks always pair an icon with words, never colour alone. */
export const outcomeMark: Record<Outcome, { icon: "up" | "down" | "updown" | null; label: string; className: string }> = {
  gained: { icon: "up", label: "Gained", className: "text-success" },
  lost: { icon: "down", label: "Lost", className: "text-danger" },
  moved: { icon: "updown", label: "Moved", className: "text-info" },
  unchanged: { icon: null, label: "Unchanged", className: "text-faint" },
  not_comparable: { icon: null, label: "Nothing to compare", className: "text-faint" },
};

/** "2 of 3" beside a mark when a check asked more than once: how many of the answers named you. */
export function NamedOf({ c }: { c: { answered: number; named: number } }) {
  if (c.answered <= 1) return null;
  return (
    <span className="text-xs whitespace-nowrap text-faint tabular-nums" title={`${c.named} of ${c.answered} answers named you`}>
      {c.named} of {c.answered}
    </span>
  );
}

export function CellMark({ cell }: { cell: Cell | null }) {
  if (!cell) return <span className="text-faint" title="Not asked in this AI app">–</span>;
  const o = outcomeMark[cell.outcome];
  let body;
  if (cell.status === "failed") body = <span className="text-xs text-faint" title="The call failed, so it counts neither way">Failed</span>;
  else if (cell.status === "no_answer") body = <span className="text-xs text-faint" title="This AI app showed no AI answer">No answer</span>;
  else if (cell.mentioned)
    body = (
      <span className="inline-flex h-5 items-center gap-1 rounded-control bg-success-soft px-1.5 text-xs font-semibold text-success tabular-nums" title={`Named you${cell.position ? ` at #${cell.position}` : ""}${cell.cited ? " and linked to your site" : ""}`}>
        #{cell.position ?? "?"}
        {cell.cited && <Icon name="link" className="size-3" />}
      </span>
    );
  else if (cell.cited)
    body = (
      <span className="inline-flex h-5 items-center gap-1 rounded-control bg-info-soft px-1.5 text-xs font-medium text-info" title="Linked to your site without naming you">
        <Icon name="link" className="size-3" />
        Linked
      </span>
    );
  else body = <span className="text-xs text-faint" title="Did not name you">Not named</span>;
  return (
    <span className="inline-flex items-center gap-1">
      {body}
      <NamedOf c={cell} />
      {o.icon && (
        <span className={o.className} title={`${o.label} since the previous check`}>
          <Icon name={o.icon} className="size-3" />
          <span className="sr-only">{o.label}</span>
        </span>
      )}
    </span>
  );
}

/** first marks the first check, which has nothing before it to change from. */
export function ChangeMark({ row, first }: { row: Pick<QuestionRow, "gained" | "lost" | "moved">; first?: boolean }) {
  const parts = (["gained", "lost", "moved"] as const).filter((k) => row[k] > 0);
  if (first) return <span className="text-xs text-faint">First check</span>;
  if (parts.length === 0) return <span className="text-xs text-faint">No change</span>;
  return (
    <span className="inline-flex items-center gap-2 text-xs font-medium tabular-nums">
      {parts.map((k) => (
        <span key={k} className={cx("inline-flex items-center gap-0.5", outcomeMark[k].className)} title={`${row[k]} ${outcomeMark[k].label.toLowerCase()}`}>
          <Icon name={outcomeMark[k].icon!} className="size-3" />
          {row[k]}
          <span className="sr-only">{outcomeMark[k].label.toLowerCase()}</span>
        </span>
      ))}
    </span>
  );
}

const results = [
  { id: "", label: "Any result" },
  { id: "named", label: "Named you somewhere" },
  { id: "missed", label: "Missed in some AI app" },
  { id: "never", label: "Never named you" },
  { id: "cited", label: "Linked to your site" },
  { id: "changed", label: "Changed since last check" },
  { id: "gained", label: "Gained" },
  { id: "lost", label: "Lost" },
] as const;

const keep: Record<string, (r: QuestionRow) => boolean> = {
  named: (r) => r.named > 0,
  missed: (r) => r.named < r.answered,
  never: (r) => r.named === 0,
  cited: (r) => r.cited > 0,
  changed: (r) => r.gained + r.lost + r.moved > 0,
  gained: (r) => r.gained > 0,
  lost: (r) => r.lost > 0,
};

/** Lower sorts first: named by position, then cited, then not named, then nothing to read. */
function cellRank(c: Cell | null): number {
  if (!c || c.status === "failed") return 10_000;
  if (c.mentioned) return c.position ?? 999;
  if (c.cited) return 1_000;
  return c.status === "no_answer" ? 3_000 : 2_000;
}

const sorters: Record<string, (a: QuestionRow, b: QuestionRow) => number> = {
  question: (a, b) => a.question.text.localeCompare(b.question.text),
  named: (a, b) => a.named - b.named || a.answered - b.answered,
  best: (a, b) => (a.best_position ?? 999) - (b.best_position ?? 999),
  change: (a, b) => a.gained - a.lost - (b.gained - b.lost) || a.moved - b.moved,
};

type Sorting = { key: string; desc: boolean; set: (k: string) => void };

/** The arrow's slot is always there, so sorting by a column never widens it and moves the others. */
function SortHead({ k, by, children, className }: { k: string; by: Sorting; children: React.ReactNode; className?: string }) {
  const on = by.key === k;
  return (
    <th scope="col" aria-sort={on ? (by.desc ? "descending" : "ascending") : undefined} className={cx("px-2.5 py-2 text-left font-medium", className)}>
      <button type="button" onClick={() => by.set(k)} className="inline-flex items-center gap-1 text-left hover:text-fg">
        {children}
        <Icon name={on && by.desc ? "down" : "up"} className={cx("size-3", !on && "invisible")} />
      </button>
    </th>
  );
}

export function Instead({ names, max = 3 }: { names: string[]; max?: number }) {
  if (names.length === 0) return <span className="text-xs text-faint">–</span>;
  return (
    <span className="flex flex-wrap gap-1.5" title={names.join(", ")}>
      {names.slice(0, max).map((n) => (
        <Badge key={n} tone="outline">
          {n}
        </Badge>
      ))}
      {names.length > max && <span className="text-xs text-muted">+{names.length - max}</span>}
    </span>
  );
}

/** Both question views keep search on screen and tuck the extra controls into a sheet on phones. */
export function QuestionToolbar({ groups, outcomes, sorts, columnSort, compact, children }: {
  groups: string[];
  outcomes: readonly { id: string; label: string }[];
  sorts: { id: string; label: string }[];
  columnSort?: boolean;
  compact?: boolean;
  children?: ReactNode;
}) {
  const view = useView();
  const wide = useWide() && !compact;
  const [open, setOpen] = useState(false);
  const group = view.get("group");
  const result = view.get("result");
  const sort = view.get("sort");
  const order = columnSort && sort ? `${sort}:${view.get("dir")}` : sort;
  const active = [group, result && outcomes.find((o) => o.id === result)?.label, order && sorts.find((o) => o.id === order)?.label].filter(Boolean);
  const reset = () => view.set({ search: null, group: null, result: null, sort: null, dir: null });
  const fields = (
    <>
      <label className="grid min-w-0 gap-1.5">
        <span className={cx("text-xs font-medium text-muted", wide && "sr-only")}>Group</span>
        <select className={cx(selectClass, "w-full", wide && (group ? "md:max-w-52" : "md:w-32"))} value={group} title={group || undefined} onChange={(e) => view.set({ group: e.target.value })}>
          <option value="">All groups</option>
          {group && !groups.includes(group) && <option value={group}>{group}</option>}
          {groups.map((g) => <option key={g} value={g}>{g}</option>)}
        </select>
      </label>
      <label className="grid min-w-0 gap-1.5">
        <span className={cx("text-xs font-medium text-muted", wide && "sr-only")}>Result</span>
        <select className={cx(selectClass, "w-full", wide && !result && "md:w-32")} value={result} onChange={(e) => view.set({ result: e.target.value })}>
          {outcomes.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
        </select>
      </label>
      {(!columnSort || !wide) && (
        <label className="grid min-w-0 gap-1.5">
          <span className={cx("text-xs font-medium text-muted", wide && "sr-only")}>Sort questions</span>
          <select className={cx(selectClass, "w-full")} value={sorts.some((s) => s.id === order) ? order : ""} onChange={(e) => {
            const [key, direction] = e.target.value.split(":");
            view.set({ sort: key, dir: direction || null });
          }}>
            {sorts.map((s) => <option key={s.id} value={s.id}>{s.label}</option>)}
          </select>
        </label>
      )}
    </>
  );
  const clear = <Button size="sm" variant="ghost" disabled={!(view.get("search") || group || result || sort)} onClick={reset}>Clear table filters</Button>;
  return (
    <div className={cx("flex flex-wrap items-center gap-2", compact ? "max-md:w-full md:max-w-[19rem]" : "px-3 py-3 md:px-4")}>
      <label className={cx("relative min-w-0 flex-1", compact ? "md:w-48 md:flex-none" : "md:min-w-48 md:max-w-72")}>
        <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
        <input type="search" aria-label="Search questions" placeholder="Search questions" value={view.get("search")} onChange={(e) => view.set({ search: e.target.value })} className={cx(inputClass, "pl-9 max-[360px]:placeholder:text-sm")} />
      </label>
      {wide ? (
        <>
          {fields}
          {(view.get("search") || group || result || sort) && clear}
        </>
      ) : (
        <>
          <Button onClick={() => setOpen(true)} aria-haspopup="dialog" variant={active.length ? "primary" : "secondary"} aria-label="Filter and sort questions" icon={!compact}><Icon name="filter" />{compact && <span className="max-[360px]:hidden">Filter</span>}</Button>
          {active.length > 0 && (
            <button type="button" onClick={() => setOpen(true)} className="w-full rounded-control bg-accent-soft px-3 py-2 text-left text-xs font-medium break-words text-accent md:max-w-72">
              {active.join(" · ")}
            </button>
          )}
          <Dialog open={open} onClose={() => setOpen(false)} title="Filter and sort questions">
            <DialogBody>
              <div className="grid gap-4">{fields}</div>
              <div className="mt-5 flex items-center justify-between gap-2">
                {clear}
                <Button variant="primary" onClick={() => setOpen(false)}>Done</Button>
              </div>
            </DialogBody>
          </Dialog>
        </>
      )}
      {children}
    </div>
  );
}

export function QuestionsTable({ run, filter }: { run: Run; filter: ResultsFilter }) {
  const view = useView();
  const wide = useWide();
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const table = useQuery({ queryKey: keys.questions(run.id, filter), queryFn: ({ signal }) => api.runs.questions(run.id, filter, signal) });
  if (table.isPending) return <Pending />;
  if (table.isError) return <ErrorNote error={table.error} retry={table.refetch} />;
  const { columns, rows, previous_run_id } = table.data;

  const search = view.get("search").toLowerCase();
  const group = view.get("group");
  const result = view.get("result");
  const sort = view.get("sort");
  const desc = view.get("dir") === "desc";
  const groups = [...new Set(rows.map((r) => r.question.group))];
  let shown = rows.filter((r) => (!search || r.question.text.toLowerCase().includes(search)) && (!group || r.question.group === group) && (!keep[result] || keep[result](r)));
  const sorter = /^c\d+$/.test(sort) ? (a: QuestionRow, b: QuestionRow) => cellRank(a.cells[+sort.slice(1)]) - cellRank(b.cells[+sort.slice(1)]) : sorters[sort];
  if (sorter) {
    shown = [...shown].sort(sorter);
    if (desc) shown.reverse();
  }
  const by: Sorting = { key: sort, desc, set: (k) => view.set(sort === k ? { dir: desc ? null : "desc" } : { sort: k, dir: null }) };

  const open = (r: QuestionRow) => view.set({ q: r.question.id, qa: null }, { push: true });
  const surfaceTitle = labels.surfaceTitle;

  return (
    <div>
      <div className="border-y border-line">
        <QuestionToolbar columnSort groups={groups} outcomes={results} sorts={[
          { id: "", label: "In question order" },
          { id: "best:", label: "Best position first" },
          { id: "named:desc", label: "Named you most first" },
          { id: "named:", label: "Named you least first" },
          { id: "change:", label: "Biggest losses first" },
          { id: "change:desc", label: "Biggest gains first" },
          { id: "question:", label: "By question, A to Z" },
        ]}>
          <p className="text-xs text-faint max-md:w-full md:ml-auto">
            Check #{run.id}, {shortDay(runTime(run))}
            {previous_run_id ? `, changes since #${previous_run_id}` : ", the first check"}
          </p>
        </QuestionToolbar>
      </div>
      {wide ? (
        <ScrollX label="questions table">
          <table className="w-full min-w-max text-sm">
            <thead className="border-b border-line text-xs text-muted">
              <tr>
                <SortHead by={by} k="question" className="sticky left-0 z-[1] w-64 align-bottom min-w-64 bg-surface shadow-[inset_-1px_0_0_var(--line)]">
                  Question
                </SortHead>
                {columns.map((c, i) => (
                  <SortHead key={i} by={by} k={`c${i}`} className="max-w-32 align-bottom">
                    <ColumnLabel column={c} surfaceTitle={surfaceTitle} />
                  </SortHead>
                ))}
                <SortHead by={by} k="named" className="align-bottom">Named you</SortHead>
                <SortHead by={by} k="best" className="align-bottom">Best position</SortHead>
                <SortHead by={by} k="change" className="align-bottom">Since last check</SortHead>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {shown.map((r) => (
                <tr key={r.question.id} className="group relative hover:bg-subtle">
                  <td data-sticky className="sticky left-0 z-[1] w-64 min-w-64 bg-surface px-3 py-2 shadow-[inset_-1px_0_0_var(--line)] group-hover:bg-[color-mix(in_oklab,var(--surface),var(--fg)_5%)]">
                    <div className="font-medium group-hover:underline">{r.question.text}</div>
                    <div className="flex flex-wrap items-center gap-x-2 text-xs text-faint">
                      {r.question.group}
                      <LeftOutBadge question={r.question} />
                    </div>
                  </td>
                  {r.cells.map((c, i) => (
                    <td key={i} className="px-2.5 py-2 whitespace-nowrap">
                      <CellMark cell={c} />
                    </td>
                  ))}
                  <td className="px-3 py-2 whitespace-nowrap tabular-nums">
                    <RowButton label={r.question.text} onClick={() => open(r)} />
                    {r.named} <span className="text-faint">of {r.answered}</span>
                    <CountAnyway question={r.question} />
                  </td>
                  <td className="px-3 py-2 tabular-nums">{r.best_position ? `#${r.best_position}` : <span className="text-faint">–</span>}</td>
                  <td className="px-3 py-2 whitespace-nowrap">
                    <ChangeMark row={r} first={!previous_run_id} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      ) : (
        <ul className="divide-y divide-line">
          {shown.map((r) => (
            // Rows off screen skip layout, holding about the height their AI apps will need. It clips the focus ring, so that goes inside.
            <li key={r.question.id} style={{ contentVisibility: "auto", containIntrinsicSize: `auto ${110 + 22 * columns.length}px` }}>
              <button type="button" onClick={() => open(r)} className="block w-full px-4 py-3 text-left hover:bg-subtle focus-visible:-outline-offset-2">
                <span className="block font-medium">{r.question.text}</span>
                <span className="flex flex-wrap items-center gap-x-2 text-xs text-faint">
                  {r.question.group}
                  <LeftOutBadge question={r.question} />
                </span>
                <span className="mt-2 grid grid-cols-[minmax(0,1fr)_auto] gap-x-3 gap-y-1 text-xs">
                  {r.cells.map((c, i) => (
                    <span key={i} className="contents">
                      <span className="truncate text-muted">
                        {surfaceTitle(columns[i].pair.surface)}
                        {columns[i].pair.model && <span className="text-faint"> · {columns[i].pair.model}</span>}
                      </span>
                      <span className="text-right">
                        <CellMark cell={c} />
                      </span>
                    </span>
                  ))}
                </span>
                <span className="mt-2 flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-line pt-2 text-xs text-muted">
                  <span className="tabular-nums">
                    Named you <span className="font-medium text-fg">{r.named}</span> of {r.answered}
                  </span>
                  {r.best_position && <span className="tabular-nums">Best <span className="font-medium text-fg">#{r.best_position}</span></span>}
                  <span className="ml-auto">
                    <ChangeMark row={r} first={!previous_run_id} />
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {shown.length === 0 && <p className="px-4 py-8 text-center text-sm text-muted">No question matches these filters.</p>}
      <TableLegend first={!previous_run_id} />
    </div>
  );
}

export function TableLegend({ first }: { first?: boolean }) {
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-2 border-t border-line px-4 py-3 text-xs text-muted">
      <span className="inline-flex items-center gap-1.5">
        <span className="inline-flex h-5 items-center rounded-control bg-success-soft px-1.5 font-semibold text-success">#2</span>
        Named you, as the 2nd brand in the answer
      </span>
      <span className="inline-flex items-center gap-1.5">
        <Icon name="link" className="size-3 text-success" />
        Also linked to your site
      </span>
      <span className="inline-flex items-center gap-1.5">
        <span className="inline-flex h-5 items-center gap-1 rounded-control bg-info-soft px-1.5 font-medium text-info">
          <Icon name="link" className="size-3" />
          Linked
        </span>
        Linked to your site without naming you
      </span>
      {!first && (
        <span className="inline-flex items-center gap-2">
          <span className="inline-flex items-center gap-0.5 text-success"><Icon name="up" className="size-3" />Gained</span>
          <span className="inline-flex items-center gap-0.5 text-danger"><Icon name="down" className="size-3" />Lost</span>
          <span className="inline-flex items-center gap-0.5 text-info"><Icon name="updown" className="size-3" />Moved</span>
          since the last check
        </span>
      )}
      <span>Failed: the AI app did not answer, so it counts neither way</span>
    </div>
  );
}

/** A column's AI app, then its model (or accuracy label) on a line of its own, so the header stays narrow. */
function ColumnLabel({ column: c, surfaceTitle }: { column: Series; surfaceTitle: (key: string) => string }) {
  return (
    <span className="block leading-tight">
      <span className="block text-fg">{surfaceTitle(c.pair.surface)}</span>
      <span className="block font-normal [overflow-wrap:anywhere]">
        {c.pair.model || fidelityInfo[c.fidelity].label}
        {c.fidelity === "approximation" && c.pair.model && <span className="text-warn"> · stand-in</span>}
      </span>
    </span>
  );
}
