import { useId, useState, type ReactNode } from "react";
import { useSurfaces } from "../../queries";
import { Button, cx, Dialog, DialogBody, Icon, PageHeader, selectClass, useWide } from "../../ui";
import { ranges, useView } from "../../view";
import { SectionTabs, useSection } from "../../nav";

export function Segmented<T extends string>({
  label, value, options, onChange, size = "md", className, compact = false,
}: {
  label: string;
  value: T;
  options: readonly { id: T; label: string }[];
  onChange: (v: T) => void;
  size?: "sm" | "md";
  className?: string;
  compact?: boolean;
}) {
  const id = useId();
  const wide = useWide();
  if (compact && !wide) {
    return (
      <select aria-label={label} className={cx(selectClass, "max-w-28 text-sm max-[360px]:pl-2 max-[360px]:text-xs")} value={value} onChange={(e) => onChange(e.target.value as T)}>
        {options.map((o) => <option key={o.id} value={o.id}>{o.label}</option>)}
      </select>
    );
  }
  return (
    <div role="radiogroup" aria-label={label} className={cx("inline-flex max-w-full flex-wrap rounded-control bg-subtle p-1", className)}>
      {options.map((o) => (
        <label key={o.id} className={cx(
          "relative inline-flex cursor-pointer items-center justify-center rounded-inner text-center text-xs font-medium transition-colors has-focus-visible:outline-2 has-focus-visible:outline-ring",
          size === "sm" ? "min-h-11 min-w-11 px-2 md:min-h-7 md:min-w-0" : "min-h-11 min-w-11 px-2.5 md:min-h-8 md:min-w-0",
          value === o.id ? "bg-surface text-fg shadow-raised" : "text-muted hover:text-fg",
        )}>
          <input className="sr-only" type="radio" name={id} value={o.id} checked={value === o.id} onChange={() => onChange(o.id)} />
          {o.label}
        </label>
      ))}
    </div>
  );
}

export function ViewHeader({
  title, action, range = true, scope = true, grouping = false,
}: {
  title: string;
  action?: ReactNode;
  range?: boolean;
  scope?: boolean;
  grouping?: boolean;
}) {
  const section = useSection();
  return (
    <>
      <PageHeader title={section?.tabs ? section.label : title} tabs={!!section?.tabs}>
        {(range || scope) && <Filters range={range} scope={scope} grouping={grouping} />}
        {action}
      </PageHeader>
      {section?.tabs && <SectionTabs item={section} />}
    </>
  );
}

function Filters({ range, scope, grouping }: { range: boolean; scope: boolean; grouping: boolean }) {
  const view = useView();
  const surfaces = useSurfaces();
  const [open, setOpen] = useState(false);
  const used = surfaces.data?.filter((s) => s.pairs.length > 0) ?? [];
  const surface = view.get("surface");
  const model = view.get("model");
  const selected = used.find((s) => s.key === surface);
  const models = [...new Set((selected ? [selected] : used).flatMap((s) => s.pairs.map((p) => p.model)).filter(Boolean))].sort();
  const rangeLabel = ranges.find((r) => r.id === view.get("range"))?.label ?? "30 days";
  const summary = [range ? rangeLabel : undefined, scope ? selected?.title ?? (surface || "All AI apps") : undefined, scope && model ? model : undefined, grouping && !model && view.get("by") === "model" ? "By model" : undefined].filter(Boolean).join(" · ");
  const filtered = (range && view.get("range") !== "30d") || (scope && (surface || model || (grouping && view.get("by"))));
  const reset = () => view.set({ ...(range ? { range: null } : {}), ...(scope ? { surface: null, model: null, by: null } : {}) });
  const labelClass = "flex min-w-0 items-center justify-between gap-2 text-xs font-medium whitespace-nowrap text-muted";
  const fields = (
    <>
      {range && (
        <label className={labelClass}>
          Range
          <select aria-label="Date range" className={selectClass} value={view.get("range")} onChange={(e) => view.set({ range: e.target.value })}>
            {ranges.map((r) => <option key={r.id} value={r.id}>{r.label}</option>)}
          </select>
        </label>
      )}
      {scope && (
        <>
          <label className={labelClass}>
            AI app
            <select aria-label="AI app" className={cx(selectClass, surface ? "md:max-w-44" : "md:w-32")} title={selected?.title} value={surface} onChange={(e) => {
              const next = used.find((s) => s.key === e.target.value);
              view.set({ surface: e.target.value, model: model && next && !next.pairs.some((p) => p.model === model) ? null : model });
            }}>
              <option value="">All AI apps</option>
              {surface && !selected && <option value={surface}>{surface}</option>}
              {used.map((s) => <option key={s.key} value={s.key}>{s.title}</option>)}
            </select>
          </label>
          {(models.length > 0 || model) && (
            <label className={labelClass}>
              Model
              <select aria-label="Model" className={cx(selectClass, model ? "md:max-w-52" : "md:w-32")} title={model || undefined} value={model} onChange={(e) => view.set({ model: e.target.value })}>
                <option value="">All models</option>
                {model && !models.includes(model) && <option value={model}>{model}</option>}
                {models.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
            </label>
          )}
          {grouping && !model && models.length > 0 && (
            <label className={labelClass}>
              Group by
              <select aria-label="Group by" className={selectClass} value={view.get("by")} onChange={(e) => view.set({ by: e.target.value })}>
                <option value="">AI app</option><option value="model">Model</option>
              </select>
            </label>
          )}
        </>
      )}
    </>
  );
  return (
    <div data-load-visible className="min-w-0">
      <Button size="sm" aria-haspopup="dialog" aria-label={`Report filters, ${summary}`} title={summary} onClick={() => setOpen(true)} className={cx("max-w-full", filtered && "border-accent text-accent")}>
        <Icon name={range ? "calendar" : "filter"} className="hidden size-3.5 md:block" />
        <span className="hidden max-w-[28vw] truncate md:block">{summary}</span>
        <Icon name="down" className="hidden size-3.5 md:block" />
        <Icon name="filter" className="size-4 md:hidden" />
      </Button>
      <Dialog open={open} onClose={() => setOpen(false)} title="Filters">
        <DialogBody>
          <div className="space-y-3">{fields}</div>
          <div className="mt-4 flex justify-between">
            <Button variant="ghost" onClick={reset} disabled={!filtered}>Reset filters</Button>
            <Button variant="primary" onClick={() => setOpen(false)}>Done</Button>
          </div>
        </DialogBody>
      </Dialog>
    </div>
  );
}
