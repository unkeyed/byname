import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, type SocialMatching, type SocialMatchingInput, type SocialMatchingPreview, type SocialSettings } from "../../api";
import { useToast } from "../../components/Toaster";
import { useDebounced } from "../../config/naming";
import { keys, useCan } from "../../queries";
import { Button, cx, Dialog, DialogBody, ErrorNote, Icon, inputClass, labelClass } from "../../ui";
import { formatCount, networks } from "./model";
import { splitTopics, topicError } from "./topics";

const modes = [
  { id: "focused", title: "Focused", detail: "Use product phrases, topics from your questions and tracked brands, and any topics you add." },
  { id: "custom", title: "Custom", detail: "Use only the topics you choose. Leave the list empty for direct matches only." },
  { id: "all", title: "All matches", detail: "Count a search term on its own, even without supporting context." },
] as const;

export function matchingSummary(m: SocialMatching) {
  if (m.mode === "all") return "Every search result counts unless you hide it or a rule excludes it.";
  const topics = m.mode === "custom" ? m.topics : splitTopics([...m.topics, ...m.suggested].join("\n"));
  if (!topics.length) return m.mode === "focused"
    ? "Direct matches and product phrases count. Add industry topics to find more conversations."
    : "Only direct matches count. Add industry topics to find more conversations.";
  const sample = new Intl.ListFormat("en", { type: "disjunction" }).format(topics.slice(0, 3).map((t) => `“${t}”`));
  return `Posts need a direct match${m.mode === "focused" ? ", a product phrase," : ""} or a topic such as ${sample}.`;
}

export function MatchingButton({ matching }: { matching: SocialMatching }) {
  const [open, setOpen] = useState(false);
  const canEdit = useCan("config:write");
  return (
    <>
      <Button size="sm" onClick={() => setOpen(true)} aria-haspopup="dialog">
        <Icon name="settings" className="size-3.5" />
        <span className="max-[361px]:sr-only">{canEdit ? "Tune matching" : "Matching rules"}</span>
      </Button>
      <MatchingDialog matching={matching} open={open} onClose={() => setOpen(false)} />
    </>
  );
}

export function MatchingDialog({ matching, open, onClose, initial = "" }: {
  matching: SocialMatching; open: boolean; onClose: () => void; initial?: string;
}) {
  return (
    <Dialog open={open} onClose={onClose} title="What counts as a mention?" wide>
      {open && <Editor matching={matching} onClose={onClose} initial={initial} />}
    </Dialog>
  );
}

function Editor({ matching, onClose, initial }: { matching: SocialMatching; onClose: () => void; initial: string }) {
  const canEdit = useCan("config:write");
  const qc = useQueryClient();
  const toast = useToast();
  const [mode, setMode] = useState(matching.mode);
  const [showChanges, setShowChanges] = useState(false);
  const [text, setText] = useState([...matching.topics, ...(initial ? [initial] : [])].join(", "));
  const topics = mode === "all" ? matching.topics : splitTopics(text);
  const error = topicError(topics);
  const draft: SocialMatchingInput = { mode, topics };
  const wanted = useDebounced(draft, 300);
  const typing = JSON.stringify(draft) !== JSON.stringify(wanted);
  const preview = useQuery({
    queryKey: [...keys.social, "preview", wanted],
    queryFn: ({ signal }) => api.social.previewMatching(wanted, signal),
    enabled: !typing && !error,
    retry: false,
  });
  const changes = !typing && !error && preview.data?.examples.length ? preview.data : null;
  const save = useMutation({
    mutationFn: api.social.putMatching,
    onSuccess: (next) => {
      qc.setQueryData<SocialSettings>(keys.socialSettings, (s) => s && { ...s, matching: next });
      onClose();
      void qc.invalidateQueries({ queryKey: keys.social });
      toast("Matching updated for past and future posts.");
    },
  });
  const direct = [...matching.domains, ...matching.handles, ...matching.phrases];
  const copyTopics = () => {
    setMode("custom");
    setText(splitTopics([...topics, ...matching.suggested].join("\n")).join(", "));
  };
  return (
    <>
      <DialogBody>
        {showChanges && changes ? <Changes preview={changes} /> : (
          <div className="space-y-4">
            {direct.length > 0 && (
              <div className="space-y-1">
                <p className="text-sm font-medium">Direct matches</p>
                <p className="text-sm text-muted [overflow-wrap:anywhere]">
                  Posts with {direct.join(", ")} count in every mode. Hidden accounts, filters and individual decisions still apply.
                </p>
              </div>
            )}
            <fieldset disabled={!canEdit || save.isPending}>
              <legend className={labelClass}>Other search results</legend>
              <div className="divide-y divide-line rounded-surface border border-line">
                {modes.map((m) => (
                  <label key={m.id} className={cx("flex items-start gap-2.5 px-3 py-2.5 first:rounded-t-surface last:rounded-b-surface", canEdit && "cursor-pointer hover:bg-header", mode === m.id && "bg-accent-soft/60")}>
                    <input className="mt-0.5 shrink-0" type="radio" name="matching-mode" value={m.id} checked={mode === m.id} onChange={() => setMode(m.id)} />
                    <span className="text-sm font-medium">
                      {m.title}
                      <span className="block text-xs leading-relaxed font-normal text-muted">{m.detail}</span>
                    </span>
                  </label>
                ))}
              </div>
            </fieldset>
            {mode === "focused" && (
              <div>
                <div className="flex flex-wrap items-center justify-between gap-1">
                  <h3 className="text-xs font-medium text-muted">Suggested topics</h3>
                  {canEdit && matching.suggested.length > 0 && (
                    <Button variant="ghost" size="sm" onClick={copyTopics} disabled={save.isPending}>
                      <Icon name="pencil" className="size-3" />Customize list
                    </Button>
                  )}
                </div>
                {matching.suggested.length ? (
                  <ul className="mt-1 flex flex-wrap gap-1" aria-label="Suggested topics">
                    {matching.suggested.map((t) => <li className="rounded-inner bg-subtle px-2 py-1 text-xs [overflow-wrap:anywhere]" key={t}>{t}</li>)}
                  </ul>
                ) : <p className="mt-1 text-sm text-muted">No suggestions yet. Add a few words your customers use.</p>}
              </div>
            )}
            {mode !== "all" && (
              <label className="block">
                <span className="mb-1.5 flex justify-between text-xs font-medium text-muted">
                  {mode === "custom" ? "Your topics" : "Additional topics"}
                  <span className="tabular-nums">{topics.length}/40</span>
                </span>
                <textarea
                  className={cx(inputClass, "block min-h-20 py-2")}
                  value={text}
                  disabled={!canEdit || save.isPending}
                  onChange={(e) => setText(e.target.value)}
                  placeholder="e.g. API keys, rate limiting, developer tools"
                  aria-label="Product or industry topics"
                  rows={3}
                />
                <span className="mt-1 block text-xs text-muted">Separate words or phrases with commas or new lines. One matching topic is enough. This won’t add paid searches.</span>
              </label>
            )}
            {error && <p role="alert" className="text-xs text-danger">{error}</p>}
          </div>
        )}
        <ErrorNote error={save.error} />
      </DialogBody>
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-line bg-header px-4 py-3">
        <div role="status" aria-live="polite" className="text-xs text-muted">
          <p className="font-medium text-fg">Preview across all stored posts</p>
          {error ? "Check your topics to preview." : typing || preview.isPending ? "Checking…" : preview.isError ? (
            <ErrorNote error={preview.error} />
          ) : (
            <p className="mt-0.5 tabular-nums">
              {formatCount(preview.data.total)} relevant · {formatCount(preview.data.possible)} name only · {formatCount(preview.data.hidden - preview.data.possible)} hidden
            </p>
          )}
        </div>
        {changes && (
          <button type="button" className="min-h-11 text-xs font-medium text-accent hover:underline md:min-h-8"
            aria-pressed={showChanges} onClick={() => setShowChanges(!showChanges)}>
            {showChanges ? "Edit matching" : "See examples"}
          </button>
        )}
        <div className="ml-auto flex gap-2">
          <Button size="sm" variant="ghost" onClick={onClose}>{canEdit ? "Cancel" : "Close"}</Button>
          {canEdit && (
            <Button size="sm" variant="primary" onClick={() => save.mutate(draft)} disabled={!!error || save.isPending}>
              {save.isPending ? "Saving…" : "Save matching"}
            </Button>
          )}
        </div>
      </div>
    </>
  );
}

function Changes({ preview }: { preview: SocialMatchingPreview }) {
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted">These are the latest posts that would move. Existing rules and individual decisions still apply.</p>
      {(["relevant", "possible"] as const).map((status) => {
        const count = status === "relevant" ? preview.added : preview.removed;
        if (!count) return null;
        return (
          <section key={status}>
            <h3 className="mb-1 text-sm font-medium">
              {formatCount(count)} {count === 1 ? "post" : "posts"} would move to {status === "relevant" ? "Relevant" : "Name only"}
            </h3>
            <ul className="divide-y divide-line">
              {preview.examples.filter((post) => post.status === status).map((post) => (
                <li key={post.id} className="space-y-1 py-2">
                  <p className="text-xs text-muted [overflow-wrap:anywhere]">{networks[post.network].title} · {status === "relevant" ? "New match" : "Previous match"} · {post.reason}</p>
                  <p dir="auto" className="text-sm [overflow-wrap:anywhere]">{post.text || "No post text available"}</p>
                </li>
              ))}
            </ul>
          </section>
        );
      })}
    </div>
  );
}
