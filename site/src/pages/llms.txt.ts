import type { APIRoute } from "astro";
import { allDocs, description, title, textHeaders } from "../lib/docs";
import { guides } from "../lib/reading";
import { origin, repo, sections } from "../lib/site";

// /llms.txt (https://llmstxt.org): what Byname is and where each doc's
// Markdown lives, for language models and agents.
export const GET: APIRoute = async () => {
  const docs = await allDocs();
  const byId = new Map(docs.map((d) => [d.id, d]));
  const lines = [
    "# Byname: open source AI visibility tracker (AEO / GEO)",
    "",
    "> Byname is an open source AI visibility tracker (AEO / GEO) you host yourself. It asks your buyers’ questions in 12 AI apps on a schedule, including ChatGPT, Google AI Mode and the models behind coding agents. Each answer records the brands named, their positions, the links and the cost.",
    "",
    "This week compares the latest scores with your normal range. In AI answers, review missed questions, read cited sources, create a writing brief and track whether later answers link to a page you published. In Search, inspect Google and Bing traffic separately, compare changed pages with untouched pages and see which AI crawlers fetched your site. In Social, review mentions across seven networks. Only relevant posts count in reports and digests.",
    "",
    "Each brand has its own settings, results and MCP server. Agents use OAuth over MCP or scoped API keys with the REST API. The team shares one install and one set of provider keys. Byname runs as one container with Postgres, is MIT licensed and is provided by Unkey.",
    "",
    `To deploy Byname on Unkey with a coding agent, add Unkey's MCP server (\`claude mcp add --transport http unkey https://mcp.unkey.com\`) and follow the prompt at ${origin}/deploy-prompt.md.`,
    "",
  ];
  lines.push("## Cost, alternatives, and posts", "");
  for (const g of guides) lines.push(`- [${g.title}](${origin}${g.path}): ${g.description}`);
  lines.push("");
  for (const s of sections) {
    lines.push(`## ${s.title === "Get started" ? "Docs" : s.title}`, "");
    for (const id of s.pages) {
      const d = byId.get(id)!;
      lines.push(`- [${title(d)}](${origin}/docs/${id}.md): ${description(d)}`);
    }
    lines.push("");
  }
  lines.push(
    "## Optional",
    "",
    `- [Deploy Byname on Unkey](${origin}/deploy-prompt.md): The prompt a coding agent follows to deploy Byname through Unkey's MCP server.`,
    `- [Full documentation](${origin}/llms-full.txt): Every doc above in one Markdown file.`,
    `- [Source code](${repo}): The Go server, React UI, and these docs.`,
    `- [OpenAPI spec](${repo}/blob/main/internal/httpapi/openapi.yaml): Every REST route. A running Byname also serves it at /v1/openapi.yaml.`,
    "",
  );
  return new Response(lines.join("\n"), { headers: textHeaders });
};
