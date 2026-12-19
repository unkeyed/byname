import type { Change } from "../../api";

type SearchableChange = Pick<Change, "url" | "pr_title" | "pr_number" | "notes" | "verdict">;

/** An interim reading isn't a final verdict. Keep it in progress until the verdict arrives. */
export function filterChanges<T extends SearchableChange>(changes: T[], query: string, result: string): T[] {
  const search = query.trim().toLowerCase();
  return changes.filter((change) => {
    if (result && (change.verdict ?? "pending") !== result) return false;
    if (!search) return true;
    const number = change.pr_number ? `#${change.pr_number}` : "";
    return [change.url, change.pr_title, number, change.notes].some((value) => value.toLowerCase().includes(search));
  });
}
