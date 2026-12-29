# AI crawlers

Send request logs to Byname to see which AI crawlers visit your site, which pages they fetch and why.

Open **Search > AI crawlers** to see requests for live questions, search indexing and model training. Crawlers that skip JavaScript can visit a page without triggering your analytics script. Their requests still appear in your server logs.

You send the logs to one URL. Byname reads whatever shape your platform sends, keeps only the requests from a crawler in [the crawler table](#the-crawlers-byname-recognizes), and drops every other line.

`internal/crawlers` holds the crawler registry, the log parser and the stored hits.

## What the page shows

- **Whether logs arrive.** How many log lines Byname has received, AI or not, and when the last one came. A drain you just wired shows lines here before any AI crawler visits, so you know it works.
- **Hits by purpose.** One card each for **Fetched for a person's question**, **Search index** and **Training**, with the hits over the range, the change from the days before, and a sparkline. Fetched for a person's question comes first: each of those hits is someone asking an AI app a question your page answers.
- **Hits per day**, one line per purpose, counted in days of the instance's time zone.
- **By crawler**: the AI app, the crawler, its operator, its purpose, hits, distinct pages and when it last came. Select a row to show only that crawler in the log.
- **Most fetched pages**: the 20 pages AI crawlers fetched most, with which crawlers fetched each.
- **The log**: every stored request, newest first, with the time, crawler, page and status. **Load more** pages back through it.

The range is 7, 28 or 90 days.

Crawlers are identified by user agent. Byname does not yet check that a request came from the operator's published IP addresses, and anyone can send a fake user agent, so treat the numbers as what the requests claimed to be.

## Create the ingest URL

Only an Admin can create the ingest URL. Open **Search > AI crawlers** and click **Create ingest URL**. Byname shows the URL once, with the token in it, such as:

```text
https://byname.example.com/e/northwind/ingest/crawlers?token=byn_crawl_...
```

Copy it then. Byname stores only the token's SHA-256 hash and its last 4 characters, which the page shows afterwards. **Replace URL** makes a new token, and the old one stops working at once. Someone who is not an Admin sees whether logs arrive and that an Admin creates the URL.

The URL is under `/e/<entity>`, so each entity gets its own logs and its own token.

The token works two ways:

- As `Authorization: Bearer byn_crawl_...`, for a drain or a script that can set a header.
- As `?token=byn_crawl_...` in the URL, for drains that take only a URL.

Byname checks the token before it reads the body, so a request without a valid token is turned away at once with a 401.

## Connect your platform

After you create the URL, the page shows the steps for each platform with your URL and the current crawler pattern filled in. They are the same as below, where `INGEST_URL` stands for the URL without `?token=`.

### Any log drain

Point the drain at the ingest URL with the token. Byname takes:

- A JSON array of log records, or JSON records one per line (NDJSON).
- Plain access log lines in Combined Log Format, the default for nginx and Apache, or Common Log Format with a user agent after it.
- Any of these gzipped, marked with `Content-Encoding: gzip` or not.

A body may be up to 10 MiB once unzipped. To try it, send a log file:

```sh
curl -X POST "INGEST_URL" \
  -H "Authorization: Bearer $BYNAME_CRAWLER_TOKEN" \
  --data-binary @access.log
```

The answer is `202` with what the batch held:

```json
{"lines": 300, "crawlers": 138, "new": 138}
```

`lines` counts every line or record, `crawlers` the ones from a known AI crawler, and `new` the ones Byname had not stored before. A drain that resends a batch after a timeout gets `"new": 0`, and nothing is stored twice.

### Vercel

In Vercel, open **Team Settings > Drains** and add a drain for **Logs**. Pick the project and the sources **Static**, **Edge**, **Lambda** and **External**, choose a custom endpoint, the format **JSON** or **NDJSON**, and paste the ingest URL with the token. Byname reads Vercel's `proxy` fields: `proxy.userAgent`, `proxy.path`, `proxy.host`, `proxy.statusCode`, `proxy.clientIp` and `proxy.timestamp`. Records without a `proxy` object, such as build logs, count as lines and are dropped.

### Netlify

In Netlify, open **Logs & metrics > Log drains**, choose **General HTTP endpoint**, the log type **Traffic logs** and the format **JSON** or **NDJSON**, and paste the ingest URL with the token. Leave **Exclude PII** off: it removes the user agent, which is what tells an AI crawler from a person.

### Cloudflare Logpush

Logpush to an HTTP endpoint needs a Cloudflare Enterprise plan. Create a job for your zone's HTTP requests with these six fields:

```sh
curl "https://api.cloudflare.com/client/v4/zones/$ZONE_ID/logpush/jobs" \
  -H "Authorization: Bearer $CLOUDFLARE_API_TOKEN" -H "Content-Type: application/json" \
  -d '{"name":"byname-ai-crawlers","dataset":"http_requests","destination_conf":"INGEST_URL?token=byn_crawl_...","output_options":{"field_names":["ClientIP","ClientRequestHost","ClientRequestURI","ClientRequestUserAgent","EdgeResponseStatus","EdgeStartTimestamp"],"timestamp_format":"rfc3339"},"enabled":true}'
```

Logpush sends gzipped NDJSON. `EdgeStartTimestamp` may be RFC 3339, unix seconds or unix nanoseconds, and Byname reads each. Before it saves the job, Cloudflare sends a test file with none of these fields, which Byname accepts and counts as one line.

### Cloudflare Worker

On any Cloudflare plan, a Worker in front of the site can report likely AI crawlers after it answers. Add a secret named `BYNAME_CRAWLER_TOKEN` to the Worker, and deploy it on your site's routes:

```js
const AI = new RegExp("GPTBot|ChatGPT-User|ClaudeBot", "i"); // the page fills in every token

export default {
  async fetch(request, env, ctx) {
    const response = await fetch(request);
    const ua = request.headers.get("user-agent") ?? "";
    if (AI.test(ua)) {
      ctx.waitUntil(
        fetch("INGEST_URL", {
          method: "POST",
          headers: { Authorization: `Bearer ${env.BYNAME_CRAWLER_TOKEN}`, "Content-Type": "application/json" },
          body: JSON.stringify({ timestamp: new Date().toISOString(), url: request.url, user_agent: ua, status: response.status, ip: request.headers.get("cf-connecting-ip") }),
        }).catch(() => {}),
      );
    }
    return response;
  },
};
```

The pattern only saves requests. Byname identifies each crawler itself, so a pattern that is a little out of date sends a few extra lines and misses only crawlers added since.

### nginx or Apache, with Vector

[Vector](https://vector.dev) reads the access log, keeps likely AI crawler lines and sends them gzipped. Set `BYNAME_CRAWLER_TOKEN` in Vector's environment and add this to `vector.toml`:

```toml
[sources.access_log]
type = "file"
include = ["/var/log/nginx/access.log"] # or /var/log/apache2/access.log

[transforms.ai_crawlers]
type = "filter"
inputs = ["access_log"]
condition = '''match(string!(.message), r'(?i)GPTBot|ChatGPT-User|ClaudeBot')''' # the page fills in every token

[sinks.byname]
type = "http"
inputs = ["ai_crawlers"]
uri = "INGEST_URL"
encoding.codec = "json"
compression = "gzip"
auth.strategy = "bearer"
auth.token = "${BYNAME_CRAWLER_TOKEN}"
```

Vector sends each line as a JSON object with the line in `message`. Byname reads a record with no user agent field but a `message` or `log` text field as that access log line, so Fluent Bit works the same way. The log must use the default combined format. Combined format has no host, so these hits have an empty host.

### Next.js middleware

Set `BYNAME_CRAWLER_TOKEN` in the project's environment and add this to `middleware.ts`, or merge it into the middleware you have:

```ts
import { NextResponse, type NextFetchEvent, type NextRequest } from "next/server";

const AI = new RegExp("GPTBot|ChatGPT-User|ClaudeBot", "i"); // the page fills in every token

export function middleware(request: NextRequest, event: NextFetchEvent) {
  const ua = request.headers.get("user-agent") ?? "";
  if (AI.test(ua)) {
    event.waitUntil(
      fetch("INGEST_URL", {
        method: "POST",
        headers: { Authorization: `Bearer ${process.env.BYNAME_CRAWLER_TOKEN}`, "Content-Type": "application/json" },
        body: JSON.stringify({ timestamp: new Date().toISOString(), url: request.url, user_agent: ua, ip: request.headers.get("x-forwarded-for")?.split(",")[0] }),
      }).catch(() => {}),
    );
  }
  return NextResponse.next();
}
```

Middleware runs before the page answers, so these hits have no status.

### Node or Express

Set `BYNAME_CRAWLER_TOKEN` in the server's environment. This needs Node 18 or later for `fetch`. Add it before your routes:

```js
const AI = new RegExp("GPTBot|ChatGPT-User|ClaudeBot", "i"); // the page fills in every token

app.use((req, res, next) => {
  const ua = req.get("user-agent") ?? "";
  if (AI.test(ua)) {
    res.on("finish", () => {
      fetch("INGEST_URL", {
        method: "POST",
        headers: { Authorization: `Bearer ${process.env.BYNAME_CRAWLER_TOKEN}`, "Content-Type": "application/json" },
        body: JSON.stringify({ timestamp: new Date().toISOString(), url: `${req.protocol}://${req.get("host")}${req.originalUrl}`, user_agent: ua, status: res.statusCode, ip: req.ip }),
      }).catch(() => {});
    });
  }
  next();
});
```

### Fastly and other platforms

Fastly checks `/.well-known/fastly/logging/challenge` on the host before it streams logs to an HTTPS endpoint. Byname answers `*`, which accepts any Fastly service, since every batch still needs the token. Set Fastly's log format to a JSON object with the plain field names below, and its header to `Authorization` with `Bearer byn_crawl_...`.

Any other source works if each record has a user agent. Byname tries these field names, in order, for each fact, and matches a name exactly or else ignoring case:

| Fact | Field names |
|---|---|
| User agent | `proxy.userAgent`, `ClientRequestUserAgent`, `request.headers.User-Agent`, `user_agent`, `userAgent`, `http_user_agent`, `ua` |
| Page | `proxy.path`, `ClientRequestURI`, `request.uri`, `path`, `url`, `uri`, `request_uri` |
| Host | `proxy.host`, `ClientRequestHost`, `request.host`, `host`, `hostname` |
| Status | `proxy.statusCode`, `EdgeResponseStatus`, `status`, `statusCode`, `status_code` |
| Time | `proxy.timestamp`, `EdgeStartTimestamp`, `ts`, `timestamp`, `time`, `@timestamp`, `date` |
| Client address | `proxy.clientIp`, `ClientIP`, `request.client_ip`, `request.remote_ip`, `client_ip`, `clientIp`, `ip`, `remote_addr` |

A field that holds an array gives its first value. A page that is a full URL gives the host too. A time may be RFC 3339, the access log format, or unix seconds, milliseconds, microseconds or nanoseconds. A record without a time is dated when it arrives, so a resend of such a record is stored again: send a time where you can.

## What Byname stores

- Only requests from a crawler in the table below. Every other line counts toward **lines received** and is dropped.
- For each request: the time, the crawler, the host, the path, the status, the client address and the user agent, cut to 512 bytes.
- Never the query string. It can carry tokens or personal data, so Byname cuts it off before anything is stored.
- Request details for 90 days. The daily cleanup keeps counts by timestamp and crawler for up to 180 days so you can compare two 90-day periods. Counts cannot restore history deleted before this change.

Two requests from one crawler for the same page at the same time, with the same status and address, are stored once. That is what makes a resent batch add nothing. Combined Log Format counts in whole seconds, so it can merge two such requests in one second.

## The purposes

| Purpose | Stored as | Means |
|---|---|---|
| Fetched for a person's question | `user` | An AI app fetched the page live because someone asked it something. |
| Search index | `search` | A crawler that builds the index an AI app searches before it answers. |
| Training | `training` | A crawler that collects pages to train models. |

Each crawler's purpose comes from its operator's own description. Some operators use one crawler for more than one purpose. Byname lists those under the purpose the operator gives first, so Applebot counts as search, though Apple says its pages may also train its models.

## The crawlers Byname recognizes

Each token comes from the operator's page in the last column. Byname matches it ignoring case, as a whole word: `GPTBot/1.1` is GPTBot, but `XGPTBot` is not. Tokens that only appear in robots.txt, such as `Google-Extended` and `Applebot-Extended`, never reach a log, so they are not here. Bytespider and Cohere are left out because their operators publish no page that documents a token.

A test fails when this table and `internal/crawlers/registry.go` disagree.

| Key | User agent token | Operator | AI app | Purpose | Documented at |
|---|---|---|---|---|---|
| `chatgpt-user` | `ChatGPT-User` | OpenAI | ChatGPT | `user` | [OpenAI](https://developers.openai.com/api/docs/bots) |
| `oai-searchbot` | `OAI-SearchBot` | OpenAI | ChatGPT | `search` | [OpenAI](https://developers.openai.com/api/docs/bots) |
| `gptbot` | `GPTBot` | OpenAI | ChatGPT | `training` | [OpenAI](https://developers.openai.com/api/docs/bots) |
| `claude-user` | `Claude-User` | Anthropic | Claude | `user` | [Anthropic](https://support.claude.com/en/articles/8896518-does-anthropic-crawl-data-from-the-web-and-how-can-site-owners-block-the-claudebot-crawler) |
| `claude-searchbot` | `Claude-SearchBot` | Anthropic | Claude | `search` | [Anthropic](https://support.claude.com/en/articles/8896518-does-anthropic-crawl-data-from-the-web-and-how-can-site-owners-block-the-claudebot-crawler) |
| `claudebot` | `ClaudeBot` | Anthropic | Claude | `training` | [Anthropic](https://support.claude.com/en/articles/8896518-does-anthropic-crawl-data-from-the-web-and-how-can-site-owners-block-the-claudebot-crawler) |
| `perplexity-user` | `Perplexity-User` | Perplexity | Perplexity | `user` | [Perplexity](https://docs.perplexity.ai/guides/bots) |
| `perplexitybot` | `PerplexityBot` | Perplexity | Perplexity | `search` | [Perplexity](https://docs.perplexity.ai/guides/bots) |
| `google-agent` | `Google-Agent` | Google | Google agents | `user` | [Google](https://developers.google.com/search/docs/crawling-indexing/google-user-triggered-fetchers) |
| `google-gemininotebook` | `Google-GeminiNotebook` | Google | Gemini Notebook | `user` | [Google](https://developers.google.com/search/docs/crawling-indexing/google-user-triggered-fetchers) |
| `google-cloudvertexbot` | `Google-CloudVertexBot` | Google | Vertex AI Agents | `search` | [Google](https://developers.google.com/crawling/docs/crawlers-fetchers/google-common-crawlers) |
| `meta-externalfetcher` | `meta-externalfetcher` | Meta | Meta AI | `user` | [Meta](https://developers.facebook.com/docs/sharing/webmasters/web-crawlers) |
| `meta-webindexer` | `meta-webindexer` | Meta | Meta AI | `search` | [Meta](https://developers.facebook.com/docs/sharing/webmasters/web-crawlers) |
| `meta-externalagent` | `meta-externalagent` | Meta | Meta AI | `training` | [Meta](https://developers.facebook.com/docs/sharing/webmasters/web-crawlers) |
| `mistralai-user` | `MistralAI-User` | Mistral AI | Vibe | `user` | [Mistral AI](https://docs.mistral.ai/robots) |
| `mistralai-index` | `MistralAI-Index` | Mistral AI | Vibe | `search` | [Mistral AI](https://docs.mistral.ai/robots) |
| `mistralai-training` | `MistralAI-Training` | Mistral AI | Mistral models | `training` | [Mistral AI](https://docs.mistral.ai/robots) |
| `amzn-user` | `Amzn-User` | Amazon | Alexa | `user` | [Amazon](https://developer.amazon.com/amazonbot) |
| `amzn-searchbot` | `Amzn-SearchBot` | Amazon | Amazon | `search` | [Amazon](https://developer.amazon.com/amazonbot) |
| `amazonbot` | `Amazonbot` | Amazon | Amazon | `training` | [Amazon](https://developer.amazon.com/amazonbot) |
| `applebot` | `Applebot` | Apple | Siri and Spotlight | `search` | [Apple](https://support.apple.com/en-us/119829) |
| `duckassistbot` | `DuckAssistBot` | DuckDuckGo | DuckAssist | `search` | [DuckDuckGo](https://duckduckgo.com/duckduckgo-help-pages/results/duckassistbot) |
| `youbot` | `YouBot` | You.com | You.com | `search` | [You.com](https://you.com/docs/youbot) |
| `ccbot` | `CCBot` | Common Crawl | Common Crawl | `training` | [Common Crawl](https://commoncrawl.org/ccbot) |

## REST and MCP

| Route | Access | What it does |
|---|---|---|
| `POST /ingest/crawlers` | The ingest token | Takes a batch of request logs. Outside `/v1` because it checks its own token, not a person or an API key. |
| `GET /v1/crawlers/summary?days=` | `results:read` | Whether logs arrive, and hits by purpose, crawler, day and page. Never the token. MCP tool `ai_crawler_summary`. |
| `GET /v1/crawlers/hits?crawler=&path=&before=&limit=` | `results:read` | The stored requests, newest first, a page at a time. MCP tool `list_ai_crawler_hits`. |
| `POST /v1/crawlers/token` | A signed-in Admin | Creates or replaces the token, and returns it and the ingest URL once. |

See [Agents](agents.md) for API keys and MCP.
