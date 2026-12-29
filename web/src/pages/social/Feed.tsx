import { useEffect, useState } from "react";
import { Link, useLocation } from "react-router";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api, type SocialCounts, type SocialDecision, type SocialMention, type SocialReview, type SocialSettings, type SocialStatus } from "../../api";
import { useDebounced } from "../../config/naming";
import { keys, useCan, useIsAdmin, useSocialMentions } from "../../queries";
import { Button, buttonClass, Card, cx, EmptyState, ErrorNote, Icon, inputClass, Pending, RelativeTime, selectClass, useMedia } from "../../ui";
import { sinceDay } from "../../format";
import { useView } from "../../view";
import { AnalyticsActions } from "../results/AnalyticsActions";
import { MatchingButton, matchingSummary } from "./Matching";
import { MentionRow } from "./MentionRow";
import { filtersPath, formatCount, mentionDateSource, networkOrder, networks, settingsPath, tregPath } from "./model";

const pageSize = 25;
const periods = [7, 30, 90];
const labels = { relevant: "Relevant", possible: "Name only", hidden: "Hidden" };
const statuses = Object.keys(labels) as SocialStatus[];

function count(c: SocialCounts, status: SocialStatus) {
  return status === "relevant" ? c.total : status === "possible" ? c.possible : c.hidden - c.possible;
}

export function Feed({ settings: s }: { settings: SocialSettings }) {
  const view = useView();
  const { hash } = useLocation();
  const canEdit = useCan("config:write");
  const tab = statuses.find((v) => view.get("tab") === v) ?? (view.get("hidden") === "yes" ? "hidden" : "relevant");
  const network = networkOrder.find((n) => n === view.get("network"));
  const sort = view.get("sort") === "engagement" ? "engagement" : "newest";
  const days = periods.find((days) => view.get("since") === `${days}d`);
  const since = days ? sinceDay(days, s.time_zone) : undefined;
  const narrow = useMedia("(max-width: 389px)");
  const typed = view.get("search");
  const search = useDebounced(typed.trim(), 250);
  const n = Number(view.get("page"));
  const page = Number.isSafeInteger(n) && Number.isSafeInteger(n * pageSize) ? Math.max(1, n) : 1;
  const offset = (page - 1) * pageSize;
  const query = useSocialMentions({ status: tab, search, network, since, limit: pageSize, offset, sort });
  const list = query.data;
  const total = list ? count(list, tab) : 0;
  const filtered = !!(search || network || days);
  const [showFilters, setShowFilters] = useState(false);
  const filterCount = Number(!!network) + Number(!!days) + Number(sort === "engagement");
  const statusNote = tab === "relevant" ? matchingSummary(s.matching)
    : tab === "possible" ? "These posts match a search term but lack supporting context. They stay out of your totals and digests unless you keep them."
    : "Your team hid these posts or excluded them with a rule. Removing a rule restores automatic matching and past decisions.";
  const switchTab = (status: SocialStatus) => view.set({ tab: status === "relevant" ? null : status, hidden: null, page: null });
  const clear = () => view.set({ network: null, search: null, since: null, page: null });

  const qc = useQueryClient();
  const [selected, setSelected] = useState<number[] | null>(null);
  const [undo, setUndo] = useState<{ previous: SocialReview[]; message: string } | null>(null);
  const review = useMutation({
    mutationFn: api.social.review,
    onSuccess: async () => {
      setSelected(null);
      await qc.invalidateQueries({ queryKey: keys.social });
    },
  });
  const decide = (items: SocialMention[], decision: SocialDecision) => {
    const previous = items.filter((m) => m.decision !== decision).map((m) => ({ id: m.id, decision: m.decision }));
    if (!previous.length) return;
    const action = decision === "hide" ? "Hidden" : decision === "keep" ? "Kept" : "Reset";
    review.mutate(previous.map(({ id }) => ({ id, decision })), {
      onSuccess: () => setUndo({ previous, message: `${action} ${previous.length} ${previous.length === 1 ? "post" : "posts"}.` }),
    });
  };
  const eligible = list?.mentions.filter((m) => !m.left_out_as && !m.filtered_by) ?? [];
  const chosen = eligible.filter((m) => selected?.includes(m.id));
  const busy = review.isPending || search !== typed.trim();
  useEffect(() => {
    if (!undo) return;
    const timer = window.setTimeout(() => setUndo(null), 12000);
    return () => window.clearTimeout(timer);
  }, [undo]);
  useEffect(() => setSelected(null), [tab, network, since, sort, typed, page]);
  useEffect(() => {
    if (hash === "#mentions" && !query.isPending) document.getElementById("mentions")?.scrollIntoView({ block: "start" });
  }, [hash, query.isPending]);
  useEffect(() => {
    // Reviewing the last item on a page can remove that page entirely.
    if (list && page > 1 && !list.mentions.length && !query.isFetching) {
      view.set({ page: total <= pageSize ? null : Math.ceil(total / pageSize) });
    }
  }, [page, list, total, query.isFetching]);
  const changePage = (next: number) => {
    view.set({ page: next === 1 ? null : next });
    document.getElementById("mentions")?.scrollIntoView({ block: "start" });
  };

  return (
    <section id="mentions" className="scroll-mt-3">
      <Card>
        <div className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 px-4 py-3">
          <h2 className="text-base font-semibold tracking-tight max-[360px]:text-sm">Mentions</h2>
          <p className="col-span-2 text-xs text-muted [overflow-wrap:anywhere] md:col-span-1 md:col-start-1 md:row-start-2 md:mt-0.5">
            {s.terms.join(" · ") || "No search terms"}{" "}
            {!s.enabled ? "· Paused" : s.last_fetch_at ? <>· Last searched <RelativeTime iso={s.last_fetch_at} /></> : null}
          </p>
          <div className="col-start-2 row-start-1 flex items-center gap-1 md:row-[1/3]">
            <MatchingButton matching={s.matching} />
            <AnalyticsActions
              page="social-mentions" exportLabel="Export this page"
              scope={[labels[tab], since ? `Since ${since}` : "All time", network || "All networks", search, sort, `Page ${page}`].filter(Boolean).join(" · ")}
              csv={list && !busy ? {
                headers: ["Date", "Network", "Author", "Post", "URL", "Engagement", "Status", "Reason", "Decision", "Search term", "Date source"],
                rows: list.mentions.map((m) => [m.posted_at, m.network, m.author_handle || m.author_name, m.text, m.url, m.engagement.total, m.status, m.reason, m.decision, m.term, mentionDateSource(m)]),
              } : undefined}
            />
          </div>
        </div>
        <div className="flex items-center justify-between gap-x-4 border-b border-line px-4">
          <div className="flex min-w-0 flex-1 gap-x-3 sm:gap-x-6" role="group" aria-label="Mention relevance">
            {statuses.map((status) => (
              <button key={status} type="button" aria-pressed={tab === status} onClick={() => switchTab(status)}
                className={cx("flex min-h-11 min-w-0 flex-wrap items-center justify-center gap-x-1.5 border-b-2 py-2 text-xs font-medium sm:text-sm", tab === status ? "border-accent text-accent" : "border-transparent text-muted hover:text-fg")}>
                {labels[status]}
                <span className={cx("rounded-inner px-1.5 py-0.5 text-xs tabular-nums", tab === status ? "bg-accent-soft" : "bg-subtle")}>
                  {list ? formatCount(count(list, status)) : "–"}
                </span>
              </button>
            ))}
          </div>
          <Link className="hidden shrink-0 items-center gap-1 text-xs font-medium text-muted hover:text-fg hover:underline md:flex" to={filtersPath}>
            Manage exclusions <Icon name="right" className="size-3" />
          </Link>
        </div>
        <div className="space-y-2 bg-header px-4 py-3">
          <div className="flex flex-wrap items-center gap-2">
            <label className="relative min-w-0 flex-1 md:min-w-48">
              <Icon name="search" className="absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
              <input value={typed} type="search" className={cx(inputClass, "pl-9 placeholder:text-sm")} aria-label="Search posts or authors"
                placeholder={narrow ? "Search" : "Search posts or authors"} maxLength={200} onChange={(e) => view.set({ search: e.target.value, page: null })} />
            </label>
            <Button size="sm" className={cx("md:hidden", filterCount > 0 && "text-accent")}
              aria-expanded={showFilters} aria-controls="social-filters" onClick={() => setShowFilters(!showFilters)}>
              <Icon name="filter" className="size-3.5" />Filters{filterCount > 0 && ` (${filterCount})`}
            </Button>
            <div id="social-filters" className={cx(showFilters ? "grid" : "hidden", "w-full grid-cols-2 gap-2 md:contents")}>
              <select aria-label="Network" className={cx(selectClass, "max-md:text-sm max-[360px]:pl-2 max-[360px]:text-xs")} value={network ?? ""} onChange={(e) => view.set({ network: e.target.value, page: null })}>
                <option value="">All networks</option>
                {networkOrder.map((n) => <option key={n} value={n}>{networks[n].title}</option>)}
              </select>
              <select aria-label="Mention date range" className={cx(selectClass, "max-md:text-sm max-[360px]:pl-2 max-[360px]:text-xs")} value={days ? `${days}d` : ""} onChange={(e) => view.set({ since: e.target.value, page: null })}>
                <option value="">All time</option>
                {periods.map((d) => <option key={d} value={`${d}d`}>Last {d} days</option>)}
              </select>
              <select aria-label="Sort mentions" className={cx(selectClass, "max-md:text-sm max-[360px]:pl-2 max-[360px]:text-xs")} value={sort} onChange={(e) => view.set({ sort: e.target.value === "engagement" ? "engagement" : null, page: null })}>
                <option value="newest">Newest</option><option value="engagement">Most engaged</option>
              </select>
              {canEdit && !selected && (
                <Button size="sm" disabled={!eligible.length || busy} onClick={() => { setSelected([]); setShowFilters(false); }}>Select posts</Button>
              )}
            </div>
          </div>
          <div className={cx("flex-wrap items-center justify-between gap-x-2 text-xs leading-relaxed text-muted md:flex",
            showFilters || filtered || tab !== "relevant" ? "flex" : "hidden")}>
            <p className={cx("min-w-0 [overflow-wrap:anywhere]", tab === "relevant" && !showFilters && "max-md:hidden")}>{statusNote}</p>
            {filtered && <button className="min-h-11 font-medium text-accent hover:underline md:min-h-5" onClick={clear}>Clear filters</button>}
            {(showFilters || tab === "hidden") && <Link to={filtersPath} className="inline-flex min-h-11 items-center gap-1 font-medium hover:underline md:hidden">Manage exclusions<Icon name="right" className="size-3" /></Link>}
          </div>
        </div>
        {selected && canEdit && (
          <div className="sticky top-0 z-10 flex flex-wrap items-center gap-2 border-y border-line bg-accent-soft px-4 py-2 text-xs shadow-raised">
            <label className="mr-auto flex min-h-11 items-center gap-2 font-medium md:min-h-8">
              <input type="checkbox" checked={chosen.length === eligible.length && !!eligible.length}
                onChange={(e) => setSelected(e.target.checked ? eligible.map((m) => m.id) : [])} />
              {chosen.length ? `${chosen.length} selected` : "Select all on this page"}
            </label>
            {tab !== "relevant" && <Button size="sm" variant="primary" disabled={busy || !chosen.length} onClick={() => decide(chosen, "keep")}>Keep</Button>}
            {tab !== "hidden" && <Button size="sm" disabled={busy || !chosen.length} onClick={() => decide(chosen, "hide")}>Hide</Button>}
            {chosen.some((m) => m.decision !== "auto") && <Button size="sm" disabled={busy} onClick={() => decide(chosen, "auto")}>Reset</Button>}
            <Button size="sm" variant="ghost" onClick={() => setSelected(null)}>Cancel</Button>
          </div>
        )}
        <ErrorNote error={review.error} />
        {query.isPending ? <Pending /> : query.isError ? <ErrorNote error={query.error} /> : !list?.mentions.length ? (
          <div className="p-3">
            {list && !filtered && !list.total && !list.hidden && tab === "relevant" ? (
              <Empty s={s} />
            ) : (
              <EmptyState icon="message"
                title={tab === "relevant" ? "No relevant mentions here" : tab === "possible" ? "No name-only matches here" : "No hidden posts here"}
                action={tab === "relevant" && !!list?.possible ? (
                  <Button onClick={() => switchTab("possible")}>Review {formatCount(list.possible)} name-only {list.possible === 1 ? "match" : "matches"}</Button>
                ) : filtered ? <Button onClick={clear}>Clear filters</Button> : <Button onClick={() => switchTab(tab === "relevant" ? "hidden" : "relevant")}>{tab === "relevant" ? "View hidden posts" : "View relevant posts"}</Button>}>
                {tab === "relevant" && list?.possible ? "Some posts use the name without a clear link to your brand. You can keep the ones that belong." : filtered ? "Try another search, network or date range." : statusNote}
              </EmptyState>
            )}
          </div>
        ) : (
          <ul aria-label="Mentions" className="divide-y divide-line border-t border-line">
            {list.mentions.map((m) => (
              <MentionRow key={m.id} m={m} settings={s} busy={busy} canEdit={canEdit}
                onReview={(decision) => decide([m], decision)}
                selected={selected ? selected.includes(m.id) : undefined}
                onSelect={(checked) => setSelected(checked ? [...(selected ?? []), m.id] : (selected ?? []).filter((id) => id !== m.id))} />
            ))}
          </ul>
        )}
        {list && (page > 1 || total > pageSize) && (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-4 py-2">
            <span className="text-xs text-muted">{offset + 1}–{offset + list.mentions.length} of {formatCount(total)}</span>
            <div className="flex gap-1">
              <Button size="sm" disabled={page === 1} onClick={() => changePage(page - 1)}>Previous</Button>
              <Button size="sm" disabled={offset + pageSize >= total} onClick={() => changePage(page + 1)}>Next</Button>
            </div>
          </div>
        )}
      </Card>
      {undo && (
        <div role="status" className="fixed right-4 bottom-4 z-40 flex max-w-[calc(100%-2rem)] items-center gap-2 rounded-surface bg-surface py-1.5 pr-1.5 pl-4 text-sm shadow-floating">
          <Icon name="check" className="size-4 text-success" />{undo.message}
          <Button size="sm" variant="ghost" className="text-accent" disabled={review.isPending}
            onClick={() => review.mutate(undo.previous, { onSuccess: () => setUndo(null) })}>Undo</Button>
          <Button size="sm" icon variant="ghost" aria-label="Dismiss" onClick={() => setUndo(null)}><Icon name="x" /></Button>
        </div>
      )}
    </section>
  );
}

function Empty({ s }: { s: SocialSettings }) {
  const admin = useIsAdmin();
  const canEdit = useCan("config:write");
  const on = s.networks.filter((n) => n.enabled);
  if (!on.length || !s.terms.length) return (
    <EmptyState icon="settings" title={!on.length ? "Every network is off" : "Choose a search term"}
      action={canEdit && <Link to={settingsPath} className={buttonClass()}>Social settings</Link>}>
      Choose a name or domain and at least one network to start looking for mentions.
    </EmptyState>
  );
  if (!s.token_set && !on.some((n) => n.route === "direct")) return (
    <EmptyState icon="key" title="Add a Treg token to search" action={admin && <Link to={tregPath} className={buttonClass()}>Add a token</Link>}>
      The selected networks need a Treg token. An admin can add one in Settings. Bluesky is free and requires no token.
    </EmptyState>
  );
  return (
    <EmptyState icon="message" title="No mentions yet">
      {!s.enabled ? "Searches are paused." : s.last_fetch_at ? "No posts matched your search terms yet. Check your terms in Social settings." : "Once setup is complete, the first search starts within a minute."}
    </EmptyState>
  );
}
