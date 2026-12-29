import { useState, type ReactNode } from "react";
import { Link, NavLink, Outlet, useLocation, useNavigate, type RouteObject } from "react-router";
import { mcpChecker } from "../../nav";
import { searchPages } from "../../pageSearch";
import { useMe } from "../../queries";
import { useEntity } from "../../routing";
import { Button, Card, cx, EmptyState, Icon, inputClass, LoadBoundary, PageHeader, reportBody, scrollArea, selectClass, type IconName } from "../../ui";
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

type Page = { path: string; icon: IconName; label: string; description: string; admin?: boolean };
type Group<T extends Page = Page> = { label: string; connections?: boolean; scope: "brand" | "instance" | "account"; pages: T[] };

/**
 * Settings grouped by what changes and who is affected. admin marks the
 * pages only admins can use; the API refuses them to everyone else.
 */
const sections: Group<Page & { element: ReactNode }>[] = [
  {
    label: "Your brand",
    scope: "brand",
    pages: [
      { path: "general", icon: "building", description: "Brand name, website, tracked details, and data retention.", label: "General", element: <General /> },
      { path: "competitors", icon: "users", description: "Choose the other brands you want to compare against.", label: "Competitors", element: <Competitors /> },
      { path: "questions", icon: "message", description: "Manage the questions Byname asks about your brand.", label: "Questions", element: <Questions /> },
    ],
  },
  {
    label: "Where Byname asks",
    scope: "brand",
    pages: [
      { path: "ai-apps", icon: "sparkles", description: "Choose which AI apps answer your questions.", label: "AI apps", element: <WherePeopleAsk /> },
    ],
  },
  {
    label: "Schedule and spending",
    scope: "brand",
    pages: [
      { path: "schedule", icon: "calendar", description: "Set check frequency, pause checks, and manage spending limits.", label: "Schedule and limits", element: <ScheduleAndSpending /> },
      { path: "checks", icon: "clock", description: "Review previous checks, their progress, and any failures.", label: "Check history", element: <CheckHistory /> },
    ],
  },
  {
    label: "Connections",
    connections: true,
    scope: "brand",
    pages: [
      { path: "search-engines", icon: "globe", description: "Connect Google Search Console and Bing Webmaster Tools.", label: "Search engines", element: <SearchEngines />, admin: true },
      { path: "site-changes", icon: "layers", description: "Choose which website pages to watch for changes.", label: "Site changes", element: <SiteChanges />, admin: true },
      { path: "social", icon: "note", description: "Tune matching, industry topics, exclusions, social searches and digests.", label: "Social", element: <SocialSettings /> },
      { path: "notifications", icon: "bell", description: "Choose where updates and alerts are delivered.", label: "Notification delivery", element: <NotificationSettings />, admin: true },
    ],
  },
  {
    label: "Instance access",
    scope: "instance",
    pages: [
      { path: "team", icon: "users", description: "Invite people and manage their access to Byname.", label: "Team", element: <Team />, admin: true },
      { path: "provider-keys", icon: "key", description: "Manage credentials for connected providers.", label: "Provider keys", element: <ProviderKeys />, admin: true },
      { path: "keys", icon: "keyboard", description: "Create and revoke API keys for programmatic access.", label: "API keys", element: <ApiKeys />, admin: true },
      { path: "apps", icon: "bot", description: "Manage AI clients connected to your Byname account.", label: "AI client access", element: <Apps />, admin: true },
      { path: "treg", icon: "plug", description: "Configure the Treg token used to ask AI apps.", label: "Treg", element: <Treg />, admin: true },
    ],
  },
  { label: "Personal settings", scope: "account", pages: [{ path: "account", icon: "login", description: "Manage your profile, passkeys, other sign-in methods, and devices.", label: "Account", element: <Account /> }] },
];

const checker: Page = { ...mcpChecker, path: mcpChecker.to };

/** Both the directory and quick navigation use the same access rules. */
export const settingsSections = (admin: boolean) => sections
  .map((section) => ({ ...section, pages: section.pages.filter((page) => !page.admin || admin) }))
  .filter((section) => section.pages.length > 0);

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
  const shown = settingsSections(admin);
  const current = pathname.split("/")[2] ?? "";
  if (!current) return (
    <>
      <PageHeader title="Settings" context={brand?.name} />
      <div className={reportBody}>
        <div className="report-width"><Outlet /></div>
      </div>
    </>
  );
  const scope = shown.find((s) => s.pages.some((p) => p.path === current))?.scope;
  const scopeLabel = scope === "instance" ? "Shared by all brands" : scope === "account" ? "Your personal account" : brand?.name;
  const scopeDescription = scope === "instance" ? "These settings apply to all brands in this Byname instance." :
    scope === "account" ? "These settings affect your sign-in and devices." :
    brand ? `These settings apply to ${brand.name}.` : undefined;
  return (
    <>
      <PageHeader title="Settings" context={scopeLabel} />
      <div className={cx("relative min-h-0 flex-1 scroll-pb-36", scrollArea)}>
        <div className="report-width report-inset lg:grid lg:grid-cols-[13rem_minmax(0,1fr)] lg:gap-7 xl:gap-12">
          <nav aria-label="Settings" className={cx("bg-bg pt-4 lg:sticky lg:top-0 lg:max-h-[calc(100dvh-5.6rem)] lg:self-start lg:py-6 lg:pr-1", scrollArea)}>
            <select aria-label="Settings page" className={cx(selectClass, "w-full lg:hidden")} value={current} onChange={(e) => void navigate(`/settings${e.target.value ? "/" + e.target.value : ""}`)}>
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
              <NavLink to="/settings" end className="flex h-8 items-center gap-1 rounded-control px-2 text-sm font-medium text-muted hover:bg-subtle hover:text-fg">
                <Icon name="left" className="size-4" />All settings
              </NavLink>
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
          <div className="min-w-0 py-6 pb-16 lg:max-w-3xl lg:pt-7">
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
  return <h2 className="mb-6 text-[1.5rem] leading-tight font-semibold tracking-tight">{title}</h2>;
}

export function ConnectionDetails({ rows }: { rows: [string, ReactNode][] }) {
  return (
    <Card>
      <dl className="divide-y divide-line">
        {rows.map(([k, v]) => (
          <div key={k} className="grid grid-cols-1 gap-0.5 px-4 py-2.5 text-sm sm:grid-cols-[9rem_minmax(0,1fr)] sm:gap-4">
            <dt className="text-xs font-medium text-muted sm:text-sm sm:font-normal">{k}</dt>
            <dd className="min-w-0">{v}</dd>
          </div>
        ))}
      </dl>
    </Card>
  );
}

export function SettingsSubhead({ children, className }: { children: ReactNode; className?: string }) {
  return <h3 className={cx("mb-3 text-sm font-semibold", className)}>{children}</h3>;
}

/** A searchable directory keeps infrequently used settings easy to discover. */
function SettingsOverview() {
  const me = useMe();
  const [search, setSearch] = useState("");
  const admin = me.data?.role === "admin";
  const query = search.trim();
  const shown: Group[] = settingsSections(admin).map((s) => ({
    ...s,
    pages: searchPages(s.pages, query, s.label),
  })).filter((s) => s.pages.length > 0);
  const includeChecker = query && searchPages([checker], query).length > 0;
  if (includeChecker) shown.push({ label: "Tools", scope: "brand", pages: [checker] });
  const count = shown.reduce((n, s) => n + s.pages.length, 0);
  const resultLabel = includeChecker ? "page" : "setting";
  const columns = count <= 5 ? [shown] : admin ? [
    shown.filter((s) => !s.connections && s.scope !== "instance"),
    shown.filter((s) => s.connections || s.scope === "instance"),
  ].filter((col) => col.length) : [shown.slice(0, 2), shown.slice(2)].filter((col) => col.length);
  return (
    <>
      <div className="mb-6 flex flex-wrap items-center justify-between gap-3">
        <label className="relative w-full max-w-xl">
          <span className="sr-only">Find a setting</span>
          <Icon name="search" className="pointer-events-none absolute top-1/2 left-3.5 size-5 -translate-y-1/2 text-faint" />
          <input type="search" value={search} onChange={(e) => setSearch(e.target.value)} className={cx(inputClass, "min-h-11 pl-11")} placeholder="Find a setting by name or purpose…" />
        </label>
        <span role="status" className="text-xs text-muted">
          {query ? `${count} matching ${resultLabel}${count === 1 ? "" : "s"}` : `${count} settings`}
        </span>
      </div>
      {count === 0 ? (
        <EmptyState icon="search" title="No matching settings" action={<Button onClick={() => setSearch("")}>Clear search</Button>}>
          Try another name or purpose, such as schedule or sign-in.
        </EmptyState>
      ) : (
        <div className={cx("grid gap-6", columns.length > 1 ? "lg:grid-cols-2 lg:gap-7" : "max-w-2xl")}>
          {columns.map((column) => (
            <div className="min-w-0 space-y-6" key={column[0].label}>
              {column.map((s) => (
                <section key={s.label}>
                  <div className="mb-2.5 flex flex-wrap items-baseline justify-between gap-2">
                    <h2 className="text-base font-semibold tracking-tight">{s.label}</h2>
                    <span className="text-xs text-muted">{s.scope === "instance" ? "All brands" : s.scope === "account" ? "Just you" : "This brand"}</span>
                  </div>
                  <div className="divide-y divide-line rounded-surface border border-line bg-surface shadow-raised">
                    {s.pages.map((p) => (
                      <Link key={p.path} to={p.path} className="group flex items-center gap-3 px-4 py-3 transition-colors first:rounded-t-surface last:rounded-b-surface hover:bg-header">
                        <span className="grid size-9 shrink-0 place-items-center rounded-control bg-subtle text-muted transition-colors group-hover:bg-accent-soft group-hover:text-accent">
                          <Icon name={p.icon} className="size-[1.125rem]" />
                        </span>
                        <div className="min-w-0 flex-1">
                          <div className="text-sm font-medium group-hover:text-accent">{p.label}</div>
                          <p className="mt-0.5 text-xs text-muted">{p.description}</p>
                        </div>
                        <Icon name="right" className="size-4 shrink-0 text-faint group-hover:text-accent" />
                      </Link>
                    ))}
                  </div>
                </section>
              ))}
            </div>
          ))}
        </div>
      )}
      {!query && (
        <Link to={checker.path} className="mt-6 inline-flex min-h-11 items-center gap-2 rounded-control text-sm font-medium text-accent hover:underline">
          <Icon name={checker.icon} />Open {checker.label}<Icon name="arrow" />
        </Link>
      )}
    </>
  );
}
