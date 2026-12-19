type Page = { label: string; group?: string; description?: string };

/** Keep the navigation order within each group of matches. Enter picks the first page. */
export function searchPages<T extends Page>(pages: T[], query: string, section = ""): T[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return pages;
  const direct: T[] = [];
  const related: T[] = [];
  for (const page of pages) {
    const title = `${page.group ?? ""} ${page.label}`.toLowerCase();
    if (words.every((word) => title.includes(word))) direct.push(page);
    else {
      const context = `${section} ${page.description ?? ""}`.toLowerCase();
      if (words.every((word) => title.includes(word) || context.includes(word))) related.push(page);
    }
  }
  return [...direct, ...related];
}
