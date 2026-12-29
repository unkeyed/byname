import type { SitePage } from "./site";

export type GuideGroup = "cost" | "alternatives" | "blog";

export interface Guide extends SitePage {
  group: GuideGroup;
  /** Short name for the comparison directory. */
  product?: string;
  diagram?: "trend" | "terminal" | "link";
}

export const guides: Guide[] = [
  {
    path: "/cost",
    title: "What does Byname cost?",
    metaTitle: "Byname pricing · Hosting and AI provider costs",
    description:
      "Byname is free and open source. See what you pay for hosting and provider calls, including a sample check that cost $2.96 for 390 answers.",
    group: "cost",
    updated: "2026-12-19",
  },
  {
    path: "/alternatives",
    title: "Compare Byname",
    metaTitle: "Byname alternatives · Compare six AI visibility trackers",
    description:
      "Compare Byname with ByDefault, Peec AI, Profound, OtterlyAI, Semrush and Ahrefs Brand Radar on AI coverage, setup and pricing.",
    group: "alternatives",
    updated: "2026-12-06",
  },
  {
    path: "/alternatives/bydefault",
    product: "ByDefault.so",
    title: "What are the best ByDefault.so alternatives?",
    metaTitle: "ByDefault.so alternatives for AI visibility · Byname",
    description:
      "Compare ByDefault’s daily checks, crawler logs and article writer with Byname, Peec AI, Semrush and Notra.",
    group: "alternatives",
    updated: "2026-12-19",
  },
  {
    path: "/alternatives/peec-ai",
    product: "Peec AI",
    title: "Byname and Peec AI",
    metaTitle: "Byname vs. Peec AI · AI visibility tracking and pricing",
    description:
      "Compare Peec’s daily prompt tracking, sentiment analysis and reports for marketing teams with Byname’s scheduled checks.",
    group: "alternatives",
    updated: "2026-11-26",
  },
  {
    path: "/alternatives/profound",
    product: "Profound",
    title: "Byname and Profound",
    metaTitle: "Byname vs. Profound · AI visibility for teams",
    description:
      "See how Profound’s enterprise plans, prompt research and content agents compare with running Byname on your own server.",
    group: "alternatives",
    updated: "2026-11-26",
  },
  {
    path: "/alternatives/otterly",
    product: "OtterlyAI",
    title: "Byname and OtterlyAI",
    metaTitle: "Byname vs. OtterlyAI · AI monitoring for multiple brands",
    description:
      "Compare OtterlyAI’s workspace plans and content audits with tracking several brands on one Byname install.",
    group: "alternatives",
    updated: "2026-11-26",
  },
  {
    path: "/alternatives/semrush",
    product: "Semrush AI Visibility",
    title: "Byname and Semrush AI Visibility",
    metaTitle: "Byname vs. Semrush AI Visibility Toolkit",
    description:
      "Weigh the AI Visibility Toolkit’s prompt research and site audits against Byname’s tracking and search integrations.",
    group: "alternatives",
    updated: "2026-11-26",
  },
  {
    path: "/alternatives/ahrefs",
    product: "Ahrefs Brand Radar",
    title: "Byname and Ahrefs Brand Radar",
    metaTitle: "Byname vs. Ahrefs Brand Radar · AI visibility tracking",
    description:
      "Explore the difference between measuring visibility across Ahrefs’ prompt index and checking your own buyer questions.",
    group: "alternatives",
    updated: "2026-11-26",
  },
  {
    path: "/blog",
    title: "The Byname blog",
    cardLines: ["The Byname", "blog."],
    metaTitle: "Byname blog · AI recommendations, search and social",
    description: "Practical guides to tracking AI recommendations, search traffic and public mentions, with examples for developer tools startups.",
    group: "blog",
  },
  {
    path: "/blog/seo-social-and-ai-visibility",
    diagram: "trend",
    cardLines: ["SEO, social and", "AI visibility", "in one place"],
    title: "What tool tracks SEO, social and AI visibility in one place?",
    metaTitle: "Track SEO, social and AI visibility together · Byname",
    description:
      "Follow your brand across AI answers, Google and Bing search results, and public posts on seven social networks.",
    group: "blog",
    date: "2026-11-26",
    updated: "2026-12-19",
  },
  {
    path: "/blog/developer-tools-startup",
    diagram: "terminal",
    cardLines: ["What AI assistants", "say about your", "developer tool"],
    title: "How can a developer tools startup see what AI assistants say about it?",
    metaTitle: "AI visibility for developer tools startups · Byname",
    description:
      "Check the models behind Claude Code and Codex CLI, then use MCP to read the answers from your own coding agent.",
    group: "blog",
    date: "2026-11-26",
    updated: "2026-12-19",
  },
  {
    path: "/blog/recommended-by-chatgpt",
    diagram: "link",
    cardLines: ["How to get", "recommended", "by ChatGPT"],
    title: "How do I get my product recommended by ChatGPT?",
    description:
      "Start with a buyer’s question, publish a page that answers it and see whether later responses cite your work.",
    group: "blog",
    date: "2026-11-26",
    updated: "2026-12-19",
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
