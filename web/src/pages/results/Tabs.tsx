import { useView } from "../../view";
import { Segmented } from "./Header";

/** A page's tabs, kept in ?tab= so a tab can be linked. The first tab is the default. */
export function useTab<T extends string>(tabs: readonly { id: T }[]): T {
  const v = useView().get("tab");
  return (tabs.find((t) => t.id === v) ?? tabs[0]).id;
}

export function Tabs<T extends string>({ label, tabs, current }: { label: string; tabs: readonly { id: T; label: string }[]; current: T }) {
  const view = useView();
  return <Segmented label={label} value={current} options={tabs} onChange={(id) => view.set({ tab: id === tabs[0].id ? null : id })} />;
}
