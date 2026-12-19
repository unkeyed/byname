import { useId, useState, type ReactNode } from "react";
import { useSurfaces } from "../../queries";
import { useEntity } from "../../routing";
import { Button, cx, Dialog, DialogBody, Icon, PageHeader, selectClass, useMedia, useWide } from "../../ui";
import { ranges, useView } from "../../view";
import { SectionTabs, useSection } from "../../nav";

export function Segmented<T extends string>({
  label, value, options, onChange, size = "md", className, compact = false,
}: {
  label: string;
  value: T;
  options: { id: T; label: string }[];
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
  // Leave space to read the report in landscape and split-screen windows.
  const landscape = useMedia("(min-width: 36rem) and (height < 32rem)");
  const wide = useWide() && !landscape;
  const filters = (range || scope) && <Filters inline={wide} inHeader={landscape} range={range} scope={scope} grouping={grouping} />;
  const [open, setOpen] = useState(false);
  const { current } = useEntity();
  const label = [current?.name, section?.label, context].filter(Boolean).join(" / ");
  return (
    <>
      <PageHeader
        title={section?.tabs && !wide ? (
          <button type="button" aria-haspopup="dialog" aria-expanded={open} className="relative flex items-center gap-1.5 text-left after:absolute after:-inset-y-3 after:inset-x-0" onClick={() => setOpen(true)}>
            {title}
            <span className="mb-1 grid size-5 shrink-0 place-items-center rounded-full bg-subtle-strong text-muted"><Icon name="down" className="size-3.5" /></span>
          </button>
        ) : title}
        context={label}
        tabs={!!section?.tabs && wide}
      >
        {action}
        {landscape && filters}
      </PageHeader>
      {section?.tabs && (wide ? <SectionTabs item={section} /> : (
        <Dialog open={open} onClose={() => setOpen(false)} title={section.label}>
          <DialogBody><SectionTabs item={section} onSelect={() => setOpen(false)} /></DialogBody>
        </Dialog>
      ))}
      {!landscape && filters}
    </>
  );
}

function Filters({ inline, inHeader, range, scope, grouping }: { inline: boolean; inHeader: boolean; range: boolean; scope: boolean; grouping: boolean }) {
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
    <div data-load-visible className={inHeader ? "min-w-0" : cx("report-inset shrink-0 border-b border-line bg-surface", inline ? "py-3" : "py-2")}>
      {inline ? (
        <div className="report-width flex flex-wrap items-center gap-x-3 gap-y-2 xl:gap-x-5">
          {fields}
          {filtered && <Button size="sm" variant="ghost" onClick={reset}>Reset filters</Button>}
        </div>
      ) : (
        <div className="report-width flex min-w-0 items-center justify-between gap-2">
          <span className={cx("truncate text-xs font-medium text-muted", inHeader && "max-w-[25vw]")} title={summary}>{summary}</span>
          <Button size="sm" aria-haspopup="dialog" onClick={() => setOpen(true)}><Icon name="filter" className="size-3.5" />Filters</Button>
        </div>
      )}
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
