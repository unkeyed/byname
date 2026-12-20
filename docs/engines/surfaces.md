# AI apps

Choose which AI apps to check and see how closely each answer matches what a buyer would see.

**For a first check, keep the recommended apps.** ChatGPT and Gemini cover AI chat. Google AI Mode covers questions asked in Google Search. Byname selects these apps where available in your market. Each app chooses its own model, so you can start without knowing any model names.

In the **AI apps** step, add a [Treg token](treg.md#add-the-token). Check the estimated costs for one check, a month and the connection tests. **Test and continue** saves your choices and asks one short question for each active app or model that still needs a test. If one fails, fix its connection or deselect it. Byname skips tests that already passed. Review your choices before starting the first check.

## When to customize

Open **Customize** during setup or **Settings > AI apps** later.

- Add another chat or search app if you know your buyers use it. Google AI Overview tracks summaries above search results. A search can succeed without showing a summary.
- Add a developer tool if your buyers use it to write code. For example, choose Claude Code if they use Claude in the terminal.
- Choose Claude app or Perplexity app if you want to follow their models. These are stand-ins. The apps themselves may answer differently.

**Use recommended apps** restores the selection of apps. It leaves saved connections in place. In Settings you can discard changes before saving. **Test all** sends a new test for every active app and model, including ones that already passed.

## Accuracy labels

Every AI app, chart and answer carries one of three labels, which say how close Byname gets to the real thing. Answers with different labels are stored, charted and compared apart, and never averaged together.

| Label | Stored as | What it means |
|---|---|---|
| Real app answer | `app` | Read from the real app or search page by a scraping provider. The most faithful option, used wherever one exists. |
| Same model, not the full tool | `model_match` | For a developer tool that runs in a terminal: an API call with the model your team uses and web search turned on. It does not include the tool's own system prompt or agent loop. |
| Stand-in (not the real app) | `approximation` | The closest option when there is no real app answer, such as the Claude API standing in for the Claude app. Never called the app. |

The label is decided for each AI app and model, in `PairFidelity`:

- An app is a Real app answer when its app is read, through Treg or a scraping provider's own key. On a direct model key or a gateway it becomes a Stand-in, because a model API stands in for the app.
- A developer tool is Same model, not the full tool while the route accepts the model, search was forced (or turned on, where it cannot be forced) and the test call actually searched. Otherwise it is a Stand-in. Until the test call runs, it shows the label it is expected to get.
- The Claude app and the Perplexity app are always Stand-ins.

## AI apps and their pinned endpoints

Each AI app calls one pinned Treg endpoint, never a routed one that picks a provider per call, so checks compare only when the same endpoint answered every time. The endpoint, the model and the label are stored on every answer, and changing any of them starts a new line on the charts. The sample cost is what 1,000 calls cost at the price one call cost in a sample on November 21, 2026. Byname uses it for the estimate before your first check.

| AI app | Key | Pinned Treg endpoint | Label | Sample cost per 1,000 answers |
|---|---|---|---|---|
| ChatGPT app | `chatgpt_app` | `dataforseo.x.ai-optimization-chat-gpt-llm-scraper-live-advanced` | Real app answer | $4.00 |
| Gemini app | `gemini_app` | `cloro.ai-search.gemini.scrape` | Real app answer | $2.40 |
| Google AI Mode | `google_ai_mode` | `cloro.google.serp.ai_mode` | Real app answer | $2.40 |
| Google AI Overview | `google_ai_overview` | `cloro.google.serp.organic` | Real app answer | $2.80 |
| Microsoft Copilot | `copilot` | `serpapi.x.bing-copilot` | Real app answer | $15.00 |
| Bing AI Mode | `bing_ai_mode` | `cloro.bing.serp.ai_mode` | Real app answer | $2.40 |
| Brave AI answers | `brave` | `serpapi.x.brave-ai-mode` | Real app answer | $15.00 |
| Claude Code | `claude_code` | `dataforseo.x.ai-optimization-claude-llm-responses-live` | Same model, not the full tool | $55.00 |
| Gemini CLI | `gemini_cli` | `dataforseo.x.ai-optimization-gemini-llm-responses-live` | Same model, not the full tool | $60.00 |
| Codex CLI | `codex_cli` | `dataforseo.x.ai-optimization-chat-gpt-llm-responses-live` | Same model, not the full tool | $73.00 |
| Claude app | `claude_app` | `dataforseo.x.ai-optimization-claude-llm-responses-live` | Stand-in (not the real app) | $55.00 |
| Perplexity app | `perplexity_app` | `dataforseo.x.ai-optimization-perplexity-llm-responses-live` | Stand-in (not the real app) | $6.10 |

Each row in **Customize** shows the estimated cost of asking your questions. For an app with a model picker, that price is per model. The total also includes [finding other brands](../other-brands.md) when enabled. If the estimate exceeds a saved spend cap, Byname warns you before you save. Token-billed answers can cost a different amount each time. See [Treg](treg.md#cost) for an example.

The API calls an AI app a surface. `GET /v1/surfaces` lists the apps, their connections and any known market restrictions. `GET /v1/costs` gives the estimated cost of one answer on each saved connection.

## Models

For a real app answer the app decides which model to use. Byname saves the model name when the app reports one.

For a developer tool or a stand-in, **start with one model**. When you first add one through Treg, Byname looks for a model with web search in the live list. For Claude it prefers Sonnet, for Codex it prefers a Codex model, for Gemini CLI it prefers Pro and for Perplexity it prefers Sonar. It favors undated releases and skips previews. A suggestion is a starting point. It cannot tell which model your buyers use.

If you know the model your buyers use, open **Change model** and search for it. That replaces your current choice. To keep both, use **Compare models**. Each model gets a separate chart line, answers every question and is billed separately. With 10 questions asked once, a second model adds 10 answers per check.

How web search is turned on depends on the endpoint:

| Endpoint | Search |
|---|---|
| Claude and ChatGPT LLM responses | `web_search` on, and `force_web_search` on the models that accept it. Some models refuse forced search, and become a Stand-in. |
| Gemini LLM responses | `web_search` on. It cannot be forced. |
| Perplexity LLM responses | The `sonar` models search on every call. |
| App scrapes | The app decides for itself. |

Model lists are read for free and refreshed once a day, and an hour after a failed refresh. If a model you picked leaves its list, Byname stops asking it, shows a notice and raises a **Model paused** notification. It never switches to another model on its own. Every answer stores the exact model name the endpoint reported, such as a dated snapshot name, so a change shows on the charts. Picking a dated name pins the version.

## What every answer stores

- The answer text, with reasoning items dropped.
- Every brand the answer named with its position, and every link, with Google redirect links resolved to their targets.
- The AI app's own web searches, where the endpoint exposes them. The Claude, ChatGPT and Gemini LLM responses do. Perplexity and the app scrapes do not.
- The raw response, exactly as received, until raw response retention removes it.
- The cost, or a flag that the call reported none. A missing cost is never stored as $0.

Each endpoint's success rate over recent checks shows on **Settings > Check history**, so a flaky provider reads as a provider problem, not as AI apps naming you less. The question sent is always the raw question text, never your brand name and never a system prompt that mentions it.

## Routes

One [Treg](treg.md) token covers all 12 apps. To change how Byname asks a question, select an app and open **Connection** under **Settings > AI apps**. During setup, **Use your own keys** opens the connection options for all selected apps.

| Route | Calls | Label for an app | Page |
|---|---|---|---|
| Treg | The pinned endpoint through Treg | Real app answer | [Treg](treg.md) |
| Scraping provider | The same pinned endpoint at DataForSEO, cloro or SerpApi, with your key | Real app answer | [Scraping providers](scraping-providers.md) |
| Model provider | OpenAI, Anthropic, Google Gemini or Perplexity directly, with your key | Stand-in (not the real app) | [Model providers](model-providers.md) |
| Gateway | An OpenAI-compatible gateway at its base URL | Stand-in (not the real app) | [Gateways](gateways.md) |

Moving an AI app to another route resets each model's test, and the stored endpoint changes, so the AI app starts a new line on the charts.

## Known gaps

- No app scrape exists for the Claude app or the Perplexity app, so both are Stand-ins. When a faithful endpoint appears, the pin changes and a new line starts.
- No endpoint exists for Grok, Meta AI or DeepSeek.
- Google shows an AI Overview for some queries and not others. A search with none is stored as a `no_answer` result, which counts as not naming anyone.
- Treg's catalog marks the Copilot endpoint's parameter names as unconfirmed. `engine=bing_copilot` and `q` work.
- Byname can read ChatGPT app answers in 17 markets with a DataForSEO location code (AU, BR, CA, DE, ES, FR, GB, IE, IN, IT, JP, MX, NL, NZ, SE, SG and US). Elsewhere it leaves ChatGPT out of the initial selection. Changing markets keeps your saved choices and flags an unavailable connection.
- Byname never sets temperature, and does not know the providers' defaults. It does not know whether the app scrapes run signed in or with personalization, so a signed-in person may see a different answer.
