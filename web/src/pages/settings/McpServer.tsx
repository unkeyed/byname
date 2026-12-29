import { useEffect, useRef, useState, type FormEvent } from "react";
import { useIsMutating, useMutation, useMutationState, useQueryClient } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router";
import { api, ApiError, type McpCategory, type McpGrade, type McpReview, type McpServer as Server, type McpTool } from "../../api";
import { Donut, Sparkline } from "../../charts";
import { useToast } from "../../components/Toaster";
import { ReadOnlyNote } from "../../config/forms";
import { money } from "../../money";
import { keys, useCan, useIsAdmin, useMcpServer } from "../../queries";
import { Badge, Button, Card, CardHeader, ConfirmButton, cx, Dialog, DialogBody, EmptyState, ErrorNote, Field, Icon, inputClass, Pending, RelativeTime, ScrollX, Spinner } from "../../ui";
import {
  docScore,
  duration,
  hintLabel,
  letterColor,
  letterTone,
  partialNote,
  reviewDone,
  reviewOpen,
  reviewStopped,
  scoresOverTime,
  shortfalls,
  statusLabel,
  statusTone,
  toolCount,
  transportLabel,
} from "./mcpserver/model";
import { useReauthMutation } from "./Reauth";
import { Banner } from "./SearchEngines";
import { SettingsSubhead } from "./Settings";

const gradingHint = "Byname reads the metadata and tool list without calling any tools. This takes up to 30 seconds.";

const areas = [
  { icon: "plug", title: "Connection", detail: "Can an agent reach the server and sign in?" },
  { icon: "search", title: "Discovery", detail: "Can agents find the server and identify what it does?" },
  { icon: "layers", title: "Tools", detail: "Are the tools and their inputs clearly defined and documented?" },
] as const;

export function McpServer() {
  const server = useMcpServer();
  const canEdit = useCan("config:write");
  return (
    <>
      <SignInReturn />
      {!canEdit && <ReadOnlyNote>You can see the grade. An admin or editor can change the server and grade it again.</ReadOnlyNote>}
      {server.isPending ? <Pending /> : server.isError ? <div className="space-y-3"><ErrorNote error={server.error} /><Button onClick={() => void server.refetch()}>Try again</Button></div> : <Page s={server.data} canEdit={canEdit} />}
    </>
  );
}

// Every caller shares the in-flight state and newest error through the
// mutation key, so a grade started by the URL form shows on the button.
function useGrade() {
  const qc = useQueryClient();
  const { mutate } = useMutation({ mutationKey: keys.mcpServerGrade, mutationFn: api.mcpServer.grade, onSuccess: (s) => qc.setQueryData(keys.mcpServer, s) });
  const pending = useIsMutating({ mutationKey: keys.mcpServerGrade }) > 0;
  const error = useMutationState({ filters: { mutationKey: keys.mcpServerGrade }, select: (m) => m.state.error }).at(-1);
  return { run: () => mutate(), pending, error };
}

function Page({ s, canEdit }: { s: Server; canEdit: boolean }) {
  if (!s.url) {
    return (
      <Card className="grid overflow-hidden xl:grid-cols-[1.5fr_1fr]">
        <div className="min-w-0 px-5 py-6 md:p-8 xl:p-10">
          <h2 className="font-display text-3xl font-medium tracking-tight">Grade your MCP server</h2>
          <p className="mt-2 mb-6 max-w-lg text-sm leading-relaxed text-muted">
            Get a score from 0 to 100 and a list of fixes to help agents connect and use your tools.
          </p>
          {canEdit ? <UrlForm url="" /> : <p className="text-sm">Ask an admin or editor to add the server URL.</p>}
        </div>
        <div className="border-line bg-header px-5 py-6 max-xl:border-t md:p-8 xl:border-l xl:p-10">
          <h3 className="mb-5 text-sm font-semibold">What Byname checks</h3>
          <ul className="grid gap-5 md:max-xl:grid-cols-3">
            {areas.map((area) => (
              <li key={area.title} className="flex gap-3">
                <span className="grid size-9 shrink-0 place-items-center rounded-control bg-accent-soft text-accent"><Icon name={area.icon} className="size-[18px]" /></span>
                <div>
                  <p className="text-sm font-medium">{area.title}</p>
                  <p className="mt-0.5 text-xs text-pretty text-muted">{area.detail}</p>
                </div>
              </li>
            ))}
          </ul>
        </div>
      </Card>
    );
  }
  const g = s.latest;
  return (
    <div className="space-y-5">
      <details className="group/server rounded-surface border border-line bg-surface shadow-raised"
        open={!g || g.partial === "needs_sign_in" || g.url !== s.url}>
        <summary className="flex min-h-13 cursor-pointer list-none items-center gap-2 px-4 py-3 text-sm md:gap-3">
          <Icon name="plug" className="size-4 text-muted" />
          <h2 className="font-medium">{canEdit ? "Server settings" : "Server details"}</h2>
          <span className="hidden min-w-0 truncate text-xs text-muted md:block">{s.url}</span>
          <span className="ml-auto shrink-0"><Badge tone={s.signed_in ? "success" : "outline"}>{s.signed_in ? "Signed in" : "Not signed in"}</Badge></span>
          <Icon name="down" className="size-4 text-muted transition-transform group-open/server:rotate-180" />
        </summary>
        <div className="grid items-start gap-5 border-t border-line p-4 md:p-5 xl:grid-cols-2">
          {canEdit ? (
            <UrlForm key={s.url} url={s.url} />
          ) : (
            <p className="text-sm">
              <span className="text-muted">Server </span>
              <span className="font-mono text-xs [overflow-wrap:anywhere]">{s.url}</span>
            </p>
          )}
          <SignInRow s={s} />
        </div>
      </details>
      {g ? (
        <>
          <div className="grid gap-4 xl:grid-cols-[1.15fr_1fr]">
            <ScoreCard g={g} current={s.url} />
            <NeedsAttention categories={g.categories} />
          </div>
          <CategoryTiles categories={g.categories} review={s.review} />
          {g.categories.map((c) => (
            <CategoryCard key={c.id} c={c} />
          ))}
          {g.tools.length > 0 && (
            <>
              <Tools tools={g.tools} />
              <ReviewCard r={s.review} />
            </>
          )}
          <History s={s} />
        </>
      ) : (
        <NotGraded />
      )}
    </div>
  );
}

function GradeButton({ label = "Grade again" }: { label?: string }) {
  const grade = useGrade();
  if (!useCan("runs:write")) return null;
  return (
    <Button variant="primary" onClick={grade.run} disabled={grade.pending}>
      <Icon name="refresh" className={cx("size-3.5", grade.pending && "animate-spin")} />
      {grade.pending ? "Grading…" : label}
    </Button>
  );
}

function NotGraded() {
  const grade = useGrade();
  return (
    <div className="space-y-3">
      <EmptyState icon="chart" title="Not graded yet" action={<GradeButton label="Grade now" />}>
        {gradingHint}
      </EmptyState>
      <ErrorNote error={grade.error} />
    </div>
  );
}

function UrlForm({ url }: { url: string }) {
  const qc = useQueryClient();
  const grade = useGrade();
  const canRun = useCan("runs:write");
  const [value, setValue] = useState(url);
  const save = useMutation({
    mutationFn: (v: string) => api.mcpServer.set(v),
    onSuccess: (s) => {
      qc.setQueryData(keys.mcpServer, s);
      if (canRun && s.url) grade.run();
    },
  });
  const trimmed = value.trim();
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (trimmed) save.mutate(trimmed);
  };
  const busy = save.isPending || grade.pending;
  return (
    <form onSubmit={submit} className="space-y-3">
      <Field label="Server URL" hint={url ? "Use the Streamable HTTP endpoint. Changing the host signs you out of the server." : "Use the Streamable HTTP endpoint that agents connect to."}>
        <input className={cx(inputClass, "font-mono text-[16px] max-sm:placeholder:text-sm md:text-xs")} value={value} onChange={(e) => setValue(e.target.value)} placeholder="https://example.com/mcp" type="url" autoCapitalize="none" spellCheck={false} />
      </Field>
      <div className="flex flex-wrap items-center gap-2">
        <Button type="submit" variant="primary" disabled={!trimmed || busy}>
          {save.isPending ? "Saving…" : grade.pending ? "Grading…" : canRun ? "Save and grade" : "Save"}
          {!busy && canRun && <Icon name="arrow" />}
        </Button>
        {url && (
          <ConfirmButton label="Remove server" confirmLabel="Remove the server and sign out?" onConfirm={() => save.mutate("")} disabled={busy} className="ml-auto">
            <Icon name="trash" className="size-3.5" />
            Remove
          </ConfirmButton>
        )}
      </div>
      {!url && canRun && <p className="max-w-md pt-1 text-xs text-muted">{gradingHint}</p>}
      <ErrorNote error={save.error} />
    </form>
  );
}

function SignInRow({ s }: { s: Server }) {
  const qc = useQueryClient();
  const admin = useIsAdmin();
  // The URL is captured at the click, so a retry after reauth still names
  // the server the admin saw. A 409 means an editor changed it; refetch to show it.
  const start = useReauthMutation({
    mutationFn: (url: string) =>
      api.mcpServer.signIn(url).catch((err: unknown) => {
        if (err instanceof ApiError && err.status === 409) void qc.invalidateQueries({ queryKey: keys.mcpServer });
        throw err;
      }),
    onSuccess: ({ url }) => window.location.assign(url),
  });
  const signOut = useMutation({ mutationFn: api.mcpServer.signOut, onSuccess: (st) => qc.setQueryData(keys.mcpServer, st) });
  if (!admin) {
    return (
      <p className="flex flex-wrap items-center gap-2 text-sm text-muted">
        <span>Only an admin can sign in to a server that asks for sign-in.</span>
      </p>
    );
  }
  return (
    <div className="rounded-surface border border-line p-3">
      <h3 className="mb-2 text-sm font-semibold">Sign-in</h3>
      <p className="mb-3 text-xs text-muted">
        Sign in through the server to grade the tools you can access. Byname encrypts your sign-in details and sends the token only to the server URL.
      </p>
      <div className="flex flex-wrap gap-2">
        <Button onClick={() => start.mutate(s.url)} disabled={start.isPending || signOut.isPending}>
          <Icon name="login" className="size-3.5" />
          {start.isPending ? "Opening sign-in…" : s.signed_in ? "Sign in again" : "Sign in"}
        </Button>
        {s.signed_in && (
          <ConfirmButton label="Sign out" confirmLabel="Sign out?" onConfirm={() => signOut.mutate()} disabled={start.isPending || signOut.isPending}>
            <Icon name="x" className="size-3.5" />
            Sign out
          </ConfirmButton>
        )}
      </div>
      <div className="mt-2 empty:hidden">
        <ErrorNote error={start.error ?? signOut.error} />
      </div>
    </div>
  );
}

/** What the server's sign-in said, from ?signed_in=1 or ?error= on the page it returned to. A sign-in grades once. */
function SignInReturn() {
  const [params, setParams] = useSearchParams();
  const grade = useGrade();
  const canRun = useCan("runs:write");
  const signedIn = params.get("signed_in") === "1";
  const failed = params.get("error");
  const graded = useRef(false);
  useEffect(() => {
    if (!signedIn || graded.current) return;
    graded.current = true;
    setParams({}, { replace: true });
    if (canRun) grade.run();
  }, [signedIn, canRun, grade, setParams]);
  if (!failed) return null;
  return (
    <Banner tone="danger" onDismiss={() => setParams({}, { replace: true })}>
      Signing in to the MCP server failed: {failed}
    </Banner>
  );
}

function ScoreCard({ g, current }: { g: McpGrade; current: string }) {
  const grade = useGrade();
  const note = partialNote(g.partial);
  const rows = [
    ["Protocol", g.server.protocol_version || "No session"],
    ["Transport", transportLabel[g.server.transport]],
    ["Session start", duration(g.server.negotiate_ms)],
  ];
  return (
    <Card className="flex flex-col only:col-span-full">
      <div className="flex flex-1 flex-wrap items-center gap-4 p-4 md:gap-6 md:p-5">
        <Donut
          size={116}
          label={`Score ${g.score} of 100, grade ${g.grade}`}
          segments={[
            { key: "score", label: `Score ${g.score}`, value: g.score, color: letterColor(g.grade) },
            { key: "rest", label: `Missing ${100 - g.score}`, value: 100 - g.score, color: "var(--subtle-strong)" },
          ]}
        >
          <div>
            <div className="text-2xl font-semibold">{g.grade}</div>
            <div className="text-xs text-muted tabular-nums">{g.score} / 100</div>
          </div>
        </Donut>
        <div className="min-w-0 flex-[1_1_7rem] space-y-1.5 [overflow-wrap:anywhere]">
          <h2 className="text-xl font-semibold tracking-tight">{g.server.title || g.server.name || "Server grade"}</h2>
          <p className="text-xs text-muted md:text-sm">{g.url}</p>
          <p className="text-xs text-muted">Graded <RelativeTime iso={g.graded_at} /> · {toolCount(g.tools.length)}</p>
        </div>
      </div>
      <dl className="grid grid-cols-3 gap-3 px-4 pb-4 text-xs max-[360px]:grid-cols-2 md:px-5">
        {rows.map(([k, v]) => (
          <div key={k} className="min-w-0 [overflow-wrap:anywhere]">
            <dt className="text-muted">{k}</dt>
            <dd className="mt-1 font-medium tabular-nums">{v}</dd>
          </div>
        ))}
      </dl>
      <div className="space-y-3 border-t border-line px-4 py-3">
        {note && (
          <p role="note" className="flex items-start gap-2 rounded-control bg-warn-soft px-3 py-2 text-sm text-warn">
            <Icon name="alert" className="mt-0.5 size-4 shrink-0" />
            <span>{note}</span>
          </p>
        )}
        {g.url !== current && <p className="text-sm text-muted">This grade is for the URL above. Grade again to grade the one you saved.</p>}
        <div className="flex flex-wrap items-center gap-3">
          <GradeButton />
          <span className="flex-[1_1_14rem] text-xs text-muted">{grade.pending ? "Grading. This takes up to 30 seconds." : gradingHint}</span>
        </div>
        <ErrorNote error={grade.error} />
      </div>
    </Card>
  );
}

function NeedsAttention({ categories }: { categories: McpCategory[] }) {
  const issues = categories.map((category) => ({
    category,
    count: category.checks.filter((check) => check.status === "fail" || check.status === "partial").length,
  })).filter(({ count }) => count > 0);
  if (!issues.length) return null;
  return (
    <Card>
      <CardHeader title="Needs attention" description="Start with these checks to improve your server's grade." />
      <ul className="divide-y divide-line border-t border-line">
        {issues.map(({ category, count }) => (
          <li key={category.id}>
            <a href={`#${category.id}`} className="flex min-h-12 items-center gap-2 px-4 py-2.5 text-sm hover:bg-subtle">
              <Icon name="alert" className="size-4 shrink-0 text-warn" />
              <span className="min-w-0 flex-1 font-medium [overflow-wrap:anywhere]">{category.title}</span>
              <span className="text-xs text-muted">{count} {count === 1 ? "check" : "checks"}</span>
              <Icon name="right" className="size-4 shrink-0 text-faint" />
            </a>
          </li>
        ))}
      </ul>
    </Card>
  );
}

function CategoryTiles({ categories, review }: { categories: McpCategory[]; review: McpReview }) {
  return (
    <section>
      <SettingsSubhead>Categories</SettingsSubhead>
      <p className="mb-3 text-sm text-muted">The score is the mean of the categories that count. Sign-in and discoverability are left out when there is nothing to assess.</p>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-3 xl:grid-cols-6">
        {categories.map((c) => (
          <a key={c.id} href={`#${c.id}`} className="flex min-w-0 flex-col gap-1 rounded-surface border border-line bg-surface p-3 shadow-raised transition-colors [overflow-wrap:anywhere] hover:border-line-hover">
            <span className="text-xs font-medium text-muted">{c.title}</span>
            {c.score == null ? (
              <span className="text-lg font-semibold text-faint">Left out</span>
            ) : c.id === "documentation" && review.score != null ? (
              <span className="text-lg font-semibold tabular-nums">{docScore(c.score, review)}</span>
            ) : (
              <span className="text-2xl font-semibold tabular-nums">{c.score}</span>
            )}
            {c.note && <span className="text-xs text-muted">{c.note}</span>}
            {c.score != null && (
              <span aria-hidden="true" className="mt-auto pt-2">
                <span className="block h-1.5 overflow-hidden rounded-full bg-subtle-strong">
                  <span className="block h-full rounded-full bg-accent/80" style={{ width: `${c.score}%` }} />
                </span>
              </span>
            )}
          </a>
        ))}
      </div>
    </section>
  );
}

function CategoryCard({ c }: { c: McpCategory }) {
  const counted = c.checks.filter((ch) => ch.status !== "skipped");
  const passed = counted.filter((ch) => ch.status === "pass").length;
  return (
    <section id={c.id} className="scroll-mt-4">
      <Card>
        <CardHeader title={c.title} description={c.score == null ? `Left out. ${c.note}.` : `${passed} of ${counted.length} checks pass${c.note ? `. ${c.note}` : ""}.`}>
          {c.score != null && <span className="text-lg font-semibold tabular-nums">{c.score}</span>}
        </CardHeader>
        <ul className="divide-y divide-line border-t border-line">
          {c.checks.map((ch) => (
            <li key={ch.id} className="flex items-start gap-3 px-4 py-2.5 text-sm">
              <Badge tone={statusTone[ch.status]} className="mt-0.5 w-14 justify-center">
                {statusLabel[ch.status]}
              </Badge>
              <div className="min-w-0 flex-1">
                <p className="font-medium">{ch.title}</p>
                <p className="text-xs text-muted [overflow-wrap:anywhere]">{ch.finding}</p>
                {ch.fix && (
                  <p className="mt-1 text-xs [overflow-wrap:anywhere]">
                    <span className="font-medium">Fix: </span>
                    {ch.fix}
                  </p>
                )}
              </div>
            </li>
          ))}
        </ul>
      </Card>
    </section>
  );
}

function Tools({ tools }: { tools: McpTool[] }) {
  return (
    <section>
      <SettingsSubhead>Tools</SettingsSubhead>
      <p className="mb-3 text-sm text-muted">
        Each tool's documentation score: its title, description, inputs, hints and output schema, as the rules read them. AI is a model's score for the title, description and inputs, once
        someone reviews them below.
      </p>
      <Card>
        <ScrollX label="tools">
          <table className="w-full min-w-[46rem] text-left text-sm">
            <thead className="text-xs text-muted">
              <tr className="border-b border-line">
                <th className="px-4 py-2 font-medium">Tool</th>
                <th className="py-2 pr-4 text-right font-medium">Docs</th>
                <th className="py-2 pr-4 text-right font-medium">
                  AI <span className="font-normal text-faint">advisory</span>
                </th>
                <th className="py-2 pr-4 font-medium">Hints</th>
                <th className="py-2 pr-4 font-medium">Falls short on</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-line">
              {tools.map((t) => {
                const short = shortfalls(t);
                const r = t.review;
                const summary = [short.length > 0 && `${short.length} ${short.length === 1 ? "check" : "checks"}`, r && "AI notes"].filter(Boolean).join(" · ");
                return (
                  <tr key={t.key || t.name} className="align-top">
                    <td className="min-w-36 px-4 py-2">
                      <div className="font-mono text-xs [overflow-wrap:anywhere]">{t.name}</div>
                      {t.title && <div className="text-xs text-muted">{t.title}</div>}
                    </td>
                    <td className="py-2 pr-4 text-right font-medium tabular-nums">{t.score}</td>
                    <td className="py-2 pr-4 text-right tabular-nums">{r ? r.score : <span className="text-faint">–</span>}</td>
                    <td className="py-2 pr-4">
                      <div className="flex flex-wrap gap-1">
                        {t.hints.length ? t.hints.map((h) => <Badge key={h}>{hintLabel(h)}</Badge>) : <span className="text-xs text-faint">None</span>}
                      </div>
                    </td>
                    <td className="py-2 pr-4 text-xs">
                      {!summary ? (
                        <span className="text-faint">Nothing</span>
                      ) : (
                        <details>
                          <summary className="cursor-pointer text-muted hover:text-fg">{summary}</summary>
                          <ul className="mt-1 space-y-1">
                            {short.map((m) => (
                              <li key={m.check}>
                                <Badge tone={statusTone[m.status]}>{statusLabel[m.status]}</Badge> <span className="font-mono">{m.check}</span>
                                <span className="text-muted">: {m.finding}</span>
                              </li>
                            ))}
                            {r &&
                              (
                                [
                                  ["Title", r.title],
                                  ["Description", r.description],
                                  ["Inputs", r.inputs],
                                ] as const
                              ).map(([label, p]) => (
                                <li key={label}>
                                  <Badge tone="info">AI {p.score}</Badge> <span className="font-medium">{label}</span>
                                  {p.reason && <span className="text-muted">: {p.reason}</span>}
                                </li>
                              ))}
                          </ul>
                        </details>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </ScrollX>
      </Card>
    </section>
  );
}

function ReviewCard({ r }: { r: McpReview }) {
  const qc = useQueryClient();
  const toast = useToast();
  const canRun = useCan("runs:write");
  const admin = useIsAdmin();
  const [asking, setAsking] = useState(false);
  const start = useMutation({
    mutationFn: api.mcpServer.review,
    onSuccess: (s) => {
      setAsking(false);
      qc.setQueryData(keys.mcpServer, s);
    },
  });
  const open = reviewOpen(r.status);
  const watched = useRef(open);
  useEffect(() => {
    if (open) watched.current = true;
    else if (watched.current) {
      watched.current = false;
      toast(reviewDone(r), r.status === "completed" ? "done" : "error");
    }
  }, [open]);
  const stopped = reviewStopped(r);
  const cost = money(r.estimate_usd, "about");
  return (
    <>
      <Card>
        <CardHeader
          title="AI review of tool docs"
          description="A model reads each tool's title, description and inputs, scores each from 0 to 100 and says what to change. It is advisory: the grade's score never moves."
        >
          {r.score != null && <span className="text-lg font-semibold tabular-nums">AI {r.score}</span>}
        </CardHeader>
        <div className="space-y-3 border-t border-line px-4 py-3 text-sm">
          {open ? (
            <p className="flex items-center gap-2 text-muted" aria-live="polite">
              <Spinner className="size-3.5 border" />
              {r.status === "queued" ? "Queued. The review starts within a minute." : `Reviewing: ${r.reviewed} of ${toolCount(r.tools)} done.`}
            </p>
          ) : (
            <p className="text-muted">
              {r.reviewed > 0 ? `${r.reviewed} of ${toolCount(r.tools)} reviewed. ` : ""}
              {r.estimate_tools > 0
                ? `Reviewing ${r.estimate_tools === r.tools ? "" : "the other "}${toolCount(r.estimate_tools)} costs ${cost}, one Treg call a tool, counted against the monthly spend cap.`
                : "Every tool has a review of its current definition. A tool is reviewed again only when its definition changes."}
              {r.estimate_tools === 100 && r.tools > 100 && " A review reads at most 100 tools, worst rule score first."}
            </p>
          )}
          {stopped && (
            <p role="note" className="flex items-start gap-2 rounded-control bg-warn-soft px-3 py-2 text-warn">
              <Icon name="alert" className="mt-0.5 size-4 shrink-0" />
              <span>
                {stopped} {r.error && <span className="[overflow-wrap:anywhere]">{r.error}</span>}
              </span>
            </p>
          )}
          {!r.has_token && (
            <p className="text-muted">
              Reviewing needs a Treg token, which bills each call.{" "}
              {admin ? (
                <Link to="/settings/treg" className="font-medium text-fg underline underline-offset-2">
                  Add it under Settings &gt; Treg
                </Link>
              ) : (
                "An admin adds it under Settings > Treg."
              )}
            </p>
          )}
          {canRun && !open && r.estimate_tools > 0 && (
            <Button onClick={() => setAsking(true)} disabled={!r.has_token}>
              <Icon name="sparkles" className="size-3.5" />
              Review tool docs
            </Button>
          )}
          <ErrorNote error={start.error} />
        </div>
      </Card>
      <Dialog open={asking} onClose={() => setAsking(false)} title="Review tool docs?">
        <DialogBody>
          <div className="space-y-3">
            <p className="text-sm">
              A model reviews {toolCount(r.estimate_tools)} for {cost}, charged through Treg and counted against your monthly spend cap. It stops if the month reaches the cap.
            </p>
            <p className="text-sm text-muted">It runs in the background within a minute and shows in Check history. The grade's score stays as it is.</p>
            <ErrorNote error={start.error} />
            <div className="flex justify-end gap-2 pt-1">
              <Button variant="ghost" onClick={() => setAsking(false)}>
                Cancel
              </Button>
              <Button variant="primary" onClick={() => start.mutate()} disabled={start.isPending} data-autofocus>
                {start.isPending && <Spinner className="size-3.5 border" />}
                Review {toolCount(r.estimate_tools)}
              </Button>
            </div>
          </div>
        </DialogBody>
      </Dialog>
    </>
  );
}

function History({ s }: { s: Server }) {
  const [expanded, setExpanded] = useState(false);
  const shown = expanded ? s.history : s.history.slice(0, 10);
  return (
    <section>
      <div className="mb-3 flex items-center justify-between gap-3">
        <h3 className="text-sm font-semibold">History</h3>
        {s.history.length > 1 && <Sparkline values={scoresOverTime(s.history)} />}
      </div>
      <Card>
        <ul className="divide-y divide-line">
          {shown.map((h) => (
            <li key={h.id} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-4 py-2 text-sm">
              <Badge tone={letterTone(h.grade)} className="w-8 justify-center">
                {h.grade}
              </Badge>
              <span className="w-8 font-medium tabular-nums">{h.score}</span>
              <RelativeTime iso={h.graded_at} className="text-muted" />
              {h.url !== s.url && <span className="min-w-0 font-mono text-xs text-faint [overflow-wrap:anywhere]">{h.url}</span>}
            </li>
          ))}
        </ul>
      </Card>
      {s.history.length > 10 && <Button className="mt-3" size="sm" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>{expanded ? "Show latest 10" : `Show all ${s.history.length} grades`}</Button>}
    </section>
  );
}
