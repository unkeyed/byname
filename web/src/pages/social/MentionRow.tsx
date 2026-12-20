import { useRef, useState } from "react";
import { Link } from "react-router";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, type SocialDecision, type SocialFilterKind, type SocialMention, type SocialSettings } from "../../api";
import { useToast } from "../../components/Toaster";
import { keys, useSocialMentions } from "../../queries";
import { Button, cx, ErrorNote, Icon, inputClass, Pending, RelativeTime } from "../../ui";
import { MatchingDialog } from "./Matching";
import { authorLabel, engagementParts, filtersPath, formatCount, leftOutPath, mentionDateSource, NetworkMark, networks, postLink } from "./model";

type Props = {
  m: SocialMention;
  settings: SocialSettings;
  canEdit: boolean;
  busy: boolean;
  selected?: boolean;
  onSelect: (checked: boolean) => void;
  onReview: (decision: SocialDecision) => void;
};

export function MentionRow({ m, settings, canEdit, busy, selected, onSelect, onReview }: Props) {
  const [filter, setFilter] = useState<string | null>(null);
  const [expanded, setExpanded] = useState(false);
  const text = useRef<HTMLParagraphElement>(null);
  const link = postLink(m);
  const parts = engagementParts(m.network, m.engagement);
  const author = authorLabel(m.network, m.author_handle, m.author_name);
  const dateSource = mentionDateSource(m);
  const excluded = !!(m.left_out_as || m.filtered_by);
  const selecting = selected !== undefined;
  const more = m.text.length > 440 || m.text.split("\n").length > 6;
  const excerpt = more && !expanded ? m.text.split("\n").slice(0, 6).join("\n").slice(0, 440).trimEnd() + "…" : m.text;
  const selectedText = () => {
    const selection = window.getSelection();
    if (!selection?.rangeCount || !text.current?.contains(selection.getRangeAt(0).commonAncestorContainer)) return "";
    return selection.toString().replace(/\s+/g, " ").trim().slice(0, 100);
  };

  return (
    <li className={cx("flex items-start gap-2.5 px-4 py-4 sm:gap-3", selected && "bg-accent-soft/50")}>
      {selecting && !excluded && (
        <label className="flex size-8 shrink-0 items-center justify-center">
          <input type="checkbox" aria-label={`Select post by ${author}`} checked={selected} onChange={(e) => onSelect(e.target.checked)} />
        </label>
      )}
      <NetworkMark network={m.network} className={cx("size-8", selecting && "max-sm:hidden")} />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs">
          <span className="text-sm font-semibold [overflow-wrap:anywhere]">{author}</span>
          {m.author_name && !networks[m.network].byName && m.author_handle && <span className="text-muted [overflow-wrap:anywhere]">{m.author_name}</span>}
          {m.subreddit && <span className="text-muted">r/{m.subreddit}</span>}
          <span className="text-faint" title={dateSource === "Estimated" ? "The network gave only an approximate date." : undefined}>
            {dateSource === "First seen" && <span title="Reddit did not provide a posting date.">First seen </span>}
            <RelativeTime iso={m.posted_at} />{dateSource === "Estimated" && " (approx.)"}
          </span>
          <span className={cx("rounded-inner px-1.5 py-0.5 text-xs [overflow-wrap:anywhere] sm:ml-auto", m.hidden ? "bg-subtle text-muted" : "bg-accent-soft text-accent")}>
            {m.filtered_by && !m.left_out_as && "Filter · "}{m.reason}
          </span>
        </div>
        <p ref={text} dir="auto" className="mt-1 max-w-[86ch] text-sm leading-relaxed whitespace-pre-line [overflow-wrap:anywhere]">
          {excerpt || "No post text available"}
        </p>
        {more && <button type="button" className="min-h-11 text-xs font-medium text-accent hover:underline md:min-h-6" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>{expanded ? "Show less" : "Read more"}</button>}
        <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted">
          <a href={link.href} target="_blank" rel="noreferrer" className="inline-flex min-h-11 items-center gap-1 font-medium text-accent hover:underline md:min-h-8">
            {link.label}<Icon name="external" className="size-3" />
          </a>
          {!!parts.length && <span className="tabular-nums">{parts.join(" · ")}</span>}
          {canEdit && !selecting && (
            <div className="-ml-2.5 flex flex-wrap items-center sm:ml-auto">
              {excluded ? (
                <Link className="inline-flex min-h-11 items-center gap-1 pl-2.5 font-medium text-muted hover:underline md:min-h-8" to={m.left_out_as ? leftOutPath : filtersPath}>
                  {m.left_out_as ? "Manage accounts" : "Manage filters"} <Icon name="right" className="size-3" />
                </Link>
              ) : (
                <>
                  {m.decision !== "auto" && (
                    <Button size="sm" variant="ghost" onClick={() => onReview("auto")} disabled={busy}>
                      <Icon name="reset" className="size-3.5" />Reset
                    </Button>
                  )}
                  {m.status !== "relevant" && (
                    <Button size="sm" variant="ghost" className="text-accent" onClick={() => onReview("keep")} disabled={busy}>
                      <Icon name="check" className="size-3.5" />Keep
                    </Button>
                  )}
                  {m.status !== "hidden" && (
                    <Button size="sm" variant="ghost" disabled={busy} onClick={() => onReview("hide")}>
                      <Icon name="x" className="size-3.5" />{m.status === "relevant" ? "Not relevant" : "Hide"}
                    </Button>
                  )}
                  <Button size="sm" variant="ghost" disabled={busy} aria-expanded={filter !== null} onClick={() => setFilter(filter === null ? selectedText() : null)}>
                    <Icon name="filter" className="size-3.5" />Filter similar
                  </Button>
                </>
              )}
            </div>
          )}
        </div>
        {canEdit && !selecting && filter !== null && (
          <PostRules m={m} settings={settings} initial={filter} onClose={() => setFilter(null)} />
        )}
      </div>
    </li>
  );
}

type Exclusion = { kind: SocialFilterKind | "account"; value: string };

/** Individual decisions never silently create rules for other posts. */
function PostRules({ m, settings, initial, onClose }: { m: SocialMention; settings: SocialSettings; initial: string; onClose: () => void }) {
  const [topic, setTopic] = useState(initial);
  const [tuning, setTuning] = useState(false);
  const [exclusion, setExclusion] = useState<Exclusion | null>(null);
  const value = topic.trim().replace(/\s+/g, " ");
  if (exclusion) return <ExclusionPreview m={m} rule={exclusion} back={() => setExclusion(null)} onClose={onClose} />;
  return (
    <div className="mt-2 space-y-3 rounded-surface border border-line bg-header p-3">
      <label className="block text-xs font-medium text-muted">
        Word or phrase from this post
        <input className={cx(inputClass, "mt-1")} value={topic} maxLength={100} autoFocus spellCheck={false} onChange={(e) => setTopic(e.target.value)} placeholder="Type a word or phrase" />
      </label>
      <div className="flex flex-wrap items-center gap-2">
        {settings.matching.mode !== "all" && (
          <Button size="sm" disabled={value.length < 2 || value.length > 80} onClick={() => setTuning(true)} aria-haspopup="dialog">
            <Icon name="plus" className="size-3.5" />Add as a topic
          </Button>
        )}
        <Button size="sm" disabled={value.length < 2} onClick={() => setExclusion({ kind: "topic", value })}>
          Exclude phrase
        </Button>
        {m.subreddit && (
          <Button size="sm" onClick={() => setExclusion({ kind: "subreddit", value: m.subreddit })}>Exclude r/{m.subreddit}</Button>
        )}
        {m.author_handle && (
          <Button size="sm" onClick={() => setExclusion({ kind: "account", value: m.author_handle })}>
            <span className="truncate">Hide {authorLabel(m.network, m.author_handle, m.author_name)} on {networks[m.network].title}</span>
          </Button>
        )}
        <Button size="sm" variant="ghost" onClick={onClose}>Cancel</Button>
      </div>
      <p className="text-xs text-muted">Preview the effect before saving. Rules cover past and future posts for your whole team.</p>
      <MatchingDialog matching={settings.matching} open={tuning} initial={value} onClose={() => setTuning(false)} />
    </div>
  );
}

function ExclusionPreview({ m, rule, back, onClose }: {
  m: SocialMention; rule: Exclusion; back: () => void; onClose: () => void;
}) {
  const { kind, value } = rule;
  const toast = useToast();
  const qc = useQueryClient();
  const query = kind === "account" ? { network: m.network, author: value } : { [kind]: value };
  const posts = useSocialMentions({ ...query, limit: 2 });
  // Changing a positive rule in place could bring back unrelated posts.
  // Let the settings editor handle that case explicitly.
  const filters = useQuery({ queryKey: keys.socialFilters, queryFn: api.social.filters, enabled: kind !== "account" });
  const existing = filters.data?.find((f) => f.kind === kind && f.value === value.toLowerCase());
  const save = useMutation({
    mutationFn: async () => {
      if (kind === "account") await api.social.leaveOut({ network: m.network, handle: value, label: "Hidden accounts" });
      else await api.social.addFilter({ kind, mode: "leave_out", value });
    },
    onSuccess: () => {
      toast("Exclusion saved. You can remove it in Social settings.");
      onClose();
      void qc.invalidateQueries({ queryKey: keys.social });
    },
  });
  const name = kind === "account" ? `${authorLabel(m.network, value, m.author_name)} on ${networks[m.network].title}`
    : kind === "subreddit" ? `r/${value}` : `“${value}”`;
  const list = posts.data;
  const ready = !!list && (kind === "account" || filters.isSuccess) && !existing;
  const impact = list && [
    list.total && `${formatCount(list.total)} relevant ${list.total === 1 ? "post" : "posts"}`,
    list.possible && `${formatCount(list.possible)} name-only ${list.possible === 1 ? "match" : "matches"}`,
  ].filter(Boolean).join(" and ");
  return (
    <div className="mt-2 space-y-3 rounded-surface border border-line bg-header p-3">
      <h3 className="text-sm font-medium [overflow-wrap:anywhere]">Exclude {name}?</h3>
      {existing ? (
        <p className="text-sm">
          {existing.mode === "only" ? "This is a required match. Changing it here could also bring back other posts." : "This exclusion already exists."}{" "}
          <Link to={filtersPath} className="text-accent underline">Manage filters</Link>
        </p>
      ) : posts.isPending || (kind !== "account" && filters.isPending) ? <Pending /> : ready ? (
        <>
          <p className="text-sm" role="status">
            {impact ? <>This will hide <strong>{impact}</strong> across all dates.</> : "No posts would move today."} The rule also applies to future posts.
          </p>
          {list.mentions.length > 0 && (
            <ul aria-label="Relevant posts that would be hidden" className="space-y-2 text-xs text-muted">
              {list.mentions.map((item) => (
                <li key={item.id} className="line-clamp-2 [overflow-wrap:anywhere]">
                  <span className="font-medium text-fg">{networks[item.network].title} · </span>
                  {item.text || item.reason}
                </li>
              ))}
            </ul>
          )}
        </>
      ) : <ErrorNote error={posts.error ?? filters.error} />}
      <div className="flex flex-wrap items-center gap-2">
        {ready && <Button size="sm" variant="primary" onClick={() => save.mutate()} disabled={save.isPending}>Save exclusion</Button>}
        <Button size="sm" onClick={back} disabled={save.isPending}>Back</Button>
        <Button size="sm" variant="ghost" onClick={onClose} disabled={save.isPending}>Cancel</Button>
      </div>
      <ErrorNote error={save.error} />
    </div>
  );
}
