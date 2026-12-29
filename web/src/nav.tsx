import { createContext, useContext, useLayoutEffect, useRef } from "react";
import { Navigate, NavLink, Outlet, useLocation } from "react-router";
import { cx, type IconName } from "./ui";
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

/** Keep the current tab in view on phones, including on deep links. */
export function SectionTabs({ item }: { item: NavItem }) {
  const view = useView();
  const query = item.filters ? view.filterSearch() : "";
  const { pathname } = useLocation();
  const ref = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const nav = ref.current;
    const link = nav?.querySelector<HTMLElement>('a[aria-current="page"]');
    if (nav && link && nav.scrollWidth > nav.clientWidth)
      nav.scrollLeft = Math.max(0, (link.previousElementSibling as HTMLElement | null)?.offsetLeft ?? 0) - 16;
  }, [pathname]);

  return (
    <nav ref={ref} aria-label={item.label} data-load-visible className="report-inset relative shrink-0 overflow-x-auto border-b border-line bg-bg [scrollbar-width:none] max-md:[mask-image:linear-gradient(90deg,transparent,#000_1rem,#000_calc(100%_-_1.5rem),transparent)]">
      <div className="report-width flex min-w-max gap-x-5 pr-4 lg:gap-x-8">
        {item.tabs!.map((t) => (
          <NavLink
            key={t.path}
            to={`${item.to}/${t.path}${t.filters === false ? "" : query}`}
            className={({ isActive }) => cx(
              "flex h-11 items-center border-b-2 text-sm font-medium transition-colors focus-visible:-outline-offset-2 md:h-12",
              isActive ? "border-accent text-accent" : "border-transparent text-muted hover:text-fg",
            )}
          >
            {t.label}
          </NavLink>
        ))}
      </div>
    </nav>
  );
}
