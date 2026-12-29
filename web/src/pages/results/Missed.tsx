import { useState } from "react";
import { Navigate, useSearchParams } from "react-router";
import { useQuery } from "@tanstack/react-query";
import { api, type Gap, type GapPair, type PageCheck, type ResultsFilter, type SourcePage } from "../../api";
import { andList, shortUrl, useLabels } from "../../lines";
import { keys, useAnsweredRuns, useSettings, useSurfaces } from "../../queries";
import { Badge, Button, Card, CardHeader, cx, EmptyState, ErrorNote, Icon, Pending, reportBody, ScrollX, Totals, useLoading, useWide } from "../../ui";
import { useFilter, useView } from "../../view";
import { AgentPromptButton } from "./AgentPrompt";
import { HandledList, MarkedPages, MarkHandled } from "./Handled";
import { AnalyticsActions } from "./AnalyticsActions";
import { ViewHeader } from "./Header";
import { Instead } from "./QuestionsTable";
import { Tabs, useTab } from "./Tabs";

const tabs = [
  { id: "questions", label: "Missed questions" },
  { id: "handled", label: "Handled" },
] as const;

/** AI answers > Missed questions: where an AI app left you out, what to do about it, and the pages AI reads. */
export function Missed() {
  const settings = useSettings();
  const runs = useAnsweredRuns();
  const { filter, ready } = useFilter();
  const tab = useTab(tabs);
  const [params] = useSearchParams();
  const brand = settings.data?.brand.name || "you";
  useLoading(settings.isPending);

  let body;
  if (runs.isPending || (!ready && !runs.isError)) body = <Pending />;
  else if (runs.isError) body = <ErrorNote error={runs.error} retry={runs.refetch} />;
  else if (!runs.data?.length)
    body = (
      <EmptyState icon="alert" title="No checks yet">
        Once a check has run, this lists the questions where an AI app did not name {brand}, and the pages AI links to.
      </EmptyState>
    );
  else if (tab === "questions") body = <MissedQuestions filter={{ surface: filter.surface, model: filter.model }} />;
  else body = <HandledList />;

  if (params.get("tab") === "sources") {
    const next = new URLSearchParams(params);
    next.delete("tab");
    return <Navigate replace to={`/ai/sources${next.size ? "?" + next.toString() : ""}`} />;
  }

  return (
    <>
      <ViewHeader
        title="Missed questions"
        range={false}
        scope={tab === "questions"}
      />
      <div className={reportBody}>
        <div className="report-width space-y-4">
          <Tabs label="Missed questions views" tabs={tabs} current={tab} />
          {body}
        </div>
      </div>
    </>
  );
}

export function SourcesPage() {
  const { filter, ready, latestError, retry } = useFilter();
  return (
    <>
      <ViewHeader title="Sources" />
      <div className={reportBody}>
        <div className="report-width">{latestError ? <ErrorNote error={latestError} retry={retry} /> : ready ? <LinkedPages filter={filter} /> : <Pending />}</div>
      </div>
    </>
  );
}

/** How many AI apps left you out. */
function MissedIn({ gap }: { gap: Gap }) {
  return (
    <span className="inline-flex shrink-0 items-center gap-1 rounded-inner bg-warn-soft px-2 py-1 text-xs font-medium text-warn">
      Missed in <span className="tabular-nums">{gap.engines - gap.named}</span> of <span className="tabular-nums">{gap.engines}</span> app/model series
    </span>
  );
}

/**
 * Which AI apps named you, by name: the shorter of the two lists, so a
 * question most apps missed lists the few that named you, and one most
 * named lists the few that missed you.
 */
function WhoNamedYou({ gap }: { gap: Gap }) {
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const named = gap.pairs.filter((p) => p.named);
  const missed = gap.pairs.filter((p) => !p.named);
  const names = (ps: GapPair[]) => andList(ps.map((p) => labels.line(p.pair) + (p.answered > 1 ? ` (${p.named_answers} of ${p.answered})` : "")));
  if (named.length === 0) return <p className="text-xs text-danger">{gap.pairs.some((p) => p.named_answers > 0) ? "No AI app consistently named you." : "No AI app named you."}</p>;
  if (named.length <= missed.length)
    return (
      <p className="text-xs text-muted">
        <span className="font-medium text-success">Named you:</span> {names(named)}
      </p>
    );
  return (
    <p className="text-xs text-muted">
      <span className="font-medium text-danger">Missed you:</span> {names(missed)}
    </p>
  );
}

/**
 * Pages to pitch that name each competitor, most linked first: the pages AI
 * reads where a competitor is and you are not.
 */
function pitchByCompetitor(pages: SourcePage[]): Map<string, SourcePage[]> {
  const by = new Map<string, SourcePage[]>();
  for (const p of pages) {
    if (!p.outreach || !p.check) continue;
    for (const c of p.check.competitors) by.set(c, [...(by.get(c) ?? []), p]);
  }
  return by;
}

/**
 * What to do about one missed question, built from who AI named and the
 * pages this question's missed answers linked to that name them and not you.
 */
function WhatToDo({ gap, pitch }: { gap: Gap; pitch: Map<string, SourcePage[]> }) {
  const names = gap.named_on_miss;
  const linked = new Set(gap.pairs.filter((p) => !p.named).flatMap((p) => p.links));
  const pages = [...new Map(names.flatMap((n) => pitch.get(n) ?? []).filter((p) => linked.has(p.url)).map((p) => [p.url, p])).values()].slice(0, 2);
  return (
    <div className="max-w-3xl rounded-control border-l-2 border-accent bg-accent-soft/60 px-3 py-2.5 text-sm leading-relaxed text-muted">
      {names.length > 0 ? (
        <>
          The answers recommend {andList(names.slice(0, 3))}.{" "}
          {pages.length > 0 ? (
            <>
              They cite{" "}
              {pages.map((p, i) => (
                <span key={p.url}>
                  {i > 0 && " and "}
                  <a href={p.url} target="_blank" rel="noreferrer noopener" className="font-medium text-fg underline-offset-2 hover:underline [overflow-wrap:anywhere]">
                    {shortUrl(p.url)}
                  </a>
                </span>
              ))}
              , which {pages.length === 1 ? "mentions" : "mention"} your competition. Ask {pages.length === 1 ? "that site" : "those sites"} to include you. Publish your own answer with a comparison.
            </>
          ) : (
            "Write a page on your site that answers this question and says how you compare, so AI has something of yours to read and link to."
          )}
        </>
      ) : (
        "Write a page on your site that answers this question directly, so AI has something of yours to read and link to."
      )}
    </div>
  );
}

function MissedQuestions({ filter }: { filter: ResultsFilter }) {
  const view = useView();
  const gaps = useQuery({ queryKey: keys.gaps(0, filter), queryFn: ({ signal }) => api.gaps(undefined, filter, signal) });
  const sources = useQuery({ queryKey: keys.sources(filter), queryFn: ({ signal }) => api.sources(filter, signal) });
  if (gaps.isPending) return <Pending />;
  if (gaps.isError) return <ErrorNote error={gaps.error} retry={gaps.refetch} />;
  const all = gaps.data.gaps;
  const pitch = pitchByCompetitor(sources.data?.pages ?? []);
  const hasDemand = all.some((g) => g.demand != null);
  const open = (g: Gap) => view.set({ q: g.question.id, qa: g.pairs.find((p) => !p.named && p.missed_answer_id)?.missed_answer_id ?? null, qv: null }, { push: true });

  return (
    <div className={cx("space-y-3", gaps.isPlaceholderData && "opacity-60")}>
      {sources.isError && all.length > 0 && (
        <div role="status" className="flex items-center gap-2 text-sm text-muted">
          Cited pages couldn’t load.
          <Button size="sm" onClick={() => void sources.refetch()}>Retry</Button>
        </div>
      )}
      <p className="text-xs text-muted">
        Ranked by opportunity, based on the share of AI apps that left you out{hasDemand ? " and monthly Google search volume" : ""}. When two tie, the one whose answers named more competitors comes first.
      </p>
      {all.length === 0 ? (
        <Card className="px-4 py-10 text-center text-sm text-muted">
          {gaps.data.answered ? `No missed questions in the scored answers from check #${gaps.data.run_id}.` : "No scored answers from the AI apps in view yet."}
        </Card>
      ) : (
        <Card>
          <CardHeader title={`${all.length} missed ${all.length === 1 ? "question" : "questions"}`} description={`Check #${gaps.data.run_id}. Open a question to read each answer and the exact pages it linked to.`} />
          <ul className="divide-y divide-line border-t border-line">
            {all.map((g) => (
              <li key={g.question.id} className="group relative">
                <div className="flex flex-col gap-2 px-4 py-4 sm:gap-3 md:px-5 md:py-5">
                  <div className="flex flex-wrap items-center gap-2 text-xs text-faint"><MissedIn gap={g} /> {g.question.group}</div>
                  <div className="min-w-0 flex-1 space-y-2">
                    <div className="min-w-0">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.currentTarget.focus();
                          open(g);
                        }}
                        className="text-left text-base leading-snug font-semibold tracking-tight text-fg hover:text-accent hover:underline md:text-lg"
                      >
                        {g.question.text}
                      </button>
                    </div>
                    <MarkedPages pages={g.pages} />
                    <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-xs text-muted tabular-nums">
                      {hasDemand && (
                        <span>
                          Google searches a month <span className="font-medium text-fg">{g.demand == null ? "–" : g.demand.toLocaleString()}</span>
                        </span>
                      )}
                      {g.named_on_miss.length > 0 && (
                        <span className="flex flex-wrap items-center gap-1.5">
                          <span className="whitespace-nowrap">Named instead</span> <Instead names={g.named_on_miss} max={4} />
                        </span>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 pt-1">
                      <Button size="sm" onClick={() => open(g)}>Read answers <Icon name="right" className="size-3.5" /></Button>
                      <AgentPromptButton question={g.question.id} run={gaps.data.run_id} filter={filter} />
                      <MarkHandled question={g.question.id} marked={g.pages.length > 0} />
                    </div>
                    <details className="group/evidence space-y-2 text-xs">
                      <summary className="inline-flex min-h-11 cursor-pointer list-none items-center gap-1 font-medium text-accent md:min-h-8">
                        Evidence and next steps <Icon name="down" className="size-3.5 group-open/evidence:rotate-180" />
                      </summary>
                      <WhoNamedYou gap={g} />
                      {sources.isPending ? <p role="status">Checking cited pages…</p> : <WhatToDo gap={g} pitch={pitch} />}
                      <Searches pairs={g.pairs} />
                    </details>
                  </div>
                </div>
              </li>
            ))}
          </ul>
        </Card>
      )}
    </div>
  );
}

/** What each AI app searched Google for, for the apps that show it. */
function Searches({ pairs }: { pairs: GapPair[] }) {
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const searched = pairs.filter((p) => p.fan_out && p.fan_out.length > 0);
  if (searched.length === 0) return null;
  const apps = [...new Set(searched.map((p) => labels.surfaceTitle(p.pair.surface)))];
  return (
    <div className="px-0.5 text-xs">
      <div className="mb-1 flex flex-wrap items-center gap-x-1.5 text-muted">
        <Icon name="search" className="size-3.5" />
        What the AI searched Google for
        <span className="text-faint">(only {andList(apps)} {apps.length === 1 ? "shows" : "show"} this)</span>
      </div>
      <ul className="space-y-1">
        {searched.map((p) => (
          <li key={p.answer_id} className="[overflow-wrap:anywhere]">
            <span className="font-medium">{labels.line(p.pair)}</span>
            {!p.named && <span className="text-faint"> (missed you)</span>}
            <span className="text-muted">: </span>
            {p.fan_out!.map((f, i) => (
              <span key={i}>
                {i > 0 && ", "}“{f}”
              </span>
            ))}
          </li>
        ))}
      </ul>
    </div>
  );
}

/** What a linked page says about you, in words, never colour alone. */
export function PageMark({ check }: { check: PageCheck | null }) {
  if (!check) return <span className="text-xs text-faint">Not read yet</span>;
  if (check.status !== "ok") {
    const why = { failed: "Couldn't open this page", disallowed: "The site doesn't allow reading", refused: "Not read" }[check.status];
    return <span className="text-xs text-faint">{why}</span>;
  }
  return check.self_present ? <Badge tone="success">Names you</Badge> : <span className="text-xs text-muted">Does not name you</span>;
}

/** Pages listed before Show all. */
const firstPages = 25;

function LinkedPages({ filter }: { filter: ResultsFilter }) {
  const view = useView();
  const [all, setAll] = useState(false);
  const wide = useWide();
  const sources = useQuery({ queryKey: keys.sources(filter), queryFn: ({ signal }) => api.sources(filter, signal) });
  if (sources.isPending) return <Pending />;
  if (sources.isError) return <ErrorNote error={sources.error} retry={sources.refetch} />;
  const s = sources.data;
  if (s.citations === 0) return <Card className="px-4 py-10 text-center text-sm text-muted">No answer in this range linked to a page.</Card>;
  const sites = s.domains.slice(0, 15);
  const most = Math.max(1, ...sites.map((d) => d.citations));
  const pitchOnly = view.get("only") === "outreach";
  const pitchCount = s.pages.filter((p) => p.outreach).length;
  const pages = pitchOnly ? s.pages.filter((p) => p.outreach) : s.pages;

  return (
    <div className={cx("space-y-4", sources.isPlaceholderData && "opacity-60")}>
      <Card className="px-4 py-4 md:px-5 md:py-5">
        <Totals items={[
          { label: "Links", value: s.citations.toLocaleString(), icon: "link" },
          { label: "Answers with links", value: s.citing.toLocaleString(), detail: `of ${s.answered.toLocaleString()}`, icon: "message" },
          { label: "Sites", value: s.domain_count.toLocaleString(), icon: "globe" },
          { label: "Pages", value: s.page_count.toLocaleString(), icon: "layers" },
        ]} />
      </Card>
      <Card>
        <CardHeader title="Sites AI links to most" description={s.domain_count > sites.length ? `The top ${sites.length} of ${s.domain_count.toLocaleString()} linked sites.` : undefined} />
        {!wide ? (
          <ol className="divide-y divide-line border-t border-line">
            {sites.map((d) => (
              <li key={d.domain} className="space-y-1.5 px-4 py-3 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="min-w-0 truncate text-sm font-medium">{d.domain || "Unknown"} {d.is_self && <Badge>You</Badge>}</span>
                  <span className="shrink-0 font-medium tabular-nums">{d.citations.toLocaleString()} {d.citations === 1 ? "link" : "links"}</span>
                </div>
                <CitationBar count={d.citations} max={most} self={d.is_self} />
                <p className="text-muted">
                  {d.answers.toLocaleString()} {d.answers === 1 ? "answer" : "answers"} · {d.pages} {d.pages === 1 ? "page" : "pages"}
                  {d.outreach > 0 && <span className="text-warn"> · {d.outreach} to pitch</span>}
                </p>
              </li>
            ))}
          </ol>
        ) : (
          <ScrollX label="linked sites">
            <table className="w-full min-w-max text-sm">
              <thead className="border-y border-line text-xs text-muted">
                <tr>
                  <th scope="col" className="px-4 py-2 text-left font-medium">Site</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Links</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Answers</th>
                  <th scope="col" className="px-3 py-2 text-right font-medium">Pages</th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">Pages to pitch</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {sites.map((d) => (
                  <tr key={d.domain}>
                    <td className="px-4 py-2">
                      <span className="flex items-center gap-2">
                        <span className={cx(d.is_self && "font-semibold")}>{d.domain || "unknown"}</span>
                        {d.is_self && <Badge>You</Badge>}
                      </span>
                    </td>
                    <td className="w-[32%] px-3 py-2 text-right tabular-nums">
                      <div className="flex items-center justify-end gap-3">
                        <CitationBar count={d.citations} max={most} self={d.is_self} />
                        <span className="min-w-12">{d.citations.toLocaleString()}</span>
                      </div>
                    </td>
                    <td className="px-3 py-2 text-right tabular-nums">{d.answers.toLocaleString()}</td>
                    <td className="px-3 py-2 text-right tabular-nums">{d.pages}</td>
                    <td className="px-4 py-2 text-right tabular-nums">{d.outreach || <span className="text-faint">–</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollX>
        )}
      </Card>
      <Card>
        <CardHeader compactActions title="Pages AI links to most" description="A page to pitch is a third-party page that names a competitor and leaves your brand out.">
          <AnalyticsActions page="sources" scope={`${filter.since ? `Since ${filter.since}` : "All time"} · ${filter.surface ?? "All apps"} · ${filter.model ?? "All models"}${pitchOnly ? " · Outreach" : ""}`} csv={sources.isPlaceholderData ? undefined : {
            headers: ["Page", "Domain", "Links", "Answers", "Your site", "Outreach"],
            rows: pages.map((p) => [p.url, p.domain, p.citations, p.answers, p.is_self, p.outreach]),
          }} />
        </CardHeader>
        <div className="flex flex-wrap items-center justify-between gap-x-4 border-t border-line bg-header px-4 py-2 text-xs">
          <label className="inline-flex min-h-11 items-center gap-2 font-medium md:min-h-7">
            <input type="checkbox" checked={pitchOnly} onChange={(e) => view.set({ only: e.target.checked ? "outreach" : null })} className="size-4 accent-accent" />
            Pages to pitch only ({pitchCount}{s.pages.length < s.page_count ? ` in the top ${s.pages.length}` : ""})
          </label>
          <span className="max-w-xl text-muted">Byname checks who each page names. It can miss brands on pages that load their text with JavaScript.</span>
        </div>
        {pages.length === 0 ? (
          <p className="border-t border-line px-4 py-8 text-center text-sm text-muted">No page in this list names a competitor without naming you.</p>
        ) : (
          <ul className="divide-y divide-line border-t border-line">
            {(all ? pages : pages.slice(0, firstPages)).map((p) => (
              <PageRow key={p.url} page={p} />
            ))}
          </ul>
        )}
        {!all && pages.length > firstPages && (
          <div className="border-t border-line px-4 py-2.5">
            <Button size="sm" variant="ghost" onClick={() => setAll(true)}>
              Show all {pages.length} pages
            </Button>
          </div>
        )}
      </Card>
    </div>
  );
}

function CitationBar({ count, max, self }: { count: number; max: number; self: boolean }) {
  return (
    <div aria-hidden="true" className="h-1.5 flex-1 overflow-hidden rounded-full bg-subtle">
      <div className={cx("h-full rounded-full", self ? "bg-fg" : "bg-accent/75")} style={{ width: `${count / max * 100}%` }} />
    </div>
  );
}

function PageRow({ page: p }: { page: SourcePage }) {
  const others = p.check?.brands.filter((b) => !p.check!.competitors.includes(b)) ?? [];
  return (
    <li className="flex flex-wrap items-start gap-x-4 gap-y-2 px-4 py-3">
      <div className="min-w-0 flex-[1_1_16rem]">
        <a href={p.url} target="_blank" rel="noreferrer noopener" className={cx("block truncate py-3 text-sm hover:underline md:py-0", p.is_self && "font-semibold")}>
          {shortUrl(p.url)}
        </a>
        <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          <span className="tabular-nums">
            Linked {p.citations} {p.citations === 1 ? "time" : "times"} in {p.answers} {p.answers === 1 ? "answer" : "answers"}
          </span>
          {p.is_self && <Badge>Your site</Badge>}
          {p.outreach && (
            <Badge tone="warn">
              <Icon name="mail" className="size-3" />
              Page to pitch
            </Badge>
          )}
        </div>
      </div>
      <div className="flex min-w-0 flex-col gap-1 sm:ml-auto sm:items-end">
        <PageMark check={p.check} />
        {p.check && p.check.brands.length > 0 && (
          <span className="flex flex-wrap gap-1 sm:justify-end">
            {p.check.competitors.map((b) => (
              <Badge key={b} tone="outline">
                {b}
              </Badge>
            ))}
            {others.map((b) => (
              <Badge key={b}>{b}</Badge>
            ))}
          </span>
        )}
      </div>
    </li>
  );
}
