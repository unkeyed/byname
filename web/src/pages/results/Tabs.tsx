import { useView } from "../../view";
import { Segmented } from "./Header";

/** A page's tabs, kept in ?tab= so a tab can be linked. The first tab is the default. */
export function useTab<T extends string>(tabs: readonly { id: T }[]): T {
  const v = useView().get("tab");
  return (tabs.find((t) => t.id === v) ?? tabs[0]).id;
}

export function Tabs<T extends string>({ label, tabs, current }: { label: string; tabs: readonly { id: T; label: string; count?: number }[]; current: T }) {
  const view = useView();
  const options = tabs.map((t) => ({ id: t.id, label: t.count == null ? t.label : `${t.label} (${t.count})` }));
  return <Segmented label={label} value={current} options={options} onChange={(id) => view.set({ tab: id === tabs[0].id ? null : id })} />;
}
