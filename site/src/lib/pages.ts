import { allDocs, description, title, type Doc } from "./docs";
import { guides } from "./reading";
import { docsIndex, home, type SitePage } from "./site";

// Short headings such as "Social" lose their context outside the docs.
const topics: Record<string, string> = {
  "self-hosting": "Self-host Byname with Docker Compose and Postgres",
  "deploy-unkey": "Deploy Byname on Unkey Compute",
  configuration: "Environment variables and configuration",
  "sign-in": "Sign-in methods, invitations and team roles",
  "engines/surfaces": "Supported AI apps and answer accuracy labels",
  scores: "How Byname scores AI mentions and citations",
  "other-brands": "Track competitors in AI answers",
  handled: "Do AI answers cite your new page?",
  search: "Google Search Console and Bing Webmaster Tools",
  changes: "Measure how page edits affect Google traffic",
  crawlers: "Track AI crawler visits in request logs",
  social: "Track brand mentions on seven social networks",
  "engines/treg": "Connect Treg and check AI costs",
  "engines/scraping-providers": "Use DataForSEO, cloro or SerpApi",
  "engines/model-providers": "Connect AI model providers with your own keys",
  "engines/gateways": "Use an OpenAI-compatible gateway",
  agents: "Connect agents with MCP or the REST API",
  notifications: "Set up email, Slack and webhook alerts",
  "mcp-server": "Grade your MCP server and its tool definitions",
};

export function docPage(doc: Doc): SitePage {
  const path = `/docs/${doc.id}`;
  const heading = title(doc);
  const topic = topics[doc.id] ?? heading;
  return {
    path,
    group: "docs",
    title: heading,
    cardTitle: topic,
    metaTitle: `${topic} · ${topic.includes("Byname") ? "Docs" : "Byname docs"}`,
    description: description(doc),
    markdown: `${path}.md`,
  };
}

// The sitemap and the prerendered social cards cover the same public URLs.
export async function allPages(): Promise<SitePage[]> {
  return [home, docsIndex, ...guides, ...(await allDocs()).map(docPage)];
}
