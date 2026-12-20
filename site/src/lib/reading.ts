// Pages outside the docs: cost, alternatives, and posts. The sitemap,
// llms.txt and the indexes all read this list.
export type GuideGroup = "cost" | "alternatives" | "blog";

export type Guide = {
  path: string;
  title: string;
  description: string;
  group: GuideGroup;
  /** Set on posts. */
  date?: string;
  /** Short name for the comparison directory. */
  product?: string;
};

export const guides: Guide[] = [
  {
    path: "/cost",
    title: "What Byname costs",
    description:
      "Byname is free and open source. You pay your own AI provider calls. One check of 390 answers cost $2.96.",
    group: "cost",
  },
  {
    path: "/alternatives",
    title: "Alternatives",
    description:
      "Fair notes on ByDefault, Peec AI, Profound, OtterlyAI, Semrush's AI Visibility Toolkit, and Ahrefs Brand Radar, and where Byname differs.",
    group: "alternatives",
  },
  {
    path: "/alternatives/bydefault",
    product: "ByDefault.so",
    title: "ByDefault.so alternatives",
    description:
      "Compare ByDefault’s daily checks, crawler logs and article writer with Byname, Peec AI, Semrush and Notra.",
    group: "alternatives",
  },
  {
    path: "/alternatives/peec-ai",
    product: "Peec AI",
    title: "Byname and Peec AI",
    description:
      "Compare Peec’s daily prompt tracking, sentiment analysis and reports for marketing teams with Byname’s scheduled checks.",
    group: "alternatives",
  },
  {
    path: "/alternatives/profound",
    product: "Profound",
    title: "Byname and Profound",
    description:
      "See how Profound’s enterprise plans, prompt research and content agents compare with running Byname on your own server.",
    group: "alternatives",
  },
  {
    path: "/alternatives/otterly",
    product: "OtterlyAI",
    title: "Byname and OtterlyAI",
    description:
      "Compare OtterlyAI’s workspace plans and content audits with tracking several brands on one Byname install.",
    group: "alternatives",
  },
  {
    path: "/alternatives/semrush",
    product: "Semrush AI Visibility",
    title: "Byname and Semrush AI Visibility",
    description:
      "Weigh the AI Visibility Toolkit’s prompt research and site audits against Byname’s tracking and search integrations.",
    group: "alternatives",
  },
  {
    path: "/alternatives/ahrefs",
    product: "Ahrefs Brand Radar",
    title: "Byname and Ahrefs Brand Radar",
    description:
      "Explore the difference between measuring visibility across Ahrefs’ prompt index and checking your own buyer questions.",
    group: "alternatives",
  },
  {
    path: "/blog",
    title: "Posts",
    description: "Notes on AI visibility, search, social, and what a developer tools startup can measure.",
    group: "blog",
  },
  {
    path: "/blog/seo-social-and-ai-visibility",
    title: "What tool tracks SEO, social and AI visibility in one place?",
    description:
      "Follow your brand across AI answers, Google and Bing search results, and public posts on seven social networks.",
    group: "blog",
    date: "2026-11-26",
  },
  {
    path: "/blog/developer-tools-startup",
    title: "How can a developer tools startup see what AI assistants say about it?",
    description:
      "Check the models behind Claude Code and Codex CLI, then use MCP to read the answers from your own coding agent.",
    group: "blog",
    date: "2026-11-26",
  },
  {
    path: "/blog/recommended-by-chatgpt",
    title: "How do I get my product recommended by ChatGPT?",
    description:
      "Start with a buyer’s question, publish a page that answers it and see whether later responses cite your work.",
    group: "blog",
    date: "2026-11-26",
  },
];

export function guide(path: string): Guide {
  const found = guides.find((g) => g.path === path);
  if (!found) throw new Error(`no guide for ${path}`);
  return found;
}

/** Comparison pages, or posts, without the hub. */
export function childGuides(group: Exclude<GuideGroup, "cost">): Guide[] {
  return guides.filter((g) => g.group === group && g.path !== `/${group}`);
}

/** Display the publication day as written, regardless of the server's timezone. */
export function written(iso: string) {
  return new Date(iso).toLocaleDateString("en-US", { dateStyle: "long", timeZone: "UTC" });
}
