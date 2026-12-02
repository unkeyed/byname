import { useQuery } from "@tanstack/react-query";
import { api, type AnswerSummary, type Dot, type DotState, type PromptRow, type ResultsFilter, type Run, type RunRef } from "../../api";
import { shortDay, useLabels } from "../../lines";
import { keys, useAnsweredRuns, useSettings, useSurfaces } from "../../queries";
import { Badge, Button, Card, cx, EmptyState, ErrorNote, inputClass, Pending, RowButton, scrollArea, ScrollX, selectClass, useLoading, useWide } from "../../ui";
import { runTime, useFilter, useView } from "../../view";
import { AnalyticsActions } from "./AnalyticsActions";
import { ViewHeader } from "./Header";
import { CellMark } from "./QuestionsTable";
import { Tabs, useTab } from "./Tabs";
import { CountAnyway, LeftOutBadge } from "./Scoring";

const tabs = [
  { id: "questions", label: "By question" },
  { id: "answers", label: "Every answer" },
] as const;

/** AI answers > Questions: every question, which AI apps name you, and every answer of the latest check. */
export function Questions() {
  const view = useView();
  const settings = useSettings();
  const runs = useAnsweredRuns();
  const { filter, ready } = useFilter();
  const tab = useTab(tabs);
  const brand = settings.data?.brand.name || "you";
  useLoading(settings.isPending);

  const selectedRun = runs.data?.find((r) => r.id === Number(view.get("run"))) ?? runs.data?.[0];
  let body;
  if (runs.isPending || (tab === "questions" && !ready)) body = <Pending />;
  else if (runs.isError) body = <ErrorNote error={runs.error} />;
  else if (!runs.data?.length || !selectedRun)
    body = (
      <EmptyState icon="message" title="No checks yet">
        Once a check has run, every question shows here with the AI apps that named {brand}.
      </EmptyState>
    );
  else if (tab === "questions") body = <QuestionList filter={filter} />;
  else body = <AnswerList run={selectedRun} runs={runs.data} filter={filter} />;

  return (
    <>
      <ViewHeader
        title="Questions"
        range={tab === "questions"}
      />
      <div className={cx("relative min-h-0 flex-1 px-3 py-4 md:px-5 md:py-5", scrollArea)}>
        <div className="mx-auto max-w-6xl space-y-4">
          <Tabs label="Question views" tabs={tabs} current={tab} />
          {body}
        </div>
      </div>
    </>
  );
}

const dotLook: Record<DotState, { label: string; className: string }> = {
  named: { label: "Named you", className: "bg-success" },
  cited: { label: "Linked to your site, not named", className: "bg-info" },
  not_named: { label: "Not named", className: "border border-line-hover bg-transparent" },
  failed: { label: "No AI app answered", className: "bg-subtle-strong" },
};

function RunDot({ dot, run }: { dot: Dot | null; run: RunRef }) {
  const when = `Check #${run.id}, ${shortDay(run.started_at)}`;
  if (!dot) return <span className="size-2.5 shrink-0" title={`${when}: not asked`} />;
  const look = dotLook[dot.state];
  const detail = dot.state === "failed" ? look.label : `${look.label}: named you in ${dot.named} of ${dot.answered}`;
  return <span role="img" aria-label={`${when}: ${detail}`} title={`${when}: ${detail}`} className={cx("size-2.5 shrink-0 rounded-full", look.className)} />;
}

/** At most this many dots, the newest; the drawer has the full history. */
const maxDots = 10;

function RunDots({ row, runs }: { row: PromptRow; runs: RunRef[] }) {
  const from = Math.max(0, runs.length - maxDots);
  return (
    <span className="flex flex-wrap items-center gap-1.5 md:justify-end">
      {runs.slice(from).map((r, i) => (
        <RunDot key={r.id} run={r} dot={row.dots[from + i]} />
      ))}
    </span>
  );
}

function DotKey({ runs }: { runs: RunRef[] }) {
  return (
    <p className="flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-3 text-xs text-faint">
      {(Object.keys(dotLook) as DotState[]).map((k) => (
        <span key={k} className="inline-flex items-center gap-1.5">
          <span className={cx("size-2.5 rounded-full", dotLook[k].className)} aria-hidden="true" />
          {dotLook[k].label}
        </span>
      ))}
      <span>{runs.length > maxDots ? `Latest ${maxDots} of ${runs.length} checks` : "One dot per check"} · oldest first</span>
    </p>
  );
}

export function Instead({ names, max = 3 }: { names: string[]; max?: number }) {
  if (names.length === 0) return <span className="text-xs text-faint">–</span>;
  return (
    <span className="flex flex-wrap gap-1" title={names.join(", ")}>
      {names.slice(0, max).map((n) => (
        <Badge key={n} tone="outline">
          {n}
        </Badge>
      ))}
      {names.length > max && <span className="text-xs text-muted">+{names.length - max}</span>}
    </span>
  );
}

function QuestionList({ filter }: { filter: ResultsFilter }) {
  const view = useView();
  const wide = useWide();
  const prompts = useQuery({ queryKey: keys.prompts(filter), queryFn: () => api.prompts(filter) });
  const result = view.get("result");
  const latestID = prompts.data?.latest_run_id ?? 0;
  const needsDetail = result === "linked" || result === "changed" || result === "gained" || result === "lost";
  const detail = useQuery({
    queryKey: keys.questions(latestID, filter),
    queryFn: () => api.runs.questions(latestID, filter),
    enabled: needsDetail && latestID > 0 && !prompts.isPlaceholderData,
  });
  if (prompts.isPending) return <Pending />;
  if (prompts.isError) return <ErrorNote error={prompts.error} />;
  const { rows, runs, latest_run_id } = prompts.data;
  if (rows.length === 0) return <Card className="px-4 py-10 text-center text-sm text-muted">No answers in this range. Widen the date range to see the questions.</Card>;

  const search = view.get("search").toLowerCase();
  const group = view.get("group");
  const groups = [...new Set(rows.map((r) => r.question.group))];
  const sort = view.get("sort");
  const detailRows = new Map((needsDetail ? detail.data?.rows ?? [] : []).map((r) => [r.question.id, r]));
  const shown = rows.filter((r) =>
    (!search || r.question.text.toLowerCase().includes(search)) &&
    (!group || r.question.group === group) &&
    matchesResult(r),
  );
  function matchesResult(r: PromptRow) {
    const check = detailRows.get(r.question.id);
    switch (result) {
      case "missed": return r.answered > 0 && r.named_by.length < r.answered;
      case "named": return r.named_by.length > 0;
      case "never": return r.answered > 0 && r.named_by.length === 0;
      case "excluded": return !r.question.counts_in_scores;
      case "linked": return (check?.cited ?? 0) > 0;
      case "gained": return (check?.gained ?? 0) > 0;
      case "lost": return (check?.lost ?? 0) > 0;
      case "changed": return !!check && check.gained + check.lost + check.moved > 0;
      default: return true;
    }
  }
  if (sort === "question") shown.sort((a, b) => a.question.text.localeCompare(b.question.text));
  if (sort === "missed") shown.sort((a, b) => (b.answered - b.named_by.length) - (a.answered - a.named_by.length));
  if (sort === "best") shown.sort((a, b) => (a.best_position ?? Infinity) - (b.best_position ?? Infinity));
  const open = (r: PromptRow) => view.set({ q: r.question.id, qa: null, qv: null }, { push: true });
  const latest = runs[runs.length - 1];

  return (
    <Card className={cx(prompts.isPlaceholderData && "opacity-60")}>
      <div className="flex flex-col gap-2 border-b border-line px-4 py-3 sm:flex-row sm:flex-wrap sm:items-center">
        <input type="search" aria-label="Search questions" placeholder="Search questions" value={view.get("search")} onChange={(e) => view.set({ search: e.target.value })} className={cx(inputClass, "sm:max-w-64")} />
        <select aria-label="Group" className={cx(selectClass, "text-xs")} value={group} onChange={(e) => view.set({ group: e.target.value })}>
          <option value="">All groups</option>
          {groups.map((g) => (
            <option key={g} value={g}>
              {g}
            </option>
          ))}
        </select>
        <select aria-label="Result" className={selectClass} value={result} onChange={(e) => view.set({ result: e.target.value })}>
          <option value="">All results</option><option value="missed">Missed by an app or model</option><option value="named">Named you</option>
          <option value="never">Never named you</option><option value="linked">Linked to your site</option><option value="changed">Changed since prior check</option>
          <option value="gained">Gained a mention</option><option value="lost">Lost a mention</option><option value="excluded">Excluded from scores</option>
        </select>
        <select aria-label="Sort questions" className={selectClass} value={sort} onChange={(e) => view.set({ sort: e.target.value })}>
          <option value="">Question order</option><option value="missed">Most misses</option><option value="best">Best position</option><option value="question">Question A–Z</option>
        </select>
        {(search || group || result || sort) && <Button size="sm" variant="ghost" onClick={() => view.set({ search: null, group: null, result: null, sort: null })}>Clear table filters</Button>}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line px-4 py-2">
        <p className="text-xs text-muted">{needsDetail && !detail.isSuccess ? `${rows.length} questions` : `${shown.length} of ${rows.length} questions`} · Latest in scope: check #{latest_run_id}, {shortDay(latest.started_at)}</p>
        <div className="flex flex-wrap gap-1">
          <AnalyticsActions page="questions" scope={`Check #${latest_run_id} · ${shortDay(latest.started_at)} · ${filter.surface ?? "All apps"} · ${filter.model ?? "All models"}`} csv={!prompts.isPlaceholderData && (!needsDetail || detail.isSuccess) ? {
            headers: ["Question", "Group", "App/model series that named you", "Answered series", "Best position", "Named instead", "Counts in scores"],
            rows: shown.map((r) => [r.question.text, r.question.group, r.named_by.length, r.answered, r.best_position, r.instead.join(", "), r.question.counts_in_scores]),
          } : undefined} />
        </div>
      </div>
      <DotKey runs={runs} />
      {needsDetail && detail.isPending ? <Pending /> : needsDetail && detail.isError ? <div className="px-4 py-3"><ErrorNote error={detail.error} /></div> : wide ? (
        <ScrollX label="questions table">
          <table className="w-full min-w-[38rem] table-fixed text-sm">
            <thead className="border-b border-line text-xs text-muted">
              <tr>
                <th scope="col" className="sticky left-0 z-[1] w-[34%] min-w-48 bg-surface px-3 py-2 text-left font-medium shadow-[inset_-1px_0_0_var(--line)]">
                  Question
                </th>
                <th scope="col" className="w-[18%] min-w-24 px-3 py-2 text-left font-medium">Named you in</th>
                <th scope="col" className="w-[12%] min-w-20 px-3 py-2 text-left font-medium">Best position</th>
                <th scope="col" className="w-[18%] min-w-24 px-3 py-2 text-left font-medium">Named instead</th>
                <th scope="col" className="w-[18%] min-w-30 px-3 py-2 text-right font-medium">Checks, newest last</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {shown.map((r) => (
                <tr key={r.question.id} className="group relative hover:bg-subtle">
                  <td data-sticky className="sticky left-0 z-[1] w-[34%] min-w-48 max-w-72 bg-surface px-3 py-2 shadow-[inset_-1px_0_0_var(--line)] group-hover:bg-[color-mix(in_oklab,var(--surface),var(--fg)_5%)]">
                    <div className="font-medium group-hover:underline">{r.question.text}</div>
                    <div className="flex flex-wrap items-center gap-x-2 text-xs text-faint">
                      {r.question.group}
                      <LeftOutBadge question={r.question} />
                    </div>
                  </td>
                  <td className="px-3 py-2 align-top">
                    <RowButton label={r.question.text} onClick={() => open(r)} />
                    <div className="tabular-nums">
                      {r.named_by.length} <span className="text-faint">of {r.answered} app/model series</span>
                    </div>
                    <CountAnyway question={r.question} />
                  </td>
                  <td className="px-3 py-2 align-top tabular-nums">{r.best_position ? `#${r.best_position}` : <span className="text-faint">–</span>}</td>
                  <td className="px-3 py-2 align-top">
                    <Instead names={r.instead} />
                  </td>
                  <td className="px-3 py-2 align-top">
                    <RunDots row={r} runs={runs} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      ) : (
        <ul className="divide-y divide-line">
          {shown.map((r) => (
            <li key={r.question.id}>
              <button type="button" onClick={() => open(r)} className="block w-full space-y-2 px-4 py-3 text-left hover:bg-subtle">
                <span className="block">
                  <span className="block font-medium">{r.question.text}</span>
                  <span className="flex flex-wrap items-center gap-x-2 text-xs text-faint">
                    {r.question.group}
                    <LeftOutBadge question={r.question} />
                  </span>
                </span>
                <span className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted tabular-nums">
                  <span>
                    Named you in <span className="font-medium text-fg">{r.named_by.length}</span> of {r.answered} app/model series
                  </span>
                  {r.best_position && (
                    <span>
                      Best position <span className="font-medium text-fg">#{r.best_position}</span>
                    </span>
                  )}
                </span>
                {r.instead.length > 0 && (
                  <span className="flex items-start gap-2 text-xs text-muted">
                    <span className="shrink-0 pt-0.5">Instead</span>
                    <Instead names={r.instead} />
                  </span>
                )}
                <RunDots row={r} runs={runs} />
              </button>
            </li>
          ))}
        </ul>
      )}
      {shown.length === 0 && (!needsDetail || detail.isSuccess) && <p className="px-4 py-8 text-center text-sm text-muted">No question matches these filters.</p>}
    </Card>
  );
}

function AnswerList({ run, runs, filter }: { run: Run; runs: Run[]; filter: ResultsFilter }) {
  const view = useView();
  const wide = useWide();
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const answers = useQuery({ queryKey: keys.answers(run.id), queryFn: () => api.runs.answers(run.id) });
  if (answers.isPending) return <Pending />;
  if (answers.isError) return <ErrorNote error={answers.error} />;
  const search = view.get("search").toLowerCase();
  const shown = answers.data.filter(
    (a) => (!filter.surface || a.pair.surface === filter.surface) && (!filter.model || a.pair.model === filter.model) && (!search || a.question.text.toLowerCase().includes(search)),
  );
  const open = (a: AnswerSummary) => view.set({ q: a.question.id, qa: a.id, qv: "raw" }, { push: true });
  const competitors = (a: AnswerSummary) => a.mentions.filter((m) => m.kind === "competitor").length;
  const mark = (a: AnswerSummary) => (
    <CellMark
      cell={{ answer_id: a.id, answer_ids: [a.id], status: a.status, mentioned: a.mentioned, cited: a.cited, position: a.position, answered: 1, named: a.mentioned ? 1 : 0, outcome: "not_comparable" }}
    />
  );
  const asked = Math.max(1, ...answers.data.map((a) => a.sample));
  const pairLabel = (a: AnswerSummary) => (
    <>
      {labels.line(a.pair)}
      {a.fidelity === "approximation" && <span className="text-warn"> · stand-in</span>}
      {asked > 1 && (
        <span className="text-faint">
          {" "}
          · answer {a.sample} of {asked}
        </span>
      )}
    </>
  );

  return (
    <Card>
      <div className="flex flex-col gap-2 border-b border-line px-4 py-3 sm:flex-row sm:flex-wrap sm:items-center">
        <input type="search" aria-label="Search answers by question" placeholder="Search by question" value={view.get("search")} onChange={(e) => view.set({ search: e.target.value })} className={cx(inputClass, "sm:max-w-64")} />
        <select aria-label="Check" value={run.id} className={selectClass} onChange={(e) => view.set({ run: Number(e.target.value) === runs[0].id ? null : e.target.value })}>
          {runs.map((r) => <option key={r.id} value={r.id}>Check #{r.id} · {shortDay(runTime(r))}</option>)}
        </select>
        <p className="text-xs text-muted sm:ml-auto">{shown.length} of {answers.data.length} answers</p>
        <AnalyticsActions page="answers" scope={`Check #${run.id} · ${shortDay(runTime(run))} · ${filter.surface ?? "All apps"} · ${filter.model ?? "All models"}`} csv={{
          headers: ["Question", "Group", "AI app", "Model", "Sample", "Status", "Named you", "Cited you", "Position", "Links"],
          rows: shown.map((a) => [a.question.text, a.question.group, a.pair.surface, a.pair.model, a.sample, a.status, a.mentioned, a.cited, a.position, a.citation_count]),
        }} />
      </div>
      {wide ? (
        <ScrollX label="answers table">
          <table className="w-full min-w-max text-sm">
            <thead className="border-b border-line text-xs text-muted">
              <tr>
                <th scope="col" className="w-80 px-3 py-2 text-left font-medium">Question</th>
                <th scope="col" className="px-3 py-2 text-left font-medium">AI app and model</th>
                <th scope="col" className="px-3 py-2 text-left font-medium">You</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Competitors named</th>
                <th scope="col" className="px-3 py-2 text-right font-medium">Links</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {shown.map((a) => (
                <tr key={a.id} className="group relative hover:bg-subtle">
                  <td className="max-w-80 px-3 py-2">
                    <RowButton label={a.question.text} onClick={() => open(a)} />
                    <span className="font-medium group-hover:underline">{a.question.text}</span>
                  </td>
                  <td className="px-3 py-2 text-xs">
                    {pairLabel(a)}
                  </td>
                  <td className="px-3 py-2 whitespace-nowrap">{mark(a)}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{competitors(a)}</td>
                  <td className="px-3 py-2 text-right tabular-nums">{a.citation_count}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      ) : (
        <ul className="divide-y divide-line">
          {shown.map((a) => (
            <li key={a.id}>
              <button type="button" onClick={() => open(a)} className="block w-full space-y-1.5 px-4 py-3 text-left hover:bg-subtle">
                <span className="block font-medium">{a.question.text}</span>
                <span className="block text-xs text-muted">{pairLabel(a)}</span>
                <span className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted tabular-nums">
                  {mark(a)}
                  <span>
                    <span className="font-medium text-fg">{competitors(a)}</span> competitors
                  </span>
                  <span>
                    <span className="font-medium text-fg">{a.citation_count}</span> links
                  </span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      {shown.length === 0 && <p className="px-4 py-8 text-center text-sm text-muted">No answer matches these filters.</p>}
    </Card>
  );
}
