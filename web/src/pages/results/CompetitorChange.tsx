import { BrandMark } from "../../brandmark";
import type { Run, ShareSeries } from "../../api";
import { shortDay } from "../../lines";
import { useBrands, useMentionHistory } from "../../queries";
import { Button, Card, CardHeader, ErrorNote, Pending } from "../../ui";
import { runTime, useView } from "../../view";

export function mentionsInCheck(history: ShareSeries[], run: number) {
  const brands = new Map<number, ShareSeries["points"][number]["brands"][number]>();
  let answered = 0;
  for (const series of history) {
    const point = series.points.find((p) => p.run_id === run);
    if (!point) continue;
    answered += point.answered;
    for (const brand of point.brands) {
      const previous = brands.get(brand.brand_id);
      brands.set(brand.brand_id, { ...brand, mentions: (previous?.mentions ?? 0) + brand.mentions });
    }
  }
  return { answered, brands };
}

export function CompetitorChange({ id, before, after }: { id: number; before?: Run; after?: Run }) {
  const view = useView();
  const tracked = useBrands().data?.find((brand) => brand.id === id);
  const history = useMentionHistory(before && runTime(before), !!after);
  const earlier = history.data && before ? mentionsInCheck(history.data, before.id) : null;
  const later = history.data && after ? mentionsInCheck(history.data, after.id) : null;
  const name = later?.brands.get(id)?.name ?? earlier?.brands.get(id)?.name ?? tracked?.name;
  const comparing = before && after;

  return (
    <Card>
      <CardHeader title={<span className="flex items-center gap-2">{name && <BrandMark id={id} name={name} size={20} />}{name ?? "Competitor"} · Check comparison</span>}
        description="Mentions across all AI apps in the two checks behind this recommendation.">
        <Button size="sm" variant="ghost" onClick={() => view.set({ competitor: null, before: null, after: null })}>Clear comparison</Button>
      </CardHeader>
      {comparing && history.isPending ? <Pending /> : history.isError ? <ErrorNote error={history.error} /> :
        comparing && earlier?.answered && later?.answered && name ? (
          <dl className="grid grid-cols-2 gap-3 px-4 pb-4 text-sm">
            {[{ run: before, counts: earlier }, { run: after, counts: later }].map(({ run, counts }) => (
              <div key={run.id} className="rounded-control bg-subtle px-3 py-2">
                <dt className="text-muted">Check #{run.id} · {shortDay(runTime(run))}</dt>
                <dd className="mt-1 font-semibold tabular-nums">{counts.brands.get(id)?.mentions ?? 0} of {counts.answered} answers</dd>
              </div>
            ))}
          </dl>
        ) : <p className="px-4 pb-4 text-sm text-muted">This comparison is unavailable. Both checks need scored answers and the competitor must still be tracked.</p>}
    </Card>
  );
}
