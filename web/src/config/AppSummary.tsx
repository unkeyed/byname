import type { Costs, Surface } from "../api";
import { money } from "../money";
import { useSettings } from "../queries";
import { Button, Card, cx, Icon } from "../ui";
import bing from "../assets/apps/bing.svg?no-inline";
import brave from "../assets/apps/brave.svg?no-inline";
import claude from "../assets/apps/claude.svg?no-inline";
import codex from "../assets/apps/codex.svg?no-inline";
import copilot from "../assets/apps/copilot.svg?no-inline";
import gemini from "../assets/apps/gemini.svg?no-inline";
import google from "../assets/apps/google.svg?no-inline";
import openai from "../assets/apps/openai.svg?no-inline";
import perplexity from "../assets/apps/perplexity.svg?no-inline";
import type { SelectionEstimate } from "./appSelection";

// Monochrome marks from @lobehub/icons-static-svg, licensed in assets/apps.
export const appMarks: Partial<Record<string, string>> = {
  chatgpt_app: openai,
  gemini_app: gemini,
  google_ai_mode: google,
  google_ai_overview: google,
  copilot,
  bing_ai_mode: bing,
  brave,
  claude_code: claude,
  gemini_cli: gemini,
  codex_cli: codex,
  claude_app: claude,
  perplexity_app: perplexity,
};

export function AppMark({ app, large }: { app: Pick<Surface, "key">; large?: boolean }) {
  const src = appMarks[app.key];
  const size = large ? "size-6" : "size-5";
  return src ? <img className={cx(size, "shrink-0 dark:invert")} src={src} alt="" /> : <Icon className={size} name="globe" />;
}

export const count = (n: number, noun: string) => n + " " + noun + (n === 1 ? "" : "s");

/** A saved cap stays fixed when the user changes apps. The initial monthly
 * cap is calculated at the end of setup, after they make their choices. */
export function SpendCapNote({ costs, checkCost, monthCost }: { costs: Costs; checkCost: number; monthCost: number }) {
  const checkCap = useSettings().data?.spend_cap_run_usd;
  const monthCap = costs.month.cap_usd;
  const social = costs.social.month_usd;
  if (checkCap != null && checkCost > checkCap) {
    return <p className="mt-1 text-warn">Your {money(checkCap)} cap per check may leave some questions unanswered. Try fewer apps or models.</p>;
  }
  if (monthCap != null && (checkCost > monthCap || (!costs.checks.paused && monthCost + social > monthCap))) {
    return (
      <p className="mt-1 text-warn">
        {social > 0 && monthCost <= monthCap && checkCost <= monthCap ? "Including social searches, this" : "This"} exceeds your {money(monthCap)} monthly cap. Some checks may stop early.
      </p>
    );
  }
  return null;
}

export function CheckEstimate({ estimate, costs, compact }: { estimate: SelectionEstimate; costs?: Costs; compact?: boolean }) {
  const { calls, pairs, paused, unknown, checkCost, monthCost, brandCost } = estimate;
  const checks = costs?.checks;
  const days = checks?.check_every_days;
  const schedule = days === 1 ? "daily" : "every " + days + " days";
  const hasPrice = unknown < pairs;
  return (
    <div aria-live="polite" aria-atomic="true" className="text-xs text-muted">
      {!checks ? <p>Cost estimate unavailable.</p> : !checks.check.questions ? <p>Add questions to see the cost per check.</p> : !pairs ? (
        <p>{paused ? "No active models." : "Select an app and any required models to see the cost."}</p>
      ) : (
        <>
          <div className={cx("flex flex-wrap items-baseline justify-between gap-x-3 gap-y-1 tabular-nums", !compact && "text-sm")}>
            <p>
              {count(checks.check.questions, "question")}{checks.check.samples > 1 && " asked " + checks.check.samples + " times each"}
              {" · "}<span className="font-medium text-fg">{count(calls, "answer")} per check</span>
            </p>
            {hasPrice && (
              <p className="font-medium text-fg">
                {money(checkCost, "about")} per check{!checks.paused && <> · {money(monthCost, "about")} per month</>}
              </p>
            )}
          </div>
          <p className={cx("mt-1", compact && !unknown && !checks.paused && "max-sm:hidden")}>
            {checks.paused ? "Scheduled checks are paused." : "Checks run " + schedule + "."}
            {brandCost > 0 && (hasPrice
              ? <> Includes {money(brandCost, "about")} per check to find other brands.</>
              : <> Finding other brands costs {money(brandCost, "about")} per check.</>)}
            {unknown > 0 && <span className="text-warn"> {hasPrice ? "Excludes unpriced answers. The total may be higher." : "Answer prices are unavailable for this selection."}</span>}
          </p>
          {costs && <SpendCapNote costs={costs} checkCost={checkCost} monthCost={monthCost} />}
        </>
      )}
      {paused > 0 && <p className="mt-1 text-warn">{count(paused, "paused model")} excluded.</p>}
    </div>
  );
}

/** First-time setup has no model decision. Customize opens the same editor as Settings. */
export function RecommendedApps({ apps, unavailable, costs, estimate, onCustomize }: {
  apps: Surface[];
  unavailable: string[];
  costs?: Costs;
  estimate: SelectionEstimate;
  onCustomize: () => void;
}) {
  return (
    <Card>
      <div className="px-4 pt-3 pb-4 sm:px-5">
        <div className="flex items-center justify-between gap-2">
          <h3 className="font-semibold text-accent">Recommended apps</h3>
          <Button size="sm" id="customize-apps" onClick={onCustomize}><Icon name="settings" className="size-3.5" /> Customize</Button>
        </div>
        <ul className="mt-3 flex flex-wrap gap-x-6 gap-y-3 max-sm:flex-col sm:my-4">
          {apps.map((s) => (
            <li key={s.key} className="flex items-center gap-2.5 font-medium sm:text-base">
              <AppMark app={s} large /> {s.title}
            </li>
          ))}
        </ul>
        <p className="mt-3 text-sm text-muted">Start with AI chat and Google Search. Each app chooses its own model.</p>
        {unavailable.map((why) => <p key={why} className="mt-1 text-xs text-muted">{why}</p>)}
      </div>
      <div className="rounded-b-surface border-t border-line bg-header px-4 py-3 sm:px-5">
        <CheckEstimate costs={costs} estimate={estimate} />
      </div>
    </Card>
  );
}
