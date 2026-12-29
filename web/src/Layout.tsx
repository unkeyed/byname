import { useEffect, useState } from "react";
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
import { Avatar, Button, buttonClass, cx, EmptyState, ErrorNote, Icon, LoadBoundary, Logo, PageHeader, scrollArea, Spinner, useModal, usePopover, useWide, type IconName } from "./ui";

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
  const theme = useTheme();
  const { slug, current, list } = useEntity();
  const canSetUp = useCan("config:write");
  const notSetUp = current?.onboarded === false && !location.pathname.startsWith("/settings") && location.pathname !== "/mcp-checker";
  const missing = list.isSuccess && !current;

  useEffect(() => {
    if (wide) setMenuOpen(false);
  }, [wide]);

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
    <Toaster>
      <div className="flex h-full flex-col [--app-bar:3.5rem] md:[--app-bar:4rem]">
        <header className="flex h-(--app-bar) shrink-0 items-center gap-1 border-b border-line bg-bg pr-2 pl-4 md:gap-3 md:px-6">
          <Link to="/" aria-label="Byname home" className="inline-flex min-h-11 shrink-0 items-center rounded-control max-[360px]:-ml-2 max-[360px]:min-w-11 max-[360px]:justify-center">
            <Logo className="text-[1.2rem] max-[360px]:[&>span]:hidden md:text-[1.35rem]" />
          </Link>
          <span aria-hidden="true" className="mx-1 text-xl text-line-hover">/</span>
          <EntitySwitcher />
          <div className="ml-auto flex shrink-0 items-center md:gap-2">
            {wide && <div className="mr-3 w-52"><QuickNav header /></div>}
            <Bell />
            {wide ? (
              <>
                <a href="https://byname.dev/docs/" target="_blank" rel="noreferrer" aria-label="Documentation" title="Documentation" className={buttonClass({ variant: "ghost", icon: true, size: "sm" })}>
                  <Icon name="help" className="size-[18px]" />
                </a>
                <AccountMenu label={me.data.name} theme={theme} />
              </>
            ) : (
              <Button variant="ghost" icon aria-label="Open menu" aria-haspopup="dialog" onClick={() => setMenuOpen(true)}><Icon name="menu" className="size-5" /></Button>
            )}
          </div>
        </header>
        <div className="flex min-h-0 flex-1">
          {wide ? (
            <aside className={cx("w-[4.375rem] shrink-0 border-r border-line bg-sidebar [scrollbar-gutter:stable_both-edges]", scrollArea)}>
              <Navigation />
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
                <Outlet />
              )}
            </LoadBoundary>
          </main>
        </div>
      </div>
      <EngineDrawer />
      <QuestionDrawer />
    </Toaster>
  );
}

/** Settings tabs share one boundary here, and each tab holds its own inside the settings page. */
const pageKey = (path: string) => (path.startsWith("/settings") ? "/settings" : path);
type ThemeState = ReturnType<typeof useTheme>;

function MenuSheet({ open, onClose, label, theme }: { open: boolean; onClose: () => void; label: string; theme: ThemeState }) {
  const ref = useModal(open);
  return (
    <dialog
      ref={ref}
      onClose={onClose}
      onClick={(e) => e.target === ref.current && onClose()}
      aria-label="Menu"
      data-sheet
      className="m-0 h-dvh max-h-none w-80 max-w-[90vw] overscroll-contain border-0 border-r border-line bg-sidebar p-0 text-fg shadow-floating"
    >
      <div className="flex min-h-full flex-col gap-3 px-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
        <div className="sticky top-0 z-10 flex h-(--app-bar) items-center justify-between border-b border-line bg-sidebar pl-1">
          <Logo className="text-xl" />
          <Button variant="ghost" size="sm" onClick={onClose} aria-label="Close menu" className="focus-visible:-outline-offset-2" icon><Icon name="x" className="size-5" /></Button>
        </div>
        <QuickNav onNavigate={onClose} />
        <Navigation onNavigate={onClose} />
        <Account label={label} theme={theme} onNavigate={onClose} />
      </div>
    </dialog>
  );
}

function Navigation({ onNavigate }: { onNavigate?: () => void }) {
  const filters = useView().filterSearch();
  const rail = !onNavigate;
  return (
    <nav aria-label="Main" className={cx("flex flex-col", rail ? "min-h-full items-center gap-3 py-5" : "flex-1 gap-1")}>
      {nav.map((n) => (
        <NavLink
          key={n.to}
          to={n.filters ? n.to + filters : n.to}
          end={n.to === "/"}
          aria-label={n.label}
          onClick={onNavigate}
          className={({ isActive }) =>
            cx(
              "group flex items-center gap-3 rounded-control text-sm font-medium transition-colors",
              rail ? "size-10 justify-center" : "h-11 px-3",
              rail && n.to === "/settings" && "mt-auto",
              isActive ? "bg-accent-soft text-accent" : "text-faint hover:bg-subtle hover:text-fg",
            )
          }
        >
          <Icon name={n.icon} className="size-5" />
          <span className={rail ? "pointer-events-none fixed left-16 z-30 hidden rounded-control bg-fg px-2.5 py-1.5 text-xs whitespace-nowrap text-bg shadow-raised group-hover:block group-focus-visible:block" : undefined}>{n.label}</span>
        </NavLink>
      ))}
    </nav>
  );
}

function AccountMenu({ label, theme }: { label: string; theme: ThemeState }) {
  const { id, ref, onBlur } = usePopover();
  return (
    <>
      <button type="button" popoverTarget={id} onBlur={onBlur} aria-label="Account and theme" title={label} className="ml-1 inline-flex rounded-full hover:ring-2 hover:ring-halo">
        <Avatar label={label} size={32} />
      </button>
      <div popover="auto" id={id} ref={ref} onBlur={onBlur} className="inset-auto top-[calc(var(--app-bar)+0.5rem)] right-6 m-0 max-h-[calc(100dvh-var(--app-bar)-1rem)] w-64 rounded-overlay border border-line bg-surface p-3 text-fg shadow-floating">
        <Account label={label} theme={theme} onNavigate={() => ref.current?.hidePopover()} />
      </div>
    </>
  );
}

function Account({ label, theme: [theme, setTheme], onNavigate }: { label: string; theme: ThemeState; onNavigate: () => void }) {
  const role = useMe().data?.role;
  const logout = async () => {
    try {
      await api.auth.logout();
    } finally {
      toLogin();
    }
  };

  return (
    <div className="space-y-3">
      <div className="flex rounded-control bg-subtle p-1" role="radiogroup" aria-label="Theme">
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
      <div className="flex items-center gap-1 border-t border-line pt-3">
        <Link to="/settings/account" onClick={onNavigate} title="Account settings" className="flex min-h-11 min-w-0 flex-1 items-center gap-2.5 rounded-control px-1 hover:bg-subtle">
          <Avatar label={label} size={32} />
          <span className="min-w-0 flex-1">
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
  );
}

export function NotFound() {
  return (
    <>
      <PageHeader title="Not found" />
      <div className={cx("relative min-h-0 flex-1 px-4 py-16", scrollArea)}>
        <div className="mx-auto max-w-md">
          <EmptyState
            icon="search"
            title="Page not found"
            action={
              <Link to="/" className={buttonClass()}>
                <Icon name="left" className="size-3.5" />
                Back to this week
              </Link>
            }
          >
            That page does not exist.
          </EmptyState>
        </div>
      </div>
    </>
  );
}
