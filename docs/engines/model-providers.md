# Model providers

Use your own API key to ask models from OpenAI, Anthropic, Google Gemini or Perplexity directly.

A model API stands in for the app, so Byname labels these answers **Stand-in (not the real app)**. A developer tool keeps the **Same model, not the full tool** label while the provider accepts the model and the test call confirms it searched.

## Which AI apps each provider stands in for

Each provider serves the AI apps whose model it runs. Brave AI answers has no direct provider.

| Provider | Credential kind | AI apps | API | Web search | Cost reported |
|---|---|---|---|---|---|
| OpenAI | `openai` | ChatGPT app, Microsoft Copilot, Bing AI Mode, Codex CLI | Responses API, `POST /v1/responses` | The hosted `web_search` tool, which can be forced | No |
| Anthropic | `anthropic` | Claude Code, Claude app | Messages API, `POST /v1/messages` | The `web_search` tool, which can be forced | No |
| Google Gemini | `google` | Gemini app, Google AI Mode, Google AI Overview, Gemini CLI | `generateContent` | The `google_search` tool, which cannot be forced | No |
| Perplexity | `perplexity` | Perplexity app | Chat completions | Every call searches | Yes, in the response |

OpenAI, Anthropic and Google bill by tokens and put no dollar figure in the response. Byname stores those answers with their cost flagged as missing, never as $0. The check shows how many calls reported no cost, and the spend caps cannot count them, so set a spending limit at the provider too.

Every app on this connection needs a model. Byname reads the provider's model list with your key. Choose the model your buyers use or start with a suggested model when available. The test checks whether the model searched the web.

## Use your key

1. An Admin adds the key under **Settings > Provider keys**: an OpenAI key (`sk-...`), an Anthropic key (`sk-ant-...`), a Gemini API key from Google AI Studio, or a Perplexity key (`pplx-...`). Byname encrypts it and never returns it.
2. Click **Test**. OpenAI, Anthropic and Google have a free call that proves the key works. Perplexity has none, so test an AI app that uses it instead.
3. Under **Settings > AI apps**, select an app, open **Connection**, pick **Your own provider key** and choose at least one model.
4. Save and run each model's test call. The test shows the status, whether the answer searched and linked to anything, and the accuracy label it confirms.

The endpoint stored on each answer becomes the provider's API, such as `openai.responses`, so the AI app starts a new line on the charts.
