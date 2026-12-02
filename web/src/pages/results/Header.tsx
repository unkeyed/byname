import { useId, useState, type ReactNode } from "react";
import { useSurfaces } from "../../queries";
import { useEntity } from "../../routing";
import { Button, cx, Dialog, DialogBody, Icon, PageHeader, selectClass } from "../../ui";
import { ranges, useView } from "../../view";
import { SectionTabs, useSection } from "../../nav";

export function Segmented<T extends string>({
  label, value, options, onChange, size = "md", className,
}: {
  label: string;
  value: T;
  options: { id: T; label: string }[];
  onChange: (v: T) => void;
  size?: "sm" | "md";
  className?: string;
}) {
  const id = useId();
  return (
    <div role="radiogroup" aria-label={label} className={cx("inline-flex max-w-full flex-wrap rounded-control border border-line bg-surface p-0.5", className)}>
      {options.map((o) => (
        <label key={o.id} className={cx(
          "relative inline-flex cursor-pointer items-center justify-center rounded-inner text-center text-xs font-medium transition-colors has-focus-visible:outline-2 has-focus-visible:outline-ring",
          size === "sm" ? "min-h-11 min-w-11 px-2 md:min-h-7 md:min-w-0" : "min-h-11 min-w-11 px-2.5 md:min-h-8 md:min-w-0",
          value === o.id ? "bg-accent-soft text-accent" : "text-muted hover:text-fg",
        )}>
          <input className="sr-only" type="radio" name={id} value={o.id} checked={value === o.id} onChange={() => onChange(o.id)} />
          {o.label}
        </label>
      ))}
    </div>
  );
}

export function ViewHeader({
  title, action, range = true, scope = true, grouping = false, context,
}: {
  title: string;
  action?: ReactNode;
  range?: boolean;
  scope?: boolean;
  grouping?: boolean;
  context?: string;
}) {
  const section = useSection();
  const { current } = useEntity();
  const label = [current?.name, section?.label, context].filter(Boolean).join(" / ");
  return (
    <>
      <PageHeader title={title} context={label}>{action}</PageHeader>
      {section?.tabs && <SectionTabs item={section} />}
      {(range || scope) && <Filters range={range} scope={scope} grouping={grouping} />}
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
  const summary = [range ? rangeLabel : undefined, scope ? selected?.title ?? (surface || "All AI apps") : undefined, scope && model ? model : undefined].filter(Boolean).join(" · ");
  const filtered = (range && view.get("range") !== "30d") || (scope && (surface || model || (grouping && view.get("by"))));
  const reset = () => view.set({ ...(range ? { range: null } : {}), ...(scope ? { surface: null, model: null, by: null } : {}) });
  const fields = (
    <>
      {range && (
        <label className="flex items-center justify-between gap-2 text-xs font-medium text-muted">
          Range
          <select aria-label="Date range" className={selectClass} value={view.get("range")} onChange={(e) => view.set({ range: e.target.value })}>
            {ranges.map((r) => <option key={r.id} value={r.id}>{r.label}</option>)}
          </select>
        </label>
      )}
      {scope && (
        <>
          <label className="flex items-center justify-between gap-2 text-xs font-medium text-muted">
            AI app
            <select aria-label="AI app" className={selectClass} value={surface} onChange={(e) => {
              const next = used.find((s) => s.key === e.target.value);
              view.set({ surface: e.target.value, model: model && next && !next.pairs.some((p) => p.model === model) ? null : model });
            }}>
              <option value="">All AI apps</option>
              {surface && !selected && <option value={surface}>{surface}</option>}
              {used.map((s) => <option key={s.key} value={s.key}>{s.title}</option>)}
            </select>
          </label>
          {(models.length > 0 || model) && (
            <label className="flex items-center justify-between gap-2 text-xs font-medium text-muted">
              Model
              <select aria-label="Model" className={cx(selectClass, "max-w-52")} value={model} onChange={(e) => view.set({ model: e.target.value })}>
                <option value="">All models</option>
                {model && !models.includes(model) && <option value={model}>{model}</option>}
                {models.map((m) => <option key={m} value={m}>{m}</option>)}
              </select>
            </label>
          )}
          {grouping && !model && models.length > 0 && (
            <label className="flex items-center justify-between gap-2 text-xs font-medium text-muted">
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
    <div data-load-visible className="shrink-0 border-b border-line bg-surface px-3 py-2 md:px-6">
      <div className="hidden flex-wrap items-center gap-x-4 gap-y-2 md:flex">
        {fields}
        {filtered && <Button size="sm" variant="ghost" onClick={reset}>Reset filters</Button>}
      </div>
      <div className="flex min-w-0 items-center justify-between gap-2 md:hidden">
        <span className="truncate text-xs font-medium text-muted">{summary}</span>
        <Button size="sm" onClick={() => setOpen(true)}><Icon name="filter" className="size-3.5" />Filters</Button>
      </div>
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
