import type { CrawlerPurpose, CrawlerSummary } from "../../api";

/** User first: it is the one tied to a real person asking an AI app. */
export const purposes: { id: CrawlerPurpose; label: string; hint: string; color: string }[] = [
  { id: "user", label: "Fetched for a person's question", hint: "An AI app fetched the page live because someone asked it something.", color: "var(--series-1)" },
  { id: "search", label: "Search index", hint: "A crawler that builds the index an AI app searches before it answers.", color: "var(--series-3)" },
  { id: "training", label: "Training", hint: "A crawler that collects pages to train models.", color: "var(--series-7)" },
];

export const purposeLabel = (p: CrawlerPurpose) => purposes.find((x) => x.id === p)!.label;

/** Days the page offers; the server keeps 90. */
export const spans = [
  { id: "7", label: "7 days" },
  { id: "28", label: "28 days" },
  { id: "90", label: "90 days" },
] as const;

export type ReceivingState = "waiting" | "no_ai" | "receiving";

/** Whether logs arrive, and whether any came from an AI crawler. */
export function receiving(s: CrawlerSummary): ReceivingState {
  if (!s.status.last_received_at) return "waiting";
  return s.crawlers.length === 0 ? "no_ai" : "receiving";
}

/** The change from the period before as a signed percentage, or null when there is nothing to compare with. */
export function trend(hits: number, previous: number): string | null {
  if (previous === 0) return hits === 0 ? null : "new";
  const pct = Math.round(((hits - previous) / previous) * 100);
  return `${pct > 0 ? "+" : ""}${pct}%`;
}

export type Platform = "drain" | "vercel" | "netlify" | "cloudflare-logpush" | "cloudflare-worker" | "vector" | "nextjs" | "express";

export const platforms: { id: Platform; label: string }[] = [
  { id: "drain", label: "Any log drain" },
  { id: "vercel", label: "Vercel" },
  { id: "netlify", label: "Netlify" },
  { id: "cloudflare-logpush", label: "Cloudflare Logpush" },
  { id: "cloudflare-worker", label: "Cloudflare Worker" },
  { id: "vector", label: "nginx or Apache, with Vector" },
  { id: "nextjs", label: "Next.js middleware" },
  { id: "express", label: "Node or Express" },
];

export interface SnippetInput {
  /** The ingest URL without the token. */
  url: string;
  /** The token, only right after an admin created it; otherwise a placeholder is shown. */
  token?: string;
  /** The server's MatchPattern. */
  pattern: string;
}

export interface Snippet {
  steps: string[];
  code: string;
  label: string;
}

export const tokenPlaceholder = "YOUR_INGEST_TOKEN";

/** The exact steps and code for one platform, with the ingest URL and the user agent pattern filled in. */
export function snippet(p: Platform, { url, token, pattern }: SnippetInput): Snippet {
  const tok = token ?? tokenPlaceholder;
  const withToken = `${url}?token=${tok}`;
  const env = "BYNAME_CRAWLER_TOKEN";
  const post = (body: string, indent: string) =>
    [
      `fetch(${JSON.stringify(url)}, {`,
      `  method: "POST",`,
      `  headers: { Authorization: \`Bearer \${process.env.${env}}\`, "Content-Type": "application/json" },`,
      `  body: JSON.stringify(${body}),`,
      `})`,
    ].join(`\n${indent}`);
  switch (p) {
    case "drain":
      return {
        steps: [
          "Point the drain at the URL below. It takes JSON arrays, one JSON object per line, or access log lines, gzipped or not.",
          "If the drain lets you add a header, you can send Authorization: Bearer <token> instead of the token in the URL.",
          "To try it, send a log file with curl.",
        ],
        label: "Ingest URL and a test with curl",
        code: `${withToken}\n\ncurl -X POST ${JSON.stringify(url)} \\\n  -H "Authorization: Bearer ${tok}" \\\n  --data-binary @access.log`,
      };
    case "vercel":
      return {
        steps: [
          "In Vercel, open Team Settings > Drains and add a drain for Logs.",
          "Pick the project, and the sources Static, Edge, Lambda and External.",
          "Choose a custom endpoint, format JSON or NDJSON, and paste this URL. Vercel tests it when you save.",
        ],
        label: "Endpoint URL",
        code: withToken,
      };
    case "netlify":
      return {
        steps: [
          "In Netlify, open Logs & metrics > Log drains and enable a log drain.",
          "Choose General HTTP endpoint, the log type Traffic logs, format JSON or NDJSON, and paste this URL.",
          "Leave Exclude PII off: the user agent is what tells an AI crawler from a person.",
        ],
        label: "Endpoint URL",
        code: withToken,
      };
    case "cloudflare-logpush":
      return {
        steps: [
          "Logpush to an HTTP endpoint needs a Cloudflare Enterprise plan. On other plans, use the Cloudflare Worker.",
          "Create a job for your zone's HTTP requests with these six fields. Byname drops every line that is not an AI crawler.",
        ],
        label: "Create the Logpush job",
        code: [
          `curl "https://api.cloudflare.com/client/v4/zones/$ZONE_ID/logpush/jobs" \\`,
          `  -H "Authorization: Bearer $CLOUDFLARE_API_TOKEN" -H "Content-Type: application/json" \\`,
          `  -d '${JSON.stringify({
            name: "byname-ai-crawlers",
            dataset: "http_requests",
            destination_conf: withToken,
            output_options: {
              field_names: ["ClientIP", "ClientRequestHost", "ClientRequestURI", "ClientRequestUserAgent", "EdgeResponseStatus", "EdgeStartTimestamp"],
              timestamp_format: "rfc3339",
            },
            enabled: true,
          })}'`,
        ].join("\n"),
      };
    case "cloudflare-worker":
      return {
        steps: [
          `Add a secret named ${env} to the Worker with the ingest token.`,
          "Deploy this Worker on your site's routes. It passes every request through and, for likely AI crawlers only, reports the request after the response is sent.",
        ],
        label: "worker.js",
        code: [
          `const AI = new RegExp(${JSON.stringify(pattern)}, "i");`,
          ``,
          `export default {`,
          `  async fetch(request, env, ctx) {`,
          `    const response = await fetch(request);`,
          `    const ua = request.headers.get("user-agent") ?? "";`,
          `    if (AI.test(ua)) {`,
          `      ctx.waitUntil(`,
          `        ${post(`{ timestamp: new Date().toISOString(), url: request.url, user_agent: ua, status: response.status, ip: request.headers.get("cf-connecting-ip") }`, "        ").replace(`process.env.${env}`, `env.${env}`)}.catch(() => {}),`,
          `      );`,
          `    }`,
          `    return response;`,
          `  },`,
          `};`,
        ].join("\n"),
      };
    case "vector":
      return {
        steps: [
          "Install Vector on the server, set BYNAME_CRAWLER_TOKEN in its environment, and add this to vector.toml.",
          "It reads the access log in the default combined format, keeps only likely AI crawler lines, and sends them gzipped.",
        ],
        label: "vector.toml",
        code: [
          `[sources.access_log]`,
          `type = "file"`,
          `include = ["/var/log/nginx/access.log"] # or /var/log/apache2/access.log`,
          ``,
          `[transforms.ai_crawlers]`,
          `type = "filter"`,
          `inputs = ["access_log"]`,
          `condition = '''match(string!(.message), r'(?i)${pattern}')'''`,
          ``,
          `[sinks.byname]`,
          `type = "http"`,
          `inputs = ["ai_crawlers"]`,
          `uri = ${JSON.stringify(url)}`,
          `encoding.codec = "json"`,
          `compression = "gzip"`,
          `auth.strategy = "bearer"`,
          `auth.token = "\${${env}}"`,
        ].join("\n"),
      };
    case "nextjs":
      return {
        steps: [
          `Set ${env} in the project's environment variables.`,
          "Add this to middleware.ts at the project root, or merge it into the middleware you have. It reports likely AI crawlers without delaying the response.",
        ],
        label: "middleware.ts",
        code: [
          `import { NextResponse, type NextFetchEvent, type NextRequest } from "next/server";`,
          ``,
          `const AI = new RegExp(${JSON.stringify(pattern)}, "i");`,
          ``,
          `export function middleware(request: NextRequest, event: NextFetchEvent) {`,
          `  const ua = request.headers.get("user-agent") ?? "";`,
          `  if (AI.test(ua)) {`,
          `    event.waitUntil(`,
          `      ${post(`{ timestamp: new Date().toISOString(), url: request.url, user_agent: ua, ip: request.headers.get("x-forwarded-for")?.split(",")[0] }`, "      ")}.catch(() => {}),`,
          `    );`,
          `  }`,
          `  return NextResponse.next();`,
          `}`,
        ].join("\n"),
      };
    case "express":
      return {
        steps: [
          `Set ${env} in the server's environment. Needs Node 18 or later for fetch.`,
          "Add this before your routes. It reports likely AI crawlers once the response is sent.",
        ],
        label: "server.js",
        code: [
          `const AI = new RegExp(${JSON.stringify(pattern)}, "i");`,
          ``,
          `app.use((req, res, next) => {`,
          `  const ua = req.get("user-agent") ?? "";`,
          `  if (AI.test(ua)) {`,
          `    res.on("finish", () => {`,
          `      ${post("{ timestamp: new Date().toISOString(), url: `${req.protocol}://${req.get(\"host\")}${req.originalUrl}`, user_agent: ua, status: res.statusCode, ip: req.ip }", "      ")}.catch(() => {});`,
          `    });`,
          `  }`,
          `  next();`,
          `});`,
        ].join("\n"),
      };
  }
}
