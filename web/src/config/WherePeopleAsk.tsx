import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, type Costs, type Fidelity, type Pair, type PairTest, type Route, type RouteOption, type SearchControl, type Surface, type SurfaceGroup, type SurfaceInput, type SurfaceKey } from "../api";
import { fidelityInfo } from "../lines";
import { money } from "../money";
import { keys, useCan, useCosts, useIsAdmin, useSurfaces } from "../queries";
import { Badge, Button, Card, cx, ErrorNote, errorMessage, Icon, inputClass, labelClass, Pending, RelativeTime, Spinner, SteadyLabel, useLoading, type Tone } from "../ui";
import { CredentialForm, useCredentials } from "./Credentials";
import { Disclosure, FieldNote, NoteSlot, type Footer } from "./forms";

export const groupInfo: Record<SurfaceGroup, { title: string; detail: string }> = {
  apps: { title: "AI apps and AI search", detail: "Byname reads the answer a person sees in the app, word for word." },
  developer_tools: { title: "Developer tools", detail: "Only if developers are your buyers. Byname asks the model the tool uses, with the same web search." },
  approximations: { title: "Stand-ins", detail: "Byname can't read these apps' own answers yet, so the closest model stands in. Their answers are labeled and charted apart." },
};

export const routeInfo: Record<Route, { title: string; detail: string }> = {
  treg: { title: "Treg", detail: "The default. One Treg token runs every AI app." },
  scraper: { title: "Your own scraping key", detail: "The same scraping service, called with your key. AI apps keep the Real app answer label." },
  provider: { title: "Your own provider key", detail: "The model provider's API, called with your key. On an AI app this makes a Stand-in." },
  gateway: { title: "OpenAI-compatible gateway", detail: "Such as OpenRouter or Vercel AI Gateway. On an AI app this makes a Stand-in. Not yet a tested integration." },
};

export const searchInfo: Record<SearchControl, string> = {
  by_app: "The app decides whether to search the web.",
  forceable: "Searches the web on every answer.",
  enable_only: "Web search is on, but this route can't force it, so some answers may not search.",
  always: "Searches the web on every answer.",
  by_model: "Searches the web where the model allows it. A model that refuses counts as a Stand-in.",
};

export const fidelityTone = (f: Fidelity): Tone => (f === "approximation" ? "warn" : f === "app" ? "success" : "info");

export function FidelityBadge({ fidelity, expected }: { fidelity: Fidelity; expected?: boolean }) {
  return (
    <Badge tone={fidelityTone(fidelity)} title={fidelityInfo[fidelity].detail}>
      {fidelityInfo[fidelity].label}
      {expected && <span className="font-normal opacity-80">, expected</span>}
    </Badge>
  );
}

/** What the person picks for a surface before saving it. */
interface Draft {
  enabled: boolean;
  route: Route;
  base_url: string;
  /** force is whether web search is forced, where the route can force it. */
  models: { model: string; force: boolean }[];
}

const fromServer = (s: Surface): Draft => ({ enabled: s.enabled, route: s.route, base_url: s.base_url, models: s.pairs.filter((p) => p.model).map((p) => ({ model: p.model, force: p.force_web_search })) });
const modelsKey = (d: Draft) => d.models.map((m) => `${m.model}:${m.force}`).join("\n");
const same = (a: Draft, b: Draft) => a.enabled === b.enabled && a.route === b.route && a.base_url === b.base_url && modelsKey(a) === modelsKey(b);
const optionFor = (s: Surface, route: Route): RouteOption =>
  s.routes.find((r) => r.route === route) ?? { route: s.route, credential: s.credential, provider: "", fidelity: s.fidelity, takes_model: s.takes_model, search: s.search };

/** What stops a ticked surface from saving. The row says it short, so the note fits its one reserved line on a phone; the status line under Test and continue names the surface. */
type Problem = "no_base_url" | "no_model";
const problemText: Record<Problem, { row: string; named: (title: string) => string }> = {
  no_base_url: { row: "Give the gateway's base URL.", named: (t) => `Give the gateway's base URL for ${t}, under Advanced.` },
  no_model: { row: "Pick at least one model.", named: (t) => `Pick at least one model for ${t}.` },
};

function draftProblem(s: Surface, d: Draft): Problem | null {
  if (!d.enabled) return null;
  if (d.route === "gateway" && !/^https?:\/\/\S+$/.test(d.base_url.trim())) return "no_base_url";
  if (optionFor(s, d.route).takes_model && d.models.length === 0) return "no_model";
  return null;
}

function toInput(s: Surface, d: Draft): SurfaceInput {
  const opt = optionFor(s, d.route);
  return {
    enabled: d.enabled,
    route: d.route !== s.route ? d.route : undefined,
    base_url: d.route === "gateway" ? d.base_url.trim() : undefined,
    // A new route that takes a model needs the models, even on a surface being turned off.
    models:
      opt.takes_model && (d.enabled || d.route !== s.route)
        ? d.models.map((m) => ({ model: m.model, force_web_search: opt.search === "forceable" ? m.force : undefined }))
        : undefined,
  };
}

const testable = (s: Surface) => (s.enabled ? s.pairs.filter((p) => p.enabled) : []);

/**
 * Where onboarding's one action is: saving the picks, testing each AI app,
 * and moving on are one press of Test and continue, which walks these.
 */
type Run = { phase: "idle" } | { phase: "saving" } | { phase: "testing"; done: number; total: number } | { phase: "blocked"; message: string };

/**
 * The AI apps Byname asks: onboarding step 4 and Settings > Where people
 * ask. Ticks, models and routes are drafts until saved; tests run against
 * what is saved. With onContinue (onboarding), one Test and continue saves,
 * tests and moves on; without it, Settings shows Save and Test all.
 */
export function WherePeopleAsk({ prefillDefaults, onContinue, footer }: { prefillDefaults?: boolean; onContinue?: () => void; footer?: Footer }) {
  const surfaces = useSurfaces();
  const costs = useCosts();
  if (surfaces.isPending) return <Pending />;
  if (surfaces.isError) return <ErrorNote error={surfaces.error} />;
  return <Body surfaces={surfaces.data ?? []} costs={costs.data} prefillDefaults={prefillDefaults} onContinue={onContinue} footer={footer} />;
}

/** One answer's estimated cost in US dollars, from GET /v1/costs. */
function answerCost(costs: Costs | undefined, key: SurfaceKey): number | null {
  return costs?.per_answer.find((a) => a.surface === key)?.cost_per_answer_usd ?? null;
}

/** What an AI app adds at the saved questions and schedule: "about $0.04 a check, about $0.40 a month". */
function appCost(costs: Costs | undefined, key: SurfaceKey): string | null {
  const answer = answerCost(costs, key);
  if (answer == null || !costs) return null;
  const questions = costs.checks.check.questions;
  if (questions === 0) return `${money(answer * 1000, "about")} per 1,000 answers`;
  const check = answer * questions * costs.checks.check.samples;
  const month = costs.checks.checks_per_month;
  return month > 0 ? `${money(check, "about")} a check, ${money(check * month, "about")} a month` : `${money(check, "about")} a check`;
}

/** How many times an AI app's answer a developer tool's answer costs, on average. */
function devToolRatio(costs: Costs | undefined): number | null {
  const mean = (g: SurfaceGroup) => {
    const list = (costs?.per_answer ?? []).filter((a) => a.group === g && a.cost_per_answer_usd != null).map((a) => a.cost_per_answer_usd!);
    return list.length ? list.reduce((x, y) => x + y, 0) / list.length : null;
  };
  const apps = mean("apps");
  const dev = mean("developer_tools");
  return apps && dev && dev / apps >= 2 ? Math.round(dev / apps) : null;
}

function Body({
  surfaces,
  costs,
  prefillDefaults,
  onContinue,
  footer,
}: {
  surfaces: Surface[];
  costs: Costs | undefined;
  prefillDefaults?: boolean;
  onContinue?: () => void;
  footer?: Footer;
}) {
  const qc = useQueryClient();
  const canEdit = useCan("config:write");
  const admin = useIsAdmin();
  const creds = useCredentials();
  useLoading(admin && creds.isPending);
  const onboarding = !!onContinue;
  const [drafts, setDrafts] = useState<Record<SurfaceKey, Draft>>(() =>
    prefillDefaults && !surfaces.some((s) => s.enabled) ? Object.fromEntries(surfaces.filter((s) => s.default_on).map((s) => [s.key, { ...fromServer(s), enabled: true }])) : {},
  );
  const [advanced, setAdvanced] = useState<Record<SurfaceKey, boolean>>({});
  const [saveErrors, setSaveErrors] = useState<Record<SurfaceKey, unknown>>({});
  const [saving, setSaving] = useState(false);
  const [tests, setTests] = useState<Record<number, PairTest>>({});
  const [testErrors, setTestErrors] = useState<Record<number, unknown>>({});
  const [testing, setTesting] = useState<Set<number>>(new Set());
  const [tried, setTried] = useState(false);
  const [run, setRun] = useState<Run>({ phase: "idle" });

  const draftOf = (s: Surface) => drafts[s.key] ?? fromServer(s);
  const dirty = surfaces.filter((s) => drafts[s.key] && !same(drafts[s.key], fromServer(s)));
  const setDraft = (s: Surface, patch: Partial<Draft>) => {
    setDrafts((all) => ({ ...all, [s.key]: { ...(all[s.key] ?? fromServer(s)), ...patch } }));
    setSaveErrors(({ [s.key]: _, ...rest }) => rest);
    if (run.phase === "blocked") setRun({ phase: "idle" });
  };
  const putSurface = (next: Surface) => qc.setQueryData<Surface[]>(keys.surfaces, (list) => list?.map((x) => (x.key === next.key ? next : x)));
  const putPair = (pair: Pair) =>
    qc.setQueryData<Surface[]>(keys.surfaces, (list) => list?.map((x) => (x.key === pair.surface ? { ...x, pairs: x.pairs.map((p) => (p.id === pair.id ? pair : p)) } : x)));

  /** Saves every changed surface; returns the ones that failed. */
  const saveAll = async (): Promise<Record<SurfaceKey, unknown>> => {
    setSaving(true);
    const errors: Record<SurfaceKey, unknown> = {};
    for (const s of dirty) {
      try {
        putSurface(await api.surfaces.put(s.key, toInput(s, drafts[s.key])));
        setDrafts(({ [s.key]: _, ...rest }) => rest);
      } catch (err) {
        errors[s.key] = err;
      }
    }
    setSaveErrors(errors);
    setSaving(false);
    setTried(false);
    void qc.invalidateQueries({ queryKey: keys.estimate });
    void qc.invalidateQueries({ queryKey: keys.credentials });
    void qc.invalidateQueries({ queryKey: keys.costs });
    return errors;
  };
  const save = async () => {
    setTried(true);
    if (dirty.some((s) => draftProblem(s, drafts[s.key]))) return;
    await saveAll();
    void qc.invalidateQueries({ queryKey: keys.surfaces });
  };

  const runTest = async (pair: Pair): Promise<boolean> => {
    setTesting((t) => new Set(t).add(pair.id));
    setTestErrors(({ [pair.id]: _, ...rest }) => rest);
    try {
      const result = await api.pairs.test(pair.id);
      setTests((t) => ({ ...t, [pair.id]: result }));
      putPair(result.pair);
      return result.status === "ok";
    } catch (err) {
      setTestErrors((e) => ({ ...e, [pair.id]: err }));
      return false;
    } finally {
      setTesting((t) => {
        const next = new Set(t);
        next.delete(pair.id);
        return next;
      });
    }
  };
  const allPairs = surfaces.flatMap(testable);
  const testAll = () => Promise.all(allPairs.filter((p) => !testing.has(p.id)).map(runTest)).then(() => qc.invalidateQueries({ queryKey: keys.estimate }));

  const ticked = surfaces.filter((s) => draftOf(s).enabled);
  const needsTreg = ticked.some((s) => draftOf(s).route === "treg");
  const tregMissing = admin && needsTreg && creds.data !== undefined && !creds.data.find((c) => c.kind === "treg")?.set;
  const failing = allPairs.filter((p) => p.test_status !== "ok");
  // One test answer per ticked AI app and per model picked on it.
  const testCost = ticked.reduce((sum, s) => sum + (answerCost(costs, s.key) ?? 0) * Math.max(1, draftOf(s).models.length), 0);

  const testAndContinue = async () => {
    setTried(true);
    const stuck = ticked.find((s) => draftProblem(s, draftOf(s)));
    if (stuck) return setRun({ phase: "blocked", message: problemText[draftProblem(stuck, draftOf(stuck))!].named(stuck.title) });
    if (ticked.length === 0) return setRun({ phase: "blocked", message: "Tick at least one AI app." });
    if (tregMissing) return setRun({ phase: "blocked", message: "Paste your Treg token above first." });
    setRun({ phase: "saving" });
    const errors = await saveAll();
    const failed = Object.keys(errors);
    if (failed.length) return setRun({ phase: "blocked", message: `Couldn't save ${failed.map((k) => surfaces.find((s) => s.key === k)?.title ?? k).join(", ")}. The reason is under each one.` });
    const fresh = await qc.fetchQuery({ queryKey: keys.surfaces, queryFn: api.surfaces.list, staleTime: 0 });
    const pending = fresh.flatMap(testable).filter((p) => p.test_status !== "ok");
    let done = 0;
    setRun({ phase: "testing", done, total: pending.length });
    const results = await Promise.all(
      pending.map(async (p) => {
        const ok = await runTest(p);
        setRun({ phase: "testing", done: ++done, total: pending.length });
        return ok;
      }),
    );
    void qc.invalidateQueries({ queryKey: keys.estimate });
    void qc.invalidateQueries({ queryKey: keys.costs });
    const bad = results.filter((ok) => !ok).length;
    if (bad) return setRun({ phase: "blocked", message: `${bad} of ${pending.length} ${pending.length === 1 ? "test" : "tests"} didn't pass. The reason is under each AI app. Fix it, or untick that app, and press Test and continue again.` });
    setRun({ phase: "idle" });
    onContinue?.();
  };

  const groups = (Object.keys(groupInfo) as SurfaceGroup[]).map((g) => ({ g, list: surfaces.filter((s) => s.group === g) })).filter((x) => x.list.length > 0);
  const ratio = devToolRatio(costs);
  const busy = run.phase === "saving" || run.phase === "testing";
  const label = run.phase === "saving" ? "Saving…" : run.phase === "testing" ? "Testing…" : "Test and continue";
  const status =
    run.phase === "blocked" ? (
      <FieldNote tone="error">{run.message}</FieldNote>
    ) : run.phase === "testing" ? (
      <FieldNote tone="info">
        Asked {run.done} of {run.total}. Each AI app answers one short test question.
      </FieldNote>
    ) : dirty.length === 0 && ticked.length > 0 && failing.length === 0 && allPairs.length > 0 ? (
      <FieldNote tone="info">Every AI app here passed its test.</FieldNote>
    ) : (
      <FieldNote tone="info">Byname asks each AI app one short test question. It takes up to a minute{testCost > 0 && <> and costs {money(testCost, "about")}</>}.</FieldNote>
    );

  return (
    <div className="space-y-6">
      {onboarding ? (
        <TregToken needed={needsTreg} onNoTreg={() => setAdvanced(Object.fromEntries(surfaces.map((s) => [s.key, true])))} canEdit={canEdit} />
      ) : (
        <TregLink missing={tregMissing} />
      )}

      {!onboarding && canEdit && dirty.length === 0 && allPairs.length > 0 && (
        <div className="flex flex-wrap items-center gap-2">
          <p className="mr-auto text-xs text-muted" aria-live="polite">
            {allPairs.length - failing.length} of {allPairs.length} AI app and model {allPairs.length === 1 ? "test" : "tests"} passed.
          </p>
          <Button onClick={() => void testAll()} disabled={testing.size > 0}>
            {testing.size > 0 ? <Spinner className="size-3 border" /> : <Icon name="check" className="size-3.5" />}
            Test all
          </Button>
        </div>
      )}

      {groups.map(({ g, list }) => (
        <section key={g} aria-labelledby={`group-${g}`}>
          <div className="mb-1 flex flex-wrap items-baseline justify-between gap-x-3">
            <h3 id={`group-${g}`} className="text-sm font-semibold">{groupInfo[g].title}</h3>
            <span className="text-xs text-muted tabular-nums">{list.filter((s) => draftOf(s).enabled).length} of {list.length} selected</span>
          </div>
          <p className="mb-2 text-xs text-muted">
            {groupInfo[g].detail}
            {g === "developer_tools" && ratio && ` Each answer costs about ${ratio} times more than an AI app's.`}
          </p>
          <Card>
            <ul className="divide-y divide-line">
              {list.map((s) => (
                <SurfaceRow
                  key={s.key}
                  s={s}
                  draft={draftOf(s)}
                  dirty={dirty.includes(s)}
                  onboarding={onboarding}
                  cost={appCost(costs, s.key)}
                  canEdit={canEdit}
                  onChange={(patch) => setDraft(s, patch)}
                  advancedOpen={advanced[s.key] ?? false}
                  onAdvanced={(open) => setAdvanced((a) => ({ ...a, [s.key]: open }))}
                  problem={tried ? draftProblem(s, draftOf(s)) : null}
                  saveError={saveErrors[s.key]}
                  tests={tests}
                  testErrors={testErrors}
                  testing={testing}
                  onTest={(p) => void runTest(p)}
                />
              ))}
            </ul>
          </Card>
        </section>
      ))}

      {canEdit && onboarding && footer && (
        <div className="space-y-1">
          {footer(
            <Button variant="primary" onClick={() => void testAndContinue()} disabled={busy}>
              <SteadyLabel labels={["Test and continue", "Saving…", "Testing…"]} current={label} />
            </Button>,
          )}
          {/* Two lines kept on phones, where the longest status wraps, so a shorter one never shortens the page under a scrolled-down reader. */}
          <div className="flex min-h-9 justify-end md:min-h-5" aria-live="polite">
            {status}
          </div>
        </div>
      )}

      {canEdit && !onboarding && (dirty.length > 0 || allPairs.length === 0) && (
        <div className="bottom-0 z-10 border-t border-line bg-bg py-3 md:sticky">
          <div className="flex flex-wrap items-center gap-2">
            <p className="mr-auto text-xs text-muted" aria-live="polite">
              {dirty.length > 0
                ? `${dirty.length} unsaved ${dirty.length === 1 ? "change" : "changes"}. ${ticked.length} ${ticked.length === 1 ? "AI app" : "AI apps"} ticked.`
                : "Tick the AI apps your buyers use, then save."}
            </p>
            {dirty.length > 0 && (
              <>
                <Button variant="ghost" onClick={() => setDrafts({})} disabled={saving}>
                  Discard
                </Button>
                <Button variant="primary" onClick={() => void save()} disabled={saving}>
                  <SteadyLabel labels={["Save changes", "Saving…"]} current={saving ? "Saving…" : "Save changes"} />
                </Button>
              </>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

/** Settings > AI apps points at Settings > Treg, which holds the token, rather than repeating its form. */
function TregLink({ missing }: { missing: boolean }) {
  return (
    <p className="text-sm text-muted">
      {missing ? <span className="text-warn">No AI app on the Treg route can be asked until the Treg token is saved. </span> : "Treg runs each question and bills you per answer. "}
      <Link to="/settings/treg" className="inline-flex min-h-11 items-center font-medium text-fg underline underline-offset-2 md:min-h-0">
        {missing ? "Add the Treg token" : "Manage the Treg token"}
      </Link>
    </p>
  );
}

function TregToken({ needed, onNoTreg, canEdit }: { needed: boolean; onNoTreg: () => void; canEdit: boolean }) {
  const admin = useIsAdmin();
  const creds = useCredentials();
  const [replacing, setReplacing] = useState(false);
  const treg = creds.data?.find((c) => c.kind === "treg");
  const tested = treg?.set ? treg.last_test_status : "";
  return (
    <Card className="p-4">
      <div className="mb-2 flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold">Connect Treg (pays for the AI answers)</h3>
        {treg && (treg.set ? <Badge tone="success">Saved</Badge> : needed ? <Badge tone="warn">Required</Badge> : <Badge>Not needed</Badge>)}
        {canEdit && (
          <button type="button" onClick={onNoTreg} className="ml-auto inline-flex h-11 items-center text-xs text-muted underline underline-offset-2 hover:text-fg md:h-auto">
            Use your own keys instead
          </button>
        )}
      </div>
      <p className="mb-3 text-sm text-muted">
        Byname asks ChatGPT, Gemini, Google and the others through Treg, a service that runs each question and bills you for each answer. Each AI app below shows what it adds to a check and a month. One Treg
        token covers every AI app below. Treg bills you, not Byname.{" "}
        <a href="https://treg.to" target="_blank" rel="noreferrer" className="inline-flex min-h-11 items-center gap-1 font-medium text-fg underline underline-offset-2 md:min-h-0">
          Get a token at treg.to
          <Icon name="external" className="size-3" />
        </a>
      </p>
      {!needed && <p className="mb-3 text-xs text-muted">Not needed now: every ticked AI app uses your own key or a gateway.</p>}
      {admin ? (
        creds.isPending ? (
          <Pending />
        ) : creds.isError ? (
          <ErrorNote error={creds.error} />
        ) : treg?.set && !replacing ? (
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2 text-sm">
              <span className="text-muted">
                Saved {treg.updated_at && <RelativeTime iso={treg.updated_at} />}
                {treg.org && <> for the Treg organization {treg.org}</>}. Byname keeps it encrypted, sends it only to Treg and never shows it again.
              </span>
              <Button size="sm" onClick={() => setReplacing(true)}>
                Replace
              </Button>
            </div>
            {tested === "ok" ? (
              <FieldNote tone="info">
                <span className="text-success">Treg accepted the token.</span>
              </FieldNote>
            ) : tested && !tested.startsWith("untested") ? (
              <div>
                <FieldNote tone="error">Treg didn&apos;t accept this token. Copy it again from treg.to and replace it.</FieldNote>
                <p className="mt-0.5 pl-4 text-xs text-muted [overflow-wrap:anywhere]">Treg said: {tested}</p>
              </div>
            ) : null}
          </div>
        ) : (
          <CredentialForm kind="treg" title="Treg" set={!!treg?.set} org={treg?.org} compact onDone={() => setReplacing(false)} onCancel={treg?.set ? () => setReplacing(false) : undefined} />
        )
      ) : (
        <p className="text-xs text-muted">An admin pastes the Treg token, here or under Settings &gt; Treg.</p>
      )}
    </Card>
  );
}

function SurfaceRow({
  s,
  draft,
  dirty,
  onboarding,
  cost,
  canEdit,
  onChange,
  advancedOpen,
  onAdvanced,
  problem,
  saveError,
  tests,
  testErrors,
  testing,
  onTest,
}: {
  s: Surface;
  draft: Draft;
  dirty: boolean;
  onboarding: boolean;
  cost: string | null;
  canEdit: boolean;
  onChange: (patch: Partial<Draft>) => void;
  advancedOpen: boolean;
  onAdvanced: (open: boolean) => void;
  problem: Problem | null;
  saveError: unknown;
  tests: Record<number, PairTest>;
  testErrors: Record<number, unknown>;
  testing: Set<number>;
  onTest: (p: Pair) => void;
}) {
  const opt = optionFor(s, draft.route);
  const pairs = !dirty ? testable(s) : [];
  const id = `surface-${s.key}`;
  return (
    <li className={cx("px-4 py-3 transition-colors first:rounded-t-surface last:rounded-b-surface",
      draft.enabled ? "bg-accent-soft/50" : canEdit && "hover:bg-header")}>
      <label className="-mx-4 -my-3 flex items-start gap-3 px-4 py-3">
        <input id={id} type="checkbox" className="mt-0.5" aria-labelledby={`${id}-title`} aria-describedby={`${id}-detail`}
          checked={draft.enabled} disabled={!canEdit} onChange={(e) => onChange({ enabled: e.target.checked })} />
        <span className="min-w-0 flex-1">
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span id={`${id}-title`} className="font-medium">
              {s.title}
            </span>
            <FidelityBadge fidelity={opt.fidelity} />
            {draft.route !== "treg" && <Badge tone="outline">{opt.provider || routeInfo[draft.route].title}</Badge>}
            {dirty && !onboarding && <Badge tone="info">Unsaved</Badge>}
            {cost != null && (
              <span className="basis-full text-xs text-muted tabular-nums sm:ml-auto sm:basis-auto sm:whitespace-nowrap">
                {cost}{opt.takes_model && " per model"}
              </span>
            )}
          </span>
          <span id={`${id}-detail`} className="mt-0.5 block text-xs text-muted">{fidelityInfo[opt.fidelity].detail}</span>
        </span>
      </label>

      {draft.enabled && (
        <div className="mt-3 space-y-3 sm:pl-7">
          {opt.takes_model ? (
            <ModelChips s={s} draft={draft} opt={opt} canEdit={canEdit} onChange={(models) => onChange({ models })} />
          ) : (
            <p className="text-xs text-muted">The app picks its own model, the way it does for a person.</p>
          )}
          {opt.search !== "forceable" && <p className="text-xs text-muted">{searchInfo[opt.search]}</p>}

          {pairs.length > 0 && (
            <ul className="divide-y divide-line rounded-surface border border-line">
              {pairs.map((p) => (
                <PairRow key={p.id} p={p} result={tests[p.id]} error={testErrors[p.id]} testing={testing.has(p.id)} canTest={canEdit && !onboarding} onTest={() => onTest(p)} />
              ))}
            </ul>
          )}
          {dirty && s.enabled && !onboarding && <p className="text-xs text-muted">Save to test the new setup.</p>}

          <Disclosure summary="Advanced: your own key or a gateway" open={advancedOpen} onToggle={onAdvanced}>
            <RoutePicker s={s} draft={draft} canEdit={canEdit} onChange={onChange} />
          </Disclosure>
        </div>
      )}
      {dirty && (
        <div className="sm:pl-7">
          <NoteSlot>{problem ? <FieldNote tone="error">{problemText[problem].row}</FieldNote> : saveError != null && <FieldNote tone="error">{errorMessage(saveError)}</FieldNote>}</NoteSlot>
        </div>
      )}
      {!dirty && saveError != null && (
        <div className="mt-2 sm:pl-7">
          <ErrorNote error={saveError} />
        </div>
      )}
    </li>
  );
}

function ModelChips({ s, draft, opt, canEdit, onChange }: { s: Surface; draft: Draft; opt: RouteOption; canEdit: boolean; onChange: (models: Draft["models"]) => void }) {
  const creds = useCredentials();
  const admin = useIsAdmin();
  const cred = creds.data?.find((c) => c.kind === opt.credential);
  // Admins can see whether the route's key is set, so they wait for the
  // credentials before asking for models: without the key it is a 400.
  const keyMissing = admin ? !cred?.set : false;
  // Only Treg's and DataForSEO's lists say which models search; provider and gateway lists do not, so the test call decides there.
  const listsSearch = draft.route === "treg" || draft.route === "scraper";
  const ready = draft.route !== "gateway" || /^https?:\/\/\S+$/.test(draft.base_url.trim());
  const models = useQuery({
    queryKey: keys.models(s.key, draft.route, draft.route === "gateway" ? draft.base_url.trim() : ""),
    queryFn: async () => (await api.surfaces.models(s.key, draft.route, draft.route === "gateway" ? draft.base_url.trim() : undefined)) ?? [],
    enabled: ready && !keyMissing,
    staleTime: 5 * 60_000,
    retry: false,
  });
  const picked = new Set(draft.models.map((m) => m.model));
  const toggle = (name: string) =>
    onChange(picked.has(name) ? draft.models.filter((m) => m.model !== name) : [...draft.models, { model: name, force: opt.search === "forceable" }]);
  const setForce = (name: string, force: boolean) => onChange(draft.models.map((m) => (m.model === name ? { ...m, force } : m)));
  const listed = new Set((models.data ?? []).map((m) => m.name));
  const offList = draft.models.map((m) => m.model).filter((m) => !listed.has(m));
  return (
    <fieldset>
      <legend className={labelClass}>
        Models <span className="font-normal text-faint">· pick the ones your buyers use. Each model is charted on its own line.</span>
      </legend>
      {!ready ? (
        <p className="text-xs text-muted">Give the gateway&apos;s base URL under Advanced to list its models.</p>
      ) : keyMissing && cred ? (
        <p className="text-xs text-muted">
          Models load once the {cred.title} {cred.kind === "treg" ? "token" : "key"} is saved{cred.kind === "treg" ? " above" : " under Advanced"}.
        </p>
      ) : models.isPending ? (
        <Spinner className="size-3.5" />
      ) : models.isError ? (
        <div className="space-y-1">
          <ErrorNote error={models.error} />
          {opt.route === "treg" && <p className="text-xs text-muted">Models load once the Treg token is saved.</p>}
        </div>
      ) : (
        <div className="flex flex-wrap gap-1.5">
          {[...offList.map((name) => ({ name, web_search: true, off: true })), ...(models.data ?? []).map((m) => ({ ...m, off: false }))].map((m) => {
            const on = picked.has(m.name);
            return (
              <button
                key={m.name}
                type="button"
                aria-pressed={on}
                disabled={!canEdit}
                onClick={() => toggle(m.name)}
                title={m.off ? "Not on the route's current list" : !listsSearch ? "The test call shows whether it searches" : m.web_search ? "Searches the web" : "Can't search the web"}
                className={cx(
                  "inline-flex h-11 items-center gap-1 rounded-full border px-3 font-mono md:h-7 md:px-2.5 text-xs transition-colors disabled:cursor-default",
                  on ? "border-fg bg-fg text-bg" : "border-line-strong text-muted hover:border-line-hover hover:text-fg",
                  m.off && "border-dashed",
                )}
              >
                {on && <Icon name="check" className="size-3" />}
                {m.name}
                {listsSearch && !m.web_search && <span className="font-sans opacity-70">· no web search</span>}
              </button>
            );
          })}
          {models.data?.length === 0 && offList.length === 0 && <p className="text-xs text-muted">This route lists no models.</p>}
        </div>
      )}
      {opt.search === "forceable" && draft.models.length > 0 && (
        <ul className="mt-2 space-y-1" aria-label="Web search per model">
          {draft.models.map((m) => (
            <li key={m.model}>
              <label className="flex min-h-11 flex-wrap items-center gap-x-2 text-xs md:min-h-0">
                <input type="checkbox" checked={m.force} disabled={!canEdit} onChange={(e) => setForce(m.model, e.target.checked)} />
                <span>
                  Search the web on every answer from <span className="font-mono">{m.model}</span>
                </span>
                {!m.force && <span className="text-warn">Without it some answers won&apos;t search, so it counts as a Stand-in.</span>}
              </label>
            </li>
          ))}
        </ul>
      )}
    </fieldset>
  );
}

const statusBadge: Record<PairTest["status"], { label: string; tone: Tone }> = {
  ok: { label: "Passed", tone: "success" },
  no_answer: { label: "No answer", tone: "danger" },
  failed: { label: "Failed", tone: "danger" },
};

function PairRow({ p, result, error, testing, canTest, onTest }: { p: Pair; result?: PairTest; error: unknown; testing: boolean; canTest: boolean; onTest: () => void }) {
  const tested = p.test_status !== "";
  const failed = result ? result.status !== "ok" : tested && p.test_status !== "ok";
  return (
    <li className="space-y-1.5 px-3 py-2">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <span className={cx("min-w-0 text-sm [overflow-wrap:anywhere]", p.model ? "font-mono text-xs" : "text-muted")}>{p.model || "The app picks the model"}</span>
        <FidelityBadge fidelity={p.fidelity} expected={!tested} />
        {p.paused_reason && (
          <Badge tone="warn" title={p.paused_reason}>
            Paused
          </Badge>
        )}
        <span className="ml-auto flex items-center gap-2">
          {testing ? (
            <Badge>Testing…</Badge>
          ) : result ? (
            <Badge tone={statusBadge[result.status].tone}>{statusBadge[result.status].label}</Badge>
          ) : tested ? (
            <Badge tone={p.test_status === "ok" ? "success" : "danger"}>{p.test_status === "ok" ? "Passed" : "Failed"}</Badge>
          ) : (
            <Badge>Not tested</Badge>
          )}
          {canTest && (
            <Button size="sm" variant="ghost" onClick={onTest} disabled={testing}>
              {testing ? <Spinner className="size-3 border" /> : null}
              <SteadyLabel labels={["Test", "Test again", "Testing…"]} current={testing ? "Testing…" : tested ? "Test again" : "Test"} />
            </Button>
          )}
        </span>
      </div>
      {error != null ? (
        <p className="text-xs text-danger [overflow-wrap:anywhere]">{errorMessage(error)}</p>
      ) : result ? (
        <TestDetails r={result} />
      ) : (
        tested && (
          <p className="text-xs text-muted [overflow-wrap:anywhere]">
            {p.test_status === "ok" ? (
              <>
                {p.test_searched === true ? "Searched the web. " : p.test_searched === false ? "Didn't search the web. " : ""}
                {fidelityInfo[p.fidelity].label} confirmed
              </>
            ) : (
              <span className="text-danger">{p.test_status}</span>
            )}
            {p.last_tested_at && (
              <>
                {" "}
                · tested <RelativeTime iso={p.last_tested_at} />
              </>
            )}
          </p>
        )
      )}
      {!tested && !result && error == null && <p className="text-xs text-faint">The label is what this should give. A test confirms it, or lowers it to Stand-in.</p>}
      {p.paused_reason && <p className="text-xs text-warn">{p.paused_reason}</p>}
      {failed && p.force_web_search && (
        <p className="text-xs text-muted">
          If the model refused web search, untick “Search the web on every answer” for it above and test again. It then counts as a Stand-in.
        </p>
      )}
    </li>
  );
}

function TestDetails({ r }: { r: PairTest }) {
  const facts = [
    r.cost_reported && r.cost_usd != null ? `Cost ${money(r.cost_usd)}` : "Cost not reported (billed by tokens)",
    r.searched ? "searched the web" : "didn't search the web",
    r.cited ? `linked to ${r.citations} ${r.citations === 1 ? "page" : "pages"}` : "linked to nothing",
    r.reported_model ? `answered with ${r.reported_model}` : "no model reported",
  ];
  return (
    <div className="space-y-0.5 text-xs text-muted">
      {r.status !== "ok" && r.error && <p className="text-danger [overflow-wrap:anywhere]">{r.error}</p>}
      <p className="[overflow-wrap:anywhere]">{facts.join(" · ")}</p>
      {r.status === "ok" && (
        <p>
          Confirmed <span className="font-medium text-fg">{fidelityInfo[r.pair.fidelity].label}</span>.
        </p>
      )}
    </div>
  );
}

function RoutePicker({ s, draft, canEdit, onChange }: { s: Surface; draft: Draft; canEdit: boolean; onChange: (patch: Partial<Draft>) => void }) {
  const admin = useIsAdmin();
  const creds = useCredentials();
  const opt = optionFor(s, draft.route);
  const cred = creds.data?.find((c) => c.kind === opt.credential);
  const current = optionFor(s, s.route);
  const changed = draft.route !== s.route;
  return (
    <>
      <fieldset>
        <legend className={labelClass}>How Byname asks {s.title}</legend>
        <div className="space-y-1.5">
          {s.routes.map((r) => (
            <label key={r.route} className="flex cursor-pointer items-start gap-2 text-sm has-disabled:cursor-default">
              <input
                type="radio"
                className="mt-0.5"
                name={`route-${s.key}`}
                checked={draft.route === r.route}
                disabled={!canEdit}
                onChange={() => onChange({ route: r.route, models: r.takes_model ? draft.models.map((m) => ({ ...m, force: r.search === "forceable" })) : [] })}
              />
              <span className="min-w-0">
                <span className="font-medium">{routeInfo[r.route].title}</span>
                {r.route !== "treg" && r.provider && <span className="text-muted"> · {r.provider}</span>}
                <span className="ml-1.5 inline-block align-middle">
                  <FidelityBadge fidelity={r.fidelity} />
                </span>
                <span className="block text-xs text-muted">{routeInfo[r.route].detail}</span>
              </span>
            </label>
          ))}
        </div>
      </fieldset>

      {draft.route === "gateway" && (
        <label className="block">
          <span className={labelClass}>Gateway base URL</span>
          <input
            className={inputClass}
            value={draft.base_url}
            disabled={!canEdit}
            onChange={(e) => onChange({ base_url: e.target.value })}
            placeholder="https://openrouter.ai/api/v1"
            inputMode="url"
            autoCapitalize="none"
            spellCheck={false}
          />
        </label>
      )}

      <div className="rounded-control bg-subtle px-3 py-2 text-xs">
        {changed ? (
          <p className="flex flex-wrap items-center gap-1.5">
            Once saved: <FidelityBadge fidelity={current.fidelity} /> <Icon name="right" className="size-3" /> <FidelityBadge fidelity={opt.fidelity} />
            <span className="basis-full text-muted">Saving clears this app&apos;s tests, and its answers start a new line on the charts.</span>
          </p>
        ) : (
          <p className="flex flex-wrap items-center gap-1.5">
            On this route: <FidelityBadge fidelity={opt.fidelity} />
          </p>
        )}
      </div>

      {draft.route === "treg" ? (
        <p className="text-xs text-muted">Uses the Treg token above.</p>
      ) : admin ? (
        cred?.set ? (
          <p className="text-xs text-muted">
            The {cred.title} key is saved. Replace or test it under Settings &gt; Provider keys.
          </p>
        ) : (
          <CredentialForm kind={opt.credential} title={cred?.title ?? opt.provider} hint={cred?.hint} set={false} compact />
        )
      ) : (
        <p className="text-xs text-muted">This route calls with the {opt.provider || routeInfo[draft.route].title} key. An admin must set it under Settings &gt; Provider keys.</p>
      )}
    </>
  );
}
