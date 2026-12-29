import { createContext, useContext, useState } from "react";
import { Navigate, NavLink, Outlet, useLocation } from "react-router";
import { cx, Dialog, DialogBody, Icon, useMedia, type IconName } from "./ui";
import { useView } from "./view";

export type SectionTab = { path: string; label: string; filters?: boolean };
export type NavItem = { to: string; label: string; icon: IconName; tabs?: SectionTab[]; filters?: boolean; description?: string };

export const mcpChecker = { to: "/mcp-checker", label: "MCP checker", icon: "plug", description: "Grade an MCP server and review its tools." } satisfies NavItem;

/**
 * The app's main places, by what a person tracks rather than how it is
 * measured. Notifications are not a place: the bell beside the account
 * opens them. A section with tabs is a layout route, and its first tab is
 * where the bare path lands. filters marks the sections whose pages share
 * the date range and AI app filters, which follow you between them.
 */
export const nav: NavItem[] = [
  { to: "/", label: "This week", icon: "overview" },
  {
    to: "/ai",
    label: "AI answers",
    icon: "conversations",
    filters: true,
    tabs: [
      { path: "visibility", label: "Visibility" },
      { path: "questions", label: "Questions" },
      { path: "competitors", label: "Competitors" },
      { path: "missed", label: "Missed questions" },
      { path: "sources", label: "Sources" },
      { path: "what-changed", label: "What changed", filters: false },
    ],
  },
  {
    to: "/search",
    label: "Search",
    icon: "globe",
    tabs: [
      { path: "traffic", label: "Traffic" },
      { path: "site-changes", label: "Site changes" },
      { path: "ai-crawlers", label: "AI crawlers" },
    ],
  },
  { to: "/social", label: "Social", icon: "at" },
  mcpChecker,
  { to: "/settings", label: "Settings", icon: "settings" },
];

export const section = (to: string) => nav.find((n) => n.to === to)!;

/** A section's bare path opens its first tab, keeping the query so the filters carry over. */
export function FirstTab({ item }: { item: NavItem }) {
  const { search, hash } = useLocation();
  return <Navigate to={`${item.to}/${item.tabs![0].path}${search}${hash}`} replace />;
}

const Current = createContext<NavItem | null>(null);

/** The section a page renders in, for the header's title and tab row. */
export const useSection = () => useContext(Current);

export function Section({ item }: { item: NavItem }) {
  return (
    <Current.Provider value={item}>
      <Outlet />
    </Current.Provider>
  );
}

/** Keep whole labels visible, including when a phone opens a deep link. */
export function SectionTabs({ item }: { item: NavItem }) {
  const view = useView();
  const query = item.filters ? view.filterSearch() : "";
  const compact = useMedia("(width < 40rem)");
  const tabs = item.tabs!;
  const main = compact && tabs.length > 3 ? tabs.slice(0, 2) : tabs;
  const more = tabs.slice(main.length);
  const to = (tab: SectionTab) => `${item.to}/${tab.path}${tab.filters === false ? "" : query}`;
  return (
    <nav aria-label={item.label} data-load-visible className="report-inset shrink-0 border-b border-line bg-bg">
      <div className="report-width flex items-center gap-x-5 max-[360px]:gap-x-3 lg:gap-x-8">
        {main.map((tab) => (
          <NavLink key={tab.path} to={to(tab)} className={({ isActive }) => tabClass(isActive)}>
            {tab.label}
          </NavLink>
        ))}
        {more.length > 0 && <MoreReports tabs={more} to={to} />}
      </div>
    </nav>
  );
}

function tabClass(active: boolean) {
  return cx(
    "flex h-11 items-center border-b-2 text-sm font-medium transition-colors focus-visible:-outline-offset-2 md:h-12",
    active ? "border-accent text-accent" : "border-transparent text-muted hover:text-fg",
  );
}

function MoreReports({ tabs, to }: { tabs: SectionTab[]; to: (tab: SectionTab) => string }) {
  const [open, setOpen] = useState(false);
  const { pathname } = useLocation();
  const path = pathname.split("/").filter(Boolean).at(-1)?.toLowerCase();
  const current = tabs.find((tab) => tab.path === path);
  return (
    <>
      <button type="button" className={cx(tabClass(!!current), "ml-auto gap-1")} aria-haspopup="dialog" onClick={() => setOpen(true)}>
        {current?.label ?? "More reports"} <Icon name="down" className="size-3.5" />
      </button>
      <Dialog open={open} onClose={() => setOpen(false)} title="More reports">
        <DialogBody>
          {tabs.map((tab) => (
            <NavLink
              key={tab.path}
              to={to(tab)}
              onClick={() => setOpen(false)}
              className="flex min-h-11 items-center justify-between rounded-control px-3 text-sm font-medium hover:bg-subtle aria-[current=page]:bg-accent-soft aria-[current=page]:text-accent"
            >
              {tab.label}
              {tab === current && <Icon name="check" />}
            </NavLink>
          ))}
        </DialogBody>
      </Dialog>
    </>
  );
}
