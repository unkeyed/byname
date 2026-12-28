# Treg

Connect all 12 AI apps with one [Treg](https://treg.to) token and see what each call costs.

Treg is the default route for [AI apps](surfaces.md). It runs each question through the app's pinned endpoint, bills you per answer and reports the cost to Byname. You don't need an account with DataForSEO, cloro or SerpApi.

## Add the token

An Admin can paste a Treg team token in the **AI apps** step or under **Settings > Treg**. Choose **Get a token** during setup to [open Treg](https://treg.to/app). For a personal token, select **Using a personal token?** and enter your team slug, the short name of the team in Treg. Byname sends it as `X-Treg-Org`. Byname encrypts the token with `ENCRYPTION_KEY`, sends it only to Treg and never returns it through any API.

Saving the token makes a free call to read the Claude Code model list. **Retry connection** in setup or **Test it** under **Settings > Treg** makes the same call again. The token is required while any selected app uses Treg. If all your apps use your own keys or a gateway, you can finish setup without a Treg token.

## How calls work

- Each call goes to `https://treg.to/call/<endpoint>` with the provider's own request body. Treg adds only headers, so the response is the provider's own shape, and Byname parses it the same way on the scraping provider route.
- Each call carries an idempotency key built from the check, the question, the AI app and model, and a number. A retry after a lost response keeps the number, so Treg replays the answer it already has instead of charging for a new one. The number moves on only when a provider failed, or when Treg no longer has the answer. Social searches and cited pages carry keys of their own.
- Checks ask Treg for a live answer (`Cache-Control: no-cache`), so an answer Treg stored for the same question earlier is never counted as a new one.
- Each paid call for an answer, a brand or tool review or a cited page names the most it may cost, in `X-Treg-Route-Max-Cost`. Treg compares it with the amount it sets aside before the call, and refuses the call without a charge when that is more. It is a guard before the call, not a limit on the bill: DataForSEO's price for a model depends on the tokens used and can settle higher. The spend caps count what Treg charged.
- Treg reports each call's cost in the `X-Treg-Cost-Micro` header. Byname stores it on the answer and adds it to the check's spend, which the spend caps under **Settings > Schedule and limits** read.
- Model lists come from DataForSEO's model-list endpoints through Treg, which cost nothing.

## When Treg refuses a call

Treg can decline a call on its own behalf, for example `402 insufficient_balance` when the balance is empty or `429 org_rate_limit`. Nothing reached the provider and nothing was charged, so Byname does not count it against the endpoint's success rate. The check stops, and Byname raises a **Check refused** notification with Treg's reason. Top up or wait, then use **Check now**.

Two refusals are about one call, not your account, so the check goes on. When Treg is still working on a call whose response was lost (`409 idempotency_in_progress`), Byname waits as long as Treg asks and collects the answer. If it takes longer than the timeout for one call, it is stored as a failed answer. A call that would cost more than its limit (`402 route_max_cost`) is stored as a failed answer too.

A provider error that Treg passes through is different. It is stored as a failed answer and counts against that endpoint's success rate on **Settings > Check history**.

## Reading cited pages

Byname fetches the pages answers link to itself, for free. When a site answers with an error or not at all, or sends an HTML page with under 200 characters of text, Byname asks Treg to read the page, which costs at most about $0.01 a page. It reads a page again after 7 days. When it could not read a site's `robots.txt`, it tries that site's pages again after 6 hours.

Byname never asks Treg for a page that `robots.txt` disallows, a page whose `robots.txt` it could not read, a private address, or a file that is not a web page or is too large. It also asks for none without a Treg token, before onboarding is finished, or once the month reaches its spend cap. The page then keeps what its own site answered. When Treg refuses a read for a reason that would hold for the next one, such as an empty balance, Byname reads no more pages through Treg until the next round.

`GET /v1/sources` says who served each page in `read_by`: `direct` or `treg`.

## Cost

A check costs questions times each AI app and model you turned on times each endpoint's cost per call, times how many times it asks each question. That is once unless you raise [Ask each question](../scores.md#ask-each-question-more-than-once). The review step and `GET /v1/estimate` estimate it from each endpoint's past answers, or from the sample cost in [AI apps](surfaces.md#ai-apps-and-their-pinned-endpoints) before the first check. The per-check spend cap stops asking new questions once a check passes it. The monthly cap stops a check from starting, and social searches from calling Treg, once the month's checks and social searches have spent that much. An [MCP tool review](../mcp-server.md#ai-review-of-tool-docs) and [cited pages read through Treg](#reading-cited-pages) count toward the same cap and stop at it.

Treg bills you, not Byname. `GET /v1/costs`, or the `get_costs` tool, gathers every cost figure in one place, in US dollars:

- `per_answer`: what one answer costs in each AI app on its current route, from past answers or the sample cost, with the models turned on. Every model in an AI app costs the same per answer.
- `checks`: one check, the same estimate as `GET /v1/estimate`, how many checks the schedule runs in an average month (0 while paused), and what they cost. **Check now** adds to it.
- `social`: social searches at their settings, one call per network and term each fetch. `treg_month_usd` is what the Treg networks would cost, `bluesky_month_usd` is always 0, and `month_usd` is 0 while social is off.
- `month_estimate_usd`: checks and social searches in an average month.
- `default_month_cap_usd`: the monthly cap finishing onboarding sets when none is set, from `month_estimate_usd`.
- `month`: what the calendar month has spent so far in the instance's time zone, with checks, social searches, other brands, [MCP tool reviews](../mcp-server.md#ai-review-of-tool-docs) and [cited pages](#reading-cited-pages) (`sources_usd`) apart, how many calls reported no cost, and the monthly cap.

**Settings > Schedule and limits** shows the month's estimate and spend. **Check now** shows what a check will cost before it starts.

For example, 10 questions asked once in ChatGPT, Gemini and Google AI Mode produce 30 answers. At the sample rates the answers cost about $0.09 per check. [Finding other brands](../other-brands.md) in those answers adds about $0.09. Together that is about $0.18 per check or $1.81 a month on the default three-day schedule. One-time logo lookups, cited pages read through Treg and optional social searches are separate. Social searches for two terms on all seven networks every 6 hours add about $1.60 a month.

### The default monthly cap

When onboarding finishes and no monthly cap is set, Byname sets one: three times the monthly estimate of checks and social searches, rounded up to a whole dollar, and at least $5.00. A normal month stays well under it, and a mistake, such as a question list ten times longer than meant, stops at it. Onboarding's **Schedule and spend caps** step and its review show the cap finishing will set, and the estimate beside each cap. Change it or remove it under **Settings > Schedule and limits**, or with `PUT /v1/settings`.
