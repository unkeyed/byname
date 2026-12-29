import { NavLink, useMatch } from "react-router";
import { useBellCount } from "../../queries";
import { buttonClass, cx, Icon } from "../../ui";

export function Bell() {
  const unread = useBellCount(!!useMatch("/notifications"));
  const label = unread > 0 ? `Notifications, ${unread} unread` : "Notifications";
  return (
    <NavLink
      to="/notifications"
      aria-label={label}
      title={label}
      className={({ isActive }) => cx(buttonClass({ variant: "ghost", size: "sm", icon: true }), "relative", isActive && "bg-subtle-strong text-fg")}
    >
      <Icon name="bell" />
      <span
        aria-hidden="true"
        className={cx(
          "absolute top-0.5 right-0 grid h-4 min-w-4 place-items-center rounded-full bg-accent px-1 text-[0.625rem] leading-none font-semibold text-primary-fg tabular-nums ring-2 ring-bg md:-top-1 md:-right-1 md:ring-sidebar",
          unread === 0 && "invisible",
        )}
      >
        {unread > 9 ? "9+" : unread}
      </span>
    </NavLink>
  );
}
