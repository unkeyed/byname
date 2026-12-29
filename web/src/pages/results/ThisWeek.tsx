import { useEffect, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, type Change, type Costs, type Gap, type Grouping, type LeftOut, type OtherBrands, type QuestionSet, type ResultsFilter, type Run, type RunSummary, type SearchStatus, type Series, type SettingsView, type SocialMentionList, type SocialSettings, type Sources } from "../../api";
import { BrandMark } from "../../brandmark";
import { ChartTable, LineChart, LineKey, Sparkline, type ChartLine } from "../../charts";
import { nextCheckDay, nextCheckPhrase } from "../../checks";
import { useToast } from "../../components/Toaster";
import { money } from "../../money";
import { andList, fidelityInfo, lineKey, normalRange, normalRangeMin, palette, pct, rangeLabel, shortDay, useLabels, type NormalBand } from "../../lines";
import { sinceDay } from "../../format";
import { isOpen, keys, useChanges, useCosts, useLeftOut, useMe, useMentionHistory, useOtherBrands, useQuestions, useRuns, useSearchProviders, useSettings, useSocialSettings, useSurfaces } from "../../queries";
import { useEntity } from "../../routing";
import { Button, buttonClass, Card, CardHeader, cx, EmptyState, ErrorNote, Icon, MetricHeading, Pending, reportBody, scrollArea, ScrollX, useLoading, type IconName } from "../../ui";
import { runTime, useFilter, useView, type RangeID } from "../../view";
import { DailyChart } from "../search/DailyChart";
import { day, figureInfo, readyEngines, spanFrom, useSearchDaily } from "../search/model";
import { settingsPath as searchEnginesSettings } from "../search/Search";
import { AnalyticsActions } from "./AnalyticsActions";
import { useBrandActions } from "./AlsoNamed";
import { mentionsInCheck } from "./CompetitorChange";
import { useOpenEngine } from "./EngineDrawer";
import { Segmented, ViewHeader } from "./Header";
import { QuestionsTable } from "./QuestionsTable";
import { RunNowButton, runStatus, useCanRun } from "./RunNow";

/**
 * This week: what the latest check found, whether it is normal, and what to
 * do next. Every number and every to-do is built from data Byname holds; a
 * to-do with nothing behind it does not show.
 */
export function ThisWeek() {
  const settings = useSettings();
  const runs = useRuns();
  const canRun = useCanRun();
  const brand = settings.data?.brand.name || "your brand";
  const latest = runs.data?.[0];
  const answered = runs.data?.filter((r) => r.succeeded > 0 && (r.status === "completed" || r.status === "capped")) ?? [];
  const active = runs.data?.some(isOpen) ?? false;
  const interrupted = latest && !isOpen(latest) && latest.status !== "completed" ? latest : undefined;
  useLoading(settings.isPending);

  const checkIssue = interrupted && (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-surface border border-line bg-warn-soft px-4 py-3">
      <div className="min-w-0">
        <p className="text-sm font-semibold">Check #{interrupted.id} · {runStatus[interrupted.status].label}</p>
        <p className="mt-1 text-sm text-muted [overflow-wrap:anywhere]">{interrupted.error || "Some or all answers could not be collected."}</p>
      </div>
      <Link className={buttonClass({ size: "sm" })} to="/settings/checks">Check history</Link>
    </div>
  );
  let body;
  if (runs.isPending) body = <Pending />;
  else if (runs.isError && !runs.data) body = <ErrorNote error={runs.error} retry={runs.refetch} />;
  else if (!answered.length)
    body = (
      <div className="space-y-4">
        {checkIssue}
        <EmptyState
          illustrated={!interrupted}
          icon="alert"
          title={active ? "First check in progress" : interrupted ? "No results from the first check" : latest ? "No answers recorded yet" : "Your first check"}
          action={canRun ? <RunNowButton label={interrupted && !active ? "Retry check" : !latest ? "Start first check" : undefined} /> : undefined}
        >
          {active ? "Results appear here as soon as the check collects answers." : interrupted
            ? canRun ? "Review the check details, resolve the issue, then retry." : "Ask an editor or admin to review the check and retry."
            : canRun ? `See which AI apps name ${brand}, when they link to your site, and who they recommend instead.` : "An editor or admin can start the first check."}
        </EmptyState>
      </div>
    );
  else body = <div className="space-y-4">{checkIssue}<Week runs={answered} /></div>;

  return (
    <>
      <ViewHeader
        title="This week"
        range={false}
        scope={false}
        action={canRun && answered.length > 0 ? <RunNowButton /> : undefined}
      />
      <div className={reportBody}>
        <div className="report-width">
          {runs.isRefetchError && <ErrorNote error={runs.error} retry={runs.refetch} />}
          {body}
        </div>
      </div>
    </>
  );
}

/** The headline, recommendations and setup checks on This week. */
type WeekData = {
  settings: SettingsView;
  summary: RunSummary[];
  gaps: Gap[];
  sources: Sources | undefined;
  competitorGains: Item[];
  /** The brands the latest check named that you don't track. */
  others: OtherBrands | undefined;
  changes: Change[];
  social: SocialSettings | undefined;
  socialMentions: SocialMentionList | undefined;
  leftOut: LeftOut[] | undefined;
  questions: QuestionSet | null | undefined;
  costs: Costs | undefined;
  /** The search engines whose numbers are in, each with its own card. */
  searchEngines: SearchStatus[] | undefined;
  admin: boolean;
  canEdit: boolean;
};

function Week({ runs }: { runs: Run[] }) {
  const me = useMe();
  const { slug } = useEntity();
  const settings = useSettings();
  const { filter, by } = useFilter();
  const latestRun = runs[0].id;
  const priorRun = runs[1];
  const latestStart = runTime(runs[0]);
  const summary = useQuery({ queryKey: keys.summary({}), queryFn: ({ signal }) => api.metrics.summary({}, signal) });
  const gaps = useQuery({ queryKey: keys.gaps(latestRun), queryFn: ({ signal }) => api.gaps(latestRun, {}, signal) });
  const sources = useQuery({ queryKey: keys.sources(filter), queryFn: ({ signal }) => api.sources(filter, signal) });
  const mentionHistory = useMentionHistory(priorRun && runTime(priorRun));
  const others = useOtherBrands({ since: latestStart });
  const changes = useChanges();
  const social = useSocialSettings();
  const since = social.data ? sinceDay(7, social.data.time_zone) : undefined;
  const socialNew = useQuery({ queryKey: keys.socialMentions({ since, limit: 1 }), queryFn: () => api.social.mentions({ since, limit: 1 }), enabled: !!social.data?.enabled });
  const leftOut = useLeftOut();
  const questions = useQuestions();
  const costs = useCosts();
  const engines = useSearchProviders();
  const actionQueries = [gaps, sources, others, changes, social, ...(priorRun ? [mentionHistory] : []), ...(social.data?.enabled ? [socialNew] : [])];
  // Only wait for the headline. Setup and recommendation data can fill in
  // independently, and each chart and table has its own loading state.
  if (settings.isPending || summary.isPending) return <Pending />;
  if (!settings.data || !summary.data) {
    const failed = !settings.data ? settings : summary;
    return <ErrorNote error={failed.error} retry={failed.refetch} />;
  }
  const loadingActions = actionQueries.some((q) => q.isPending);
  const failedActions = actionQueries.filter((q) => q.isError);

  const d: WeekData = {
    settings: settings.data,
    summary: summary.data?.filter((r) => r.run_id <= latestRun) ?? [],
    gaps: gaps.data?.gaps ?? [],
    sources: sources.data,
    competitorGains: [],
    others: others.data,
    changes: changes.data ?? [],
    social: social.data,
    socialMentions: socialNew.data,
    leftOut: leftOut.data,
    questions: questions.data,
    costs: costs.data,
    searchEngines: engines.data && readyEngines(engines.data),
    admin: me.data?.role === "admin",
    canEdit: me.data?.scopes.includes("config:write") ?? false,
  };
  if (!mentionHistory.isError && mentionHistory.data && priorRun) {
    const before = mentionsInCheck(mentionHistory.data, priorRun.id);
    const after = mentionsInCheck(mentionHistory.data, latestRun);
    if (before.answered && after.answered) {
      d.competitorGains = [...after.brands.values()]
        .filter((b) => b.kind === "competitor")
        .map((b) => ({ ...b, gain: b.mentions - (before.brands.get(b.brand_id)?.mentions ?? 0) }))
        .filter((b) => b.gain >= 2)
        .sort((a, b) => b.gain - a.gain)
        .slice(0, 2)
        .map((b) => ({
          key: `gain-${b.brand_id}`,
          icon: "users",
          text: `${b.name} appeared in ${b.gain} more answers than last check.`,
          to: `/ai/competitors?competitor=${b.brand_id}&before=${priorRun.id}&after=${latestRun}`,
          action: "Compare mentions",
        }));
    }
  }
  const todos = todoRules.flatMap((rule) => rule(d));
  const setup = setupRules.flatMap((rule) => rule(d));
  const storageKey = me.data && `byname:next-actions:v1:${me.data.user_id}:${slug}`;

  return (
    <div className="space-y-4">
      {runs.length === 1 && <FirstResults settings={d.settings} />}
      <Headline d={d} latestRun={latestRun} />
      <div className="grid gap-4 min-[1180px]:grid-cols-[minmax(0,1.7fr)_minmax(21rem,1fr)]">
        <RatesCard filter={filter} by={by} through={latestRun} compact />
        <NextActions key={storageKey} storageKey={storageKey} items={todos} latestRun={latestRun} loading={loadingActions} schedule={<CheckSchedule d={d} />}
          empty={failedActions.length ? "Available results produced no recommendations." : gaps.data?.answered ? "You’re caught up. No opportunities from this check." : "This check has no scored answers to recommend changes from."}
          note={failedActions.length > 0 && (
            <div role="status" className="flex flex-wrap items-center gap-2 border-t border-line px-4 py-2 text-sm text-muted">
              Some recommendations couldn’t load.
              <Button size="sm" onClick={() => void Promise.all(failedActions.map((q) => q.refetch()))}>Retry</Button>
            </div>
          )} />
      </div>
      {setup.length > 0 && (
        <details className="rounded-surface border border-line bg-surface">
          <summary className="cursor-pointer px-4 py-3 text-sm font-semibold">Finish setting up <span className="ml-1 font-normal text-muted">· {setup.length} remaining</span></summary>
          <ItemList title="Setup checklist" items={setup} />
        </details>
      )}
      <div className={cx("grid grid-cols-1 gap-4", !!d.searchEngines?.length && "lg:grid-cols-2")}>
        <ShareCard filter={filter} />
        {d.searchEngines?.map((s) => (
          <SearchClicksCard key={s.provider} s={s} />
        ))}
      </div>
      <Card>
        <CardHeader title="Questions" description="Each question in each AI app in the latest check. Open one to see its history and read the answers." />
        <QuestionsTable run={runs[0]} filter={filter} />
      </Card>
    </div>
  );
}

function FirstResults({ settings: s }: { settings: SettingsView }) {
  return (
    <div className="flex items-start gap-3 rounded-surface border border-line bg-info-soft px-4 py-3 text-sm">
      <Icon name="sparkles" className="mt-0.5 size-4 text-info" />
      <p>
        <span className="font-semibold">Your first results are in.</span>{" "}
        {s.next_check ? `A second check runs ${nextCheckDay(s.next_check)} so you can see what moves.` : "Check again later to see what moves."} Until then, numbers have nothing to compare with, so
        nothing reads as up or down.
      </p>
    </div>
  );
}

/** The latest check and its three headline metrics. */
function Headline({ d, latestRun }: { d: WeekData; latestRun: number }) {
  const all = d.summary;
  const cur = all[all.length - 1];
  if (!cur) return <Card className="px-4 py-3 text-sm text-muted">The latest check has no answers that count in scores yet.</Card>;
  const domain = d.settings.brand.domains[0];
  return (
    <section aria-label="Latest check" className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted">
          <h2 className="font-medium text-fg">{cur.run_id === latestRun ? "Latest check" : "Latest scored check"}</h2>
          <Link className="font-mono text-2xs text-muted hover:text-accent hover:underline" to="/settings/checks">#{cur.run_id}</Link>
          <span>·</span>
          <time dateTime={cur.run_started_at}>{shortDay(cur.run_started_at)}</time>
          <span>·</span>
          <span>{cur.answered.toLocaleString()} scored {cur.answered === 1 ? "answer" : "answers"}</span>
        </div>
        <Link to="/settings/checks" className="hidden items-center gap-1 text-xs font-medium text-muted hover:text-accent sm:inline-flex">Check history <Icon name="right" className="size-3.5" /></Link>
      </div>
      <div className="grid grid-cols-1 max-md:divide-y max-md:divide-line max-md:rounded-surface max-md:border max-md:border-line max-md:bg-surface max-md:shadow-raised md:grid-cols-3 md:gap-4">
        <Score color="var(--series-1)" label="Named you" hint="How often an answer said your name." value={cur.mention_rate} detail={`${cur.mentioned} of ${cur.answered} answers`} history={all.map((r) => r.mention_rate)} confidence={cur.mention_band} />
        <Score
          color="var(--series-3)"
          label="Linked to your site"
          hint={`How often an answer linked to ${domain || "your site"}.`}
          value={cur.citation_rate}
          detail={`${cur.cited} of ${cur.answered} answers`}
          history={all.map((r) => r.citation_rate)}
          confidence={cur.citation_band}
        />
        <Score color="var(--series-4)" label="Share of mentions" hint="Of all the times AI named you or a competitor, how often it was you." value={cur.share} detail={`Of ${cur.mentions} mentions`} history={all.map((r) => r.share)} />
      </div>
    </section>
  );
}

/**
 * A metric with its normal range. A swing inside the range of the checks
 * before is called normal, because answers drift from check to check with
 * nothing changed; only a move outside it reads as up or down.
 */
function Score({ label, hint, value, detail, history, confidence, color }: {
  label: string;
  hint: string;
  value: number | null;
  detail: string;
  history: (number | null)[];
  confidence?: RunSummary["mention_band"];
  color: string;
}) {
  const earlier = history.slice(0, -1);
  const prev = [...earlier].reverse().find((v) => v != null);
  const band = normalRange(earlier);
  const below = value != null && band && value < band.low;
  const above = value != null && band && value > band.high;
  const moved = value != null && prev != null ? Math.round((value - prev) * 100) : null;
  const status = value == null ? "No score" : prev == null ? "First check" : !band ? "Building range"
    : below ? "Below normal" : above ? "Above normal" : "In range";
  const trend = history.slice(-12);

  return (
    <div className="group @container relative min-w-0 px-4 py-3 transition-colors hover:bg-header md:rounded-surface md:border md:border-line md:bg-surface md:py-4 md:shadow-raised md:hover:border-line-hover xl:px-5">
      <MetricHeading label={label}>
        <p className="mb-4 text-sm text-muted">{hint}</p>
        <div className="flex items-baseline gap-3">
          <span className="text-3xl font-semibold tabular-nums">{pct(value)}</span>
          <span className="text-sm text-muted">{detail}</span>
        </div>
        {value != null && (
          <div className="my-4 px-1">
            <RangeBar value={value} band={band} />
            <div className="mt-2 flex justify-between text-xs text-faint"><span>0%</span><span>100%</span></div>
          </div>
        )}
        <div className="space-y-2 text-sm text-muted">
          {value == null ? <p>No answers counted toward this score.</p> : (
            <>
              {band ? (
                <p><strong className="font-medium text-fg">{status}.</strong> The shaded range is {rangeLabel(band)}, based on the previous {band.checks} scored checks.</p>
              ) : <p>{prev == null && "This is your first score. "}Your normal range appears after {normalRangeMin + 1} scored checks.</p>}
              {moved != null && <p>{moved === 0 ? "Same as the last scored check." : `${Math.abs(moved)} percentage ${Math.abs(moved) === 1 ? "point" : "points"} ${moved > 0 ? "higher" : "lower"} than the last scored check (${pct(prev)}).`}</p>}
              {confidence && <p>The 95% confidence interval for this check is {pct(confidence.low)} to {pct(confidence.high)}.</p>}
            </>
          )}
        </div>
      </MetricHeading>
      <div className="mt-1 flex items-center justify-between gap-2 md:mt-3">
        <span className="text-[1.875rem] leading-none font-medium tracking-[-0.055em] tabular-nums md:text-[2.5rem] xl:text-[2.75rem]">{pct(value)}</span>
        {trend.filter((v) => v != null).length > 1 && <Sparkline values={trend} color={color} className="h-8 w-auto max-w-[47%] md:h-11" />}
      </div>
      <div className="mt-1 flex flex-wrap items-center justify-between gap-x-1 gap-y-1 text-xs text-muted @max-[15rem]:flex-col @max-[15rem]:items-start md:mt-3">
        <span>{detail}</span>
        <span className={cx("inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-2xs font-medium",
          below ? "bg-danger-soft text-danger" : above ? "bg-success-soft text-success" : "bg-subtle text-muted")}>
          {(above || below) && <Icon name={above ? "rising" : "falling"} className="size-3.5" />}
          {status}
        </span>
      </div>
    </div>
  );
}

/** 0 to 100% with the normal range shaded and the latest value marked. */
function RangeBar({ value, band }: { value: number | null; band: NormalBand | null }) {
  return (
    <div className="relative my-1 h-1.5 rounded-full bg-subtle" aria-hidden="true">
      {band && <div className="absolute inset-y-0 rounded-full bg-accent/35" style={{ left: `${Math.min(band.low * 100, 99)}%`, width: `${Math.max((band.high - band.low) * 100, 1)}%` }} />}
      {value != null && <div className="absolute top-1/2 size-3.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-surface bg-accent shadow-button" style={{ left: `${value * 100}%` }} />}
    </div>
  );
}

/** A to-do. track is a brand you don't track, shown with its logo and a Track button. */
type Item = { key: string; icon: IconName; text: string; to: string; action: string; track?: { id: number; name: string } };

/** Actions outside a check carry their own revision so a new check doesn't bring them back. */
type NextAction = Item & { revision?: string };

const quote = (s: string) => `“${s.length > 70 ? `${s.slice(0, 68).trimEnd()}…` : s}”`;

/** Each rule turns data into to-dos, or none when there is nothing behind it. Order is the order shown. */
const todoRules: ((d: WeekData) => NextAction[])[] = [
  (d) => {
    const never = d.gaps.filter((g) => g.named === 0 && g.question.counts_in_scores);
    const shown: Item[] = never.slice(0, 3).map((g) => {
      const answer = g.pairs.find((p) => p.missed_answer_id)?.missed_answer_id;
      const samplesNamedYou = g.pairs.some((p) => p.named_answers > 0);
      return {
        key: `never-${g.question.id}`,
        icon: "alert",
        text: `No AI app ${samplesNamedYou ? "consistently " : ""}named you for ${quote(g.question.text)}${/[?!.]$/.test(g.question.text.trimEnd()) ? "" : "."}${g.named_on_miss.length ? ` They named ${andList(g.named_on_miss.slice(0, 3))}.` : ""}`,
        to: `/?q=${g.question.id}${answer ? `&qa=${answer}&qv=raw` : ""}`,
        action: answer ? "Read a missed answer" : "View question",
      };
    });
    if (never.length > 3) shown.push({ key: "never-more", icon: "alert", text: `${never.length - 3} more ${never.length === 4 ? "question" : "questions"} where no AI app consistently named you.`, to: "/ai/missed", action: "See all missed questions" });
    return shown;
  },
  (d) => {
    const n = d.sources?.pages.filter((p) => p.outreach).length ?? 0;
    if (!n) return [];
    return [{ key: "pitch", icon: "mail", text: `${d.sources && d.sources.pages.length < d.sources.page_count ? `Among the top ${d.sources.pages.length} cited pages, ` : ""}${n} cited ${n === 1 ? "page mentions" : "pages mention"} a competitor but leave${n === 1 ? "s" : ""} you out.`, to: "/ai/sources?only=outreach", action: "See pages to pitch" }];
  },
  (d) => d.competitorGains,
  (d) => {
    // Named in at least 3 answers and a fifth of the check: often enough that you likely compete with it.
    const o = d.others;
    if (!o) return [];
    const often = Math.max(3, Math.ceil(o.answered / 5));
    return o.brands
      .filter((b) => b.latest >= often)
      .slice(0, 2)
      .map((b) => ({
        key: `other-${b.brand_id}`,
        icon: "users" as const,
        text: `${b.name} was named in ${b.latest} ${b.latest === 1 ? "answer" : "answers"} and you don't track it.`,
        to: "/ai/competitors#also-named",
        action: "See other brands",
        track: { id: b.brand_id, name: b.name },
      }));
  },
  (d) => {
    const today = new Date().toISOString().slice(0, 10);
    const soon = new Date(Date.now() + 7 * 86_400_000).toISOString().slice(0, 10);
    const weekAgo = new Date(Date.now() - 7 * 86_400_000).toISOString().slice(0, 10);
    const page = (c: Change) => c.url.replace(/^https?:\/\/[^/]+/, "") || "/";
    return d.changes.flatMap((c): NextAction[] => {
      const to = `/search/site-changes?chg=${c.id}`;
      if (c.final && c.final.read_on >= weekAgo) return [{ key: `chg-${c.id}`, revision: `final-${c.final.read_on}`, icon: "pencil", text: `The final result for your change to ${page(c)} is in.`, to, action: "See the result" }];
      if (c.interim && c.interim.read_on >= weekAgo) return [{ key: `chg-${c.id}`, revision: `interim-${c.interim.read_on}`, icon: "pencil", text: `The first result for your change to ${page(c)} is in.`, to, action: "See the result" }];
      if (!c.verdict && c.verdict_on && c.verdict_on >= today && c.verdict_on <= soon) return [{ key: `chg-${c.id}`, revision: `due-${c.verdict_on}`, icon: "pencil", text: `The final result for your change to ${page(c)} is due ${shortDay(c.verdict_on)}.`, to, action: "See the change" }];
      return [];
    });
  },
  (d) => {
    const latest = d.socialMentions?.mentions[0];
    const count = d.socialMentions?.total ?? 0;
    if (!d.social?.enabled || !latest || count === 0) return [];
    return [{ key: "social", revision: String(latest.id), icon: "message", text: `${count} relevant social ${count === 1 ? "mention" : "mentions"} in the last 7 days.`, to: "/social?since=7d#mentions", action: count === 1 ? "Read it" : "Read them" }];
  },
];

function readSeenActions(storageKey?: string): Record<string, string> {
  if (!storageKey) return {};
  try {
    const stored = JSON.parse(localStorage.getItem(storageKey) ?? "{}");
    return stored && typeof stored === "object" && !Array.isArray(stored) ? stored : {};
  } catch {
    return {};
  }
}

function NextActions({ items, latestRun, storageKey, loading, empty, note, schedule }: {
  items: NextAction[];
  latestRun: number;
  storageKey?: string;
  loading: boolean;
  empty: string;
  note?: ReactNode;
  schedule: ReactNode;
}) {
  const toast = useToast();
  const [showAll, setShowAll] = useState(false);
  const [seen, setSeen] = useState(() => readSeenActions(storageKey));
  useEffect(() => {
    if (!storageKey) return;
    const sync = (event: StorageEvent) => {
      if (event.key === storageKey || event.key === null) setSeen(readSeenActions(storageKey));
    };
    window.addEventListener("storage", sync);
    return () => window.removeEventListener("storage", sync);
  }, [storageKey]);

  const revision = (item: NextAction) => item.revision ?? String(latestRun);
  const unseen = items.filter((item) => seen[item.key] !== revision(item));
  const markSeen = (actions: NextAction[]) => {
    if (!storageKey) return;
    const next = { ...readSeenActions(storageKey), ...Object.fromEntries(actions.map((item) => [item.key, revision(item)])) };
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
      setSeen(next);
    } catch {
      toast("This browser couldn’t save which actions you’ve seen.", "error");
    }
  };

  const canMarkAll = Boolean(storageKey) && unseen.length > 1;
  // When the list is short, the schedule fits under it beside the chart.
  return (
    <div className={unseen.length < 3 ? "flex min-w-0 flex-col gap-4" : "contents"}>
      <ItemList
        title="Next actions"
        count={unseen.length}
        items={showAll ? unseen : unseen.slice(0, 3)}
        empty={loading ? "Checking for recommendations…" : items.length > 0 ? "You’re caught up. You’ve seen all available actions." : empty}
        note={note}
        onSeen={storageKey ? (item) => markSeen([item]) : undefined}
        action={canMarkAll && (
          <Button size="sm" variant="ghost" onClick={() => markSeen(unseen)}>
            <Icon name="check" className="size-3.5" />Mark all as seen
          </Button>
        )}
        footer={unseen.length > 3 && (
          <button type="button" className="mt-auto flex min-h-11 w-full items-center justify-center gap-1.5 rounded-b-surface border-t border-line text-xs font-medium text-muted hover:bg-header hover:text-fg"
            onClick={() => setShowAll(!showAll)} aria-expanded={showAll}>
            {showAll ? "Show fewer" : `See all ${unseen.length}`} <Icon name={showAll ? "up" : "down"} className="size-3.5" />
          </button>
        )}
      />
      {schedule}
    </div>
  );
}

/** Setup that makes the numbers better, shown until each is done. */
const setupRules: ((d: WeekData) => Item[])[] = [
  (d) =>
    d.searchEngines?.length === 0 && d.admin
      ? [
          {
            key: "search",
            icon: "plug",
            text: "Connect a search engine. Google Search Console and Bing Webmaster Tools are free reports of how often your site shows up in their results and how many people click, to see next to your AI results.",
            to: searchEnginesSettings,
            action: "Connect one",
          },
        ]
      : [],
  (d) =>
    d.social?.enabled && d.leftOut?.length === 0 && d.canEdit
      ? [{ key: "left-out", icon: "users", text: "Your team's own posts count as mentions. Leave out your team and company accounts so you see what other people say.", to: "/settings/social#left-out", action: "Leave out accounts" }]
      : [],
  (d) =>
    d.settings.spend_cap_month_usd == null && d.canEdit
      ? [
          {
            key: "cap",
            icon: "key",
            text: `Add a monthly spend cap, so checks and social searches stop when they reach it.${d.costs ? ` You can expect ${money(d.costs.month_estimate_usd, "about")} a month.` : ""}`,
            to: "/settings/schedule",
            action: "Add a cap",
          },
        ]
      : [],
  (d) => {
    const brand = d.settings.brand.name || "your brand";
    const naming = d.questions?.questions.filter((q) => q.names_brand && !q.count_in_scores) ?? [];
    if (!naming.length || !d.canEdit) return [];
    const first = naming[0];
    return [
      {
        key: "naming",
        icon: "pencil",
        text: `${quote(first.text)}${naming.length > 1 ? ` and ${naming.length - 1} more` : ""} ${naming.length > 1 ? "name" : "names"} ${brand}, so AI names you because you asked, and ${naming.length > 1 ? "they are" : "it is"} left out of your scores. Rewrite ${naming.length > 1 ? "them" : "it"} the way a buyer who hasn't heard of you would ask.`,
        to: "/settings/questions",
        action: "Edit questions",
      },
    ];
  },
];

function ItemList({ title, count, items, empty, note, action, footer, onSeen }: {
  title: string;
  count?: number;
  items: Item[];
  empty?: string;
  note?: ReactNode;
  action?: ReactNode;
  footer?: ReactNode;
  onSeen?: (item: Item) => void;
}) {
  const actions = useBrandActions();
  const canEdit = useMe().data?.scopes.includes("config:write") ?? false;
  return (
    <Card className="flex flex-1 flex-col">
      <div className="flex min-h-16 flex-wrap items-center justify-between gap-1 py-2 pr-2 pl-4">
        <h2 className="flex items-center gap-2 text-base font-semibold tracking-tight">
          {title}
          {!!count && <span className="rounded-full bg-accent-soft px-2 text-xs font-medium text-accent tabular-nums">{count}</span>}
        </h2>
        {action}
      </div>
      {items.length === 0 ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 border-t border-line px-6 py-8 text-center text-sm text-balance text-muted">
          <span className="grid size-10 place-items-center rounded-full bg-success-soft text-success"><Icon name="check" className="size-5" /></span>
          <p role="status">{empty}</p>
        </div>
      ) : (
        <ul className="flex flex-1 flex-col divide-y divide-line border-t border-line">
          {items.map((it) => (
            <li key={it.key} className="flex flex-1 items-start gap-3 px-4 pt-4 pb-2 md:pb-3">
              {it.track ? <BrandMark id={it.track.id} name={it.track.name} size={30} /> : (
                <span className={cx("grid size-8 shrink-0 place-items-center rounded-control",
                  it.icon === "alert" ? "bg-warn-soft text-warn" : it.icon === "users" ? "bg-subtle text-muted" : "bg-accent-soft text-accent")}>
                  <Icon name={it.icon} />
                </span>
              )}
              <div className="min-w-0 flex-1 text-sm">
                <p className="[overflow-wrap:anywhere]">{it.text}</p>
                <div className="flex flex-wrap items-center gap-x-4 md:mt-1.5">
                  <Link to={it.to} className="inline-flex min-h-11 items-center gap-1 text-xs font-medium text-accent hover:underline md:min-h-6">
                    {it.action}
                    <Icon name="arrow" className="size-3.5" />
                  </Link>
                  {it.track && canEdit && (
                    <button
                      type="button"
                      disabled={actions.track.isPending}
                      onClick={() => actions.track.mutate(it.track!.id)}
                      aria-label={`Track ${it.track.name} as a competitor`}
                      className="inline-flex h-11 items-center gap-1 text-xs font-medium text-fg hover:underline disabled:opacity-50 md:h-auto md:pt-1"
                    >
                      <Icon name="plus" className="size-3" />
                      Track
                    </button>
                  )}
                  {onSeen && (
                    <button type="button" onClick={() => onSeen(it)} aria-label={`Mark as seen: ${it.text}`} className="inline-flex min-h-11 items-center gap-1 text-xs text-muted hover:text-fg hover:underline md:min-h-6">
                      <Icon name="check" className="size-3" />
                      Mark as seen
                    </button>
                  )}
                </div>
              </div>
            </li>
          ))}
        </ul>
      )}
      {note}
      {footer}
      {items.some((it) => it.track) && (
        <div className="min-h-5 px-4 pb-2">
          <ErrorNote error={actions.track.error} />
        </div>
      )}
    </Card>
  );
}

/** When the next check runs, and this month's spend against the cap. */
function CheckSchedule({ d }: { d: WeekData }) {
  const s = d.settings;
  const m = d.costs?.month;
  return (
    <div className="@container col-span-full rounded-surface border border-line bg-surface text-xs text-muted shadow-raised">
      <div className="flex flex-col gap-x-5 gap-y-3 px-4 py-4 @3xl:flex-row @3xl:flex-wrap @3xl:items-center @3xl:py-3">
        <span className="@max-3xl:text-sm">
          <Icon name="clock" className="mr-1.5 inline size-4 align-[-3px] text-faint" />
          Next check{" "}
          <span className="font-medium text-fg">{s.checks_paused ? "paused" : s.next_check ? nextCheckPhrase(s.next_check) : "not scheduled yet"}</span>
        </span>
        {m && (
          <div className="tabular-nums @max-3xl:border-t @max-3xl:border-line @max-3xl:pt-3">
            Spent <span className="font-medium text-fg">{money(m.spent_usd)}</span>
            {m.cap_usd != null ? ` of your ${money(m.cap_usd)} cap` : ""} this month
            {m.cap_usd != null && m.cap_usd > 0 && (
              <div aria-hidden="true" className="my-2 h-1.5 overflow-hidden rounded-full bg-subtle-strong @3xl:hidden">
                <div className={cx("h-full rounded-full", m.spent_usd >= m.cap_usd ? "bg-warn" : "bg-accent")} style={{ width: `${Math.min(100, m.spent_usd / m.cap_usd * 100)}%` }} />
              </div>
            )}
            {d.costs && <><span className="@max-3xl:hidden">, </span><span className="@max-3xl:mt-1 @max-3xl:block @max-3xl:first-letter:uppercase">{money(d.costs.month_estimate_usd, "about")} expected</span></>}
          </div>
        )}
        <Link to="/settings/schedule" className="inline-flex min-h-11 items-center gap-1 font-medium text-fg hover:underline md:min-h-0 @3xl:ml-auto">
          Schedule and spending <Icon name="right" className="size-3" />
        </Link>
      </div>
    </div>
  );
}

/** Spans for the date range presets; the newest check alone maps to the 28-day headline window. */
const searchSpan: Record<RangeID, number> = { latest: 28, "7d": 7, "14d": 14, "30d": 30, "90d": 90, all: 480 };

/** One search engine's clicks per day over the page's range, for an engine whose numbers are in. */
function SearchClicksCard({ s }: { s: SearchStatus }) {
  const { range } = useFilter();
  const from = spanFrom(s, searchSpan[range]);
  const daily = useSearchDaily(s, from);
  const clicks = figureInfo(s.title).clicks.hint;
  let body;
  if (daily.isPending) body = <Pending />;
  else if (daily.isError) body = <div className="px-4 pb-4"><ErrorNote error={daily.error} retry={daily.refetch} /></div>;
  else
    body = (
      <div className={cx(daily.isPlaceholderData && "opacity-60")}>
        <DailyChart engine={s.title} days={daily.data.days} from={from} latestFinal={daily.data.latest_final_day} show={["clicks"]} height={200} />
      </div>
    );
  const partial = !s.latest_final_day ? ` ${s.title} is still counting the first reporting period.` : s.partial_days.length > 0 ? ` Days after ${day(daily.data?.latest_final_day ?? s.latest_final_day)} are still being counted by ${s.title}.` : "";
  return (
    <Card className="min-w-0">
      <CardHeader title={`${s.title} clicks`} description={`${clicks}${partial}`}>
        <Link to={`/search/traffic?provider=${s.provider}`} className="inline-flex h-11 shrink-0 items-center gap-1 text-xs font-medium text-muted hover:text-fg md:h-auto">
          Traffic <Icon name="right" className="size-3" />
        </Link>
      </CardHeader>
      {body}
    </Card>
  );
}

function RatesCard({ filter, by, compact = false, through }: { filter: ResultsFilter; by: Grouping; compact?: boolean; through?: number }) {
  const view = useView();
  const settings = useSettings();
  const next = settings.data?.next_check;
  const openEngine = useOpenEngine();
  const surfaces = useSurfaces();
  const labels = useLabels(surfaces.data);
  const color = palette(surfaces.data);
  const [highlighted, setHighlighted] = useState<string>();
  const metric = view.get("metric") === "citation" ? "citation" : "mention";
  const rates = useQuery({ queryKey: keys.rates(filter, by), queryFn: ({ signal }) => api.metrics.rates(filter, by, signal) });
  const rangeLabel = filter.since ? `Since ${shortDay(filter.since)}` : "All time";
  const scope = [rangeLabel, filter.surface ? labels.surfaceTitle(filter.surface) : "All AI apps", filter.model || (by === "pair" ? "By model" : "By AI app")].join(" · ");

  let body;
  if (rates.isPending) body = <Pending />;
  else if (rates.isError) body = <ErrorNote error={rates.error} retry={rates.refetch} />;
  else {
    const runIDs = [...new Set(rates.data.flatMap((s) => s.points.map((p) => p.run_id)))].filter((id) => through == null || id <= through).sort((a, b) => a - b);
    const at = new Map(rates.data.flatMap((s) => s.points.map((p) => [p.run_id, p.run_started_at] as const)));
    const xs = runIDs.map((id) => ({ key: String(id), label: shortDay(at.get(id)!), title: `Check #${id}, ${shortDay(at.get(id)!)}` }));
    const lines: (ChartLine & { fidelity: keyof typeof fidelityInfo; latest: number | null; models: string[]; series: Series })[] = rates.data.map((s) => {
      const byRun = new Map(s.points.map((p) => [p.run_id, metric === "mention" ? p.mention_rate : p.citation_rate]));
      const values = runIDs.map((id) => byRun.get(id) ?? null);
      return {
        key: lineKey(s),
        label: labels.line(s.pair, s.models),
        color: color(s.pair),
        approx: s.fidelity === "approximation",
        values,
        fidelity: s.fidelity,
        latest: values.reduce<number | null>((l, v) => (v == null ? l : v), null),
        models: s.models,
        series: s,
      };
    });
    body =
      runIDs.length === 0 ? (
        <p className="px-4 py-10 text-center text-sm text-muted">No answers in this range.</p>
      ) : (
        <div className={cx("grid grid-cols-[minmax(0,1fr)] gap-4 px-4 pb-4", !compact && "lg:grid-cols-[minmax(0,1fr)_16rem]", rates.isPlaceholderData && "opacity-60")}>
          {xs.length === 1 && (
            <p className={cx("order-last text-xs text-muted", !compact && "lg:col-span-2")}>
              One check so far, so each AI app is a single dot. Lines start after your second check{next ? `, ${nextCheckDay(next)}` : ""}.
            </p>
          )}
          <LineChart highlighted={highlighted} height={compact ? 215 : 300} xs={xs} lines={lines} format={(v) => pct(v)} label={`${metric === "mention" ? "Named you" : "Linked to your site"} per check, one line per ${by === "surface" ? "AI app" : "AI app and model"}`} />
          <ul aria-label="AI apps, with each one's latest value. Open one for its detail." className={cx("-mx-1.5 self-start text-xs", compact ? "grid gap-x-3 sm:grid-cols-2" : "space-y-1 lg:max-h-76", scrollArea)}>
            {lines.map((l) => (
              <li key={l.key}>
                <button type="button" onClick={() => openEngine(l.series)}
                  onFocus={() => setHighlighted(l.key)} onBlur={() => setHighlighted(undefined)}
                  onPointerEnter={() => setHighlighted(l.key)} onPointerLeave={() => setHighlighted(undefined)}
                  title={`${l.models.length ? `${l.models.join(", ")}. ` : ""}Open ${l.label}`} className="flex min-h-11 w-full items-center gap-2 rounded-control px-2 py-1.5 text-left hover:bg-subtle focus-visible:bg-subtle">
                  <LineKey color={l.color} dashed={l.approx} />
                  <span className="min-w-0 flex-1">
                    <span className="block text-sm font-medium [overflow-wrap:anywhere]">{l.label}</span>
                    <span className={cx("block", l.approx ? "text-warn" : "text-faint")}>{fidelityInfo[l.fidelity].label}</span>
                  </span>
                  <span className="text-sm font-semibold tabular-nums">{pct(l.latest)}</span>
                  <Icon name="right" className="size-3.5 text-faint" />
                </button>
              </li>
            ))}
          </ul>
          <ChartTable className={cx(!compact && "lg:col-span-2")}>
            <div className="mt-2">
              <ScrollX label="rates table">
                <table className="w-full min-w-max text-left tabular-nums">
                  <thead className="text-muted">
                    <tr>
                      <th className="sticky left-0 bg-surface py-1 pr-4 font-medium">AI app</th>
                      {xs.map((x) => (
                        <th key={x.key} className="py-1 pr-4 font-medium" title={x.title}>
                          {x.label}
                        </th>
                      ))}
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-line">
                    {lines.map((l) => (
                      <tr key={l.key}>
                        <td data-sticky className="sticky left-0 max-w-48 bg-surface py-1 pr-4">
                          {l.label} <span className="text-faint">({fidelityInfo[l.fidelity].label})</span>
                        </td>
                        {l.values.map((v, i) => (
                          <td key={i} className="py-1 pr-4">
                            {pct(v)}
                          </td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </ScrollX>
            </div>
          </ChartTable>
        </div>
      );
  }

  return (
    <Card className="self-start">
      <CardHeader
        title="AI visibility over time"
        description={compact ? rangeLabel : "Dashed lines indicate stand-in answers. Select an app for details."}
      >
        {compact && <Link to={`/ai/visibility${view.filterSearch()}`} className={buttonClass({ variant: "ghost", size: "sm" })}>Explore trends <Icon name="right" className="size-3" /></Link>}
        {!compact && <AnalyticsActions page="visibility" scope={scope} csv={rates.data && !rates.isPlaceholderData ? {
          headers: ["Check", "Date", "AI app", "Model", "Answer type", "Answers", "Mentions", "Citations", "Mention rate", "Citation rate"],
          rows: rates.data.flatMap((s) => s.points.map((p) => [p.run_id, p.run_started_at, labels.surfaceTitle(s.pair.surface), s.pair.model || s.models.join(", "), s.fidelity, p.answered, p.mentioned, p.cited, p.mention_rate, p.citation_rate])),
        } : undefined} />}
        <Segmented size="sm" label="Measure" value={metric} options={[{ id: "mention", label: "Named you" }, { id: "citation", label: "Linked" }]} onChange={(v) => view.set({ metric: v })} />
      </CardHeader>
      {body}
    </Card>
  );
}

export function Visibility() {
  const { filter, by, ready, latestError, retry } = useFilter();
  return (
    <>
      <ViewHeader title="Visibility" grouping />
      <div className={reportBody}>
        <div className="report-width space-y-4">
          {latestError ? <ErrorNote error={latestError} retry={retry} /> : ready ? <><RatesCard filter={filter} by={by} /><ShareCard filter={filter} /></> : <Pending />}
        </div>
      </div>
    </>
  );
}

function ShareCard({ filter }: { filter: ResultsFilter }) {
  const view = useView();
  const comp = useQuery({ queryKey: keys.competitors(filter, "surface"), queryFn: ({ signal }) => api.metrics.competitors(filter, "surface", signal) });
  if (comp.isPending) return <Pending />;
  if (comp.isError) return <ErrorNote error={comp.error} retry={comp.refetch} />;
  const self = comp.data.brands.find((b) => b.kind === "self");
  const top = comp.data.brands.filter((b) => b.mentions > 0).slice(0, 6);
  if (self && !top.includes(self)) top.push(self);
  const max = Math.max(...top.map((b) => b.share), 0.01);
  return (
    <Card>
      <CardHeader title="Share of mentions" description={`${comp.data.mentions.toLocaleString()} mentions over ${comp.data.runs} ${comp.data.runs === 1 ? "check" : "checks"}. Technologies are left out.`}>
        <Link to={`/ai/competitors${view.filterSearch()}`} className="inline-flex h-11 shrink-0 items-center gap-1 text-xs font-medium text-muted hover:text-fg md:h-auto">
          Competitors <Icon name="right" className="size-3" />
        </Link>
      </CardHeader>
      {top.length === 0 ? (
        <p className="px-4 pb-6 text-sm text-muted">No brand was named in this range.</p>
      ) : (
        <ul className="space-y-3 px-4 pb-5">
          {top.map((b) => (
            <li key={b.brand_id} className="grid grid-cols-[minmax(0,1fr)_3rem] items-center gap-x-3 gap-y-1 text-xs sm:grid-cols-[minmax(6rem,10rem)_minmax(0,1fr)_3rem]">
              <span className={cx("flex min-w-0 items-center gap-1.5", b.kind === "self" ? "font-semibold" : "text-muted")}>
                <BrandMark id={b.brand_id} name={b.name} size={22} />
                <span className="truncate">
                  {b.name}
                  {b.kind === "self" && " (you)"}
                </span>
              </span>
              <span className="col-span-2 row-start-2 h-2 rounded-full bg-subtle sm:col-span-1 sm:row-start-auto">
                <span className="block h-2 rounded-full" style={{ width: `${(b.share / max) * 100}%`, background: b.kind === "self" ? "var(--you)" : "var(--line-hover)" }} />
              </span>
              <span className="col-start-2 row-start-1 text-right font-medium tabular-nums sm:col-start-auto sm:row-start-auto">{pct(b.share)}</span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
