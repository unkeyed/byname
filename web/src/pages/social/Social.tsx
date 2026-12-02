import { useEffect, useState } from "react";
import { Link, useLocation, useSearchParams } from "react-router";
import type { Costs, LeftOut, SocialDigest, SocialMention, SocialSettings } from "../../api";
import { money } from "../../money";
import { useCan, useCosts, useIsAdmin, useLeftOut, useSocialDigest, useSocialMentions, useSocialSettings } from "../../queries";
import { Badge, Button, buttonClass, Card, CardHeader, cx, EmptyState, ErrorNote, Icon, inputClass, Pending, RelativeTime, scrollArea, selectClass, useLoading } from "../../ui";
import { AnalyticsActions } from "../results/AnalyticsActions";
import { useView } from "../../view";
import { ViewHeader } from "../results/Header";
import { Note } from "../search/Search";
import { useAddFilter } from "./Filters";
import { authorLabel, engagementParts, filtersPath, formatCount, leftOutPath, NetworkMark, networkOrder, networks, periodLabel, postLink, settingsPath, socialCost, tregPath, useSaveSocial } from "./model";

const pageSize = 25;
const periods = [{ value: "7d", label: "Last 7 days", days: 7 }, { value: "30d", label: "Last 30 days", days: 30 }, { value: "90d", label: "Last 90 days", days: 90 }];

export function Social() {
  const canEdit = useCan("config:write");
  const settings = useSocialSettings();
  const costs = useCosts();
  const leftOut = useLeftOut();
  return (
    <>
      <ViewHeader
        title="Social"
        range={false}
        scope={false}
        action={
          <Link to={settingsPath} className={buttonClass({ size: "sm" })}>
            <Icon name="settings" className="size-3.5" />
            {canEdit ? "Social settings" : "Settings"}
          </Link>
        }
      />
      <div className={cx("relative min-h-0 flex-1 px-3 py-4 md:px-5 md:py-5", scrollArea)}>
        <div className="mx-auto max-w-4xl space-y-4">
          {settings.isPending || costs.isPending || leftOut.isPending ? (
            <Pending />
          ) : settings.isError ? (
            <ErrorNote error={settings.error} />
          ) : settings.data.enabled ? (
            <>
              <Notices s={settings.data} leftOut={leftOut.data} />
              <DigestCard />
              <MentionsCard s={settings.data} />
            </>
          ) : (
            <TurnOn s={settings.data} costs={costs.data?.social} />
          )}
        </div>
      </div>
    </>
  );
}

/** Social is off: what it would do and cost, and the switch for those who may change settings. */
function TurnOn({ s, costs }: { s: SocialSettings; costs: Costs["social"] | undefined }) {
  const canEdit = useCan("config:write");
  const save = useSaveSocial();
  const turnOn = () =>
    save.mutate({
      enabled: true,
      terms: s.custom_terms ? s.terms : [],
      fetch_every_hours: s.fetch_every_hours,
      digest_cadence: s.digest_cadence,
      digest_weekday: s.digest_weekday,
    });
  return (
    <EmptyState
      icon="message"
      title="Social mentions are off"
      action={
        canEdit && (
          <div className="flex flex-col items-center gap-2">
            <div className="flex flex-wrap justify-center gap-2">
              <Button variant="primary" onClick={turnOn} disabled={save.isPending}>
                Turn on social mentions
              </Button>
              <Link to={settingsPath} className={buttonClass()}>
                Choose what to search first
              </Link>
            </div>
            <ErrorNote error={save.error} />
          </div>
        )
      }
    >
      Byname can watch X, Reddit, Hacker News, LinkedIn, YouTube, Threads and Bluesky for posts that name you.
      {costs && ` ${socialCost(s, costs)}`}
      {s.last_fetch_at && " The mentions found before it was turned off are kept and show again."}
      {!canEdit && " An admin or editor can turn it on."}
    </EmptyState>
  );
}

function Notices({ s, leftOut }: { s: SocialSettings; leftOut: LeftOut[] | undefined }) {
  const admin = useIsAdmin();
  const canEdit = useCan("config:write");
  const on = s.networks.filter((n) => n.enabled);
  const unavailable = on.filter((n) => n.unavailable);
  return (
    <>
      {leftOut?.length === 0 && (
        <Note tone="info" icon="note">
          Your team&apos;s own posts are included. Leave out your team and company accounts so you see what other people say.{" "}
          {canEdit ? (
            <Link to={leftOutPath} className="font-medium underline">
              Leave out accounts
            </Link>
          ) : (
            "An admin or editor can leave them out in Settings, Social."
          )}
        </Note>
      )}
      {!s.token_set && on.some((n) => n.route === "direct") && on.some((n) => n.route === "treg") && (
        <Note tone="info" icon="note">
          Only Bluesky is searched until a Treg token is added. The other networks are searched through Treg, the service that carries out each search and bills you for it.{" "}
          {admin ? (
            <Link to={tregPath} className="font-medium underline">
              Add the Treg token
            </Link>
          ) : (
            "An admin can add it in Settings, Treg."
          )}
        </Note>
      )}
      {unavailable.map((n) => (
        <Note key={n.network} tone="warn" icon="alert">
          {n.title} search is unavailable: its public search now asks for sign-in, so no new {n.title} posts come in. The ones found so far stay.
        </Note>
      ))}
    </>
  );
}

/** The latest finished period's digest, or with ?digest=<a day> the period that holds that day, which a social digest notification links to. */
function DigestCard() {
  const [params] = useSearchParams();
  const day = params.get("digest") ?? undefined;
  const [expanded, setExpanded] = useState(false);
  const showDetails = !!day || expanded;
  const digest = useSocialDigest(day);
  useLoading(digest.isPending);
  if (digest.isPending) return null;
  if (digest.isError) return <ErrorNote error={digest.error} />;
  const d = digest.data;
  if (d.calls === 0 && d.mentions === 0 && d.hidden === 0) return null;
  return (
    <Card>
      <CardHeader
        title={`${day ? "Digest" : "Latest digest"}: ${d.cadence === "weekly" ? "week of " : ""}${periodLabel(d.from, d.to)}`}
        description={
          <>
            New mentions first seen {d.cadence === "weekly" ? "that week" : "that day"}, the most engaged first. {searchCost(d)}
          </>
        }
      >
        {!day && <Button size="sm" variant="ghost" onClick={() => setExpanded(!expanded)} aria-expanded={expanded}>{expanded ? "Hide digest" : "View digest"}</Button>}
        {day && (
          <Link to="/social" className={buttonClass({ size: "sm" })}>
            Latest digest
          </Link>
        )}
      </CardHeader>
      <div className="space-y-4 border-t border-line px-4 py-3">
        <div className="flex flex-wrap items-baseline gap-x-6 gap-y-2">
          <Stat value={d.mentions} label={d.mentions === 1 ? "new mention" : "new mentions"} />
          <Stat value={d.new_authors.length} label={d.new_authors.length === 1 ? "new person" : "new people"} />
          {d.hidden > 0 && <Stat value={d.hidden} label="from people you left out" muted />}
        </div>
        {showDetails && <>
          {d.networks.length > 0 && (
            <ul aria-label="Mentions by network" className="flex flex-wrap gap-2">
              {d.networks.map((n) => (
                <li key={n.network} className="flex items-center gap-1.5 rounded-control border border-line px-2 py-1 text-xs">
                  <NetworkMark network={n.network} className="size-5" />
                  {n.title}
                  <span className="font-semibold tabular-nums">{n.mentions}</span>
                </li>
              ))}
            </ul>
          )}
          {d.networks.length > 0 && (
            <div>
              <h3 className="mb-1 text-xs font-medium text-muted">Most engaged</h3>
              <ul className="divide-y divide-line">
                {d.networks
                  .map((n) => n.top[0])
                  .filter(Boolean)
                  .slice(0, 3)
                  .map((m) => (
                    <li key={m.id} className="py-2">
                      <MentionLine m={m} />
                    </li>
                  ))}
              </ul>
            </div>
          )}
          {d.new_authors.length > 0 && (
            <p className="text-xs text-muted">
              <span className="font-medium text-fg">New people: </span>
              {d.new_authors
                .slice(0, 8)
                .map((a) => `${authorLabel(a.network, a.handle, a.name)} on ${networks[a.network].title}`)
                .join(", ")}
              {d.new_authors.length > 8 && ` and ${d.new_authors.length - 8} more`}.
            </p>
          )}
        </>}
      </div>
    </Card>
  );
}

function searchCost(d: SocialDigest): string {
  const cost = `Its ${d.calls} searches cost ${money(d.spend_usd)}`;
  return d.spend_missing_calls > 0 ? `${cost}, plus ${d.spend_missing_calls} that reported no cost.` : `${cost}.`;
}

function Stat({ value, label, muted }: { value: number; label: string; muted?: boolean }) {
  return (
    <span className={cx("flex items-baseline gap-1.5", muted && "text-muted")}>
      <span className="text-2xl font-semibold tabular-nums">{formatCount(value)}</span>
      <span className="text-sm text-muted">{label}</span>
    </span>
  );
}

function MentionsCard({ s }: { s: SocialSettings }) {
  const canEdit = useCan("config:write");
  const view = useView();
  const { hash } = useLocation();
  const network = networkOrder.find((n) => n === view.get("network")) ?? "";
  const showHidden = view.get("hidden") === "yes";
  const sort = view.get("sort") === "engagement" ? "engagement" : "newest";
  const period = periods.find((p) => p.value === view.get("since"));
  const since = period && new Date(Date.now() - period.days * 86_400_000).toISOString().slice(0, 10);
  const n = Number(view.get("page"));
  const page = Number.isSafeInteger(n) && Number.isSafeInteger(n * pageSize) ? Math.max(1, n) : 1;
  const offset = (page - 1) * pageSize;
  const mentions = useSocialMentions({ network: network || undefined, since, include_hidden: showHidden, limit: pageSize, offset, sort });
  useEffect(() => {
    if (hash === "#mentions" && !mentions.isPending) document.getElementById("mentions")?.scrollIntoView({ block: "start" });
  }, [hash, mentions.isPending]);
  const on = s.networks.filter((n) => n.enabled);
  const runnable = on.filter((n) => s.token_set || n.route === "direct");
  const l = mentions.data;
  const total = l ? l.total + (showHidden ? l.hidden : 0) : 0;

  let body;
  if (mentions.isPending) body = <Pending />;
  else if (mentions.isError) body = <div className="px-4 pb-4"><ErrorNote error={mentions.error} /></div>;
  else if (l!.total + l!.hidden === 0) body = <div className="px-4 pb-4"><Empty s={s} filtered={network !== ""} runnable={runnable.length} on={on.length} /></div>;
  else if (l!.mentions.length === 0 && page > 1) body = <p className="px-4 py-6 text-sm text-muted">There are no more posts in this view.</p>;
  else if (l!.mentions.length === 0)
    body = (
      <div className="px-4 pb-4">
        <EmptyState icon="users" title="Every mention here is hidden">
          They are by people you left out, or about topics or subreddits you filtered out. Turn on the toggle above to see them.
        </EmptyState>
      </div>
    );
  else
    body = (
      <ul aria-label="Mentions" className="divide-y divide-line border-t border-line">
        {l!.mentions.map((m) => (
          <li key={m.id} className={cx("px-4 py-3", m.hidden && "bg-subtle/50")}>
            <MentionLine m={m} full canFilter={canEdit} />
          </li>
        ))}
      </ul>
    );

  return (
    <section id="mentions">
      <Card>
        <CardHeader title="Mentions" description={l ? `${formatCount(total)} matching posts. ${nextFetch(s)}` : nextFetch(s)}>
          <AnalyticsActions page="social-mentions" exportLabel="Export this page" scope={`${since ? `Since ${since}` : "All time"} · ${network || "All networks"} · ${sort} · Page ${page}`} csv={l ? {
            headers: ["Date", "Network", "Author", "Post", "URL", "Engagement", "Hidden"],
            rows: l.mentions.map((m) => [m.posted_at, m.network, m.author_handle, m.text, m.url, m.engagement.total, m.hidden]),
          } : undefined} />
        </CardHeader>
        <div className="flex flex-wrap items-center gap-2 border-t border-line px-4 py-3">
          <select aria-label="Mention date range" className={selectClass} value={period?.value ?? ""} onChange={(e) => view.set({ since: e.target.value, page: null })}>
            <option value="">All time</option>
            {periods.map((p) => <option key={p.value} value={p.value}>{p.label}</option>)}
          </select>
          <select aria-label="Network" className={selectClass} value={network} onChange={(e) => view.set({ network: e.target.value, page: null })}>
            <option value="">All networks</option>
            {networkOrder.map((n) => <option key={n} value={n}>{networks[n].title}</option>)}
          </select>
          <select aria-label="Sort mentions" className={selectClass} value={sort} onChange={(e) => view.set({ sort: e.target.value === "engagement" ? "engagement" : null, page: null })}>
            <option value="newest">Newest</option><option value="engagement">Most engaged</option>
          </select>
          {l && (l.hidden > 0 || showHidden) && <label className="flex h-11 items-center gap-1.5 text-xs text-muted md:h-8">
            <input type="checkbox" checked={showHidden} onChange={(e) => view.set({ hidden: e.target.checked ? "yes" : null, page: null })} className="size-3.5 accent-[var(--primary)]" />
            Show {l.hidden} hidden
          </label>}
          {canEdit && <Link to={filtersPath} className={buttonClass({ size: "sm", variant: "ghost" })}>Manage exclusions</Link>}
        </div>
        {body}
        {l && (page > 1 || total > pageSize) && <div className="flex items-center justify-between gap-2 border-t border-line px-4 py-2">
          <span className="text-xs text-muted">{l.mentions.length ? `${offset + 1}–${offset + l.mentions.length} of ${total}` : "No posts on this page"}</span>
          <div className="flex gap-1">
            <Button size="sm" disabled={page === 1} onClick={() => view.set({ page: page === 2 ? null : page - 1 })}>Previous</Button>
            <Button size="sm" disabled={offset + pageSize >= total} onClick={() => view.set({ page: page + 1 })}>Next</Button>
          </div>
        </div>}
      </Card>
    </section>
  );
}

function nextFetch(s: SocialSettings): string {
  return `Searched every ${s.fetch_every_hours === 1 ? "hour" : `${s.fetch_every_hours} hours`} for ${s.terms.map((t) => `"${t}"`).join(" and ") || "your brand"}.`;
}

function Empty({ s, filtered, runnable, on }: { s: SocialSettings; filtered: boolean; runnable: number; on: number }) {
  const admin = useIsAdmin();
  const canEdit = useCan("config:write");
  if (on === 0)
    return (
      <EmptyState
        icon="message"
        title="Every network is off"
        action={
          canEdit && (
            <Link to={settingsPath} className={buttonClass({ variant: "primary" })}>
              Turn networks on
            </Link>
          )
        }
      >
        {canEdit ? "Choose the networks to search in Settings, Social." : "An admin or editor can turn networks on in Settings, Social."}
      </EmptyState>
    );
  if (runnable === 0)
    return (
      <EmptyState
        icon="key"
        title="Add a Treg token to search"
        action={
          admin && (
            <Link to={tregPath} className={buttonClass({ variant: "primary" })}>
              Add the Treg token
            </Link>
          )
        }
      >
        {`The networks that are on are searched through Treg, which needs a token. Treg is the service that carries out each search and bills you for it. ${admin ? "Add it in Settings, Treg." : "An admin can add it in Settings, Treg."} Bluesky needs none.`}
      </EmptyState>
    );
  if (filtered) return <EmptyState icon="search" title="No mentions on this network yet" />;
  return (
    <EmptyState icon="message" title="No mentions yet">
      {s.last_fetch_at
        ? `The searches so far found no posts with ${s.terms.map((t) => `"${t}"`).join(" or ")}. If that seems wrong, check the search terms in Settings, Social.`
        : `The first search starts within a minute, then repeats every ${s.fetch_every_hours === 1 ? "hour" : `${s.fetch_every_hours} hours`}.`}
    </EmptyState>
  );
}

function MentionLine({ m, full, canFilter }: { m: SocialMention; full?: boolean; canFilter?: boolean }) {
  const link = postLink(m);
  const parts = engagementParts(m.network, m.engagement);
  const [filtering, setFiltering] = useState<string | null>(null);
  return (
    <div className="flex items-start gap-3">
      <NetworkMark network={m.network} className="mt-0.5" />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-xs">
          <span className="font-medium text-fg [overflow-wrap:anywhere]">{authorLabel(m.network, m.author_handle, m.author_name)}</span>
          {m.author_name && !networks[m.network].byName && m.author_handle && <span className="text-muted [overflow-wrap:anywhere]">{m.author_name}</span>}
          <span className="text-faint" title={m.posted_approx ? `${networks[m.network].title} gives only the age, so this time is approximate` : undefined}>
            <RelativeTime iso={m.posted_at} />
            {m.posted_approx && ", roughly"}
          </span>
          {m.left_out_as && <Badge tone="outline">Left out: {m.left_out_as}</Badge>}
          {m.filtered_by && <Badge tone="outline">Filtered: {m.filtered_by}</Badge>}
          {m.subreddit && <span className="text-faint">r/{m.subreddit}</span>}
        </div>
        <p className={cx("mt-1 text-sm whitespace-pre-line [overflow-wrap:anywhere]", full ? "line-clamp-4" : "line-clamp-2", m.hidden && "text-muted")}>{m.text || "(no text)"}</p>
        <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          {parts.length > 0 && <span className="tabular-nums">{parts.join(" · ")}</span>}
          <a href={link.href} target="_blank" rel="noreferrer" className="inline-flex h-11 items-center gap-1 font-medium text-fg hover:underline md:h-auto">
            {link.label}
            <Icon name="external" className="size-3" />
          </a>
          {canFilter && !m.hidden && filtering === null && (
            <button
              type="button"
              className="inline-flex h-11 items-center gap-1 hover:text-fg hover:underline md:h-auto"
              onClick={() => setFiltering(selectedText())}
            >
              <Icon name="filter" className="size-3" />
              Hide posts like this
            </button>
          )}
        </div>
        {filtering !== null && <HideLikeThis m={m} initial={filtering} onClose={() => setFiltering(null)} />}
      </div>
    </div>
  );
}

/** The words selected on the page, as the first guess at a topic to leave out. */
function selectedText(): string {
  return (window.getSelection()?.toString() ?? "").replace(/\s+/g, " ").trim().slice(0, 100);
}

/** Leaves out a topic from this post, or its subreddit, so posts like it are hidden from now on and back. */
function HideLikeThis({ m, initial, onClose }: { m: SocialMention; initial: string; onClose: () => void }) {
  const [topic, setTopic] = useState(initial);
  const add = useAddFilter(onClose);
  return (
    <form
      className="mt-2 space-y-2 rounded-surface border border-line p-3"
      onSubmit={(e) => {
        e.preventDefault();
        if (topic.trim()) add.mutate({ kind: "topic", mode: "leave_out", value: topic.trim() });
      }}
    >
      <label className="block text-xs font-medium text-muted" htmlFor={`hide-topic-${m.id}`}>
        Leave out posts that mention
      </label>
      <div className="flex flex-wrap gap-2">
        <input
          id={`hide-topic-${m.id}`}
          className={cx(inputClass, "min-w-40 flex-1")}
          value={topic}
          maxLength={100}
          autoFocus
          spellCheck={false}
          onChange={(e) => setTopic(e.target.value)}
          placeholder="a word or phrase from this post, such as weather"
        />
        <Button type="submit" size="sm" disabled={add.isPending || !topic.trim()}>
          Leave out topic
        </Button>
        {m.subreddit && (
          <Button type="button" size="sm" disabled={add.isPending} onClick={() => add.mutate({ kind: "subreddit", mode: "leave_out", value: m.subreddit })}>
            Leave out r/{m.subreddit}
          </Button>
        )}
        <Button type="button" size="sm" variant="ghost" onClick={onClose}>
          Cancel
        </Button>
      </div>
      <p className="text-xs text-muted">Matches as a whole word in any case. Past posts are hidden too, and removing the filter in Settings brings them back.</p>
      <ErrorNote error={add.error} />
    </form>
  );
}
