import { useId, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { axisLabels } from "./lines";
import { cx, Icon, useMedia } from "./ui";

/**
 * A chart's figures as a table, behind a toggle. The table renders on first
 * open, since a year of checks is thousands of cells. It then stays, so closing
 * it keeps its scroll position.
 */
export function ChartTable({ className, children }: { className?: string; children: ReactNode }) {
  const [opened, setOpened] = useState(false);
  return (
    <details className={cx("group/table text-xs", className)} onToggle={(e) => e.currentTarget.open && setOpened(true)}>
      <TableToggle />
      {opened && children}
    </details>
  );
}

function TableToggle() {
  return (
    <summary className="inline-flex min-h-11 cursor-pointer list-none items-center gap-1.5 rounded-inner font-medium text-muted hover:text-fg md:min-h-6">
      <Icon name="table" className="size-3.5" />
      <span className="group-open/table:hidden">Show as a table</span>
      <span className="hidden group-open/table:inline">Hide table</span>
    </summary>
  );
}

export function useWidth<T extends HTMLElement>() {
  const ref = useRef<T>(null);
  const [width, setWidth] = useState(0);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setWidth(Math.floor(e.contentRect.width)));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return [ref, width] as const;
}

/** A line's key: a short stroke of its colour, dashed for an approximation, as in the chart. */
export function LineKey({ color, dashed, className }: { color: string; dashed?: boolean; className?: string }) {
  return (
    <svg viewBox="0 0 16 4" className={cx("h-1 w-4 shrink-0", className)} aria-hidden="true">
      <line x1="1" y1="2" x2="15" y2="2" stroke={color} strokeWidth="2.5" strokeLinecap="round" strokeDasharray={dashed ? "3 3" : undefined} />
    </svg>
  );
}

export interface ChartLine {
  key: string;
  label: string;
  color: string;
  /** Drawn dashed and named as an approximation. */
  approx: boolean;
  /** One per x, null where the line has no value. */
  values: (number | null)[];
}

export interface ChartX {
  key: string;
  label: string;
  title: string;
}


/** An event on the x axis, such as a merged change, drawn as a hairline with a flag. */
export interface ChartMarker {
  /** The index into xs. */
  at: number;
  label: string;
  onOpen?: () => void;
}

const M = { top: 10, right: 14, bottom: 24, left: 40 };
const rateTicks = [0, 0.25, 0.5, 0.75, 1];

/** Round steps from 0 that cover max, for counts. */
export function niceTicks(max: number, count = 4): number[] {
  if (!(max > 0)) return [0, 1];
  const raw = max / count;
  const mag = 10 ** Math.floor(Math.log10(raw));
  const step = ([1, 2, 2.5, 5, 10].find((s) => s * mag >= raw) ?? 10) * mag;
  const out: number[] = [];
  for (let t = 0; t < max + step * 1e-9; t += step) out.push(t);
  if (out[out.length - 1] < max) out.push(out[out.length - 1] + step);
  return out;
}

/**
 * Lines over an x axis of runs or days, on rates from 0 to 1 unless ticks
 * set the scale. A crosshair snaps to the nearest x and the tooltip lists
 * every line there; arrow keys move it too. Values from partialFrom on are
 * provisional: drawn dashed and faded on a shaded band.
 */
export function LineChart({
  xs,
  lines,
  format,
  height: preferredHeight = 240,
  label,
  ticks = rateTicks,
  partialFrom,
  partialNote = "Partial: may still change",
  markers = [],
  highlighted,
}: {
  xs: ChartX[];
  lines: ChartLine[];
  format: (v: number) => string;
  height?: number;
  label: string;
  ticks?: number[];
  partialFrom?: number;
  partialNote?: string;
  markers?: ChartMarker[];
  highlighted?: string;
}) {
  const [ref, width] = useWidth<HTMLDivElement>();
  const fillId = useId();
  const height = useMedia("(height < 32rem)") ? Math.min(preferredHeight, 180) : preferredHeight;
  const [cursor, setHover] = useState<number | null>(null);
  const hover = cursor != null && cursor >= 0 && cursor < xs.length ? cursor : null;
  const active = lines.find((line) => line.key === highlighted);
  const w = Math.max(width, 160);
  const iw = w - M.left - M.right;
  const ih = height - M.top - M.bottom;
  const lo = ticks[0];
  const hi = ticks[ticks.length - 1];
  const x = (i: number) => M.left + (xs.length === 1 ? iw / 2 : (i / (xs.length - 1)) * iw);
  const y = (v: number) => M.top + (1 - (v - lo) / (hi - lo || 1)) * ih;
  const partial = partialFrom != null && partialFrom < xs.length ? partialFrom : null;

  const path = (values: (number | null)[], from = 0, to = values.length - 1) => {
    let d = "";
    let pen = false;
    values.forEach((v, i) => {
      if (v == null || i < from || i > to) {
        pen = false;
        return;
      }
      d += `${pen ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`;
      pen = true;
    });
    return d;
  };

  const pick = (clientX: number, el: Element) => {
    const left = el.getBoundingClientRect().left;
    const rel = clientX - left - M.left;
    const i = xs.length === 1 ? 0 : Math.round((rel / iw) * (xs.length - 1));
    setHover(Math.max(0, Math.min(xs.length - 1, i)));
  };

  const labelled = axisLabels(xs.length, Math.max(1, Math.ceil(xs.length / Math.max(2, Math.floor(iw / 72)))));
  const rows = hover == null ? [] : lines.filter((l) => l.values[hover] != null).sort((a, b) => (b.values[hover] ?? 0) - (a.values[hover] ?? 0));
  const tipLeft = hover == null ? 0 : x(hover);
  const bandLeft = partial == null ? 0 : partial === 0 ? M.left : (x(partial - 1) + x(partial)) / 2;
  const here = hover == null ? [] : markers.filter((m) => m.at === hover);

  return (
    <div ref={ref} className="relative">
      <svg
        width={w}
        height={height}
        role="img"
        aria-label={label}
        tabIndex={0}
        className="block max-w-full touch-pan-y rounded-inner outline-none focus-visible:outline-2 focus-visible:outline-ring"
        onPointerDown={(e) => {
          if (e.pointerType === "touch") {
            e.currentTarget.focus({ preventScroll: true });
            pick(e.clientX, e.currentTarget);
          }
        }}
        onPointerMove={(e) => pick(e.clientX, e.currentTarget)}
        onPointerLeave={(e) => { if (e.pointerType !== "touch") setHover(null); }}
        onPointerCancel={() => setHover(null)}
        onBlur={() => setHover(null)}
        onKeyDown={(e) => {
          if (e.key === "ArrowRight") setHover(Math.min(xs.length - 1, (hover ?? -1) + 1));
          else if (e.key === "ArrowLeft") setHover(Math.max(0, (hover ?? xs.length) - 1));
          else if (e.key === "Home") setHover(0);
          else if (e.key === "End") setHover(xs.length - 1);
          else if (e.key === "Escape") setHover(null);
          else return;
          e.preventDefault();
        }}
      >
        {lines.length === 1 && xs.length > 1 && lines[0].values.every((v) => v != null) && (
          <>
            <defs>
              <linearGradient id={fillId} x1="0" x2="0" y1="0" y2="1">
                <stop stopColor={lines[0].color} stopOpacity=".12" />
                <stop offset="1" stopColor={lines[0].color} stopOpacity=".01" />
              </linearGradient>
            </defs>
            <path d={`${path(lines[0].values)} L${x(xs.length - 1)},${y(lo)} L${x(0)},${y(lo)} Z`} fill={`url(#${fillId})`} />
          </>
        )}
        {partial != null && (
          <g>
            <rect x={bandLeft} y={M.top} width={w - M.right - bandLeft} height={ih} fill="var(--subtle)" />
            {w - M.right - bandLeft >= 44 && (
              <text x={w - M.right - 4} y={M.top + 10} textAnchor="end" className="fill-faint text-2xs">
                Partial
              </text>
            )}
          </g>
        )}
        {ticks.map((t) => (
          <g key={t}>
            <line x1={M.left} x2={w - M.right} y1={y(t)} y2={y(t)} stroke={t === lo ? "var(--line-strong)" : "var(--line)"} strokeWidth="1" strokeDasharray={t === lo ? undefined : "3 4"} />
            <text x={M.left - 8} y={y(t)} dy="0.32em" textAnchor="end" className="fill-faint text-2xs tabular-nums">
              {format(t)}
            </text>
          </g>
        ))}
        {xs.map((p, i) =>
          labelled.has(i) ? (
            <text key={p.key} x={x(i)} y={height - 6} textAnchor={xs.length === 1 ? "middle" : i === 0 ? "start" : i === xs.length - 1 ? "end" : "middle"} className="fill-faint text-2xs">
              {p.label}
            </text>
          ) : null,
        )}
        {markers.map((m) => (
          <g key={`${m.at}-${m.label}`}>
            <line x1={x(m.at)} x2={x(m.at)} y1={M.top} y2={M.top + ih} stroke="var(--muted)" strokeOpacity="0.6" strokeWidth="1" />
            <circle cx={x(m.at)} cy={M.top} r="3.5" fill="var(--muted)" stroke="var(--surface)" strokeWidth="1.5">
              <title>{m.label}</title>
            </circle>
          </g>
        ))}
        {hover != null && <line x1={tipLeft} x2={tipLeft} y1={M.top} y2={M.top + ih} stroke="var(--faint)" strokeWidth="1" strokeDasharray="3 3" />}
        {lines.map((l) => {
          const last = l.values.reduce<number>((at, v, i) => (v == null ? at : i), -1);
          const dash = l.approx ? "5 4" : undefined;
          return (
            <g key={l.key} className="transition-opacity" opacity={active && active !== l ? 0.16 : 1}>
              {partial == null ? (
                <path d={path(l.values)} fill="none" stroke={l.color} strokeWidth={active === l ? 3 : 2.25} strokeLinejoin="round" strokeLinecap="round" strokeDasharray={dash} />
              ) : (
                <>
                  <path d={path(l.values, 0, partial - 1)} fill="none" stroke={l.color} strokeWidth={active === l ? 3 : 2.25} strokeLinejoin="round" strokeLinecap="round" strokeDasharray={dash} />
                  <path d={path(l.values, Math.max(0, partial - 1))} fill="none" stroke={l.color} strokeOpacity="0.55" strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" strokeDasharray="2 4" />
                </>
              )}
              {l.values.map((v, i) => {
                const isolated = v != null && l.values[i - 1] == null && l.values[i + 1] == null;
                return v != null && (i === last || isolated || i === hover) ? (
                  <circle key={i} cx={x(i)} cy={y(v)} r={i === hover ? 5 : 4.25} fill={l.color} fillOpacity={partial != null && i >= partial ? 0.55 : 1} stroke="var(--surface)" strokeWidth="2" />
                ) : null;
              })}
            </g>
          );
        })}
      </svg>
      {markers.filter((m) => m.onOpen).map((m) => (
        <button
          key={`${m.at}-${m.label}`}
          type="button"
          aria-label={`Open site change: ${m.label}`}
          title={m.label}
          className="absolute top-0 size-6 -translate-x-1/2 cursor-pointer rounded-full border border-accent bg-surface text-accent hover:bg-accent-soft"
          style={{ left: x(m.at) }}
          onClick={m.onOpen}
        >
          <span aria-hidden="true" className="mx-auto block size-2 rounded-full bg-accent" />
        </button>
      ))}
      {hover != null && (rows.length > 0 || here.length > 0) && (
        <div
          role="status"
          className="pointer-events-none absolute top-1 z-10 w-56 max-w-full rounded-control bg-surface px-3 py-2.5 text-xs shadow-floating"
          style={tipLeft > w / 2 ? { right: Math.max(0, Math.min(w - 224, w - tipLeft + 12)) } : { left: Math.max(0, Math.min(w - 224, tipLeft + 12)) }}
        >
          <div className="mb-1.5 text-muted">{xs[hover].title}</div>
          <ul className="space-y-1">
            {rows.map((l) => (
              <li key={l.key} className="flex items-center gap-2">
                <LineKey color={l.color} dashed={l.approx} />
                <span className="min-w-10 font-semibold tabular-nums">{format(l.values[hover]!)}</span>
                <span className="min-w-0 truncate text-muted">
                  {l.label}
                  {l.approx && " (approx.)"}
                </span>
              </li>
            ))}
          </ul>
          {partial != null && hover >= partial && <div className="mt-1.5 text-warn">{partialNote}</div>}
          {here.map((m) => (
            <div key={m.label} className="mt-1.5 flex items-start gap-1.5 text-fg">
              <span className="mt-1 size-2 shrink-0 rounded-full bg-muted" aria-hidden="true" />
              <span className="min-w-0 [overflow-wrap:anywhere]">{m.label}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

/** Preserve gaps in the series and draw an isolated observation as one dot. */
export function Sparkline({ values, className, color = "var(--accent)" }: { values: (number | null)[]; className?: string; color?: string }) {
  const id = useId();
  const w = 120;
  const h = 44;
  const present = values.filter((v): v is number => v != null);
  if (!present.length) return null;
  const lo = Math.min(...present);
  const hi = Math.max(...present);
  const x = (i: number) => values.length === 1 ? w / 2 : 4 + i / (values.length - 1) * (w - 9);
  const y = (v: number) => hi === lo ? h / 2 : 5 + (hi - v) / (hi - lo) * (h - 13);
  const last = values.lastIndexOf(present[present.length - 1]);
  const path = values.map((v, i) => v == null ? "" : `${values[i - 1] == null ? "M" : "L"}${x(i)},${y(v)}`).join("");
  return (
    <svg viewBox={`0 0 ${w} ${h}`} width={96} height={36} className={className} aria-hidden="true">
      {present.length === values.length && (
        <>
          <defs>
            <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
              <stop stopColor={color} stopOpacity=".22" />
              <stop offset="1" stopColor={color} stopOpacity=".01" />
            </linearGradient>
          </defs>
          <path d={`${path} L${x(last)},${h} L${x(0)},${h} Z`} fill={`url(#${id})`} />
        </>
      )}
      <path d={path} fill="none" stroke={color} strokeWidth="2" strokeLinejoin="round" strokeLinecap="round" />
      {values.map((v, i) => v != null && (i === last || (values[i - 1] == null && values[i + 1] == null)) && (
        <circle key={i} cx={x(i)} cy={y(v)} r="3.5" fill={color} stroke="var(--surface)" strokeWidth="1.5" />
      ))}
    </svg>
  );
}

export interface Segment {
  key: string;
  label: string;
  value: number;
  color: string;
}

/** Part to whole at a glance; the list beside it carries the figures. */
export function Donut({ segments, size = 168, children, label }: { segments: Segment[]; size?: number; children?: ReactNode; label: string }) {
  const total = segments.reduce((s, x) => s + x.value, 0);
  const r = size / 2;
  const inner = r * 0.64;
  let angle = -Math.PI / 2;
  const arcs = segments
    .filter((s) => s.value > 0)
    .map((s) => {
      const sweep = total ? (s.value / total) * Math.PI * 2 : 0;
      const a0 = angle;
      const a1 = angle + sweep;
      angle = a1;
      const large = sweep > Math.PI ? 1 : 0;
      const pt = (a: number, rad: number) => `${(r + rad * Math.cos(a)).toFixed(2)},${(r + rad * Math.sin(a)).toFixed(2)}`;
      const d =
        sweep >= Math.PI * 2 - 1e-6
          ? `M${pt(0, r)}A${r},${r} 0 1 1 ${pt(Math.PI, r)}A${r},${r} 0 1 1 ${pt(0, r)}M${pt(0, inner)}A${inner},${inner} 0 1 0 ${pt(Math.PI, inner)}A${inner},${inner} 0 1 0 ${pt(0, inner)}Z`
          : `M${pt(a0, r)}A${r},${r} 0 ${large} 1 ${pt(a1, r)}L${pt(a1, inner)}A${inner},${inner} 0 ${large} 0 ${pt(a0, inner)}Z`;
      return { ...s, d };
    });
  return (
    <div className="relative shrink-0" style={{ width: size, height: size }}>
      <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} role="img" aria-label={label}>
        {total === 0 && <circle cx={r} cy={r} r={(r + inner) / 2} fill="none" stroke="var(--line)" strokeWidth={r - inner} />}
        {arcs.map((a) => (
          <path key={a.key} d={a.d} fill={a.color} stroke="var(--surface)" strokeWidth="2" fillRule="evenodd">
            <title>{a.label}</title>
          </path>
        ))}
      </svg>
      {children && <div className="absolute inset-0 grid place-items-center text-center">{children}</div>}
    </div>
  );
}
