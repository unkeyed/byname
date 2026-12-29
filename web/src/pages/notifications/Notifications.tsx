import { useState } from "react";
import { Link } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, type Alert, type AlertList, type EventKindName } from "../../api";
import { keys, notificationCountKey, useIsAdmin, useNotifications, useRuns, useSurfaces } from "../../queries";
import { Button, buttonClass, cx, EmptyState, ErrorNote, errorMessage, Icon, PageHeader, Pending, scrollArea, selectClass, useLoading } from "../../ui";
import { useToast } from "../../components/Toaster";
import { useEntity } from "../../routing";
import { Segmented } from "../results/Header";
import { NotificationCard, type CardContext } from "./cards";

type Show = "all" | "unread";

const eventGroups: { label: string; kinds: EventKindName[] }[] = [
  { label: "Checks and spending", kinds: ["check_completed", "check_refused", "check_failed", "spend_cap_reached", "pair_paused"] },
  { label: "Search and site changes", kinds: ["goal_reached", "search_moved", "change_verdict"] },
  { label: "Social", kinds: ["social_digest"] },
  { label: "Citations", kinds: ["page_linked"] },
  { label: "Connections", kinds: ["token_expiring"] },
];
const unreadKey = [...keys.notifications, "unread"] as const;

/**
 * Marks notifications read at once, so the bell and the dots change with the
 * click, then confirms with the server. Opening a card leaves the page, so a
 * failure shows as a toast.
 */
function useMarkRead() {
  const qc = useQueryClient();
  const toast = useToast();
  return useMutation({
    mutationKey: keys.notifications,
    mutationFn: api.alerts.read,
    onMutate: async (body) => {
      await qc.cancelQueries({ queryKey: keys.notifications });
      // A card can navigate away immediately, even on a direct visit with no cached count.
      const prior = qc.getQueryData<AlertList>(keys.notifications) ?? qc.getQueryData<AlertList>(unreadKey);
      const remaining = (n: number) => "all" in body ? 0 : Math.max(0, n - body.ids.length);
      if (prior) qc.setQueryData<AlertList>(notificationCountKey, { alerts: [], unread: remaining(prior.unread) });
      const read = (a: Alert) => "all" in body || body.ids.includes(a.id);
      qc.setQueryData<AlertList>(keys.notifications, (l) => {
        if (!l) return l;
        const alerts = l.alerts.map((a) => (read(a) ? { ...a, read: true } : a));
        return { alerts, unread: remaining(l.unread) };
      });
      qc.setQueryData<AlertList>(unreadKey, (l) => l && ({
        alerts: l.alerts.filter((a) => !read(a)),
        unread: remaining(l.unread),
      }));
    },
    onError: (err) => toast(errorMessage(err), "error"),
    onSettled: () => qc.invalidateQueries({ queryKey: keys.notifications }),
  });
}

/** Every notification this person may see, newest first, grouped by day, as cards built from each one's data. */
export function Notifications() {
  const admin = useIsAdmin();
  const { current } = useEntity();
  const all = useNotifications();
  const runs = useRuns();
  const surfaces = useSurfaces();
  const read = useMarkRead();
  const [show, setShow] = useState<Show>("unread");
  const [type, setType] = useState("");
  const unreadList = useQuery({ queryKey: unreadKey, queryFn: () => api.alerts.list({ limit: 100, unread: true }), enabled: show === "unread", refetchInterval: 60_000 });
  const list = show === "unread" ? unreadList : all;
  const kinds = eventGroups.find((g) => g.label === type)?.kinds;
  useLoading(runs.isPending || surfaces.isPending);
  const ctx: CardContext = { runs: runs.data ?? [], surfaces: surfaces.data ?? [] };
  const unread = list.data?.unread ?? all.data?.unread ?? 0;
  const shown = list.data?.alerts.filter((a) => !kinds || kinds.includes(a.kind)) ?? [];

  let body;
  if (list.isPending) body = <Pending />;
  else if (list.isError) body = <ErrorNote error={list.error} />;
  else if (list.data.alerts.length === 0 && all.data?.alerts.length === 0)
    body = (
      <EmptyState icon="bell" title="No notifications yet">
        The first one arrives when a check finishes.
      </EmptyState>
    );
  else if (shown.length === 0)
    body = (
      <EmptyState icon="check" title={type ? "No notifications of this type" : "You’re caught up"} action={type ? <Button onClick={() => setType("")}>Show all event types</Button> : show === "unread" ? <Button onClick={() => setShow("all")}>View all notifications</Button> : undefined}>
        New notifications show here and on the bell.
      </EmptyState>
    );
  else
    body = groups(shown).map((g) => (
      <section key={g.label} aria-labelledby={`day-${g.key}`} className="space-y-2">
        <h2 id={`day-${g.key}`} className="text-xs font-medium text-muted">
          {g.label}
        </h2>
        <ul className="space-y-2">
          {g.items.map((a) => (
            <NotificationCard key={a.id} alert={a} ctx={ctx} onOpen={() => !a.read && read.mutate({ ids: [a.id] })} />
          ))}
        </ul>
      </section>
    ));

  return (
    <>
      <PageHeader title="Notifications" context={current?.name}>
        {admin && (
          <Link to="/settings/notifications" className={buttonClass({ size: "sm" })}>
            <Icon name="settings" className="size-3.5" />
            <span className="max-md:sr-only">Delivery settings</span>
          </Link>
        )}
      </PageHeader>
      <div className={cx("relative min-h-0 flex-1", scrollArea)}>
        <div className="mx-auto max-w-2xl space-y-5 px-4 py-6 pb-16 md:px-8">
          <div className="flex flex-wrap items-center gap-2">
            <Segmented
              label="Show"
              value={show}
              onChange={setShow}
              options={[
                { id: "unread", label: unread ? `Unread (${unread})` : "Unread" },
                { id: "all", label: "All" },
              ]}
            />
            <select aria-label="Notification type" className={cx(selectClass, "max-sm:order-last max-sm:w-full")} value={type} onChange={(e) => setType(e.target.value)}>
              <option value="">All event types</option>
              {eventGroups.map((g) => <option key={g.label} value={g.label}>{g.label}</option>)}
            </select>
            <Button className="ml-auto" size="sm" onClick={() => read.mutate({ all: true })} disabled={unread === 0}>
              <Icon name="check" className="size-3.5" />
              Mark all read
            </Button>
          </div>
          {body}
        </div>
      </div>
    </>
  );
}

type Group = { key: string; label: string; items: Alert[] };

/** Today, Yesterday, This week (the five days before) and Earlier, by the reader's calendar. The list is newest first, so each group is too. */
function groups(alerts: Alert[], now = new Date()): Group[] {
  const start = (daysAgo: number) => new Date(now.getFullYear(), now.getMonth(), now.getDate() - daysAgo).getTime();
  const [today, yesterday, week] = [0, 1, 6].map(start);
  const buckets: Group[] = [
    { key: "today", label: "Today", items: [] },
    { key: "yesterday", label: "Yesterday", items: [] },
    { key: "week", label: "This week", items: [] },
    { key: "earlier", label: "Earlier", items: [] },
  ];
  for (const a of alerts) {
    const t = new Date(a.created_at).getTime();
    const i = t >= today ? 0 : t >= yesterday ? 1 : t >= week ? 2 : 3;
    buckets[i].items.push(a);
  }
  return buckets.filter((b) => b.items.length > 0);
}
