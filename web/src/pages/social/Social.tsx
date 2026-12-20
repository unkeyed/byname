import { useState } from "react";
import { Link, useSearchParams } from "react-router";
import type { Costs, SocialDigest, SocialSettings } from "../../api";
import { money } from "../../money";
import { useCan, useCosts, useIsAdmin, useSocialDigest, useSocialSettings } from "../../queries";
import { Button, buttonClass, Card, EmptyState, ErrorNote, Icon, Pending, reportBody, useLoading } from "../../ui";
import { ViewHeader } from "../results/Header";
import { Note } from "../search/Search";
import { Feed } from "./Feed";
import { authorLabel, formatCount, NetworkMark, networks, periodLabel, postLink, settingsPath, socialCost, tregPath, useSaveSocial } from "./model";

export function Social() {
  const settings = useSocialSettings();
  const s = settings.data;
  return (
    <>
      <ViewHeader
        title="Social"
        range={false}
        scope={false}
        action={
          <Link to={settingsPath} className={buttonClass({ size: "sm" })}>
            <Icon name="settings" className="size-3.5" />Social settings
          </Link>
        }
      />
      <div className={reportBody}>
        <div className="report-width space-y-4">
          {settings.isPending ? <Pending /> : settings.isError ? <ErrorNote error={settings.error} /> : s && (
            <>
              {s.enabled ? <Notices s={s} /> : <Paused s={s} />}
              {(s.enabled || s.has_posts) && (
                <>
                  <DigestCard />
                  <Feed settings={s} />
                </>
              )}
            </>
          )}
        </div>
      </div>
    </>
  );
}

function Paused({ s }: { s: SocialSettings }) {
  const costs = useCosts();
  if (s.has_posts) return (
    <Note tone="info" icon="note">
      Searches are paused. You can still review saved posts and adjust matching.{" "}
      <Link to={settingsPath} className="font-medium underline">Social settings</Link>
    </Note>
  );
  if (costs.isPending) return <Pending />;
  return <TurnOn s={s} costs={costs.data?.social} />;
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
      Watch X, Reddit, Hacker News, LinkedIn, YouTube, Threads and Bluesky for posts about your brand. Byname separates name-only matches from your feed and digests.
      {costs && ` ${socialCost(s, costs)}`}
      {!canEdit && " An admin or editor can turn it on."}
    </EmptyState>
  );
}

function Notices({ s }: { s: SocialSettings }) {
  const admin = useIsAdmin();
  const on = s.networks.filter((n) => n.enabled);
  return (
    <>
      {!s.token_set && on.some((n) => n.route === "direct") && on.some((n) => n.route === "treg") && (
        <Note tone="info" icon="note">
          Only Bluesky is connected. Other networks need Treg.{" "}
          {admin ? <Link to={tregPath} className="font-medium underline">Add a token</Link> : "An admin can add it in Settings."}
        </Note>
      )}
      {on.filter((n) => n.unavailable).map((n) => (
        <Note key={n.network} tone="warn" icon="alert">
          {n.title} is asking for sign-in. Byname will try again at the next search.
        </Note>
      ))}
    </>
  );
}

/** A digest link opens the period in full. Keep the live feed in reach on ordinary visits. */
function DigestCard() {
  const [params] = useSearchParams();
  const day = params.get("digest") || undefined;
  const [expanded, setExpanded] = useState(false);
  const digest = useSocialDigest(day);
  useLoading(digest.isPending);
  if (digest.isPending) return null;
  if (digest.isError) return <ErrorNote error={digest.error} />;
  const d = digest.data;
  if (!day && d.calls === 0 && d.mentions === 0 && d.hidden === 0) return null;
  const top = d.networks.flatMap((n) => n.top).sort((a, b) => b.engagement.total - a.engagement.total).slice(0, 3);
  return (
    <Card>
      <div className="flex items-center justify-between gap-2 px-4 py-2.5">
        <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted">
          <h2 className="flex items-center gap-1.5 font-medium text-fg">
            <Icon name="calendar" className="size-3.5 shrink-0 max-[375px]:hidden" />
            <span>{day ? "Digest" : "Latest digest"} · {periodLabel(d.from, d.to)}</span>
          </h2>
          <span>
            <strong className="font-medium text-fg">{formatCount(d.mentions)}</strong> new {d.mentions === 1 ? "mention" : "mentions"}
            <span className="max-[375px]:hidden"> · <strong className="font-medium text-fg">{formatCount(d.new_authors.length)}</strong> new {d.new_authors.length === 1 ? "author" : "authors"}</span>
          </span>
        </div>
        {day ? (
          <Link to="/social" className={buttonClass({ size: "sm" })}>Latest digest</Link>
        ) : (
          <Button size="sm" variant="ghost" onClick={() => setExpanded(!expanded)} aria-expanded={expanded}>
            {expanded ? "Hide" : "View"}<span className="max-sm:sr-only"> digest</span>
            <Icon name={expanded ? "up" : "down"} className="size-3.5" />
          </Button>
        )}
      </div>
      {(!!day || expanded) && (
        <div className="space-y-3 border-t border-line p-4">
          <p className="text-xs text-muted">Posts first seen in this period, using today’s matching rules. {searchCost(d)}</p>
          {d.networks.length > 0 && (
            <ul aria-label="Mentions by network" className="flex flex-wrap gap-x-4 gap-y-2">
              {d.networks.map((n) => (
                <li key={n.network} className="flex items-center gap-1.5 text-xs">
                  <NetworkMark network={n.network} className="size-5" />
                  {n.title} <span className="font-semibold tabular-nums">{n.mentions}</span>
                </li>
              ))}
            </ul>
          )}
          {top.length > 0 && (
            <div>
              <h3 className="text-xs font-medium text-muted">Most engaged</h3>
              <ul className="divide-y divide-line">
                {top.map((m) => (
                  <li key={m.id}>
                    <a className="group flex items-center gap-3 py-2" href={postLink(m).href} target="_blank" rel="noreferrer">
                      <NetworkMark network={m.network} />
                      <div className="min-w-0 flex-1">
                        <p className="text-xs font-medium text-muted [overflow-wrap:anywhere]">{authorLabel(m.network, m.author_handle, m.author_name)} · {networks[m.network].title}</p>
                        <p className="line-clamp-2 text-sm [overflow-wrap:anywhere] group-hover:underline">{m.text || m.reason}</p>
                      </div>
                      <Icon name="external" className="size-3.5 text-accent" />
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {d.new_authors.length > 0 && (
            <p className="text-xs text-muted [overflow-wrap:anywhere]">
              <span className="font-medium text-fg">New authors </span>
              {d.new_authors.slice(0, 8).map((a) => `${authorLabel(a.network, a.handle, a.name)} on ${networks[a.network].title}`).join(", ")}
              {d.new_authors.length > 8 && ` and ${d.new_authors.length - 8} more`}.
            </p>
          )}
          {d.hidden > 0 && <p className="text-xs text-muted">Outside the digest · {formatCount(d.possible)} name only · {formatCount(d.hidden - d.possible)} hidden</p>}
        </div>
      )}
    </Card>
  );
}

function searchCost(d: SocialDigest): string {
  const cost = `${formatCount(d.calls)} ${d.calls === 1 ? "search" : "searches"} cost ${money(d.spend_usd)}`;
  return d.spend_missing_calls > 0 ? `${cost}, excluding ${d.spend_missing_calls} with no reported cost.` : `${cost}.`;
}
