import { allDocs, description, sectionOf, title, type Doc } from "./docs";
import { guides } from "./reading";
import type { Report } from "./screenshots";
import { docsIndex, home, type SitePage } from "./site";

// A short heading such as "Social" needs context outside the docs. Keep
// the card copy and the example shown on the guide together.
interface Topic {
  lines: NonNullable<SitePage["cardLines"]>;
  searchTitle?: string;
  report?: Report;
}

const topics: Record<string, Topic> = {
  "self-hosting": { lines: ["Self-host Byname", "with Docker Compose", "and Postgres"] },
  "deploy-unkey": { lines: ["Deploy Byname", "on Unkey Compute"] },
  configuration: { lines: ["Environment", "variables and", "configuration"] },
  "sign-in": { lines: ["Sign-in methods,", "invitations and", "team roles"] },
  "engines/surfaces": { lines: ["Supported AI apps", "and answer", "accuracy labels"] },
  scores: { lines: ["How Byname", "scores AI mentions", "and citations"], report: "this-week" },
  "other-brands": { lines: ["Track competitors", "in AI answers"] },
  handled: { lines: ["Do AI answers", "cite your new page?"], report: "handled" },
  search: { lines: ["Search traffic", "from Google", "and Bing"], searchTitle: "Google Search Console and Bing Webmaster Tools", report: "traffic" },
  changes: { lines: ["Measure how", "page edits affect", "Google traffic"], report: "changes" },
  crawlers: { lines: ["Track visits by", "AI crawlers in", "request logs"], searchTitle: "Track AI crawler visits in request logs", report: "crawlers" },
  social: { lines: ["Track brand", "mentions on seven", "social networks"], report: "social" },
  "engines/treg": { lines: ["Connect Treg", "and check AI costs"] },
  "engines/scraping-providers": { lines: ["Use DataForSEO,", "cloro or SerpApi"] },
  "engines/model-providers": { lines: ["Connect AI model", "providers with", "your own keys"] },
  "engines/gateways": { lines: ["Use an", "OpenAI-compatible", "gateway"] },
  agents: { lines: ["Connect agents", "with MCP or", "the REST API"] },
  notifications: { lines: ["Set up email,", "Slack and", "webhook alerts"] },
  "mcp-server": { lines: ["Grade your MCP", "server and its", "tool definitions"] },
};

export function docPage(doc: Doc): SitePage & { report?: Report } {
  const path = `/docs/${doc.id}`;
  const heading = title(doc);
  const topic = topics[doc.id];
  const subject = topic?.searchTitle ?? topic?.lines.join(" ") ?? heading;
  return {
    path,
    group: "docs",
    title: heading,
    cardLines: topic?.lines,
    report: topic?.report,
    section: sectionOf(doc.id),
    metaTitle: `${subject} · ${subject.includes("Byname") ? "Docs" : "Byname docs"}`,
    description: description(doc),
    markdown: `${path}.md`,
  };
}

// The sitemap and the prerendered social cards cover the same public URLs.
export async function allPages(): Promise<SitePage[]> {
  return [home, docsIndex, ...guides, ...(await allDocs()).map(docPage)];
}
