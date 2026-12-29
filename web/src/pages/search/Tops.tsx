import { useQuery } from "@tanstack/react-query";
import { api, type SearchStatus, type SearchTotals } from "../../api";
import { dataVersion, keys } from "../../queries";
import { Badge, Button, Card, CardHeader, cx, ErrorNote, Icon, inputClass, Pending, ScrollX, selectClass } from "../../ui";
import { useView } from "../../view";
import { AnalyticsActions } from "../results/AnalyticsActions";
import { Segmented } from "../results/Header";
import { count, ctr, dayRange, figureInfo, position } from "./model";

const sourceLimit = 200;
const pageSize = 15;

function pagePath(url: string): string {
  try {
    const u = new URL(url);
    return u.pathname + u.search;
  } catch {
    return url;
  }
}

type Row = SearchTotals & { value: string; previous_clicks?: number; branded?: boolean };
const fields = ["clicks", "impressions", "ctr", "position", "change"] as const;
type Metric = typeof fields[number];
const delta = (row: Row) => row.previous_clicks == null ? null : row.clicks - row.previous_clicks;

export function SearchBreakdown({ status, days }: { status: SearchStatus; days: number }) {
  const view = useView();
  const tab = view.get("tab") === "queries" ? "queries" : "pages";
  const segment = view.get("segment");
  const ver = dataVersion(status);
  const pages = useQuery({ queryKey: keys.searchPages(status.provider, sourceLimit, ver, days), queryFn: () => api.search.pages(status.provider, sourceLimit, days), enabled: tab === "pages" });
  const queries = useQuery({ queryKey: keys.searchQueries(status.provider, sourceLimit, segment === "nonbrand", ver, days), queryFn: () => api.search.queries(status.provider, sourceLimit, segment === "nonbrand", days), enabled: tab === "queries" });
  const source = tab === "pages" ? pages : queries;
  const rows: Row[] = tab === "pages" ? (pages.data?.pages ?? []).map((p) => ({ ...p, value: p.page })) :
    (queries.data?.queries ?? []).map((q) => ({ ...q, value: q.query }));
  const info = figureInfo(status.title);
  const search = view.get("search").trim().toLowerCase();
  const metric = fields.find((m) => m === view.get("sort")) ?? "clicks";
  const vals = (r: Row) => metric === "change" ? delta(r) : metric === "position" && r.position === 0 ? null : r[metric];
  const shown = rows
    .filter((r) => (!search || r.value.toLowerCase().includes(search)) && (tab === "pages" || !segment || !!r.branded === (segment === "brand")))
    .sort((a, b) => {
      const x = vals(a);
      const y = vals(b);
      if (x == null || y == null) return Number(x == null) - Number(y == null);
      return metric === "position" ? x - y : y - x;
    });
  const requestedPage = Number(view.get("page"));
  const lastPage = Math.max(1, Math.ceil(shown.length / pageSize));
  const page = Math.min(lastPage, Number.isInteger(requestedPage) ? Math.max(1, requestedPage) : 1);
  const from = (page - 1) * pageSize;
  const scope = source.data?.from ? `${status.title} · ${dayRange(source.data.from, source.data.to)}` : status.title;
  const exportScope = `${scope}${tab === "queries" && segment ? ` · ${segment === "brand" ? "Branded" : "Non-branded"}` : ""}${search ? ` · Search: ${search}` : ""}`;
  const labels: Record<Metric, string> = { clicks: "Clicks", impressions: info.impressions.label, ctr: info.ctr.label, position: info.position.label, change: "Click change" };

  return (
    <Card>
      <CardHeader title="Pages and queries" description={`${scope}. Up to ${sourceLimit} rows ranked by clicks from the provider.`}>
        <AnalyticsActions page="search-traffic" scope={exportScope} csv={source.isPlaceholderData ? undefined : {
          headers: [tab === "pages" ? "Page" : "Query", "Clicks", "Impressions", "CTR", "Average position", "Previous clicks", "Click change"],
          rows: shown.map((r) => [r.value, r.clicks, r.impressions, r.ctr, r.position || null, r.previous_clicks ?? null, delta(r)]),
        }} />
      </CardHeader>
      <div className="flex flex-wrap items-center gap-2 border-y border-line px-4 py-3">
        <Segmented label="Traffic breakdown" value={tab} options={[{ id: "pages", label: "Pages" }, { id: "queries", label: "Queries" }]} onChange={(value) => view.set({ tab: value === "pages" ? null : value, search: null, segment: null, page: null })} />
        <input type="search" aria-label={`Search ${tab}`} placeholder={`Search ${tab}`} value={view.get("search")} className={cx(inputClass, "w-full sm:max-w-52")} onChange={(e) => view.set({ search: e.target.value, page: null })} />
        {tab === "queries" && (
          <select aria-label="Brand filter" className={selectClass} value={segment} onChange={(e) => view.set({ segment: e.target.value, page: null })}>
            <option value="">All queries</option><option value="brand">Branded</option><option value="nonbrand">Non-branded</option>
          </select>
        )}
        <select aria-label="Sort traffic" className={selectClass} value={metric} onChange={(e) => view.set({ sort: e.target.value, page: null })}>
          {fields.map((m) => <option key={m} value={m}>Sort by {labels[m].toLowerCase()}</option>)}
        </select>
      </div>
      {source.isPending ? <Pending /> : source.isError ? <div className="px-4 py-3"><ErrorNote error={source.error} /></div> : shown.length === 0 ? (
        <p className="px-4 py-8 text-center text-sm text-muted">No {tab} match this view.</p>
      ) : (
        <>
          <ScrollX label={tab}>
            <table className={cx("w-full min-w-[40rem] table-fixed text-sm tabular-nums", source.isPlaceholderData && "opacity-60")}>
              <thead className="bg-header text-xs text-muted"><tr>
                <th scope="col" className="px-4 py-2 text-left font-medium">{tab === "pages" ? "Page" : "Query"}</th>
                {fields.map((m) => <th scope="col" aria-sort={metric === m ? m === "position" ? "ascending" : "descending" : undefined} key={m} className="w-22 px-2 py-2 text-right font-medium last:w-27 last:pr-4">{labels[m]}</th>)}
              </tr></thead>
              <tbody className="divide-y divide-line">
                {shown.slice(from, from + pageSize).map((r) => {
                  const diff = delta(r);
                  return (
                    <tr key={r.value} className="hover:bg-subtle">
                      <td className="px-4 py-2">
                        {tab === "pages" ? <a className="flex items-center gap-1 text-accent hover:underline" title={r.value} href={r.value} target="_blank" rel="noreferrer"><span className="truncate">{pagePath(r.value)}</span><Icon name="external" className="size-3" /></a> :
                          <span className="flex items-center gap-2"><span className="truncate" title={r.value}>{r.value}</span>{r.branded && <Badge>Branded</Badge>}</span>}
                      </td>
                      <td className="px-2 py-2 text-right font-medium">{count(r.clicks)}</td>
                      <td className="px-2 py-2 text-right">{count(r.impressions)}</td>
                      <td className="px-2 py-2 text-right">{ctr(r.ctr)}</td>
                      <td className="px-2 py-2 text-right">{position(r.position)}</td>
                      <td className={cx("px-4 py-2 text-right font-medium", diff != null && diff > 0 && "text-success", diff != null && diff < 0 && "text-danger")} title={diff == null ? "No reported comparison" : "Compared with the preceding equal-length window"}>{diff == null ? "—" : `${diff > 0 ? "+" : ""}${count(diff)}`}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </ScrollX>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line px-4 py-2 text-xs text-muted">
            <span>{from + 1}–{Math.min(shown.length, from + pageSize)} of {shown.length} {tab}</span>
            {lastPage > 1 && <div className="flex gap-1">
              <Button size="sm" disabled={page === 1} onClick={() => view.set({ page: page - 1 })}>Previous</Button>
              <Button size="sm" disabled={page === lastPage} onClick={() => view.set({ page: page + 1 })}>Next</Button>
            </div>}
          </div>
        </>
      )}
    </Card>
  );
}
