import { useState, type ReactNode } from "react";
import { Link, NavLink, Outlet, useLocation, useNavigate, type RouteObject } from "react-router";
import { useMe } from "../../queries";
import { useEntity } from "../../routing";
import { Button, cx, EmptyState, Icon, inputClass, LoadBoundary, PageHeader, scrollArea, selectClass } from "../../ui";
import { Account } from "./Account";
import { Apps } from "./Apps";
import { ApiKeys } from "./ApiKeys";
import { CheckHistory } from "./CheckHistory";
import { NotificationSettings } from "./Notifications";
import { ReauthProvider } from "./Reauth";
import { SearchEngines } from "./SearchEngines";
import { SiteChanges } from "./SiteChanges";
import { SocialSettings } from "../social/SocialSettings";
import { Team } from "./Team";
import { Competitors, General, ProviderKeys, Questions, ScheduleAndSpending, Treg, WherePeopleAsk } from "./SetupTabs";

type Page = { path: string; label: string; description: string; element: ReactNode; admin?: boolean };

/**
 * Settings grouped by what changes and who is affected. admin marks the
 * pages only admins can use; the API refuses them to everyone else.
 */
const sections: { label: string; scope: "brand" | "instance" | "account"; pages: Page[] }[] = [
  {
    label: "Your brand",
    scope: "brand",
    pages: [
      { path: "general", description: "Brand name, website, tracked details, and data retention.", label: "General", element: <General /> },
      { path: "competitors", description: "Choose the other brands you want to compare against.", label: "Competitors", element: <Competitors /> },
      { path: "questions", description: "Manage the questions Byname asks about your brand.", label: "Questions", element: <Questions /> },
    ],
  },
  {
    label: "Where Byname asks",
    scope: "brand",
    pages: [
      { path: "ai-apps", description: "Choose which AI apps answer your questions.", label: "AI apps", element: <WherePeopleAsk /> },
    ],
  },
  {
    label: "Schedule and spending",
    scope: "brand",
    pages: [
      { path: "schedule", description: "Set check frequency, pause checks, and manage spending limits.", label: "Schedule and limits", element: <ScheduleAndSpending /> },
      { path: "checks", description: "Review previous checks, their progress, and any failures.", label: "Check history", element: <CheckHistory /> },
    ],
  },
  {
    label: "Connections",
    scope: "brand",
    pages: [
      { path: "search-engines", description: "Connect Google Search Console and Bing Webmaster Tools.", label: "Search engines", element: <SearchEngines />, admin: true },
      { path: "site-changes", description: "Choose which website pages to watch for changes.", label: "Site changes", element: <SiteChanges />, admin: true },
      { path: "social", description: "Configure where and how Byname finds social conversations.", label: "Social", element: <SocialSettings /> },
      { path: "notifications", description: "Choose where updates and alerts are delivered.", label: "Notification delivery", element: <NotificationSettings />, admin: true },
    ],
  },
  {
    label: "Instance access",
    scope: "instance",
    pages: [
      { path: "team", description: "Invite people and manage their access to Byname.", label: "Team", element: <Team />, admin: true },
      { path: "provider-keys", description: "Manage credentials for connected providers.", label: "Provider keys", element: <ProviderKeys />, admin: true },
      { path: "keys", description: "Create and revoke API keys for programmatic access.", label: "API keys", element: <ApiKeys />, admin: true },
      { path: "apps", description: "Manage AI clients connected to your Byname account.", label: "AI client access", element: <Apps />, admin: true },
      { path: "treg", description: "Configure the Treg token used to ask AI apps.", label: "Treg", element: <Treg />, admin: true },
    ],
  },
  { label: "Personal settings", scope: "account", pages: [{ path: "account", description: "Manage your profile, sign-in methods, and devices.", label: "Account", element: <Account /> }] },
];

export const settingsRoutes: RouteObject[] = [
  { index: true, element: <SettingsOverview /> },
  ...sections.flatMap((s) => s.pages).map((p) => ({ path: p.path, element: p.element })),
];

/**
 * From lg up, the groups are a list beside the page. Below it they are one
 * select, so the whole list never pushes the page off a phone's screen.
 */
export function Settings() {
  const me = useMe();
  const { current: brand } = useEntity();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const admin = me.data?.role === "admin";
  const shown = sections.map((s) => ({ ...s, pages: s.pages.filter((p) => !p.admin || admin) })).filter((s) => s.pages.length > 0);
  const current = pathname.split("/")[2] ?? "";
  const scope = shown.find((s) => s.pages.some((p) => p.path === current))?.scope;
  const scopeLabel = !current ? "Find and manage your preferences" : scope === "instance" ? "Shared by all brands" : scope === "account" ? "Your personal account" : brand?.name;
  const scopeDescription = !current ? undefined : scope === "instance" ? "These settings apply to all brands in this Byname instance." :
    scope === "account" ? "These settings affect your sign-in and devices." :
    brand ? `These settings apply to ${brand.name}.` : undefined;
  return (
    <>
      <PageHeader title="Settings" context={scopeLabel} />
      <div className={cx("relative min-h-0 flex-1 scroll-pb-36", scrollArea)}>
        <div className="mx-auto max-w-3xl lg:grid lg:max-w-5xl lg:grid-cols-[12rem_minmax(0,1fr)] lg:gap-8 lg:px-8">
          <nav aria-label="Settings" className="bg-bg px-4 pt-4 md:px-8 lg:sticky lg:top-0 lg:self-start lg:px-0 lg:py-8">
            <select aria-label="Settings page" className={cx(selectClass, "w-full lg:hidden")} value={current} onChange={(e) => void navigate(e.target.value)}>
              <option value="">Overview</option>
              {shown.map((s) => (
                <optgroup key={s.label} label={s.label}>
                  {s.pages.map((p) => (
                    <option key={p.path} value={p.path}>
                      {p.label}
                    </option>
                  ))}
                </optgroup>
              ))}
            </select>
            <div className="hidden space-y-4 lg:block">
              <NavLink to="/settings" end className={({ isActive }) => cx("flex h-8 items-center rounded-control px-2.5 text-sm font-medium", isActive ? "bg-accent-soft text-accent" : "text-muted hover:bg-subtle hover:text-fg")}>Overview</NavLink>
              {shown.map((s) => (
                <div key={s.label}>
                  <h2 className="mb-1 px-2.5 text-xs font-medium text-faint">{s.label}</h2>
                  <div className="flex flex-col gap-0.5">
                    {s.pages.map((p) => (
                      <NavLink
                        key={p.path}
                        to={p.path}
                        className={({ isActive }) =>
                          cx("flex h-8 items-center rounded-control px-2.5 text-sm font-medium whitespace-nowrap transition-colors", isActive ? "bg-accent-soft text-accent" : "text-muted hover:bg-subtle hover:text-fg")
                        }
                      >
                        {p.label}
                      </NavLink>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          </nav>
          <div className="min-w-0 px-4 py-6 pb-16 md:px-8 md:py-8 lg:px-0">
            {scopeDescription && <p className="mb-3 text-xs text-muted">{scopeDescription}</p>}
            <ReauthProvider>
              <LoadBoundary key={pathname}>
                <Outlet />
              </LoadBoundary>
            </ReauthProvider>
          </div>
        </div>
      </div>
    </>
  );
}

export function SettingsHeader({ title }: { title: string }) {
  return <h2 className="mb-6 text-2xl font-semibold tracking-tight">{title}</h2>;
}

export function SettingsSubhead({ children, className }: { children: ReactNode; className?: string }) {
  return <h3 className={cx("mb-3 text-sm font-semibold", className)}>{children}</h3>;
}

/** A searchable directory keeps infrequently used settings easy to discover. */
function SettingsOverview() {
  const me = useMe();
  const [search, setSearch] = useState("");
  const admin = me.data?.role === "admin";
  const words = search.trim().toLowerCase().split(/\s+/).filter(Boolean);
  const shown = sections.map((s) => ({
    ...s,
    pages: s.pages.filter((p) => (!p.admin || admin) && words.every((word) => `${s.label} ${p.label} ${p.description}`.toLowerCase().includes(word))),
  })).filter((s) => s.pages.length > 0);
  return (
    <>
      <SettingsHeader title="Settings overview" />
      <label className="mb-6 block">
        <span className="mb-2 block text-sm font-medium">Find a setting</span>
        <input type="search" value={search} onChange={(e) => setSearch(e.target.value)} className={cx(inputClass, "w-full")} placeholder="Search by name or purpose…" />
      </label>
      {search.trim() && <p role="status" className="mb-4 text-xs text-muted">{shown.reduce((count, s) => count + s.pages.length, 0)} matching settings</p>}
      <div className="space-y-6">
        {shown.map((s) => (
          <section key={s.label}>
            <div className="mb-2 flex flex-wrap items-baseline justify-between gap-2">
              <h3 className="text-sm font-semibold">{s.label}</h3>
              <span className="text-xs text-muted">{s.scope === "instance" ? "All brands" : s.scope === "account" ? "Just you" : "This brand"}</span>
            </div>
            <div className="divide-y divide-line overflow-hidden rounded-surface border border-line">
              {s.pages.map((p) => (
                <Link key={p.path} to={p.path} className="flex items-center gap-3 px-4 py-3 transition-colors hover:bg-subtle">
                  <div className="min-w-0 flex-1">
                    <div className="text-sm font-medium">{p.label}</div>
                    <p className="mt-1 text-xs text-muted">{p.description}</p>
                  </div>
                  <Icon name="right" className="size-4 shrink-0 text-faint" />
                </Link>
              ))}
            </div>
          </section>
        ))}
        {shown.length === 0 && <EmptyState icon="search" title="No matching settings" action={<Button onClick={() => setSearch("")}>Clear search</Button>}>Try a different name or purpose, such as schedule, team, or sign-in.</EmptyState>}
      </div>
      <div className="mt-8 rounded-surface border border-line p-4 text-sm">
        <Link to="/mcp-checker" className="font-medium text-accent hover:underline">Open MCP checker</Link>
        <p className="mt-1 text-xs text-muted">Server grades, tool reviews, and grade history now have their own page in the main menu.</p>
      </div>
    </>
  );
}
