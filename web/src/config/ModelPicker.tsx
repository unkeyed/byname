import { useEffect, useState, type ReactNode } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router";
import { api, type ModelOption, type RouteOption, type Surface } from "../api";
import { keys, useIsAdmin } from "../queries";
import { Badge, Button, cx, ErrorNote, Icon, inputClass, scrollArea, Spinner } from "../ui";
import { useCredentials } from "./Credentials";
import { FieldNote } from "./forms";
import { hasSearchInfo, modelChoices, modelLabel, suggestedModel, validGateway, type Draft } from "./appSelection";

type Props = {
  s: Surface;
  draft: Draft;
  opt: RouteOption;
  onboarding: boolean;
  onChange: (models: Draft["models"]) => void;
  testFor: (model: string) => ReactNode;
};

export function ModelPicker({ s, draft, opt, onboarding, onChange, testFor }: Props) {
  const creds = useCredentials();
  const admin = useIsAdmin();
  const cred = creds.data?.find((c) => c.kind === opt.credential);
  const [browse, setBrowse] = useState<"change" | "compare" | null>(null);
  const [query, setQuery] = useState("");
  const [requestedBase, setRequestedBase] = useState("");
  const base = opt.route === "gateway" ? draft.base_url.trim() : "";
  const ready = opt.route !== "gateway" || validGateway(base);
  // A model request uses the saved gateway key. Wait for the user to finish
  // entering a new address before asking the server to contact it.
  const confirmGateway = opt.route === "gateway" && base !== s.base_url && base !== requestedBase;
  const missing = admin && !cred?.set;
  const models = useQuery({
    queryKey: keys.models(s.key, opt.route, base),
    queryFn: async () => (await api.surfaces.models(s.key, opt.route, base || undefined)) ?? [],
    enabled: ready && !missing && !confirmGateway,
    staleTime: 5 * 60_000,
    retry: false,
  });
  const list = models.data ?? [];
  const searchable = hasSearchInfo(opt.route);
  const suggested = suggestedModel(s.key, opt.route, list);
  const choices = draft.models;
  const selected = (name: string) => choices.some((m) => m.model === name);
  const pick = (m: ModelOption) => ({ model: m.name, force: opt.search === "forceable" && (!searchable || m.web_search) });
  const remove = (name: string) => onChange(choices.filter((m) => m.model !== name));
  const showList = !!browse || (!choices.length && !suggested);
  const comparing = browse === "compare";
  const onlyChoice = list.length === 1 && (choices.length === 0 || (choices.length === 1 && selected(list[0].name)));
  const choose = (m: ModelOption, checked: boolean) => {
    if (!comparing) {
      setBrowse("change");
      onChange([pick(m)]);
    } else if (checked) {
      onChange([...choices, pick(m)]);
    } else {
      remove(m.name);
    }
  };

  // Consume the opt-in once. Never change an existing choice on a catalog
  // refresh, a manual deselection, or a visit to a saved configuration.
  useEffect(() => {
    if (draft.suggest && !choices.length && searchable && suggested && models.isSuccess && !models.isFetching && !missing) {
      onChange([{ model: suggested.name, force: opt.search === "forceable" }]);
    }
  }, [draft.suggest, choices.length, searchable, suggested, models.isSuccess, models.isFetching, missing, opt.search, onChange]);

  const filtered = showList ? modelChoices(list, opt.route, suggested, query) : [];
  const hasCatalog = ready && !missing && !confirmGateway && models.isSuccess;
  const needsTreg = opt.credential === "treg";
  return (
    <fieldset className="min-w-0 space-y-2">
      <legend className="sr-only">{s.title} models</legend>
      {choices.map((choice) => {
        const name = choice.model;
        const entry = list.find((m) => m.name === name);
        const offList = hasCatalog && !entry;
        const noSearch = searchable && entry && !entry.web_search;
        const label = modelLabel(name);
        return (
          <div key={name} className="rounded-control border border-line bg-surface px-3 py-2.5">
            <div className="flex items-center gap-2">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-medium [overflow-wrap:anywhere]">{label}</span>
                  {hasCatalog && name === suggested?.name && <Badge tone="info">Suggested</Badge>}
                </div>
                {name !== label && <span className="font-mono text-xs text-muted [overflow-wrap:anywhere]">{name}</span>}
              </div>
              <Button size="sm" icon variant="ghost" aria-label={"Remove " + label + " from " + s.title} onClick={() => remove(name)}><Icon name="x" /></Button>
            </div>
            {offList ? (
              <FieldNote tone="warn">This model is no longer listed. Choose another model or wait for it to return.</FieldNote>
            ) : noSearch ? (
              <FieldNote tone="warn">This model can’t search the web. Choose one with web search to check current sources.</FieldNote>
            ) : opt.search === "forceable" ? (
              <label className="mt-1 flex min-h-11 items-center gap-2 text-xs text-muted md:min-h-7">
                <input type="checkbox" checked={choice.force}
                  onChange={(e) => onChange(choices.map((m) => m.model === name ? { ...m, force: e.target.checked } : m))} />
                <span>Require web search for every answer<span className="sr-only"> from {label}</span></span>
              </label>
            ) : null}
            {!offList && !noSearch && opt.search === "forceable" && !choice.force && (
              <FieldNote tone="warn">The model can skip web search. Byname will label its answers as stand-ins.</FieldNote>
            )}
            {testFor(name)}
          </div>
        );
      })}
      {!ready ? (
        <p className="text-xs text-muted">Enter a gateway URL in Connection to see its models.</p>
      ) : missing && creds.isError ? (
        <ErrorNote error={creds.error} />
      ) : missing && !creds.isPending ? (
        <p className="text-xs text-muted">
          {needsTreg ? (onboarding ? "Save your Treg token to load model suggestions." : <><Link className="font-medium text-fg underline" to="/settings/treg">Add a Treg token</Link> to load models.</>) :
            <>Save your {cred?.title ?? opt.provider} key in Connection to load models.</>}
        </p>
      ) : confirmGateway ? (
        <Button size="sm" onClick={() => setRequestedBase(base)}>Load gateway models</Button>
      ) : models.isPending ? (
        <p className="flex items-center gap-2 text-xs text-muted" role="status"><Spinner className="size-3.5" /> Loading models…</p>
      ) : models.isError ? (
        <div className="space-y-1">
          <ErrorNote error={models.error} />
          <Button size="sm" onClick={() => void models.refetch()}>Retry loading models</Button>
        </div>
      ) : !list.length ? (
        <p className="text-xs text-muted">No models are available. Check the connection or turn off this app.</p>
      ) : (
        <>
          <p className="text-xs text-muted">
            {opt.route === "gateway" ? "Choose a model with built-in web search. " :
              opt.search === "always" ? "Sonar searches the web for each answer. " :
              opt.search === "enable_only" ? "Gemini decides when to search the web. " :
              !searchable ? "The test checks whether the model searches the web. " :
              onlyChoice ? "" :
              suggested && choices.length === 1 && selected(suggested.name) ? "This model supports web search. Switch if you know your buyers use a different version. " :
              "Web search lets models cite current sources. "}
            {onlyChoice ? "This connection offers one model." : choices.length > 1 ? "Each model is billed separately." :
              choices.length ? "Comparing models costs extra." : "Start with one model that can search the web."}
          </p>
          <div className="flex flex-wrap gap-2">
            {suggested && !selected(suggested.name) && (!choices.length || (choices.length === 1 && !showList)) && (
              <Button size="sm" className="max-w-full" onClick={() => onChange([pick(suggested)])}>
                <span className="min-w-0 [overflow-wrap:anywhere]">{choices.length ? "Switch to " : "Use "}{modelLabel(suggested.name)}</span>
                <Badge tone="info">Suggested</Badge>
              </Button>
            )}
            {browse ? (
              <Button size="sm" aria-expanded onClick={() => { setBrowse(null); setQuery(""); }}>
                Hide models <Icon name="up" className="size-3.5" />
              </Button>
            ) : !showList && !onlyChoice && (
              <>
                {choices.length < 2 && (
                  <Button size="sm" aria-expanded={false} onClick={() => setBrowse("change")}>
                    {choices.length ? "Change model" : "All models"} <Icon name="down" className="size-3.5" />
                  </Button>
                )}
                {choices.length > 0 && (
                  <Button size="sm" aria-expanded={false} onClick={() => setBrowse("compare")}>
                    <Icon name="plus" className="size-3.5" /> {choices.length === 1 ? "Compare models" : "Edit comparison"}
                  </Button>
                )}
              </>
            )}
          </div>
          {showList && (
            <div className="rounded-control border border-line bg-surface">
              <p className="px-3 py-2 text-xs text-muted">
                {comparing ? "Select the models to compare. Each one adds a separate answer per question." :
                  "Choose one model. If you know which release your buyers use, pick its exact name."}
              </p>
              {list.length > 6 && (
                <div className="border-b border-line p-2">
                  <input className={inputClass} type="search" aria-label={"Search models for " + s.title} placeholder={"Search " + list.length + " models"}
                    value={query} onChange={(e) => setQuery(e.target.value)} autoCapitalize="none" spellCheck={false} />
                </div>
              )}
              <div className={cx(scrollArea, "max-h-64 divide-y divide-line")}>
                {filtered.map((m, index) => (
                  <label key={m.name} className="flex min-h-11 items-center gap-2.5 px-3 py-2 hover:bg-subtle md:min-h-10">
                    <input type={comparing ? "checkbox" : "radio"} name={"models-" + s.key} checked={selected(m.name)} aria-label={m.name}
                      aria-describedby={"choice-" + s.key + "-" + index}
                      onChange={(e) => choose(m, e.target.checked)} />
                    <span id={"choice-" + s.key + "-" + index} className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="mr-auto min-w-0 [overflow-wrap:anywhere]">
                        {modelLabel(m.name) !== m.name && <span className="block text-sm">{modelLabel(m.name)}</span>}
                        <span className="font-mono text-xs text-muted" aria-hidden="true">{m.name}</span>
                      </span>
                      {m.name === suggested?.name && <Badge tone="info">Suggested</Badge>}
                      {searchable && <span className={cx("text-xs", m.web_search ? "text-muted" : "text-warn")}>{m.web_search ? "Web search" : "No web search"}</span>}
                    </span>
                  </label>
                ))}
                {!filtered.length && <p role="status" className="px-3 py-2 text-xs text-muted">No models match. Try a shorter name.</p>}
              </div>
            </div>
          )}
        </>
      )}
    </fieldset>
  );
}
