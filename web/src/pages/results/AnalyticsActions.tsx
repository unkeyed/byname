import { useState } from "react";
import { useLocation, useNavigate } from "react-router";
import { useMe } from "../../queries";
import { useEntity } from "../../routing";
import { Button, Dialog, DialogBody, Field, Icon, inputClass } from "../../ui";

type Csv = { headers: string[]; rows: (string | number | boolean | null)[][] };
type SavedView = { name: string; search: string };

const csvCell = (value: string | number | boolean | null) => {
  const text = String(value ?? "");
  // Spreadsheet apps can execute text cells beginning with a formula prefix.
  const safe = typeof value === "string" && /^[\s]*[=+\-@\t\r\n]/.test(text) ? "'" + text : text;
  return '"' + safe.replaceAll('"', '""') + '"';
};

function exportCsv(csv: Csv, slug: string, brand: string, scope: string, page: string) {
  const lines = [["Brand", "Scope", ...csv.headers], ...csv.rows.map((row) => [brand, scope, ...row])];
  const url = URL.createObjectURL(new Blob(["\ufeff", lines.map((row) => row.map(csvCell).join(",")).join("\r\n")], { type: "text/csv;charset=utf-8" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = `${slug}-${page}.csv`;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function AnalyticsActions({ page, scope, csv, exportLabel, compact }: { compact?: boolean; page: string; scope: string; csv?: Csv; exportLabel?: string }) {
  const entity = useEntity();
  const user = useMe().data?.user_id;
  const storageKey = `byname:saved-views:${user}:${entity.slug}:${page}`;
  return <Actions key={storageKey} storageKey={storageKey} slug={entity.slug} brand={entity.current?.name ?? entity.slug} page={page} scope={scope} csv={csv} exportLabel={exportLabel} compact={compact} />;
}

function Actions({ storageKey, slug, brand, page, scope, csv, exportLabel = "Export CSV", compact }: { compact?: boolean; storageKey: string; slug: string; brand: string; page: string; scope: string; csv?: Csv; exportLabel?: string }) {
  const location = useLocation();
  const navigate = useNavigate();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [views, setViews] = useState<SavedView[]>(() => {
    try {
      const value: unknown = JSON.parse(localStorage.getItem(storageKey) ?? "[]");
      return Array.isArray(value) ? value.filter((item) => typeof item?.name === "string" && typeof item?.search === "string") : [];
    } catch {
      return [];
    }
  });
  const params = new URLSearchParams(location.search);
  for (const drawer of ["q", "qa", "inspect", "qv", "qbefore", "qafter", "eng", "chg"]) params.delete(drawer);
  const save = (next: SavedView[]) => {
    try {
      localStorage.setItem(storageKey, JSON.stringify(next));
      setViews(next);
      setName("");
      setError("");
    } catch {
      setError("This browser couldn’t save the view.");
    }
  };
  return (
    <>
      <Button size="sm" variant="ghost" icon={compact} title="Saved views" aria-haspopup="dialog" onClick={() => setOpen(true)}>
        <Icon name="bookmark" /><span className={compact ? "sr-only" : "max-md:sr-only"}>Saved views</span>
      </Button>
      {csv && <Button size="sm" icon={compact} variant={compact ? "ghost" : "secondary"} title={exportLabel} disabled={csv.rows.length === 0} onClick={() => exportCsv(csv, slug, brand, scope, page)}>
        <Icon name="download" /><span className={compact ? "sr-only" : "max-md:sr-only"}>{exportLabel}</span>
      </Button>}
      <Dialog open={open} onClose={() => setOpen(false)} title="Saved views">
        <DialogBody>
          <p className="mb-3 text-sm text-muted">Save the current filters for {brand} in this browser.</p>
          {views.length > 0 && (
            <ul className="mb-4 divide-y divide-line">
              {views.map((item) => (
                <li key={item.name} className="flex justify-between gap-2 py-1">
                  <Button variant="ghost" onClick={() => { setOpen(false); void navigate({ search: item.search }); }}>{item.name}</Button>
                  <Button variant="ghost" size="sm" aria-label={`Remove ${item.name}`} onClick={() => save(views.filter((v) => v.name !== item.name))}>Remove</Button>
                </li>
              ))}
            </ul>
          )}
          <form className="space-y-3" onSubmit={(e) => {
            e.preventDefault();
            const label = name.trim();
            if (!label) return;
            const item = { name: label, search: params.size ? "?" + params.toString() : "" };
            save([...views.filter((v) => v.name !== label), item]);
          }}>
            <Field label="View name"><input className={inputClass} value={name} onChange={(e) => setName(e.target.value)} maxLength={60} /></Field>
            {error && <p role="alert" className="text-sm text-danger">{error}</p>}
            <Button type="submit" variant="primary" disabled={!name.trim()}>{views.some((v) => v.name === name.trim()) ? "Update view" : "Save current view"}</Button>
          </form>
        </DialogBody>
      </Dialog>
    </>
  );
}
