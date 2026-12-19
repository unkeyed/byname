import { useState, type ReactNode } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Link, Navigate, useNavigate, useParams } from "react-router";
import { api, ApiError, type OnboardingStep, type StepKey } from "../../api";
import { keys, useCan, useMe, useOnboarding } from "../../queries";
import { go, useEntity } from "../../routing";
import { useTheme } from "../../theme";
import { Button, buttonClass, cx, Dialog, DialogBody, EmptyState, ErrorNote, Icon, LoadBoundary, Logo, scrollArea, Spinner, useWide } from "../../ui";
import { NotificationsSlot } from "../../config/NotificationsSlot";
import { BrandForm } from "../../config/BrandForm";
import { BrandTable } from "../../config/BrandTable";
import { QuestionEditor } from "../../config/QuestionEditor";
import { RunSettingsForm } from "../../config/RunSettings";
import { SearchStep } from "../../config/SearchStep";
import { SocialStep } from "../../config/SocialStep";
import { WherePeopleAsk } from "../../config/WherePeopleAsk";
import { ReauthProvider } from "../settings/Reauth";
import { Review } from "./Review";

/** What a step view needs to move on: where Back goes, and marking the step saved, which also moves to the next one. */
export interface StepNav {
  step: OnboardingStep;
  back?: string;
  done: () => void;
  pending: boolean;
  error: unknown;
}

/** The buttons under a step: Back, Skip for optional steps, and the step's own primary action. */
export function StepFooter({ nav, skip, children }: { nav: StepNav; skip?: boolean; children?: ReactNode }) {
  return (
    <div className="space-y-2 border-t border-line pt-4">
      <div className="flex flex-wrap items-center gap-2">
        {nav.back && (
          <Link to={nav.back} className={buttonClass({ variant: "ghost" })}>
            <Icon name="left" className="size-3.5" />
            Back
          </Link>
        )}
        <span className="ml-auto" />
        {skip && (
          <Button variant="ghost" onClick={nav.done} disabled={nav.pending}>
            Skip
          </Button>
        )}
        {children}
      </div>
      <ErrorNote error={nav.error} />
    </div>
  );
}

const continueLabel = "Save and continue";

const views: Record<StepKey, { intro: string; render: (nav: StepNav) => ReactNode }> = {
  brand: {
    intro: "Tell Byname which names and links count as a match. You can edit these in Settings.",
    render: (nav) => <BrandForm onSaved={nav.done} submitLabel={continueLabel} footer={(submit) => <StepFooter nav={nav}>{submit}</StepFooter>} />,
  },
  competitors: {
    intro:
      "Add the brands buyers compare you with. Byname tracks only the ones you list here.",
    render: (nav) => (
      <div className="space-y-5">
        <BrandTable />
        <StepFooter nav={nav} skip>
          <Button variant="primary" onClick={nav.done} disabled={nav.pending}>
            Continue
          </Button>
        </StepFooter>
      </div>
    ),
  },
  questions: {
    intro: "Ask what a buyer would ask before hearing about you. Each selected AI app answers every question, so adding questions increases the cost.",
    render: (nav) => <QuestionEditor onSaved={nav.done} submitLabel={continueLabel} footer={(submit) => <StepFooter nav={nav}>{submit}</StepFooter>} />,
  },
  surfaces: {
    intro:
      "Choose the AI apps to check. Each app shows its answer type, connection status, and estimated cost.",
    render: (nav) => <WherePeopleAsk prefillDefaults={!nav.step.saved} onContinue={nav.done} footer={(primary) => <StepFooter nav={nav}>{primary}</StepFooter>} />,
  },
  search: {
    intro:
      "Connect Google Search Console or Bing Webmaster Tools to see search traffic alongside your AI results. You can add either one later.",
    render: (nav) => (
      <SearchStep
        footer={(picked) => (
          <StepFooter nav={nav} skip={!picked}>
            {picked && (
              <Button variant="primary" onClick={nav.done} disabled={nav.pending}>
                Continue
              </Button>
            )}
          </StepFooter>
        )}
      />
    ),
  },
  social: {
    intro: "Public posts on social networks that name you, gathered in one digest.",
    render: (nav) => <SocialStep onSaved={nav.done} footer={(primary) => <StepFooter nav={nav}>{primary}</StepFooter>} />,
  },
  schedule: {
    intro: "How often Byname checks, and the most a check or a month may spend. Nothing runs until you start the first check on the last step.",
    render: (nav) => (
      <RunSettingsForm schedule limits tuningCollapsed extra={<NotificationsSlot />} onSaved={nav.done} submitLabel={continueLabel} footer={(submit) => <StepFooter nav={nav}>{submit}</StepFooter>} />
    ),
  },
  review: {
    intro: "Look everything over, see what it will cost, and start the first check.",
    render: (nav) => <Review nav={nav} />,
  },
};

/** For people who cannot change setup, while nobody has finished it. */
export function NotSetUp() {
  return (
    <div className="mx-auto mt-16 max-w-md px-4">
      <EmptyState icon="settings" title="Byname is not set up yet">
        An admin or editor finishes setup: your brand, your questions and the AI apps to ask. Results show here after the first check.
      </EmptyState>
    </div>
  );
}

/**
 * Setup steps have their own page. Opening it resumes at the first step
 * not saved yet; any step can be opened again from the list.
 */
export function Onboarding() {
  useTheme();
  const me = useMe();
  const canEdit = useCan("config:write");
  const onboarding = useOnboarding();
  const entities = useEntity().list;
  if (me.isPending || entities.isPending || (canEdit && onboarding.isPending) || (me.error instanceof ApiError && me.error.status === 401)) {
    return (
      <div className="grid h-full place-items-center">
        <Spinner />
      </div>
    );
  }
  if (!canEdit) {
    return (
      <Shell>
        <NotSetUp />
      </Shell>
    );
  }
  if (onboarding.isError || !onboarding.data) {
    return (
      <Shell>
        <div className="mx-auto mt-16 max-w-sm space-y-3 px-4">
          <ErrorNote error={onboarding.error ?? me.error} />
          <Button onClick={() => void onboarding.refetch()}>Try again</Button>
        </div>
      </Shell>
    );
  }
  return (
    <ReauthProvider>
      <Wizard steps={onboarding.data.steps} finished={!!onboarding.data.finished_at} />
    </ReauthProvider>
  );
}

function Shell({ children, aside, header }: { children: ReactNode; aside?: ReactNode; header?: ReactNode }) {
  const { slug, current } = useEntity();
  return (
    <div className="flex h-full flex-col bg-bg">
      <header className="flex h-16 shrink-0 items-center gap-3 border-b border-line bg-surface px-4 md:px-6">
        <Logo className="text-2xl md:text-3xl" />
        <span aria-hidden="true" className="mx-1 hidden h-5 w-px bg-line-strong sm:block" />
        <span className="hidden min-w-0 truncate text-sm font-medium sm:block">{current?.name ?? slug}</span>
        <span className="hidden text-sm text-faint sm:inline">/</span>
        <h1 className="text-sm text-muted max-sm:sr-only">Setup<span className="sr-only"> for {current?.name ?? slug}</span></h1>
        <div className="ml-auto flex min-w-0 items-center gap-2">{header}</div>
      </header>
      <div className="flex min-h-0 flex-1">
        {aside}
        <main className={cx("relative min-w-0 flex-1 scroll-pb-36", scrollArea)}>{children}</main>
      </div>
    </div>
  );
}

function Wizard({ steps, finished }: { steps: OnboardingStep[]; finished: boolean }) {
  const { step: param } = useParams();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const here = useEntity().current;
  const wide = useWide();
  const [menu, setMenu] = useState(false);
  const required = steps.filter((s) => s.required);
  const optional = steps.filter((s) => !s.required);
  const resume = required.find((s) => !s.saved) ?? required[required.length - 1];
  const current = steps.find((s) => s.key === param);
  const index = required.findIndex((s) => s.key === param);
  const mark = useMutation({
    mutationFn: (key: StepKey) => api.onboarding.markSaved(key),
    onSuccess: async (o, key) => {
      qc.setQueryData(keys.onboarding, o);
      const i = required.findIndex((s) => s.key === key);
      const next = i >= 0 ? required[i + 1] : resume;
      const to = `/onboarding/${(next ?? resume).key}`;
      if (key === "brand") {
        const now = (await qc.fetchQuery({ queryKey: keys.entities, queryFn: api.entities.list, staleTime: 0 })).find((w) => w.id === here?.id);
        if (now && now.slug !== here?.slug) return go(`/e/${now.slug}${to}`, { replace: true });
      }
      if (next) void navigate(to);
    },
  });

  if (!current) return <Navigate to={`/onboarding/${resume.key}`} replace />;
  const step = current;
  const view = views[step.key];
  const nav: StepNav = {
    step,
    back: index > 0 ? `/onboarding/${required[index - 1].key}` : index < 0 ? `/onboarding/${resume.key}` : undefined,
    done: () => mark.mutate(step.key),
    pending: mark.isPending,
    error: mark.error,
  };
  const closeSteps = () => setMenu(false);
  const list = <>
    <div className="mb-4 px-2">
      <p className="flex items-baseline justify-between gap-2 text-xs font-medium">
        <span>Required steps</span>
        <span className="text-muted tabular-nums">{required.filter((s) => s.saved).length} of {required.length} complete</span>
      </p>
      <div className="mt-3 flex gap-1" aria-hidden="true">
        {required.map((s) => <span key={s.key} className={cx("h-1 flex-1 rounded-full", s.saved ? "bg-accent" : s.key === step.key ? "bg-accent/40" : "bg-subtle-strong")} />)}
      </div>
    </div>
    <StepList steps={required} current={step.key} onPick={closeSteps} />
    <details className="mt-5 border-t border-line pt-4" open={!step.required || undefined}>
      <summary className="cursor-pointer px-2 py-3 text-sm font-medium text-muted hover:text-fg md:py-1.5">Optional setup</summary>
      <div className="mt-2"><StepList steps={optional} current={step.key} onPick={closeSteps} /></div>
    </details>
  </>;

  return (
    <Shell
      key={step.key}
      header={
        <>
          {!wide && (
            <Button size="sm" variant="ghost" onClick={() => setMenu(true)} aria-haspopup="dialog" className="min-w-0">
              <span className="truncate">
                {index < 0 ? "Optional setup" : `Step ${index + 1} of ${required.length}`}
              </span>
              <span className="sr-only">All steps</span>
              <Icon name="down" className="size-3.5" />
            </Button>
          )}
          {finished && (
            <Link to="/" className={buttonClass({ size: "sm" })}>
              Dashboard
            </Link>
          )}
        </>
      }
      aside={wide && (
        <aside className={cx("flex w-60 shrink-0 flex-col border-r border-line bg-sidebar lg:w-68", scrollArea)}>
          <div className="px-3 py-6 lg:px-4">{list}</div>
          <div aria-hidden="true" className="mt-auto h-64 shrink-0 observatory-backdrop opacity-80 [mask-image:linear-gradient(transparent,#000_65%)] dark:opacity-55" />
        </aside>
      )}
    >
      <div className="mx-auto max-w-[52rem] px-4 py-6 pb-16 md:px-8 md:py-8 lg:py-10">
        <p className="text-xs font-medium text-accent">
          <span className="md:hidden">{here?.name ?? "Setup"}</span>
          <span className="hidden md:inline">{index < 0 ? "Optional setup" : `Step ${index + 1} of ${required.length}`}</span>
        </p>
        <h2 className="mt-2 font-display text-[2rem] leading-tight font-medium tracking-tight text-balance lg:text-[2.5rem]">{step.title}</h2>
        <p className="mb-6 max-w-2xl text-sm leading-relaxed text-pretty text-muted">{view.intro}</p>
        <LoadBoundary key={step.key}>{view.render(nav)}</LoadBoundary>
      </div>
      {!wide && (
        <Dialog open={menu} onClose={() => setMenu(false)} title="Setup steps">
          <DialogBody>{list}</DialogBody>
        </Dialog>
      )}
    </Shell>
  );
}

function StepList({ steps, current, onPick }: { steps: OnboardingStep[]; current: StepKey; onPick: () => void }) {
  return (
    <nav aria-label={steps[0]?.required ? "Required steps" : "Optional steps"}>
      <ol className="space-y-0.5">
        {steps.map((s, i) => {
          const active = s.key === current;
          return (
            <li key={s.key}>
              <Link
                to={`/onboarding/${s.key}`}
                onClick={onPick}
                aria-current={active ? "step" : undefined}
                className={cx("flex items-center gap-3 rounded-control px-2.5 py-3 text-sm transition-colors md:py-2.5", active ? "bg-surface text-accent shadow-raised" : "text-muted hover:bg-subtle hover:text-fg")}
              >
                <span
                  className={cx(
                    "grid size-5 shrink-0 place-items-center rounded-full text-[11px] font-semibold tabular-nums",
                    s.saved ? "bg-success-soft text-success" : active ? "bg-primary text-primary-fg" : "border border-line-strong",
                  )}
                >
                  {s.saved ? <Icon name="check" className="size-3" /> : i + 1}
                </span>
                <span className="min-w-0 flex-1">
                  <span className={cx("block truncate", active && "font-medium")}>{s.title}</span>
                </span>
              </Link>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
