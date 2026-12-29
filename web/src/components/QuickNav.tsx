import { useEffect, useId, useRef, useState } from "react";
import { useNavigate } from "react-router";
import { nav } from "../nav";
import { searchPages } from "../pageSearch";
import { settingsSections } from "../pages/settings/Settings";
import { useIsAdmin } from "../queries";
import { Button, cx, Icon, scrollArea, useModal, type IconName } from "../ui";
import { useView } from "../view";

type Destination = { label: string; to: string; icon: IconName; group?: string; description?: string };

export function QuickNav({ header, onNavigate }: { header?: boolean; onNavigate?: () => void }) {
  const [open, setOpen] = useState(false);
  const ref = useModal(open);
  useEffect(() => {
    if (!header) return;
    const onKey = (e: KeyboardEvent) => {
      if (!(e.metaKey || e.ctrlKey) || e.key.toLowerCase() !== "k" || e.altKey || e.shiftKey || e.defaultPrevented) return;
      if (document.querySelector("dialog[open]") && !ref.current?.open) return;
      e.preventDefault();
      setOpen((value) => !value);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [header, ref]);
  return (
    <>
      <button
        type="button"
        onClick={() => setOpen(true)}
        aria-label="Go to page"
        aria-keyshortcuts="Control+k Meta+k"
        title="Go to page"
        className="flex h-11 w-full items-center gap-2 rounded-control border border-line-strong bg-surface px-3 text-sm text-faint shadow-raised transition-colors hover:bg-subtle hover:text-fg md:h-9"
      >
        <Icon name="search" className="size-4" />
        <span>Go to page</span>
        {header && <kbd aria-hidden="true" data-shortcut={/Mac|iPad/.test(navigator.platform) ? "⌘ K" : "Ctrl K"} className="ml-auto rounded-inner border border-line px-1.5 font-sans text-2xs text-muted before:content-[attr(data-shortcut)]" />}
      </button>
      <dialog
        ref={ref}
        aria-label="Go to page"
        className="mx-auto mt-0 h-dvh max-h-none w-full max-w-none overflow-hidden bg-surface p-0 text-fg shadow-floating md:mt-[10dvh] md:h-auto md:w-[calc(100%-2rem)] md:max-w-lg md:rounded-overlay"
        onClose={(e) => { e.stopPropagation(); setOpen(false); }}
        onClick={(e) => e.target === ref.current && setOpen(false)}
      >
        {open && <Destinations close={() => setOpen(false)} onNavigate={onNavigate} />}
      </dialog>
    </>
  );
}

function Destinations({ close, onNavigate }: { close: () => void; onNavigate?: () => void }) {
  const id = useId();
  const navigate = useNavigate();
  const filters = useView().filterSearch();
  const admin = useIsAdmin();
  const [search, setSearch] = useState("");
  const [index, setIndex] = useState(0);
  const list = useRef<HTMLUListElement>(null);
  const pages: Destination[] = [
    ...nav.flatMap((n) => n.tabs
      ? n.tabs.map((tab) => ({
          label: tab.label, icon: n.icon, group: n.label,
          to: `${n.to}/${tab.path}${n.filters && tab.filters !== false ? filters : ""}`,
        }))
      : [n]),
    { label: "Notifications", icon: "bell", to: "/notifications" },
    ...settingsSections(admin).flatMap((s) => s.pages.map((p) => ({
      label: p.label, icon: p.icon, group: "Settings", to: "/settings/" + p.path,
      description: `${s.label} ${p.description}`,
    }))),
  ];
  const matches = searchPages(pages, search);
  const active = matches[index];
  const goTo = (page: Destination) => {
    close();
    onNavigate?.();
    void navigate(page.to);
  };
  useEffect(() => {
    list.current?.children[index]?.scrollIntoView({ block: "nearest" });
  }, [index, search]);

  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-3 border-b border-line py-2 pr-2 pl-4">
        <Icon name="search" className="size-5 text-muted" />
        <input
          data-autofocus
          role="combobox"
          aria-label="Find a page"
          aria-expanded="true"
          aria-controls={id}
          aria-autocomplete="list"
          aria-activedescendant={active && `${id}-${index}`}
          placeholder="Find a page or setting…"
          className="h-10 min-w-0 flex-1 text-[16px] outline-none placeholder:text-faint"
          value={search}
          onChange={(e) => { setSearch(e.target.value); setIndex(0); }}
          onKeyDown={(e) => {
            if (!matches.length || e.nativeEvent.isComposing) return;
            if (e.key === "ArrowDown" || e.key === "ArrowUp") {
              e.preventDefault();
              setIndex((index + (e.key === "ArrowUp" ? -1 : 1) + matches.length) % matches.length);
            } else if (e.key === "Enter" && active) goTo(active);
          }}
        />
        <Button onClick={close} aria-label="Close" size="sm" variant="ghost" icon><Icon name="x" /></Button>
      </div>
      <ul ref={list} id={id} role="listbox" aria-label="Pages" className={cx("min-h-0 scroll-py-2 p-2 md:max-h-[min(56dvh,25rem)]", scrollArea)}>
        {matches.map((p, i) => (
          <li key={p.to} role="option" id={`${id}-${i}`} aria-selected={index === i}
            onMouseDown={(e) => e.preventDefault()} onClick={() => goTo(p)}
            className={cx("flex min-h-11 cursor-pointer items-center gap-3 rounded-control px-3 md:min-h-10", index === i ? "bg-accent-soft text-accent" : "hover:bg-subtle")}>
            <Icon name={p.icon} />
            <span className="min-w-0 flex-1 font-medium">{p.label}</span>
            <span className="text-xs text-muted">{p.group}</span>
          </li>
        ))}
      </ul>
      {!active && <p role="status" className="px-4 pt-2 pb-6 text-center text-muted">No matching pages</p>}
    </div>
  );
}
