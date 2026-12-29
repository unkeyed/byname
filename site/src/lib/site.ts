export const origin = "https://byname.dev";
export const repo = "https://github.com/unkeyed/byname";

// Social cards default to the page title. Use cardLines to keep a name or
// phrase together. The last line gets the same blue emphasis as the site.
export interface SitePage {
  path: string;
  group: "home" | "docs" | "blog" | "cost" | "alternatives";
  title: string;
  cardLines?: [string, string, ...string[]];
  section?: string;
  metaTitle?: string;
  description: string;
  markdown?: string;
  date?: string;
  updated?: string;
}

export const home: SitePage = {
  path: "/",
  group: "home",
  title: "Trace every AI mention.",
  metaTitle: "Byname · Open source AI visibility tracker for AEO and GEO",
  description: "Track when ChatGPT, Google AI Mode and other AI apps recommend your product, who ranks ahead of you and which pages they cite. Self-hosted and MIT licensed.",
  markdown: "/index.md",
};

export const docsIndex: SitePage = {
  path: "/docs/",
  group: "docs",
  title: "Byname docs",
  cardLines: ["Byname", "docs."],
  metaTitle: "Byname docs · Setup, AI visibility reports and integrations",
  description: "Self-host Byname, connect AI providers, read your visibility reports and set up search, social monitoring, notifications and MCP clients.",
};

// The docs sidebar, in reading order. scripts/check-docs.mjs fails the build
// when a file under docs/ is missing here or a listed page does not exist.
export const sections = [
  { title: "Get started", pages: ["self-hosting", "deploy-unkey", "configuration", "sign-in"] },
  { title: "AI answers", pages: ["engines/surfaces", "scores", "other-brands", "handled"] },
  { title: "Search and social", pages: ["search", "changes", "crawlers", "social"] },
  { title: "Providers", pages: ["engines/treg", "engines/scraping-providers", "engines/model-providers", "engines/gateways"] },
  { title: "Integrations", pages: ["agents", "notifications", "mcp-server"] },
];

// Short sidebar labels where a page's title is long.
export const labels: Record<string, string> = {
  "self-hosting": "Self-host",
  "deploy-unkey": "Deploy on Unkey",
  agents: "Agents and API keys",
  "mcp-server": "MCP checker",
  "engines/surfaces": "AI apps and accuracy labels",
};
