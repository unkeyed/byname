import type { APIRoute } from "astro";
import { markdownHeaders } from "../lib/docs";
import { questions } from "../lib/home";
import { home, origin, repo } from "../lib/site";

// A concise text edition of the landing page, separate from the site index.
export const GET: APIRoute = () => {
  const lines = [
    `# Byname · ${home.title}`,
    "",
    `> ${home.description}`,
    "",
    ...questions.flatMap(({ q, a, href, label }) => [
      `## ${q}`, "", a, "", `[${label}](${origin}${href})`, "",
    ]),
    "## Explore Byname",
    "",
    `- [Product tour](${origin}/#tour)`,
    `- [Compare alternatives](${origin}/alternatives)`,
    `- [Connect an agent over MCP](${origin}/docs/agents.md)`,
    `- [Run Byname with Docker Compose](${origin}/docs/self-hosting.md)`,
    `- [Deploy on Unkey](${origin}/docs/deploy-unkey.md)`,
    `- [Documentation index](${origin}/llms.txt)`,
    `- [Source code and MIT license](${repo})`,
    "",
  ];
  return new Response(lines.join("\n"), {
    headers: { ...markdownHeaders, Link: `<${origin}/>; rel="canonical"` },
  });
};
