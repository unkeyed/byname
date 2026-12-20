import { Suspense, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, type Costs, type Fidelity, type Pair, type PairTest, type Route, type Surface, type SurfaceGroup, type SurfaceKey } from "../api";
import { useToast } from "../components/Toaster";
import { fidelityInfo } from "../lines";
import { money } from "../money";
import { keys, useCan, useCosts, useIsAdmin, useSurfaces } from "../queries";
import { Badge, Button, Card, cx, ErrorNote, errorMessage, Icon, inputClass, labelClass, lazyPage, Pending, RelativeTime, Spinner, SteadyLabel, useLoading, type Tone } from "../ui";
import { CredentialForm, useCredentials } from "./Credentials";
import { FieldNote, type Footer } from "./forms";
import { AppMark, CheckEstimate, count, RecommendedApps } from "./AppSummary";
import { changeRoute, choiceFidelity, fromServer, modelLabel, optionFor, pricePerAnswer, same, selectionEstimate, testable, toInput, validGateway, type Draft } from "./appSelection";

// The recommended apps do not need a model picker or any catalog requests.
const ModelPicker = lazyPage(() => import("./ModelPicker").then((m) => m.ModelPicker));

const groupInfo: Record<SurfaceGroup | "recommended", { title: string; detail: string }> = {
  recommended: { title: "Recommended apps", detail: "Start with AI chat and Google Search. On Treg, these apps pick their own models." },
  apps: { title: "More chat and search apps", detail: "Add a service if your customers use it to research products." },
  developer_tools: { title: "Developer tools", detail: "Add a tool your buyers use to write code. Byname asks the model without the coding tool’s own instructions." },
  approximations: { title: "Model stand-ins", detail: "Byname can only ask the underlying models here. The apps may answer differently, so these results are shown separately." },
};

const appDetail: Record<string, string> = {
  chatgpt_app: "Recommendations in ChatGPT conversations.",
  gemini_app: "Answers in Google’s Gemini chat app.",
  google_ai_mode: "Answers when people ask questions in Google’s AI Mode.",
  google_ai_overview: "Summaries above Google results. Some searches have no summary.",
  bing_ai_mode: "AI answers in Bing search.",
  brave: "AI answers in Brave Search.",
  copilot: "Product research in Microsoft Copilot.",
  claude_code: "For developers using Claude in their terminal.",
  gemini_cli: "For developers using Gemini in their terminal.",
  codex_cli: "For developers using Codex in their terminal.",
  claude_app: "A Claude model stands in for the chat app.",
  perplexity_app: "A Sonar model stands in for Perplexity search.",
};

export const routeInfo: Record<Route, { title: string; detail: string }> = {
  treg: { title: "Treg", detail: "One token covers all apps." },
  scraper: { title: "Your own scraping key", detail: "Use the same service as Treg with your own key." },
  provider: { title: "Your own provider key", detail: "Ask a model directly through its provider’s API." },
  gateway: { title: "OpenAI-compatible gateway", detail: "Use a service such as OpenRouter or Vercel AI Gateway. Test the connection before relying on it." },
};

export const fidelityTone = (f: Fidelity): Tone => (f === "approximation" ? "warn" : f === "app" ? "success" : "info");

export function FidelityBadge({ fidelity, expected }: { fidelity: Fidelity; expected?: boolean }) {
  const label = expected && fidelity === "model_match" ? "Expected model match" :
    expected && fidelity === "approximation" ? "Expected stand-in" : fidelityInfo[fidelity].label;
  return <Badge tone={fidelityTone(fidelity)} title={fidelityInfo[fidelity].detail}>{label}</Badge>;
}

type Problem = "no_base_url" | "no_model" | "market";
const problemText: Record<Problem, { row: string; named: (title: string) => string }> = {
  market: { row: "Change the connection or deselect this app.", named: (t) => t + " is unavailable in this market. Change its connection or deselect it." },
  no_base_url: { row: "Enter a valid gateway URL in Connection.", named: (t) => "Enter a valid gateway URL in Connection for " + t + "." },
  no_model: { row: "Pick at least one model.", named: (t) => `Pick at least one model for ${t}.` },
};

function draftProblem(s: Surface, d: Draft): Problem | null {
  if (!d.enabled) return null;
  if (optionFor(s, d.route).unavailable_reason) return "market";
  if (d.route === "gateway" && !validGateway(d.base_url)) return "no_base_url";
  if (optionFor(s, d.route).takes_model && d.models.length === 0) return "no_model";
  return null;
}

type Run = { phase: "idle" } | { phase: "saving" } | { phase: "testing"; done: number; total: number } | { phase: "blocked"; message: string };

/** Onboarding saves and tests in one step. Settings lets people save and test independently. */
export function WherePeopleAsk({ prefillDefaults, onContinue, footer }: { prefillDefaults?: boolean; onContinue?: () => void; footer?: Footer }) {
  const surfaces = useSurfaces();
  const costs = useCosts();
  if (surfaces.isPending) return <Pending />;
  if (surfaces.isError && !surfaces.data) return (
    <div className="space-y-3">
      <ErrorNote error={surfaces.error} />
      <Button onClick={() => void surfaces.refetch()} disabled={surfaces.isFetching}>Retry loading apps</Button>
    </div>
  );
  return <Body surfaces={surfaces.data ?? []} costs={costs.data} prefillDefaults={prefillDefaults} onContinue={onContinue} footer={footer} />;
}

function appCost(costs: Costs | undefined, s: Surface, draft: Draft): string | null {
  if (!costs) return null;
  const price = pricePerAnswer(costs, s, draft);
  if (price == null) return "Price unavailable";
  const { questions, samples } = costs.checks.check;
  if (!questions) return money(price * 1000, "about") + " per 1,000 answers";
  return money(price * questions * samples, "about") + " per check" + (optionFor(s, draft.route).takes_model ? " per model" : "");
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
  const toast = useToast();
  const canEdit = useCan("config:write");
  const admin = useIsAdmin();
  const creds = useCredentials();
  useLoading(admin && creds.isPending);
  const onboarding = !!onContinue;
  const [drafts, setDrafts] = useState<Record<SurfaceKey, Draft>>(() =>
    prefillDefaults && !surfaces.some((s) => s.enabled) ? Object.fromEntries(surfaces.filter((s) => s.default_on).map((s) => [s.key, { ...fromServer(s), enabled: true }])) : {},
  );
  const [customize, setCustomize] = useState(!onboarding);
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
  const putSurface = (next: Surface) => {
    qc.setQueryData<Surface[]>(keys.surfaces, (list) => list?.map((x) => (x.key === next.key ? next : x)));
    setTestErrors((old) => {
      const cleared = { ...old };
      for (const pair of next.pairs) delete cleared[pair.id];
      return cleared;
    });
  };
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
    const invalid = dirty.find((s) => draftProblem(s, drafts[s.key]));
    if (invalid) return showIssue(invalid.key);
    const errors = await saveAll();
    const firstError = Object.keys(errors)[0];
    if (firstError) showIssue(firstError);
    else toast("AI app settings saved.");
    void qc.invalidateQueries({ queryKey: keys.surfaces });
  };

  const runTest = async (pair: Pair): Promise<boolean> => {
    setTesting((t) => new Set(t).add(pair.id));
    setTestErrors(({ [pair.id]: _, ...rest }) => rest);
    try {
      const result = await api.pairs.test(pair.id);
      setTests((t) => ({ ...t, [pair.id]: result }));
      putPair(result.pair);
      return result.pair.test_status === "ok";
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

  const selected = surfaces.filter((s) => draftOf(s).enabled);
  const incomplete = selected.find((s) => draftProblem(s, draftOf(s)));
  const matchesDefaults = selected.length > 0 && surfaces.every((s) => draftOf(s).enabled === s.default_on);
  const estimate = selectionEstimate(surfaces, draftOf, costs);
  const treg = creds.data?.find((c) => c.kind === "treg");
  const tregMissing = estimate.needsTreg && (admin ? !treg?.set : costs?.other_brands.has_token === false);
  const tregFailed = estimate.needsTreg && !!treg?.set && !!treg.last_test_status && treg.last_test_status !== "ok";
  const failing = allPairs.filter((p) => p.test_status !== "ok" || testErrors[p.id] != null);
  const simple = matchesDefaults && selected.every((s) => draftOf(s).route === "treg" && !optionFor(s, "treg").takes_model && !s.pairs.some((p) => p.enabled && p.test_status && p.test_status !== "ok"));
  const compact = !customize && simple;
  const unavailable = surfaces.flatMap((s) => optionFor(s, "treg").unavailable_reason ?? []);
  const groupOf = (s: Surface) => s.default_on ? "recommended" : s.group;
  const groups = (Object.keys(groupInfo) as (keyof typeof groupInfo)[]).map((g) => ({ g, list: surfaces.filter((s) => groupOf(s) === g) })).filter((x) => x.list.length);
  const useRecommended = () => {
    for (const s of surfaces) {
      if (draftOf(s).enabled !== s.default_on) setDraft(s, { enabled: s.default_on });
    }
    if (onboarding) {
      setCustomize(false);
      requestAnimationFrame(() => document.getElementById("customize-apps")?.focus());
    }
    setTried(false);
  };
  const openApps = (connections = false) => {
    setCustomize(true);
    if (connections) setAdvanced(Object.fromEntries(surfaces.map((s) => [s.key, true])));
    requestAnimationFrame(() => {
      const heading = document.getElementById("group-recommended");
      heading?.focus({ preventScroll: true });
      heading?.scrollIntoView({ block: "start" });
    });
  };
  const showIssue = (key: string) => {
    setCustomize(true);
    requestAnimationFrame(() => {
      const field = document.getElementById("surface-" + key);
      field?.focus({ preventScroll: true });
      field?.scrollIntoView({ block: "center" });
    });
  };
  const testAndContinue = async () => {
    setTried(true);
    if (!selected.length) return setRun({ phase: "blocked", message: "Choose at least one AI app or use the recommended apps." });
    if (incomplete) {
      showIssue(incomplete.key);
      return setRun({ phase: "blocked", message: problemText[draftProblem(incomplete, draftOf(incomplete))!].named(incomplete.title) });
    }
    if (!estimate.pairs) return setRun({ phase: "blocked", message: "All selected models are paused. Choose an available model or another app." });
    setRun({ phase: "saving" });
    const errors = await saveAll();
    const failed = Object.keys(errors);
    if (failed.length) {
      showIssue(failed[0]);
      return setRun({ phase: "blocked", message: "Couldn’t save all changes. Check the highlighted apps and try again." });
    }
    let fresh: Surface[];
    try {
      fresh = await qc.fetchQuery({ queryKey: keys.surfaces, queryFn: api.surfaces.list, staleTime: 0 });
    } catch (error) {
      return setRun({ phase: "blocked", message: "Couldn’t reload the saved apps. Try again. " + errorMessage(error) });
    }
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
    if (bad) {
      showIssue(pending[results.indexOf(false)].surface);
      return setRun({ phase: "blocked", message: count(bad, "test") + " failed. Fix the connection or deselect the app, then try again. Only failed or new tests will run." });
    }
    setRun({ phase: "idle" });
    onContinue?.();
  };

  const busy = run.phase === "saving" || run.phase === "testing" || saving || testing.size > 0;
  const label = run.phase === "saving" ? "Saving…" : run.phase === "testing" ? "Testing…" : !incomplete && !estimate.pending && estimate.pairs ? "Continue" : "Test and continue";
  const status =
    run.phase === "blocked" ? (
      <FieldNote tone="error">{run.message}</FieldNote>
    ) : run.phase === "testing" ? (
      <FieldNote tone="info">
        Tested {run.done} of {run.total}.
      </FieldNote>
    ) : (tregMissing || tregFailed) && !compact ? (
      <FieldNote tone="info">
        {admin ? (
          <button type="button" className="underline underline-offset-2 hover:text-fg" onClick={() => document.getElementById("treg-connection")?.focus()}>
            {tregFailed ? "Check the Treg connection to continue" : "Save your Treg token to continue"}
          </button>
        ) : "Ask an admin to connect Treg."}
      </FieldNote>
    ) : incomplete ? (
      <FieldNote tone="info">Finish setting up {incomplete.title} to include it in the estimate.</FieldNote>
    ) : !estimate.pairs ? null : !estimate.pending ? (
      <FieldNote tone="info">All active choices have passed their tests.</FieldNote>
    ) : (
      <FieldNote tone="info">
        {count(estimate.pending, "test answer")}{estimate.pendingUnknown ? " · Some prices are unavailable" : <> · {money(estimate.testCost, "about")} total</>}.
        <span className={cx(!compact && "max-sm:hidden")}> You’ll review before starting a check.</span>
      </FieldNote>
    );

  const connection = onboarding ? (
    <TregToken needed={estimate.needsTreg} failed={tregFailed} missing={tregMissing} onNoTreg={() => openApps(true)} canEdit={canEdit && !busy} />
  ) : admin && estimate.needsTreg ? <TregLink missing={tregMissing} /> : null;

  return (
    <div className="space-y-5">
      {compact && (
        <RecommendedApps apps={selected} unavailable={unavailable} costs={costs} estimate={estimate} onCustomize={() => openApps()} />
      )}
      {connection}
      {!compact && (
        <>
          {!onboarding && (
            <div className={cx("space-y-2 rounded-surface border border-line bg-surface px-4 py-3 shadow-raised",
              dirty.length > 0 && "top-0 z-10 [@media(min-height:34rem)]:sticky")}>
              <CheckEstimate costs={costs} estimate={estimate} compact={dirty.length > 0} />
              {canEdit && (dirty.length > 0 ? (
                <div className="flex flex-wrap items-center justify-end gap-2">
                  <p className="mr-auto text-xs text-muted max-sm:sr-only" aria-live="polite">{count(dirty.length, "unsaved change")}</p>
                  <Button variant="ghost" onClick={() => { setDrafts({}); setTried(false); setSaveErrors({}); }} disabled={busy}>Discard</Button>
                  <Button variant="primary" onClick={() => void save()} disabled={busy}>
                    <SteadyLabel labels={["Save changes", "Saving…"]} current={saving ? "Saving…" : "Save changes"} />
                  </Button>
                </div>
              ) : allPairs.length > 0 && (
                <div className="flex items-center gap-2 border-t border-line pt-2">
                  <p className="mr-auto text-xs text-muted" aria-live="polite">
                    {allPairs.length - failing.length} of {allPairs.length} tests passed.{" "}
                    {incomplete ? "Check the unavailable connection before testing all apps." :
                      estimate.unknown ? "Some test prices are unavailable." : <>Testing all costs {money(estimate.testAllCost, "about")}.</>}
                  </p>
                  <Button size="sm" onClick={() => void testAll()} disabled={busy || !!incomplete}>
                    {testing.size > 0 ? <Spinner className="size-3 border" /> : <Icon name="check" className="size-3.5" />}
                    Test all
                  </Button>
                </div>
              ))}
            </div>
          )}
          {groups.map(({ g, list }) => (
            <section key={g} aria-labelledby={"group-" + g} className={!onboarding && dirty.length ? "[&_:focus]:scroll-mt-44" : undefined}>
              <div className="mb-1 flex flex-wrap items-center justify-between gap-x-2">
                <h3 id={"group-" + g} tabIndex={-1} className="scroll-mt-5 font-semibold">{groupInfo[g].title}</h3>
                {canEdit && g === "recommended" && (!matchesDefaults || (onboarding && simple)) && (
                  <Button size="sm" variant="ghost" onClick={useRecommended} disabled={busy}>
                    <Icon name={matchesDefaults ? "up" : "reset"} className="size-3.5" />
                    {matchesDefaults ? "Show summary" : "Use recommended apps"}
                  </Button>
                )}
              </div>
              <p className="mb-2 text-xs text-muted">{groupInfo[g].detail}</p>
              <Card>
                <ul className="divide-y divide-line">
                  {list.map((s) => (
                    <SurfaceRow
                      key={s.key}
                      s={s}
                      draft={draftOf(s)}
                      dirty={dirty.includes(s)}
                      onboarding={onboarding}
                      cost={appCost(costs, s, draftOf(s))}
                      canEdit={canEdit}
                      busy={busy}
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
        </>
      )}

      {canEdit && onboarding && footer && (
        <div className={cx("space-y-1", !compact && "bottom-0 z-10 border-t border-line-strong bg-bg py-2 [@media(min-height:34rem)]:sticky")}>
          {!compact && <div className="pb-2"><CheckEstimate costs={costs} estimate={estimate} compact /></div>}
          {footer(
            <Button variant="primary" onClick={() => void testAndContinue()} disabled={busy || tregMissing || tregFailed}>
              <SteadyLabel labels={["Test and continue", "Continue", "Saving…", "Testing…"]} current={label} />
            </Button>,
          )}
          <div className="flex min-h-5 justify-end" aria-live="polite">{status}</div>
        </div>
      )}

    </div>
  );
}

/** Settings > AI apps points at Settings > Treg, which holds the token, rather than repeating its form. */
function TregLink({ missing }: { missing: boolean }) {
  return (
    <p className="text-sm text-muted">
      {missing ? <span className="text-warn">Connect Treg to check the apps that use it. </span> : "Treg runs each question and bills you per answer. "}
      <Link to="/settings/treg" className="inline-flex min-h-11 items-center font-medium text-fg underline underline-offset-2 md:min-h-0">
        {missing ? "Add the Treg token" : "Manage the Treg token"}
      </Link>
    </p>
  );
}

function TregToken({ needed, failed, missing, onNoTreg, canEdit }: { needed: boolean; failed: boolean; missing: boolean; onNoTreg: () => void; canEdit: boolean }) {
  const admin = useIsAdmin();
  const creds = useCredentials();
  const [replacing, setReplacing] = useState(false);
  const treg = creds.data?.find((c) => c.kind === "treg");
  const retry = useMutation({
    mutationFn: () => api.credentials.test("treg"),
    onSuccess: () => creds.refetch(),
  });
  if (!needed) return null;
  return (
    <Card className="px-4 py-3 sm:px-5 sm:py-4">
      <div className="flex flex-wrap items-center gap-x-2">
        <h3 id="treg-connection" tabIndex={-1} className="scroll-mt-8 font-semibold">{treg?.set || !admin ? "Treg" : "Connect Treg"}</h3>
        {treg?.set && <Badge tone={failed ? "danger" : "success"}>{failed ? "Test failed" : treg.last_test_status === "ok" ? "Connected" : "Saved"}</Badge>}
        {canEdit && <Button size="sm" variant="ghost" className="ml-auto -mr-2" onClick={onNoTreg}>Use your own keys</Button>}
      </div>
      {admin ? (
        creds.isPending ? <Pending /> : creds.isError ? (
          <div className="space-y-2">
            <ErrorNote error={creds.error} />
            <Button size="sm" onClick={() => void creds.refetch()} disabled={creds.isFetching}>Retry loading connection</Button>
          </div>
        ) : treg?.set && !replacing ? (
          <div className="flex flex-wrap items-center gap-x-3">
            <p className="min-w-0 flex-1 text-sm text-muted [overflow-wrap:anywhere]">Treg bills you per answer{treg.org && <> through {treg.org}</>}.</p>
            {failed && <Button size="sm" onClick={() => retry.mutate()} disabled={!canEdit || retry.isPending}>Retry connection</Button>}
            <Button size="sm" variant="ghost" className="-mr-2" onClick={() => setReplacing(true)} disabled={!canEdit || retry.isPending}>Replace token</Button>
            {failed && <div className="basis-full"><FieldNote tone="error">Couldn’t connect to Treg. Check your token and team slug, then try again. {treg.last_test_status}</FieldNote></div>}
            <ErrorNote error={retry.error} />
          </div>
        ) : (
          <>
            <p className="mb-3 text-sm text-muted">
              One token covers all apps. Treg bills you per answer.{" "}
              <a href="https://treg.to/app" target="_blank" rel="noreferrer" className="inline-flex min-h-11 items-center gap-1 font-medium text-accent underline underline-offset-2 md:min-h-0">
                Get a token <Icon name="external" className="size-3" />
              </a>
            </p>
            <CredentialForm kind="treg" title="Treg" set={!!treg?.set} org={treg?.org} compact onDone={() => setReplacing(false)} onCancel={treg?.set ? () => setReplacing(false) : undefined} />
          </>
        )
      ) : (
        <p className="text-sm text-muted">
          {missing ? "Ask an admin to add a token in Settings > Treg before testing these apps." : "Treg bills per answer. An admin can manage the token in Settings."}
        </p>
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
  busy,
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
  busy: boolean;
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
  const pairs = !dirty && s.enabled ? s.pairs.filter((p) => p.enabled) : [];
  const id = "surface-" + s.key;
  const detail = opt.unavailable_reason || (opt.fidelity === "approximation" && s.group === "apps" ? "A model answers in place of this app." : appDetail[s.key]);
  const labels = new Map(draft.models.map((m) => [m.model, choiceFidelity(opt, m.force, pairs.find((p) => p.model === m.model))]));
  const fidelity = labels.get(draft.models[0]?.model) ?? opt.fidelity;
  const mixed = [...labels.values()].some((label) => label !== fidelity);
  const expected = opt.fidelity === "model_match" && (!pairs.length || pairs.some((p) => p.test_status !== "ok"));
  const testFor = (model: string) => {
    const p = pairs.find((pair) => pair.model === model);
    const badge = mixed && <FidelityBadge fidelity={labels.get(model) ?? opt.fidelity} expected={p?.test_status !== "ok"} />;
    if (!p) return badge;
    // A route or search change can reuse a pair ID but resets the saved test.
    const result = tests[p.id]?.pair.last_tested_at === p.last_tested_at ? tests[p.id] : undefined;
    return (
      <>
        {badge}
        <TestStatus p={p} result={result} error={testErrors[p.id]} testing={testing.has(p.id)}
          canTest={canEdit && !onboarding && !p.paused_reason && !opt.unavailable_reason} busy={busy} onTest={() => onTest(p)} />
      </>
    );
  };
  return (
    <li className={cx("px-4 py-3 first:rounded-t-surface last:rounded-b-surface",
      draft.enabled ? "bg-accent-soft/40" : canEdit && "hover:bg-header")}>
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <label className="flex min-h-11 min-w-0 flex-1 basis-64 items-center gap-3">
          <input id={id} type="checkbox" aria-labelledby={id + "-title"} aria-describedby={id + "-detail" + (problem || saveError != null ? " " + id + "-problem" : "")}
            checked={draft.enabled} disabled={!canEdit || busy}
            onChange={(e) => onChange({ enabled: e.target.checked, suggest: e.target.checked && !s.pairs.length && !draft.models.length })} />
          <AppMark app={s} />
          <span className="min-w-0 flex-1">
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span id={id + "-title"} className="font-medium">{s.title}</span>
              {draft.enabled && !mixed && (!expected || labels.size > 0) && <FidelityBadge fidelity={fidelity} expected={expected} />}
              {draft.route !== "treg" && <Badge tone="outline">{opt.provider || routeInfo[draft.route].title}</Badge>}
              {dirty && !onboarding && <Badge tone="info">Unsaved</Badge>}
            </span>
            <span id={id + "-detail"} className={cx("mt-0.5 block text-xs", opt.unavailable_reason ? "text-warn" : "text-muted")}>{detail}</span>
          </span>
        </label>
        <div className="ml-auto flex flex-wrap items-center justify-end gap-x-2">
          {cost && !opt.unavailable_reason && <span className="text-xs text-muted tabular-nums">{cost}</span>}
          {draft.enabled && canEdit && (
            <Button variant="ghost" size="sm" aria-label={"Connection for " + s.title} aria-expanded={advancedOpen} onClick={() => onAdvanced(!advancedOpen)}>
              Connection <Icon name={advancedOpen ? "up" : "down"} className="size-3.5" />
            </Button>
          )}
        </div>
      </div>

      {draft.enabled && (
        <div className="space-y-3 sm:pl-7">
          {advancedOpen && (
            <div className="mt-3 space-y-4 rounded-control border border-line bg-surface p-3">
              <RoutePicker s={s} draft={draft} canEdit={canEdit && !busy} onChange={onChange} />
            </div>
          )}
          {opt.takes_model && canEdit ? (
            <fieldset className="mt-3 min-w-0" disabled={busy}>
              <Suspense fallback={<Spinner />}>
                <ModelPicker key={opt.route} s={s} draft={draft} opt={opt} onboarding={onboarding}
                  onChange={(models) => onChange({ models, suggest: false })} testFor={testFor} />
              </Suspense>
            </fieldset>
          ) : pairs.map((p) => (
            <div key={p.id} className="mt-1">
              {p.model && <p className="text-sm font-medium [overflow-wrap:anywhere]">{modelLabel(p.model)}</p>}
              {testFor(p.model)}
            </div>
          ))}
        </div>
      )}
      {(problem || saveError != null) && (
        <div id={id + "-problem"} role="alert">
          <FieldNote tone="error">{problem ? problemText[problem].row : errorMessage(saveError)}</FieldNote>
        </div>
      )}
    </li>
  );
}

const statusBadge: Record<PairTest["status"], { label: string; tone: Tone }> = {
  ok: { label: "Passed", tone: "success" },
  no_answer: { label: "Passed · No AI answer", tone: "success" },
  failed: { label: "Failed", tone: "danger" },
};

function TestStatus({ p, result, error, testing, canTest, busy, onTest }: {
  p: Pair;
  result?: PairTest;
  error: unknown;
  testing: boolean;
  canTest: boolean;
  busy: boolean;
  onTest: () => void;
}) {
  const tested = !!p.test_status;
  const failed = tested && p.test_status !== "ok";
  const status = statusBadge[result?.status ?? (failed ? "failed" : "ok")];
  return (
    <div className="mt-1 space-y-1 text-xs text-muted">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        {p.paused_reason ? <Badge tone="warn">Paused</Badge> : testing ? <Badge>Testing…</Badge> : error != null ? <Badge tone="danger">Couldn’t test</Badge> : !tested ? <Badge>Not tested</Badge> : (
          <>
            <Badge tone={status.tone}>{status.label}</Badge>
            {p.last_tested_at && <RelativeTime iso={p.last_tested_at} />}
            {!failed && p.model && p.test_searched != null && !result && (p.test_searched ? "Searched the web" : "Web search unconfirmed")}
          </>
        )}
        {canTest && (
          <Button size="sm" variant="ghost" className="ml-auto" onClick={onTest} disabled={busy}
            aria-describedby={"surface-" + p.surface + "-title"}>
            <SteadyLabel labels={["Test", "Test again", "Testing…"]} current={testing ? "Testing…" : tested ? "Test again" : "Test"} />
          </Button>
        )}
      </div>
      {error != null ? <p className="text-danger [overflow-wrap:anywhere]">{errorMessage(error)}</p> :
        result ? <TestDetails r={result} /> : failed && <p className="text-danger [overflow-wrap:anywhere]">{p.test_status}</p>}
      {p.paused_reason && <p className="text-warn [overflow-wrap:anywhere]">{p.paused_reason}</p>}
      {failed && p.force_web_search && (
        <p>If the model refused web search, clear “Require web search for every answer” above and test again. It then counts as a stand-in.</p>
      )}
    </div>
  );
}

function TestDetails({ r }: { r: PairTest }) {
  const price = r.cost_reported && r.cost_usd != null ? money(r.cost_usd) : null;
  if (r.status === "failed") return (
    <p className="text-danger [overflow-wrap:anywhere]">
      {r.error || r.pair.test_status}{price && <> · Cost {price}</>}
    </p>
  );
  const facts = [
    price ? "Cost " + price : "Cost unavailable",
    r.pair.model && (r.searched ? "searched the web" : "web search unconfirmed"),
    r.cited ? "linked to " + count(r.citations, "page") : "no links",
    r.reported_model && "answered with " + r.reported_model,
  ];
  return (
    <div className="space-y-0.5">
      {r.status === "no_answer" && <p>The connection worked. The app showed no AI answer for this question.</p>}
      <p className="[overflow-wrap:anywhere]">{facts.filter(Boolean).join(" · ")}</p>
    </div>
  );
}

function RoutePicker({ s, draft, canEdit, onChange }: { s: Surface; draft: Draft; canEdit: boolean; onChange: (patch: Partial<Draft>) => void }) {
  const admin = useIsAdmin();
  const creds = useCredentials();
  const opt = optionFor(s, draft.route);
  const cred = creds.data?.find((c) => c.kind === opt.credential);
  const current = optionFor(s, s.route);
  const changed = draft.route !== s.route || draft.base_url.trim() !== s.base_url;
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
                onChange={() => onChange(changeRoute(s, draft, r))}
              />
              <span className="min-w-0">
                <span className="font-medium">{routeInfo[r.route].title}</span>
                {r.provider && r.provider !== routeInfo[r.route].title && <span className="text-muted"> · {r.provider}</span>}
                <span className="ml-1.5 inline-block align-middle">
                  <FidelityBadge fidelity={r.fidelity} />
                </span>
                <span className="block text-xs text-muted">{r.unavailable_reason || routeInfo[r.route].detail}</span>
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
            onChange={(e) => onChange({ base_url: e.target.value, models: e.target.value.trim() === s.base_url ? fromServer(s).models : [], suggest: false })}
            placeholder="https://openrouter.ai/api/v1"
            inputMode="url"
            autoCapitalize="none"
            spellCheck={false}
          />
        </label>
      )}

      {changed && s.pairs.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5 rounded-control bg-subtle px-3 py-2 text-xs">
          {current.fidelity !== opt.fidelity && (
            <><FidelityBadge fidelity={current.fidelity} /> <Icon name="right" className="size-3" /> <FidelityBadge fidelity={opt.fidelity} /></>
          )}
          <p className="basis-full text-muted">Saving clears this app’s tests and starts a new line on the charts.</p>
        </div>
      )}

      {draft.route === "treg" ? (
        <p className="text-xs text-muted">Uses the shared Treg token.</p>
      ) : admin ? (
        cred?.set ? (
          <p className="text-xs text-muted">
            The {cred.title} key is saved. Replace or test it under Settings &gt; Provider keys.
          </p>
        ) : (
          <CredentialForm key={opt.credential} kind={opt.credential} title={cred?.title ?? opt.provider} hint={cred?.hint} set={false} compact />
        )
      ) : (
        <p className="text-xs text-muted">This route calls with the {opt.provider || routeInfo[draft.route].title} key. An admin must set it under Settings &gt; Provider keys.</p>
      )}
    </>
  );
}
