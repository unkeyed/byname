import { useState } from "react";
import { keepPreviousData, useInfiniteQuery, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, type Crawler, type CrawlerSummary, type CrawlerToken } from "../../api";
import { LineChart, LineKey, niceTicks, Sparkline } from "../../charts";
import { keys, useIsAdmin } from "../../queries";
import { Badge, Button, Card, CardHeader, CodeBlock, ConfirmButton, CopyField, cx, Dialog, DialogBody, EmptyState, ErrorNote, Icon, MetricHeading, Pending, RelativeTime, ScrollX, reportBody } from "../../ui";
import { useView } from "../../view";
import { Segmented, ViewHeader } from "../results/Header";
import { Note } from "../search/Search";
import { compact, count, day, longDay } from "../search/model";
import { platforms, purposeLabel, purposes, receiving, snippet, spans, trend, type Platform } from "./model";

const caveat = "Byname identifies crawlers by user agent alone. User agents can be faked and IP addresses are unverified.";

export function AiCrawlers() {
  const view = useView();
  const admin = useIsAdmin();
  const days = Number(spans.find((s) => s.id === view.get("days"))?.id ?? "28");
  const summary = useQuery({ queryKey: keys.crawlerSummary(days), queryFn: () => api.crawlers.summary(days), placeholderData: keepPreviousData });
  const [token, setToken] = useState<CrawlerToken | null>(null);

  let body;
  if (summary.isPending) body = <Pending />;
  else if (summary.isError) body = <ErrorNote error={summary.error} />;
  else if (!summary.data.status.connected || token)
    body = (
      <div className="space-y-4">
        {!token && (
          <EmptyState icon="bot" title="See which AI apps read your site">
            ChatGPT, Claude, Perplexity and others fetch your pages to answer people, to build their search, and to train. They don&apos;t run JavaScript, so only your
            site&apos;s request logs see them. {admin ? "Create an ingest URL and point your platform's logs at it." : "An admin creates the ingest URL here."}
          </EmptyState>
        )}
        <Connect summary={summary.data} admin={admin} token={token} onToken={setToken} />
      </div>
    );
  else body = <Connected summary={summary.data} admin={admin} stale={summary.isPlaceholderData} onToken={setToken} />;

  return (
    <>
      <ViewHeader
        title="AI crawlers"
        range={false}
        scope={false}
        action={summary.data?.status.connected && !token ? <Segmented compact label="Days" value={String(days)} options={spans.map((s) => ({ id: s.id, label: s.label }))} onChange={(v) => view.set({ days: v })} /> : null}
      />
      <div className={reportBody}>
        <div className="report-width">{body}</div>
      </div>
    </>
  );
}

function Connect({ summary, admin, token, onToken }: { summary: CrawlerSummary; admin: boolean; token: CrawlerToken | null; onToken: (t: CrawlerToken | null) => void }) {
  const qc = useQueryClient();
  const [platform, setPlatform] = useState<Platform>("drain");
  const rotate = useMutation({
    mutationFn: api.crawlers.rotateToken,
    onSuccess: (t) => {
      onToken(t);
      return qc.invalidateQueries({ queryKey: keys.crawlers });
    },
  });
  const { status } = summary;
  const s = snippet(platform, { url: status.ingest_url, token: token?.token, pattern: status.pattern });
  return (
    <Card>
      <CardHeader
        title="Send your request logs"
        description="One URL takes the logs your platform already makes. Byname keeps only requests from known AI crawlers, without query strings, for 90 days, and drops the rest."
      >
        {admin && !status.connected && (
          <Button variant="primary" onClick={() => rotate.mutate()} disabled={rotate.isPending}>
            <Icon name="plug" className="size-3.5" />
            Create ingest URL
          </Button>
        )}
        {admin && status.connected && (
          <ConfirmButton label="Replace the ingest URL" confirmLabel="Replace: the old URL stops working" onConfirm={() => rotate.mutate()} disabled={rotate.isPending}>
            <Icon name="refresh" className="size-3.5" />
            Replace URL
          </ConfirmButton>
        )}
      </CardHeader>
      {(token || status.connected || !admin || rotate.isError) && <div className="space-y-4 border-t border-line px-4 py-4">
        {rotate.isError && <ErrorNote error={rotate.error} />}
        {token ? (
          <div className="space-y-2 rounded-surface bg-success-soft p-3 text-sm">
            <p>
              <span className="font-medium">Ingest URL created.</span> <span className="text-muted">Copy it now. It is shown only once, and it carries the token.</span>
            </p>
            <CopyField value={token.url} label="Copy URL" />
            <div className="flex justify-end">
              <Button size="sm" onClick={() => onToken(null)}>
                Done
              </Button>
            </div>
          </div>
        ) : status.connected ? (
          <p className="text-sm text-muted">
            The ingest token ends in <code className="font-mono">{status.hint}</code>. The snippets below show <code className="font-mono">YOUR_INGEST_TOKEN</code> where it goes.
            {admin ? " Lost it? Replace the URL and update your platform." : " Ask an admin for it, or to replace it."}
          </p>
        ) : (
          !admin && <p className="text-sm text-muted">Nothing is connected yet. Only an admin can create the ingest URL.</p>
        )}
        {(status.connected || token) && (
          <>
            <Segmented label="Platform" value={platform} options={platforms} onChange={setPlatform} size="sm" />
            <ol className="list-decimal space-y-1 pl-5 text-sm">
              {s.steps.map((step) => (
                <li key={step}>{step}</li>
              ))}
            </ol>
            <CodeBlock code={s.code} label={s.label} />
          </>
        )}
      </div>}
    </Card>
  );
}

function Connected({ summary, admin, stale, onToken }: { summary: CrawlerSummary; admin: boolean; stale: boolean; onToken: (t: CrawlerToken) => void }) {
  const [connecting, setConnecting] = useState(false);
  const known = new Map(summary.known.map((c) => [c.key, c]));
  return (
    <div className={cx("space-y-4", stale && "opacity-60")}>
      <Status summary={summary} onConnect={() => setConnecting(true)} />
      <PurposeCards summary={summary} />
      <DailyCard summary={summary} />
      <CrawlerTable summary={summary} />
      <TopPages summary={summary} known={known} />
      <Log known={known} />
      <Dialog title="Connect a platform" open={connecting} onClose={() => setConnecting(false)} wide>
        <DialogBody>
          <Connect summary={summary} admin={admin} token={null} onToken={(t) => t && onToken(t)} />
        </DialogBody>
      </Dialog>
    </div>
  );
}

function Status({ summary, onConnect }: { summary: CrawlerSummary; onConnect: () => void }) {
  const { status } = summary;
  const state = receiving(summary);
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        {state === "waiting" ? (
          <Note tone="warn" icon="alert">
            Waiting for the first log. Nothing has arrived at the ingest URL yet.
          </Note>
        ) : (
          <Note tone="info" icon="note">
            {count(status.lines)} log lines received · Last update <RelativeTime iso={status.last_received_at!} />
            {state === "no_ai" && ` None came from an AI crawler in the last ${summary.days} days.`}
          </Note>
        )}
        <Button size="sm" onClick={onConnect}>
          <Icon name="plug" className="size-3.5" />
          Connect a platform
        </Button>
      </div>
      <p className="text-xs text-muted">{caveat}</p>
    </div>
  );
}

function PurposeCards({ summary }: { summary: CrawlerSummary }) {
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
      <h2 className="sr-only">Crawler requests by purpose</h2>
      {purposes.map((p) => {
        const totals = summary.purposes.find((x) => x.purpose === p.id) ?? { hits: 0, previous: 0 };
        const t = trend(totals.hits, totals.previous);
        return (
          <Card key={p.id} className="group relative flex flex-col gap-2 px-4 py-3 transition-colors hover:border-line-hover hover:bg-header md:py-4">
            <MetricHeading label={p.label}>
              <p className="text-sm text-muted">{p.hint}</p>
              <p className="mt-4 text-sm">{count(totals.hits)} hits in the last {summary.days} days, compared with {count(totals.previous)} in the previous {summary.days} days.</p>
            </MetricHeading>
            <div className="mt-auto flex items-end justify-between gap-2">
              <span className="text-3xl font-medium tracking-[-0.04em] tabular-nums">{count(totals.hits)}</span>
              <Sparkline values={summary.daily.map((d) => d[p.id])} color={p.color} className="h-9 w-auto max-w-[43%]" />
            </div>
            <div className="text-xs text-muted">
              {t === "new" ? `No hits in the previous ${summary.days} days` : t ? `${t} vs. the previous ${summary.days} days` : `Hits in the last ${summary.days} days`}
            </div>
          </Card>
        );
      })}
    </div>
  );
}

function DailyCard({ summary }: { summary: CrawlerSummary }) {
  const daily = summary.daily;
  const max = Math.max(0, ...daily.flatMap((d) => [d.user, d.search, d.training]));
  return (
    <Card>
      <CardHeader title="Hits per day" description="Requests by purpose, in the instance’s time zone." />
      <div className="px-4 pb-4">
        <LineChart
          xs={daily.map((d) => ({ key: d.date, label: day(d.date), title: longDay(d.date) }))}
          lines={purposes.map((p) => ({ key: p.id, label: p.label, color: p.color, approx: false, values: daily.map((d) => d[p.id]) }))}
          ticks={niceTicks(max)}
          format={compact}
          height={200}
          label={`AI crawler hits per day by purpose over the last ${summary.days} days`}
        />
        <ul aria-label="Chart key" className="mt-2 flex flex-wrap gap-x-4 gap-y-1 text-xs text-muted">
          {purposes.map((p) => (
            <li key={p.id} className="flex items-center gap-1.5">
              <LineKey color={p.color} />
              {p.label}
            </li>
          ))}
        </ul>
      </div>
    </Card>
  );
}

function CrawlerTable({ summary }: { summary: CrawlerSummary }) {
  const view = useView();
  const selected = view.get("crawler");
  return (
    <Card>
      <CardHeader title="By crawler" description="Select a crawler to see its requests in the log below." />
      {summary.crawlers.length === 0 ? (
        <p className="border-t border-line px-4 py-8 text-center text-sm text-muted">No AI crawler requests in the last {summary.days} days.</p>
      ) : (
        <ScrollX label="crawlers">
          <table className="w-full min-w-[44rem] text-sm tabular-nums">
            <thead className="bg-header text-xs text-muted">
              <tr>
                <th scope="col" className="px-4 py-2 text-left font-medium">AI app</th>
                <th scope="col" className="px-2 py-2 text-left font-medium">Crawler</th>
                <th scope="col" className="px-2 py-2 text-left font-medium">Purpose</th>
                <th scope="col" className="px-2 py-2 text-right font-medium">Hits</th>
                <th scope="col" className="px-2 py-2 text-right font-medium">Pages</th>
                <th scope="col" className="px-4 py-2 text-right font-medium">Last seen</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {summary.crawlers.map((c) => (
                <tr
                  key={c.key}
                  className={cx("cursor-pointer hover:bg-subtle", selected === c.key && "bg-subtle")}
                  onClick={() => view.set({ crawler: selected === c.key ? null : c.key })}
                  aria-selected={selected === c.key}
                >
                  <td className="px-4 py-2">
                    <span className="font-medium">{c.product}</span> <span className="text-xs text-muted">{c.operator}</span>
                  </td>
                  <td className="px-2 py-2">
                    <button type="button" className="text-left text-accent hover:underline" onClick={(e) => { e.stopPropagation(); view.set({ crawler: selected === c.key ? null : c.key }); }}>
                      {c.name}
                    </button>
                  </td>
                  <td className="px-2 py-2">
                    <PurposeBadge purpose={c.purpose} />
                  </td>
                  <td className="px-2 py-2 text-right font-medium">{count(c.hits)}</td>
                  <td className="px-2 py-2 text-right">{count(c.pages)}</td>
                  <td className="px-4 py-2 text-right text-muted">
                    <RelativeTime iso={c.last_seen} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      )}
    </Card>
  );
}

function PurposeBadge({ purpose }: { purpose: Crawler["purpose"] }) {
  return <Badge tone={purpose === "user" ? "success" : purpose === "search" ? "info" : "neutral"}>{purposeLabel(purpose)}</Badge>;
}

function TopPages({ summary, known }: { summary: CrawlerSummary; known: Map<string, Crawler> }) {
  const hosts = new Set(summary.pages.map((p) => p.host));
  return (
    <Card>
      <CardHeader title="Most fetched pages" description={`The 20 pages AI crawlers fetched most in the last ${summary.days} days. Query strings are never stored.`} />
      {summary.pages.length === 0 ? (
        <p className="border-t border-line px-4 py-8 text-center text-sm text-muted">No pages yet.</p>
      ) : (
        <ScrollX label="pages">
          <table className="w-full min-w-[36rem] text-sm tabular-nums">
            <thead className="bg-header text-xs text-muted">
              <tr>
                <th scope="col" className="px-4 py-2 text-left font-medium">Page</th>
                <th scope="col" className="px-2 py-2 text-right font-medium">Hits</th>
                <th scope="col" className="px-4 py-2 text-left font-medium">Crawlers</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {summary.pages.map((p) => (
                <tr key={p.host + p.path}>
                  <td className="max-w-md truncate px-4 py-2" title={p.host + p.path}>
                    {hosts.size > 1 && p.host && <span className="text-muted">{p.host}</span>}
                    {p.path}
                  </td>
                  <td className="px-2 py-2 text-right font-medium">{count(p.hits)}</td>
                  <td className="px-4 py-2 text-xs text-muted">{p.crawlers.map((k) => known.get(k)?.name ?? k).join(", ")}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </ScrollX>
      )}
    </Card>
  );
}

const timeFmt = new Intl.DateTimeFormat(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit", second: "2-digit" });

function Log({ known }: { known: Map<string, Crawler> }) {
  const view = useView();
  const crawler = view.get("crawler");
  const hits = useInfiniteQuery({
    queryKey: keys.crawlerHits(crawler),
    queryFn: ({ pageParam }) => api.crawlers.hits({ crawler: crawler || undefined, before: pageParam || undefined, limit: 50 }),
    initialPageParam: "",
    getNextPageParam: (last) => last.next || undefined,
  });
  const rows = hits.data?.pages.flatMap((p) => p.hits) ?? [];
  const name = known.get(crawler)?.name;
  return (
    <Card>
      <CardHeader title={name ? `Log: ${name}` : "Log"} description="Every stored request, newest first. Kept for 90 days.">
        {crawler && (
          <Button size="sm" onClick={() => view.set({ crawler: null })}>
            Show every crawler
          </Button>
        )}
      </CardHeader>
      {hits.isPending ? (
        <Pending />
      ) : hits.isError ? (
        <div className="px-4 pb-4">
          <ErrorNote error={hits.error} />
        </div>
      ) : rows.length === 0 ? (
        <p className="border-t border-line px-4 py-8 text-center text-sm text-muted">No requests stored yet.</p>
      ) : (
        <>
          <ScrollX label="log">
            <table className="w-full min-w-[40rem] text-sm tabular-nums">
              <thead className="bg-header text-xs text-muted">
                <tr>
                  <th scope="col" className="px-4 py-2 text-left font-medium">Time</th>
                  <th scope="col" className="px-2 py-2 text-left font-medium">Crawler</th>
                  <th scope="col" className="px-2 py-2 text-left font-medium">Page</th>
                  <th scope="col" className="px-4 py-2 text-right font-medium">Status</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-line">
                {rows.map((h, i) => (
                  <tr key={`${h.at}-${h.crawler}-${h.path}-${i}`} title={h.user_agent}>
                    <td className="px-4 py-1.5 whitespace-nowrap text-muted">{timeFmt.format(new Date(h.at))}</td>
                    <td className="px-2 py-1.5 whitespace-nowrap">{known.get(h.crawler)?.name ?? h.crawler}</td>
                    <td className="max-w-md truncate px-2 py-1.5">
                      {h.host && <span className="text-muted">{h.host}</span>}
                      {h.path}
                    </td>
                    <td className={cx("px-4 py-1.5 text-right", h.status >= 400 && "text-danger")}>{h.status || "–"}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </ScrollX>
          {hits.hasNextPage && (
            <div className="border-t border-line px-4 py-2">
              <Button size="sm" onClick={() => hits.fetchNextPage()} disabled={hits.isFetchingNextPage}>
                Load more
              </Button>
            </div>
          )}
        </>
      )}
    </Card>
  );
}
