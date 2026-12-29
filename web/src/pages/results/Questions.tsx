import { useQuery } from "@tanstack/react-query";
import { api, type AnswerSummary, type Dot, type DotState, type PromptRow, type ResultsFilter, type Run, type RunRef } from "../../api";
import { shortDay, useLabels } from "../../lines";
import { keys, useAnsweredRuns, useCan, useSettings, useSurfaces } from "../../queries";
import { Badge, Card, cx, EmptyState, ErrorNote, Icon, inputClass, Pending, RowButton, reportBody, ScrollX, selectClass, useLoading, useWide } from "../../ui";
import { runTime, useFilter, useView } from "../../view";
import { AnalyticsActions } from "./AnalyticsActions";
import { ViewHeader } from "./Header";
import { CellMark, Instead, QuestionToolbar } from "./QuestionsTable";
import { useTab } from "./Tabs";
import { QuestionRanks } from "./QuestionRanks";
import { RunNowButton } from "./RunNow";
import { CountAnyway, LeftOutBadge } from "./Scoring";

const tabs = [
  { id: "questions", label: "Questions" },
  { id: "history", label: "Check history" },
  { id: "answers", label: "Every answer" },
] as const;

function QuestionView() {
  const tab = useTab(tabs);
  const view = useView();
  return (
    <label className="relative inline-flex min-h-11 items-center gap-1.5 rounded-control text-lg font-semibold tracking-tight hover:text-accent has-focus-visible:outline-2 has-focus-visible:outline-ring md:min-h-9">
      {tabs.find((t) => t.id === tab)?.label}
      <Icon name="down" className="size-4 text-faint" />
      <select aria-label="Question views" className="absolute inset-0 size-full cursor-pointer opacity-0" value={tab} onChange={(e) => view.set({ tab: e.target.value === "questions" ? null : e.target.value, inspect: null })}>
        {tabs.map((t) => <option key={t.id} value={t.id}>{t.label}</option>)}
      </select>
    </label>
  );
}

/** AI answers > Questions: every question, which AI apps name you, and every answer of the latest check. */
export function Questions() {
  const view = useView();
  const settings = useSettings();
  const canRun = useCan("runs:write");
  const runs = useAnsweredRuns();
  const { filter, ready } = useFilter();
  const tab = useTab(tabs);
  const brand = settings.data?.brand.name || "you";
  useLoading(settings.isPending);

  const selectedRun = runs.data?.find((r) => r.id === Number(view.get("run"))) ?? runs.data?.[0];
  let body;
  if (runs.isPending || (tab !== "answers" && !ready && !runs.isError)) body = <Pending />;
  else if (runs.isError) body = <ErrorNote error={runs.error} retry={runs.refetch} />;
  else if (!runs.data?.length || !selectedRun)
    body = (
      <EmptyState icon="message" title="No checks yet">
        Once a check has run, every question shows here with the AI apps that named {brand}.
      </EmptyState>
    );
  else if (tab !== "answers") body = <QuestionList filter={filter} ranks={tab === "questions"} />;
  else body = <AnswerList run={selectedRun} runs={runs.data} filter={filter} />;

  return (
    <>
      <ViewHeader
        title="Questions"
        range={tab !== "answers"}
        action={canRun && <RunNowButton />}
      />
      {tab === "questions" && selectedRun && ready ? body : (
        <div className={reportBody}>
          <div className="report-width space-y-4">
            <QuestionView />
            {body}
          </div>
        </div>
      )}
    </>
  );
}

const dotLook: Record<DotState, { label: string; className: string }> = {
  named: { label: "Named you", className: "bg-success" },
  cited: { label: "Linked to your site, not named", className: "bg-info" },
  not_named: { label: "Not named", className: "border border-faint/80 bg-transparent" },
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
    <span className="flex items-center gap-1.5 md:justify-end md:max-xl:gap-1">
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

function QuestionList({ filter, ranks }: { filter: ResultsFilter; ranks: boolean }) {
  const view = useView();
  const wide = useWide();
  const prompts = useQuery({ queryKey: keys.prompts(filter), queryFn: ({ signal }) => api.prompts(filter, signal) });
  const result = view.get("result");
  const latestID = prompts.data?.latest_run_id ?? 0;
  const needsDetail = ranks || result === "linked" || result === "changed" || result === "gained" || result === "lost";
  const detail = useQuery({
    queryKey: keys.questions(latestID, filter),
    queryFn: ({ signal }) => api.runs.questions(latestID, filter, signal),
    enabled: needsDetail && latestID > 0 && !prompts.isPlaceholderData,
  });
  if (prompts.isPending) return <Pending />;
  if (prompts.isError || prompts.data.rows.length === 0) {
    const message = prompts.isError ? <ErrorNote error={prompts.error} retry={prompts.refetch} /> :
      <Card className="px-4 py-10 text-center text-sm text-muted">No answers in this range. Widen the date range to see the questions.</Card>;
    return ranks ? <div className={reportBody}><div className="report-width space-y-4"><QuestionView />{message}</div></div> : message;
  }
  const { rows, runs, latest_run_id } = prompts.data;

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
  const toolbar = (
    <QuestionToolbar compact={ranks} groups={groups} outcomes={[
      { id: "", label: "All results" },
      { id: "missed", label: "Missed by an app or model" },
      { id: "named", label: "Named you" },
      { id: "never", label: "Never named you" },
      { id: "linked", label: "Linked to your site" },
      { id: "changed", label: "Changed since prior check" },
      { id: "gained", label: "Gained a mention" },
      { id: "lost", label: "Lost a mention" },
      { id: "excluded", label: "Excluded from scores" },
    ]} sorts={[
      { id: "", label: "Question order" },
      { id: "missed", label: "Most misses" },
      { id: "best", label: "Best position" },
      { id: "question", label: "Question A–Z" },
    ]} />
  );
  const actions = (
    <AnalyticsActions compact={ranks} page="questions" scope={`Check #${latest_run_id} · ${shortDay(latest.started_at)} · ${filter.surface ?? "All apps"} · ${filter.model ?? "All models"}`} csv={!prompts.isPlaceholderData && (!needsDetail || (detail.isSuccess && !detail.isPlaceholderData)) ? {
      headers: ["Question", "Group", "App/model series that named you", "Answered series", "Best position", "Named instead", "Counts in scores"],
      rows: shown.map((r) => [r.question.text, r.question.group, r.named_by.length, r.answered, r.best_position, r.instead.join(", "), r.question.counts_in_scores]),
    } : undefined} />
  );

  if (ranks) return (
    <QuestionRanks rows={shown} columns={detail.data?.columns ?? []} details={detailRows} stale={prompts.isPlaceholderData || detail.isPlaceholderData}>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-x-3 gap-y-2 md:mb-5">
        <div>
          <div className="flex items-center gap-2">
            <QuestionView />
            <Badge>{shown.length === rows.length ? rows.length : `${shown.length} of ${rows.length}`}</Badge>
          </div>
          <p className="text-xs text-faint">Latest check #{latest_run_id} · {shortDay(latest.started_at)}</p>
        </div>
        <div className="flex shrink-0 items-center gap-1 md:order-last md:border-l md:border-line md:pl-2">
          {actions}
        </div>
        <div className="ml-auto max-md:w-full">{toolbar}</div>
      </div>
      {detail.isPending && <Pending />}
      {detail.isError && <ErrorNote error={detail.error} retry={detail.refetch} />}
      {detail.isSuccess && detail.data.columns.length === 0 && (
        <Card className="px-4 py-10 text-center text-sm text-muted">No answers for this selection. Try another AI app or date range.</Card>
      )}
    </QuestionRanks>
  );

  return (
    <Card className={cx(prompts.isPlaceholderData && "opacity-60")}>
      {toolbar}
      <div className="flex items-center justify-between gap-2 border-b border-line px-3 pb-2 md:px-4">
        <p className="text-xs text-muted">{needsDetail && !detail.isSuccess ? `${rows.length} questions` : `${shown.length} of ${rows.length} questions`} <span className="block md:inline"><span className="max-md:hidden">· </span>Latest check #{latest_run_id}, {shortDay(latest.started_at)}</span></p>
        <div className="flex shrink-0 gap-1">
          {actions}
        </div>
      </div>
      {wide ? <DotKey runs={runs} /> : (
        <details className="border-b border-line bg-header text-xs text-muted">
          <summary className="cursor-pointer px-4 py-3.5 font-medium">Reading the check history</summary>
          <DotKey runs={runs} />
        </details>
      )}
      {needsDetail && detail.isPending ? <Pending /> : needsDetail && detail.isError ? <div className="px-4 py-3"><ErrorNote error={detail.error} retry={detail.refetch} /></div> : wide ? (
        <ScrollX label="questions table">
          <table className="w-full min-w-[38rem] table-fixed text-sm">
            <thead className="border-b border-line text-xs text-muted">
              <tr>
                <th scope="col" className="sticky left-0 z-[1] bg-surface px-3 py-2 text-left font-medium shadow-[inset_-1px_0_0_var(--line)]">
                  Question
                </th>
                <th scope="col" className="w-[19%] px-3 py-2 text-left font-medium">
                  Named you
                  <span className="block font-normal text-faint">App/model pairs</span>
                </th>
                <th scope="col" className="w-[12%] min-w-20 px-3 py-2 text-left font-medium">Best position</th>
                <th scope="col" className="w-[16%] px-3 py-2 text-left font-medium">Named instead</th>
                <th scope="col" className="w-40 px-3 py-2 text-right font-medium xl:w-46">Checks, newest last</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {shown.map((r) => (
                <tr key={r.question.id} className="group relative hover:bg-subtle">
                  <td data-sticky className="sticky left-0 z-[1] bg-surface [overflow-wrap:anywhere] px-3 py-2 shadow-[inset_-1px_0_0_var(--line)] group-hover:bg-[color-mix(in_oklab,var(--surface),var(--fg)_5%)]">
                    <div className="font-medium group-hover:underline">{r.question.text}</div>
                    <div className="flex flex-wrap items-center gap-x-2 text-xs text-faint">
                      {r.question.group}
                      <LeftOutBadge question={r.question} />
                    </div>
                  </td>
                  <td className="px-3 py-2 align-top">
                    <RowButton label={r.question.text} onClick={() => open(r)} />
                    <div className="tabular-nums">
                      <span className="font-medium">{r.named_by.length}</span> <span className="text-faint">of {r.answered}</span>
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
              <button type="button" onClick={() => open(r)} className="block w-full space-y-2 px-4 py-4 text-left hover:bg-subtle">
                <span className="block">
                  <span className="block font-medium">{r.question.text}</span>
                  <span className="flex flex-wrap items-center gap-x-2 text-xs text-faint">
                    {r.question.group}
                    <LeftOutBadge question={r.question} />
                  </span>
                </span>
                <span className="flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted tabular-nums">
                  <span>
                    Named you in <span className="font-medium text-fg">{r.named_by.length}</span> of {r.answered} app/model {r.answered === 1 ? "pair" : "pairs"}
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
  if (answers.isError) return <ErrorNote error={answers.error} retry={answers.refetch} />;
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
      <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-3">
        <input type="search" aria-label="Search answers by question" placeholder="Search by question" value={view.get("search")} onChange={(e) => view.set({ search: e.target.value })} className={cx(inputClass, "sm:max-w-64")} />
        <select aria-label="Check" value={run.id} className={cx(selectClass, "max-sm:w-full")} onChange={(e) => view.set({ run: Number(e.target.value) === runs[0].id ? null : e.target.value })}>
          {runs.map((r) => <option key={r.id} value={r.id}>Check #{r.id} · {shortDay(runTime(r))}</option>)}
        </select>
        <p className="mr-auto text-xs text-muted sm:mr-0 sm:ml-auto">{shown.length} of {answers.data.length} {answers.data.length === 1 ? "answer" : "answers"}</p>
        <AnalyticsActions page="answers" scope={`Check #${run.id} · ${shortDay(runTime(run))} · ${filter.surface ?? "All apps"} · ${filter.model ?? "All models"}`} csv={answers.isPlaceholderData ? undefined : {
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
                  <AnswerCount value={competitors(a)} label="competitor" />
                  <AnswerCount value={a.citation_count} label="link" />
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

function AnswerCount({ value, label }: { value: number; label: string }) {
  return <span><span className="font-medium text-fg">{value}</span> {label}{value === 1 ? "" : "s"}</span>;
}
