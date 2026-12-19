import { createContext, useContext } from "react";
import { Navigate, NavLink, Outlet, useLocation } from "react-router";
import { cx, Icon, type IconName } from "./ui";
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
  { to: "/", label: "This week", icon: "calendar" },
  {
    to: "/ai",
    label: "AI answers",
    icon: "sparkles",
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
    icon: "search",
    tabs: [
      { path: "traffic", label: "Traffic" },
      { path: "site-changes", label: "Site changes" },
      { path: "ai-crawlers", label: "AI crawlers" },
    ],
  },
  { to: "/social", label: "Social", icon: "message" },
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

/** Keep the same destinations in the desktop tab bar and the phone's report picker. */
export function SectionTabs({ item, onSelect }: { item: NavItem; onSelect?: () => void }) {
  const view = useView();
  const query = item.filters ? view.filterSearch() : "";
  return (
    <nav aria-label={item.label} data-load-visible className={onSelect ? "p-2" : "report-inset shrink-0 border-b border-line bg-bg"}>
      <div className={onSelect ? "space-y-1" : "report-width flex flex-wrap gap-x-4 lg:gap-x-6"}>
        {item.tabs!.map((t) => (
          <NavLink
            key={t.path}
            to={`${item.to}/${t.path}${t.filters === false ? "" : query}`}
            onClick={onSelect}
            className={({ isActive }) => cx(
              "flex items-center text-sm font-medium transition-colors",
              onSelect ? "group min-h-12 justify-between rounded-control px-3" : "-mb-px h-10 border-b-2",
              isActive
                ? onSelect ? "bg-accent-soft text-accent" : "border-accent text-accent"
                : "border-transparent text-muted hover:text-fg",
            )}
          >
            {t.label}
            {onSelect && <Icon name="check" className="hidden size-4 group-aria-[current=page]:block" />}
          </NavLink>
        ))}
      </div>
    </nav>
  );
}
