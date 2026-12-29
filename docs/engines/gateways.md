# Gateways

Route an AI app through an OpenAI-compatible gateway using a base URL and the model you choose.

Byname sends a chat completion to the gateway. Examples include OpenRouter, Vercel AI Gateway and Cloudflare AI Gateway. These integrations are untested, so run each model's test call and read its result before relying on it.

A gateway calls a model API, not the app, so an app on this route is a Stand-in (not the real app). A developer tool stays Same model, not the full tool only if the test call shows the model searched.

## How the gateway route works

- Byname sends `POST <base URL>/chat/completions` with the model and the question as the only message, and reads models from `GET <base URL>/models`.
- The request carries no search option, because gateways have no common one. Whether the model searches is the model's decision. Pick a model that searches on its own, such as one with web search built in, and check the test call.
- Links come from the message's `url_citation` annotations, then from a `search_results` or `citations` list where the gateway passes one through. Reasoning that a model puts ahead of its answer inside `<think>` tags is dropped.
- Some gateways report a cost in the response and some do not. A call with no reported cost is flagged as missing, never stored as $0.
- Byname groups gateway answers by host and base path. For example, `gateway:example.com/team-a` and `gateway:example.com/team-b` have separate chart lines and cost histories. Root URLs and answers saved before path tracking keep their original `gateway:<host>` line.

## Use a gateway

1. An Admin adds the gateway's API key under **Settings > Provider keys** as the **OpenAI-compatible gateway** key.
2. Under **Settings > AI apps**, select an app, open **Connection** and pick **OpenAI-compatible gateway**.
3. Enter the gateway's base URL, such as `https://openrouter.ai/api/v1`. Check the address before selecting **Load gateway models**. Byname uses your saved gateway key to read that list. Choose at least one model.
4. Save and run each model's test call.

One gateway key serves every AI app on the gateway route. Each AI app keeps its own base URL.
