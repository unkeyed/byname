import { useEffect, useState, type FormEvent } from "react";
import { Link, useLocation } from "react-router";
import type { Costs, SocialSettings as Settings } from "../../api";
import { ReadOnlyNote, SubmitButton } from "../../config/forms";
import { money } from "../../money";
import { useCan, useCosts, useIsAdmin, useLeftOut, useSocialSettings } from "../../queries";
import { Badge, Button, cx, EmptyState, ErrorNote, Field, Icon, inputClass, Pending, RelativeTime, selectClass } from "../../ui";
import { SettingsHeader, SettingsSubhead } from "../settings/Settings";
import { FiltersEditor } from "./Filters";
import { LeftOutEditor } from "./LeftOut";
import { MatchingButton, matchingSummary } from "./Matching";
import { NetworkMark, socialCost, tregPath, useSaveSocial, weekdays } from "./model";

const maxTerms = 5;
const fetchEvery = [1, 3, 6, 12, 24];

export function SocialSettings() {
  const [saved, setSaved] = useState(false);
  const settings = useSocialSettings();
  const costs = useCosts();
  const leftOut = useLeftOut();
  const canEdit = useCan("config:write");
  const { hash } = useLocation();
  const linked = ["#matching", "#left-out", "#filters"].includes(hash) && !settings.isPending && !costs.isPending && !leftOut.isPending;
  useEffect(() => {
    if (linked) document.getElementById(hash.slice(1))?.scrollIntoView({ block: "start" });
  }, [linked, hash]);
  return (
    <>
      <SettingsHeader title="Social" />
      {!canEdit && <ReadOnlyNote />}
      <div className="space-y-10">
        {settings.isPending || costs.isPending ? (
          <Pending />
        ) : settings.isError ? (
          <ErrorNote error={settings.error} />
        ) : (
          <>
            <section id="matching" className="scroll-mt-4">
              <SettingsSubhead>What counts as a mention</SettingsSubhead>
              <div className="flex flex-wrap items-center gap-3 rounded-surface border border-line bg-surface p-4 shadow-raised">
                <div className="min-w-0 flex-1 basis-64 text-sm">
                  <p className="font-medium">{settings.data.matching.mode === "focused" ? "Focused matching" : settings.data.matching.mode === "custom" ? "Custom matching" : "All matches"}</p>
                  <p className="mt-1 text-muted [overflow-wrap:anywhere]">{matchingSummary(settings.data.matching)}</p>
                  <p className="mt-1 text-xs text-muted">Changes apply to past posts and future digests. <Link to="/social" className="font-medium text-accent hover:underline">View mentions</Link></p>
                </div>
                <MatchingButton matching={settings.data.matching} />
              </div>
            </section>
            <SearchForm saved={saved} setSaved={setSaved} key={JSON.stringify([settings.data.enabled, settings.data.custom_terms, settings.data.terms, settings.data.fetch_every_hours, settings.data.digest_cadence, settings.data.digest_weekday, settings.data.networks.map((n) => n.enabled)])} s={settings.data} costs={costs.data?.social} canEdit={canEdit} />
          </>
        )}
        <LeftOutSection canEdit={canEdit} />
        <FiltersSection canEdit={canEdit} />
      </div>
    </>
  );
}

function SearchForm({ s, costs, canEdit, saved, setSaved }: { saved: boolean; setSaved: (value: boolean) => void; s: Settings; costs: Costs["social"] | undefined; canEdit: boolean }) {
  const admin = useIsAdmin();
  const [on, setOn] = useState(s.enabled);
  const [terms, setTerms] = useState<string[]>(s.custom_terms ? s.terms : []);
  const [enabled, setEnabled] = useState<Record<string, boolean>>(Object.fromEntries(s.networks.map((n) => [n.network, n.enabled])));
  const [every, setEvery] = useState(s.fetch_every_hours);
  const [cadence, setCadence] = useState(s.digest_cadence);
  const [weekday, setWeekday] = useState(s.digest_weekday);
  const save = useSaveSocial(() => setSaved(true));
  const cleaned = terms.map((t) => t.trim()).filter(Boolean);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    setSaved(false);
    save.mutate({
      enabled: on,
      terms: cleaned,
      fetch_every_hours: every,
      digest_cadence: cadence,
      digest_weekday: weekday,
      networks: s.networks.map((n) => ({ network: n.network, enabled: enabled[n.network] })),
    });
  };
  const defaults = s.default_terms.map((t) => `"${t}"`).join(" and ");

  return (
    <form onChange={() => setSaved(false)} onSubmit={submit} className="space-y-10">
      <section>
        <label className="flex items-start gap-3 rounded-surface border border-line bg-surface p-4 text-sm shadow-raised transition-colors has-checked:border-accent has-checked:bg-accent-soft">
          <input type="checkbox" className="mt-0.5" checked={on} disabled={!canEdit} onChange={(e) => setOn(e.target.checked)} />
          <span>
            <span className="font-medium">Watch X, Reddit, Hacker News, LinkedIn, YouTube, Threads and Bluesky for mentions</span>
            <span className="mt-0.5 block text-muted">
              {on ? "On." : "Off until you turn it on."}{costs && ` ${socialCost(s, costs)}`}
            </span>
          </span>
        </label>
      </section>

      <section>
        <SettingsSubhead>Search terms</SettingsSubhead>
        <p className="mb-3 text-sm text-muted">
          {defaults ? `Leave these empty to search for ${defaults}. ` : "Set your brand under General, or add terms here. "}
          Each term adds a search on every enabled network. Add up to {maxTerms} names, handles or domains here. To narrow the results by industry, use matching above.
        </p>
        <div className="space-y-2">
          {canEdit && terms.length < maxTerms && (
            <Button size="sm" onClick={() => { setSaved(false); setTerms([...terms, ""]); }}>
              <Icon name="plus" className="size-3.5" />
              Add a term
            </Button>
          )}
          {terms.map((t, i) => (
            <div key={i} className="flex gap-2">
              <input
                aria-label={`Search term ${i + 1}`}
                autoFocus={i === terms.length - 1 && t === ""}
                className={inputClass}
                value={t}
                disabled={!canEdit}
                maxLength={100}
                onChange={(e) => setTerms(terms.map((v, j) => (j === i ? e.target.value : v)))}
              />
              {canEdit && (
                <Button variant="ghost" onClick={() => { setSaved(false); setTerms(terms.filter((_, j) => j !== i)); }} aria-label={`Remove search term ${i + 1}`} className="w-9 shrink-0 px-0">
                  <Icon name="x" className="size-3.5" />
                </Button>
              )}
            </div>
          ))}
          {terms.length === 0 && (
            <p className="rounded-control border border-dashed border-line-strong px-3 py-2 text-sm text-muted">
              Searching for {defaults || "nothing yet"}.
            </p>
          )}
        </div>
      </section>

      <section>
        <SettingsSubhead>Networks</SettingsSubhead>
        {!s.token_set && (
          <p className="mb-3 text-sm text-muted">
            No Treg token is stored, so only Bluesky is searched.{" "}
            {admin ? (
              <Link to={tregPath} className="text-fg underline underline-offset-2">
                Add the Treg token
              </Link>
            ) : (
              "An admin can add the token in Settings, Treg."
            )}
          </p>
        )}
        <ul className="divide-y divide-line rounded-surface border border-line bg-surface shadow-raised">
          {s.networks.map((n) => (
            <li key={n.network} className="transition-colors first:rounded-t-surface last:rounded-b-surface has-checked:bg-accent-soft/50 hover:bg-header">
              <label className="flex items-start gap-3 px-3 py-2.5">
                <input
                  type="checkbox"
                  className="mt-1"
                  checked={enabled[n.network]}
                  disabled={!canEdit}
                  onChange={(e) => setEnabled({ ...enabled, [n.network]: e.target.checked })}
                />
                <NetworkMark network={n.network} />
                <span className="min-w-0 flex-1 text-sm">
                  <span className="flex flex-wrap items-center gap-2 font-medium">
                    {n.title}
                    {n.route === "direct" ? (
                      <Badge tone="success">Free, no token</Badge>
                    ) : (
                      <Badge tone="outline">{costs ? `${money(n.cost_per_call_usd * costs.terms * costs.fetches_per_month, "about")} a month through Treg` : "Through Treg"}</Badge>
                    )}
                    {n.unavailable && <Badge tone="warn">Unavailable</Badge>}
                  </span>
                  <span className="mt-0.5 block text-xs text-muted [overflow-wrap:anywhere]">
                    {n.last_call_at ? (
                      <>
                        Last searched <RelativeTime iso={n.last_call_at} />
                        {n.last_error && <span className={n.unavailable ? "text-warn" : "text-danger"}>. {n.last_error}</span>}
                      </>
                    ) : (
                      "Not searched yet"
                    )}
                  </span>
                </span>
              </label>
            </li>
          ))}
        </ul>
      </section>

      <section>
        <SettingsSubhead>Schedule</SettingsSubhead>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <Field label="Search every">
            <select className={cx(selectClass, "w-full")} value={every} disabled={!canEdit} onChange={(e) => setEvery(Number(e.target.value))}>
              {fetchEvery.map((h) => (
                <option key={h} value={h}>
                  {h === 1 ? "Hour" : h === 24 ? "Day" : `${h} hours`}
                </option>
              ))}
            </select>
          </Field>
          <Field label="Digest">
            <select className={cx(selectClass, "w-full")} value={cadence} disabled={!canEdit} onChange={(e) => setCadence(e.target.value as Settings["digest_cadence"])}>
              <option value="daily">Daily</option>
              <option value="weekly">Weekly</option>
            </select>
          </Field>
          {cadence === "weekly" && (
            <Field label="Week starts on">
              <select className={cx(selectClass, "w-full")} value={weekday} disabled={!canEdit} onChange={(e) => setWeekday(Number(e.target.value))}>
                {weekdays.map((d, i) => (
                  <option key={d} value={i}>
                    {d}
                  </option>
                ))}
              </select>
            </Field>
          )}
        </div>
        <p className="mt-2 text-xs text-muted">
          When there are relevant new posts, the digest appears under the bell at the end of each {cadence === "weekly" ? "week" : "day"} in {s.time_zone}. Choose where else to send it in{" "}
          <Link to="/settings/notifications" className="text-fg underline underline-offset-2">
            Settings, Notifications
          </Link>
          .
        </p>
      </section>

      {canEdit && (
        <div className="space-y-2">
          <div className="flex flex-wrap items-center justify-end gap-2">
            <SubmitButton pending={save.isPending} saved={saved && !save.isPending} />
          </div>
          <ErrorNote error={save.error} />
        </div>
      )}
    </form>
  );
}

function LeftOutSection({ canEdit }: { canEdit: boolean }) {
  return (
    <section id="left-out" className="scroll-mt-4">
      <SettingsSubhead>People left out</SettingsSubhead>
      <p className="mb-3 text-sm text-muted">
        Posts by these accounts are hidden from the Social page and the digest, past posts included. Byname keeps them, so taking an account off the list brings its posts back.
      </p>
      <LeftOutEditor
        canEdit={canEdit}
        empty={
          <EmptyState icon="users" title="Nobody is left out">
            {canEdit ? "Your team's own posts are included. Add your teammates' handles and your company's own accounts so you see what other people say." : "An admin or editor can add accounts here."}
          </EmptyState>
        }
      />
    </section>
  );
}

function FiltersSection({ canEdit }: { canEdit: boolean }) {
  return (
    <section id="filters" className="scroll-mt-4">
      <SettingsSubhead>Topics and subreddits</SettingsSubhead>
      <p className="mb-3 text-sm text-muted">
        Use these rules to exclude posts or require specific topics or subreddits. They take priority over matching and individual decisions. Remove a rule to see the affected posts under their usual matching rules.
      </p>
      <FiltersEditor canEdit={canEdit} />
    </section>
  );
}
