import { useId, useState, type FormEvent, type ReactNode } from "react";
import type { Costs, Settings, SettingsView } from "../api";
import { useCan, useCosts, useSettings } from "../queries";
import { cx, ErrorNote, inputClass, labelClass, Pending } from "../ui";
import { money } from "../money";
import { defaultMonthCap, missingEstimate, monthOfChecks } from "./costs";
import { defaultFooter, Disclosure, NumberField, ReadOnlyNote, SubmitButton, useSaveSettings, type Footer } from "./forms";
import { formatNumber, parseNumber, type NumberKey } from "./rules";

const scheduleKeys = ["check_every_days", "samples"] as const satisfies NumberKey[];
const capKeys = ["spend_cap_run_usd", "spend_cap_month_usd"] as const satisfies NumberKey[];
const tuningKeys = ["concurrency", "retries", "timeout_s"] as const satisfies NumberKey[];

const hints: Partial<Record<NumberKey, string>> = {
  check_every_days: "Choose 1 to 30 days. Each check asks every question in every selected AI app.",
  samples: "Choose 1 to 5 answers per question. More answers narrow the range around each score. Each additional answer costs extra.",
  spend_cap_run_usd: "A check stops asking once it has spent this much.",
  spend_cap_month_usd: "Covers AI checks and social searches together. Empty means no monthly cap.",
  concurrency: "1 to 32. Default 8.",
  retries: "0 to 3. Default 1.",
  timeout_s: "30 to 600. Default 180.",
};

export function RunSettingsForm({
  extra,
  footer = defaultFooter,
  onSaved,
  submitLabel,
}: {
  extra?: ReactNode;
  footer?: Footer;
  onSaved?: (v: SettingsView) => unknown;
  submitLabel?: string;
}) {
  const settings = useSettings();
  const costs = useCosts();
  if (settings.isPending) return <Pending />;
  if (settings.isError) return <ErrorNote error={settings.error} />;
  return (
    <Body
      initial={settings.data}
      costs={costs.data}
      extra={extra}
      footer={footer}
      onSaved={onSaved}
      submitLabel={submitLabel}
    />
  );
}

function Body({
  initial,
  costs,
  extra,
  footer,
  onSaved,
  submitLabel,
}: {
  initial: SettingsView;
  costs?: Costs;
  extra?: ReactNode;
  footer: Footer;
  onSaved?: (v: SettingsView) => unknown;
  submitLabel?: string;
}) {
  const formId = useId();
  const canEdit = useCan("config:write");
  const keysShown = [...scheduleKeys, ...capKeys, ...tuningKeys];
  const [values, setValues] = useState<Record<string, string>>(() => Object.fromEntries(keysShown.map((k) => [k, formatNumber(initial[k])])));
  const [checkTime, setCheckTime] = useState(initial.check_time || "06:00");
  const [tried, setTried] = useState(false);
  const save = useSaveSettings(onSaved);

  const parsed = Object.fromEntries(keysShown.map((k) => [k, parseNumber(k, values[k] ?? "")]));
  const errorOf = (k: NumberKey) => {
    const p = parsed[k];
    return tried && p && "error" in p ? p.error : undefined;
  };
  const timeError = !/^([01]\d|2[0-3]):[0-5]\d$/.test(checkTime) ? "Give a time as HH:MM, such as 06:00." : undefined;
  const tuningError = tuningKeys.some((k) => errorOf(k));

  // The estimate beside each cap follows the schedule and samples as they are typed.
  const typed = (k: NumberKey, saved: number) => {
    const p = parsed[k];
    return p && "value" in p && p.value ? p.value : saved;
  };
  const days = typed("check_every_days", initial.check_every_days);
  const samples = typed("samples", initial.samples);
  const perCheck = ((costs?.checks.check.known_usd ?? 0) / initial.samples) * samples;
  const checksMonth = monthOfChecks(perCheck, days);
  const socialMonth = costs?.social.month_usd ?? 0;
  const automaticCap = !initial.onboarded_at && !(values.spend_cap_month_usd ?? "").trim();
  const missing = costs && missingEstimate(costs.checks.check);
  const estimate: Partial<Record<NumberKey, string>> = costs && !missing
    ? {
        check_every_days: `${hints.check_every_days} ${days === 1 ? "Daily checks" : `Checks every ${days} days`} cost ${money(checksMonth, "about")} a month.`,
        samples: `${hints.samples} One check costs ${money(perCheck, "about")}.`,
        spend_cap_run_usd: `One check costs ${money(perCheck, "about")}. ${hints.spend_cap_run_usd}`,
        spend_cap_month_usd: `A month costs ${money(checksMonth + socialMonth, "about")}${socialMonth > 0 ? ", social searches included" : ""}. ${
          automaticCap ? `Leave this blank to use the suggested cap of ${money(defaultMonthCap(checksMonth + socialMonth))} when you finish setup.` : hints.spend_cap_month_usd
        }`,
      }
    : {
        check_every_days: missing ? `${hints.check_every_days} ${missing}` : hints.check_every_days,
        spend_cap_month_usd: automaticCap ? "Leave this blank to use the monthly cap shown on the Review step." : hints.spend_cap_month_usd,
      };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    setTried(true);
    if (!canEdit || timeError || Object.values(parsed).some((p) => "error" in p)) return;
    const patch: Partial<Settings> = Object.fromEntries(Object.entries(parsed).map(([k, p]) => [k, "value" in p ? p.value : null]));
    patch.check_time = checkTime;
    save.mutate(patch);
  };
  const field = (k: NumberKey, placeholder?: string) => (
    <NumberField
      key={k}
      name={k}
      value={values[k] ?? ""}
      onChange={(v) => {
        setValues({ ...values, [k]: v });
        if (save.isSuccess) save.reset();
      }}
      error={errorOf(k)}
      hint={estimate[k] ?? hints[k]}
      placeholder={placeholder}
    />
  );
  const tuning = <div className="grid gap-4 sm:grid-cols-3">{tuningKeys.map((k) => field(k))}</div>;

  return (
    <div className="space-y-6">
      {!canEdit && <ReadOnlyNote />}
      <form id={formId} onSubmit={submit} noValidate>
        <fieldset disabled={!canEdit} className="space-y-6">
          <div className="space-y-3">
            {field("check_every_days")}
            {costs && !missing && costs.checks.check.unknown_pairs > 0 && (
              <p className="text-sm text-warn">Estimates exclude answers without a known price. Your provider may charge for them separately.</p>
            )}
            <p className="text-sm text-muted">
              Checks run at <span className="font-medium text-fg tabular-nums">{checkTime}</span> in your brand’s time zone ({initial.time_zone.replaceAll("_", " ")}).
            </p>
            <Disclosure summary="Change the time of day">
              <label className="block w-36">
                <span className={labelClass}>Time of day</span>
                <input type="time" className={cx(inputClass, "tabular-nums")} value={checkTime} onChange={(e) => {
                  setCheckTime(e.target.value);
                  if (save.isSuccess) save.reset();
                }} aria-invalid={!!timeError} />
              </label>
              {timeError && <p className="text-xs text-danger">{timeError}</p>}
            </Disclosure>
            {field("samples")}
          </div>
          <div className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              {field("spend_cap_run_usd")}
              {field("spend_cap_month_usd", automaticCap ? "Automatic" : "No cap")}
            </div>
            <Disclosure summary="Advanced: concurrency, retries and timeout" open={tuningError || undefined}>
              {tuning}
            </Disclosure>
          </div>
        </fieldset>
      </form>
      {extra}
      {canEdit && footer(<SubmitButton form={formId} pending={save.isPending} saved={save.isSuccess} label={submitLabel} />)}
      <ErrorNote error={save.error} />
    </div>
  );
}
