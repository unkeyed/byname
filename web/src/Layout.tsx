import { Suspense, useEffect, useMemo, useState, type ReactNode } from "react";
import { Link, Navigate, NavLink, Outlet, useLocation } from "react-router";
import { api, ApiError, roleLabel } from "./api";
import { useCan, useMe } from "./queries";
import { go, toLogin, useEntity } from "./routing";
import { EntitySwitcher } from "./Entities";
import { NotSetUp } from "./pages/onboarding/Onboarding";
import { Toaster } from "./components/Toaster";
import { QuestionDrawer } from "./pages/results/QuestionDrawer";
import { EngineDrawer } from "./pages/results/EngineDrawer";
import { Bell } from "./pages/notifications/Bell";
import { useView } from "./view";
import { nav } from "./nav";
import { QuickNav } from "./components/QuickNav";
import { useTheme, type ThemeMode } from "./theme";
import { Avatar, Button, buttonClass, Crumbs, cx, EmptyState, ErrorNote, Icon, LoadBoundary, Logo, NavMenu, PageHeader, Pending, scrollArea, Spinner, useModal, useWide, type IconName } from "./ui";

const themes: { mode: ThemeMode; icon: IconName; label: string }[] = [
  { mode: "system", icon: "monitor", label: "System theme" },
  { mode: "light", icon: "sun", label: "Light theme" },
  { mode: "dark", icon: "moon", label: "Dark theme" },
];

function ToFirst({ to }: { to: string }) {
  useEffect(() => go(to, { replace: true }), [to]);
  return (
    <div className="grid h-full place-items-center">
      <Spinner />
    </div>
  );
}

export function Layout() {
  const me = useMe();
  const location = useLocation();
  const wide = useWide();
  const [menuOpen, setMenuOpen] = useState(false);
  // Here, not in NavBody: NavBody moves between the rail and the phone menu
  // as the window resizes, and the theme must follow the system throughout.
  const theme = useTheme();
  const { slug, current, list } = useEntity();
  const canSetUp = useCan("config:write");
  const notSetUp = current?.onboarded === false && !location.pathname.startsWith("/settings") && location.pathname !== "/mcp-checker";
  const missing = list.isSuccess && !current;
  const phoneBar = useMemo(() => (wide ? null : { open: () => setMenuOpen(true), end: <Bell /> }), [wide]);

  if (me.isPending || (list.isPending && !me.isError) || (me.error instanceof ApiError && me.error.status === 401)) {
    return (
      <div className="grid h-full place-items-center">
        <Spinner />
      </div>
    );
  }
  if (me.isError || list.isError) {
    return (
      <div className="mx-auto mt-24 max-w-sm space-y-3 px-4">
        <ErrorNote error={me.error ?? list.error} />
        <Button onClick={() => void (me.isError ? me.refetch() : list.refetch())}>Try again</Button>
      </div>
    );
  }

  if (notSetUp && canSetUp) return <Navigate to="/onboarding" replace />;
  const first = list.data?.find((w) => w.default);
  // Only the first entity is ever at /e/default, so a link from before it
  // took its brand's name still means it.
  if (missing && slug === "default" && first) {
    return <ToFirst to={`/e/${first.slug}${location.pathname === "/" ? "" : location.pathname}${location.search}${location.hash}`} />;
  }

  return (
    <NavMenu.Provider value={phoneBar}>
      <Toaster>
      <div className="flex h-full">
        {wide ? (
          <aside className={cx("flex w-16 shrink-0 flex-col border-r border-line bg-sidebar lg:w-56 xl:w-60", scrollArea)}>
            <NavBody label={me.data.name} theme={theme} rail />
          </aside>
        ) : (
          <MenuSheet open={menuOpen} onClose={() => setMenuOpen(false)} label={me.data.name} theme={theme} />
        )}
        <main className="flex min-w-0 flex-1 flex-col overflow-hidden bg-bg">
          <LoadBoundary
            key={missing ? "missing" : notSetUp ? "not-set-up" : pageKey(location.pathname)}
            className="flex min-h-0 flex-1 flex-col"
            revealAfter={location.pathname === "/" ? 1200 : undefined}
          >
            {missing ? (
              <>
                <PageHeader title="Not found" />
                <div className="mx-auto mt-16 max-w-md px-4">
                  <EmptyState
                    icon="building"
                    title="No entity here"
                    action={
                      <Button onClick={() => go(`/e/${first?.slug ?? ""}`)}>
                        <Icon name="left" className="size-3.5" />
                        Open {first?.name}
                      </Button>
                    }
                  >
                    Nothing is tracked at /e/{slug}. Pick an entity from the switcher.
                  </EmptyState>
                </div>
              </>
            ) : notSetUp ? (
              <>
                <PageHeader title="Byname" />
                <NotSetUp />
              </>
            ) : (
              <Suspense fallback={<Pending />}><Outlet /></Suspense>
            )}
          </LoadBoundary>
        </main>
      </div>
      <EngineDrawer />
      <QuestionDrawer />
      </Toaster>
    </NavMenu.Provider>
  );
}

/** Settings tabs share one boundary here, and each tab holds its own inside the settings page. */
const pageKey = (path: string) => (path.startsWith("/settings") ? "/settings" : path);

function MenuSheet({ open, onClose, label, theme }: { open: boolean; onClose: () => void; label: string; theme: ThemeState }) {
  const ref = useModal(open);
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onClick={(e) => e.target === ref.current && onClose()}
      aria-label="Menu"
      data-sheet
      className="m-0 h-dvh max-h-none w-72 max-w-[90vw] border-0 border-r border-line bg-sidebar p-0 text-fg shadow-floating"
    >
      <div className="flex min-h-full flex-col">
        <NavBody label={label} theme={theme} onNavigate={onClose} close={<Button variant="ghost" size="sm" onClick={onClose} aria-label="Close menu" icon className="ml-auto"><Icon name="x" /></Button>} />
      </div>
    </dialog>
  );
}

/**
 * The navigation, account and theme controls. As a rail (tablet) it shows
 * icons only until the lg breakpoint, where labels appear.
 */
type ThemeState = ReturnType<typeof useTheme>;

function NavBody({ label, theme: [theme, setTheme], rail, onNavigate, close }: { label: string; theme: ThemeState; rail?: boolean; onNavigate?: () => void; close?: ReactNode }) {
  const filters = useView().filterSearch();
  const role = useMe().data?.role;
  const wideOnly = rail ? "hidden lg:block" : "block";

  const logout = async () => {
    try {
      await api.auth.logout();
    } finally {
      toLogin();
    }
  };

  return (
    <>
      <div className={cx("flex h-18 shrink-0 items-center justify-between px-5", rail && "max-lg:justify-center max-lg:px-0")}>
        <Link to="/" aria-label="Byname home" onClick={onNavigate} className={cx(wideOnly, "rounded-control")}>
          <Logo />
        </Link>
        {close ?? <Bell />}
      </div>
      <div className={cx("flex shrink-0 px-3", rail && "max-lg:justify-center max-lg:px-0")}>
        <EntitySwitcher rail={rail} onNavigate={onNavigate} />
      </div>
      <div className="mt-3 px-3"><QuickNav rail={rail} onNavigate={onNavigate} /></div>
      <nav aria-label="Main" className="mt-4 flex flex-col gap-1 px-3 pb-6">
        {nav.map((n) => (
          <NavLink
            key={n.to}
            to={n.filters ? n.to + filters : n.to}
            end={n.to === "/"}
            aria-label={n.label}
            title={rail ? n.label : undefined}
            onClick={onNavigate}
            className={({ isActive }) =>
              cx(
                "flex h-11 items-center gap-3 rounded-control border px-3 text-sm font-medium transition-colors md:h-10",
                rail && "max-lg:justify-center max-lg:px-0",
                n.to === "/mcp-checker" && "mt-4",
                isActive ? "border-line bg-surface text-accent shadow-raised" : "border-transparent text-muted hover:bg-subtle hover:text-fg",
              )
            }
          >
            <Icon name={n.icon} className="size-[18px]" />
            <span className={cx(wideOnly, "flex-1")}>{n.label}</span>
          </NavLink>
        ))}
      </nav>

      {rail && (
        <div aria-hidden="true" className="relative hidden flex-1 lg:[@media(min-height:46rem)]:block">
          <div className="absolute inset-0 mx-auto my-auto max-h-64 observatory-backdrop opacity-40 mix-blend-multiply [mask-image:linear-gradient(transparent,#000_42%,#000_60%,transparent)] dark:opacity-30 dark:mix-blend-luminosity" />
        </div>
      )}
      <div className="mt-auto space-y-2 p-3">
        <div className="space-y-3">
          <div className={cx("flex rounded-control bg-subtle p-1", rail && "flex-col lg:flex-row")} role="radiogroup" aria-label="Theme">
            {themes.map((t) => (
              <label key={t.mode} title={t.label} className={cx(
                "relative flex min-h-11 flex-1 cursor-pointer items-center justify-center rounded-inner transition-colors has-focus-visible:outline-2 has-focus-visible:outline-ring md:min-h-7",
                theme === t.mode ? "bg-surface text-fg shadow-raised" : "text-faint hover:text-fg",
              )}>
                <input type="radio" className="sr-only" name="byname-theme" value={t.mode} aria-label={t.label} checked={theme === t.mode} onChange={() => setTheme(t.mode)} />
                <Icon name={t.icon} className="size-4" />
              </label>
            ))}
          </div>
          <div className={cx("flex items-center gap-1 border-t border-line pt-3", rail && "flex-col lg:flex-row")}>
            <Link to="/settings/account" onClick={onNavigate} title="Account settings" className="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 rounded-control px-1 hover:bg-subtle">
              <Avatar label={label} size={32} />
              <span className={cx("min-w-0 flex-1", rail && "max-lg:sr-only")}>
                <span className="sr-only">Account settings for </span>
                <span className="block truncate text-sm font-medium" title={label}>{label}</span>
                {role && <span className="block text-xs text-faint">{roleLabel[role]}</span>}
              </span>
            </Link>
            <Button variant="ghost" size="sm" onClick={() => void logout()} aria-label="Log out" title="Log out" icon>
              <Icon name="logout" className="size-3.5" />
            </Button>
          </div>
        </div>
      </div>
    </>
  );
}

export function NotFound({
  title = "Page not found",
  body = "That page does not exist.",
  parent,
}: {
  title?: string;
  body?: string;
  /** The page to go back to, as in "This week". */
  parent?: { label: string; to: string };
}) {
  const back = parent ?? { label: "This week", to: "/" };
  return (
    <>
      <PageHeader title={parent ? <Crumbs parent={parent.label} to={parent.to} current="Not found" /> : "Not found"} />
      <div className={cx("relative min-h-0 flex-1 px-4 py-16", scrollArea)}>
        <div className="mx-auto max-w-md">
          <EmptyState
            icon="search"
            title={title}
            action={
              <Link to={back.to} className={buttonClass()}>
                <Icon name="left" className="size-3.5" />
                Back to {back.label.toLowerCase()}
              </Link>
            }
          >
            {body}
          </EmptyState>
        </div>
      </div>
    </>
  );
}
