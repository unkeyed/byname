import { useQuery } from "@tanstack/react-query";
import { api, type Answer, type BrandEntry } from "../../api";
import { shortUrl } from "../../lines";
import { Markdown } from "../../markdown";
import { money } from "../../money";
import { keys, useBrands, useSettings } from "../../queries";
import { Badge, CopyButton, cx, ErrorNote, Icon, Pending, scrollArea } from "../../ui";
import { Segmented } from "./Header";

const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");

/** How the answer text marks you, a competitor, and a brand you don't track. */
const markClass = {
  self: "bg-you font-semibold text-you-fg",
  competitor: "bg-subtle-strong text-fg",
  other: "bg-transparent text-fg underline decoration-dashed decoration-line-strong underline-offset-2",
};

export function AnswerPicker({ ids, selected, onPick }: { ids: number[]; selected: number; onPick: (id: number) => void }) {
  if (ids.length < 2) return null;
  return (
    <Segmented
      compact
      label="Answer"
      value={String(selected)}
      options={ids.map((id, i) => ({ id: String(id), label: `Answer ${i + 1}` }))}
      onChange={(v) => onPick(Number(v))}
    />
  );
}

export function AnswerView({ id, comparing, preview }: { id: number; comparing?: boolean; preview?: boolean }) {
  const answer = useQuery({ queryKey: keys.answer(id), queryFn: () => api.answer(id) });
  const brands = useBrands();
  const settings = useSettings();
  if (answer.isPending) return <Pending />;
  if (answer.isError) return <ErrorNote error={answer.error} />;
  const a: Answer = answer.data;
  const names = new Map<string, "self" | "competitor" | "other">();
  const add = (b: Pick<BrandEntry, "name" | "aliases">, kind: "self" | "competitor" | "other") => [b.name, ...(b.aliases ?? [])].filter(Boolean).forEach((n) => names.set(n, kind));
  for (const o of a.others) add({ name: o.name, aliases: [] }, "other");
  for (const b of brands.data ?? []) if (b.kind === "competitor") add(b, "competitor");
  for (const b of brands.data ?? []) if (b.kind === "self") add(b, "self");
  if (settings.data) add(settings.data.brand, "self");
  const pattern = [...names.keys()].sort((x, y) => y.length - x.length).map(escape).join("|");
  const brandRe = pattern ? new RegExp(`\\b(${pattern})\\b`, "g") : null;
  const mark = (text: string) =>
    brandRe
      ? text.split(brandRe).map((p, i) =>
          i % 2 === 1 ? (
            <mark key={i} className={cx("rounded-inner px-0.5", preview && names.get(p) === "self" ? "bg-accent-soft font-semibold text-accent" : markClass[names.get(p) ?? "other"])}>
              {p}
            </mark>
          ) : (
            p
          ),
        )
      : text;

  return (
    <div className={preview ? "min-w-0" : "min-w-0 rounded-surface border border-line bg-surface shadow-raised"}>
      {preview ? (
        <div className="mb-2 flex items-center justify-between">
          <h3 className="text-sm font-semibold">Saved answer</h3>
          {a.status === "ok" && a.text && <CopyButton text={a.text} label="Copy answer" className="-mr-2 [&>span]:sr-only" />}
        </div>
      ) : !comparing && <h3 className="sr-only">Full answer</h3>}
      {!preview && (
        <div className="flex flex-wrap items-center gap-2 border-b border-line px-4 py-3 text-xs text-muted">
          {a.mentioned ? <Badge tone="success">Named you{a.position != null && ` at #${a.position}`}</Badge> : <Badge>Not named</Badge>}
          {a.cited && <Badge tone="info">Linked to your site</Badge>}
          {a.reported_model && <span className="[overflow-wrap:anywhere]">Model {a.reported_model}</span>}
          <span>{a.cost_usd == null ? <span className="text-warn">No price reported</span> : money(a.cost_usd)}</span>
          <span className="ml-auto flex items-center gap-2">
            <mark className="rounded-inner bg-you px-1 font-semibold text-you-fg">You</mark>
            <mark className="rounded-inner bg-subtle-strong px-1 text-fg">Competitor</mark>
            {a.others.length > 0 && <mark className={cx("rounded-inner px-1", markClass.other)}>Not tracked</mark>}
          </span>
        </div>
      )}
      {a.status === "failed" ? (
        <p className="px-3 py-3 text-sm text-danger">The call failed: {a.error || "no reason given"}.</p>
      ) : a.status === "no_answer" ? (
        <p className="px-3 py-3 text-sm text-muted">This AI app showed no AI answer for this question.</p>
      ) : (
        <div className={cx("text-base leading-relaxed [overflow-wrap:anywhere]", preview ? "text-muted" : "p-4 md:p-5", comparing && "md:max-h-[55dvh]", comparing && scrollArea)}>
          <Markdown text={a.text} mark={mark} />
        </div>
      )}
      {a.citations.length > 0 && (
        <div className={cx("border-t border-line", preview ? "mt-6 pt-5" : "px-4 py-3")}>
          <h4 className="mb-2 flex items-center gap-2 text-sm font-semibold">Sources <Badge>{a.citations.length}</Badge></h4>
          <ol className="text-sm">
            {a.citations.map((c, i) => (
              <li key={i} className="flex items-center gap-2">
                <span className="rounded bg-accent-soft px-1.5 font-mono text-2xs text-accent tabular-nums">{i + 1}</span>
                <a href={c.url} target="_blank" rel="noreferrer noopener" title={c.url} className={cx("inline-flex min-h-11 min-w-0 flex-1 items-center justify-between gap-1.5 py-1.5 text-muted underline-offset-2 hover:text-accent hover:underline md:min-h-9", c.is_self && "font-medium text-accent")}>
                  <span className="line-clamp-2 [overflow-wrap:anywhere]">{shortUrl(c.url)}</span>
                  <Icon name="external" className="size-3" />
                </a>
                {c.is_self && <Badge tone="info">Yours</Badge>}
              </li>
            ))}
          </ol>
        </div>
      )}
      {!preview && a.fan_out && a.fan_out.length > 0 && (
        <div className="border-t border-line px-4 py-3 text-xs [overflow-wrap:anywhere]">
          <span className="text-muted">The AI searched Google for </span>
          {a.fan_out.map((f, i) => (
            <span key={i}>
              {i > 0 && ", "}“{f}”
            </span>
          ))}
        </div>
      )}
      {!preview && a.status === "ok" && a.text && (
        <div className="flex items-center justify-end rounded-b-surface border-t border-line bg-header px-2 py-1">
          <CopyButton text={a.text} label="Copy answer" />
        </div>
      )}
    </div>
  );
}
