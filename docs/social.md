# Social

Find mentions on seven social networks, exclude your team’s accounts and choose which posts count toward your reports.

**Social** searches public conversations on X, Reddit, Hacker News, LinkedIn, YouTube, Threads and Bluesky. Byname separates posts about your product from posts that happen to use its name. Only relevant mentions count in **This week** and digests.

Six networks are searched through Treg with your Treg token. Bluesky is searched through its own public API, which needs no key and costs nothing. Without a Treg token, Byname searches Bluesky only.

Social is off until someone turns it on, in onboarding's optional **Social mentions** step or under **Settings > Social**, because the Treg searches cost money. The onboarding step shows what a month costs at the default settings, and, once switched on, the **People to leave out** form with **Our accounts** as the first label. Saving the Treg token starts nothing, and nothing is searched before onboarding is finished, even with social on. An instance upgraded from a version before the switch, which had already searched, keeps social on.

## Read and correct the feed

The three tabs show counts for the current search, network and date range. Search by post text, author name, handle or subreddit. Sort by newest or most engaged. You can save a view in this browser or export the current page with the matching reason for each post.

- **Relevant** shows posts with evidence, such as a link to your domain or a topic you track. Choose **Not relevant** to hide a false match.
- **Name only** keeps ambiguous results out of your counts and alerts. Choose **Keep** to count a post or **Hide** to dismiss it.
- **Hidden** includes dismissals and posts hidden by a rule. Each post says why. You can keep a dismissed post or follow the link to change a rule.

**Select posts** applies a decision to several posts at once. **Undo** restores their previous decisions. **Reset** returns a post to automatic matching. Decisions are shared by everyone tracking this entity and survive a repeat search. They only affect the posts you chose.

## Tune matching

Open **Tune matching** on **Social** or under **Settings > Social**. Preview the counts across all stored posts before saving. **See examples** shows up to two posts that would move in each direction and the evidence gained or lost. A change applies to old and new posts immediately. It costs nothing and leaves the search terms, networks and schedule alone.

Byname looks for a direct match first. This can be a brand domain or subdomain, a tag such as `@unkey`, or a full multiword name. The editor lists the direct matches it derived from your brand, aliases and search terms.

| Mode | When the post has no direct match |
|---|---|
| **Focused** (default) | Count a post with a product phrase, a topic from the current questions or tracked brands, or a topic you added. |
| **Custom** | Use only topics you provide. An empty list keeps just direct matches. |
| **All matches** | Count a search term on its own, as in earlier releases. |

For example, if your questions cover API keys and rate limiting, a post about rotating API keys with Unkey counts. A post using “unkey” in an unrelated conversation stays in **Name only**, regardless of its likes or language. A link to `docs.unkey.com` counts directly when `unkey.com` is your domain.

Focused matching recognizes phrases such as “switched to Unkey” and “Unkey SDK” where the product context sits next to the name. It also considers common forms of suggested topics, such as “APIs” for “API” and “rate limits” for “rate limiting”.

Topics are words or phrases, matched without regard to case. Spaces can also match hyphens. Add up to 40 topics of 2 to 80 characters each, separated by commas or new lines. If a suggestion is too broad, **Customize list** copies the suggestions into **Custom** so you can edit them. Custom lists stay fixed when the questions change.

Editors and Admins can change matching and review posts. Account, topic and subreddit filters take precedence over individual decisions and automatic matching. A post that passes a **Show only** topic rule or an applicable **Show only** subreddit rule already has context. Removing a rule reveals the earlier decision or automatic result.

## Where each network's posts come from

Treg has no single search across social networks, so Byname pins one search per network, the same way it pins one endpoint per AI app.

| Network | Searched through | Endpoint | Price per 1,000 searches | What a mention is |
|---|---|---|---|---|
| X | Treg | `anyapi.x.search.posts` | $0.75 | A post. Retweets are left out. |
| Reddit | Treg | `crawl4ai.reddit.search.posts` | $0.90 | A post, title and text. |
| Hacker News | Treg | `crawl4ai.hackernews.search.stories` | $0.15 | A story. Comments are not searched. |
| LinkedIn | Treg | `anyapi.linkedin.search.posts` | $2.00 | A post. |
| YouTube | Treg | `crawl4ai.youtube.search.videos` | $0.90 | A video whose title or description names you. The channel is the author. |
| Threads | Treg | `tikhub.x.threads-web-search-recent` | $2.00 | A post. |
| Bluesky | Bluesky's public API | `app.bsky.feed.searchPosts` on `https://api.bsky.app` | Free | A post. |

The prices are the Treg catalog's, checked on November 22, 2026. Every Treg call sends `X-Treg-Route-Max-Cost`, a ceiling a few times the listed price, so Treg refuses a dearer fallback source instead of charging for it. What a call cost is read from Treg's `X-Treg-Cost-Micro` header. A Treg call without that header is recorded as a missing cost, never as $0. A Bluesky call is recorded as a known $0, which is not a missing cost.

Byname checks the network’s results for a whole search term in the post or a linked destination. A brand-name search can also keep a result with a configured domain, tag or multiword alias. An author’s handle in a post URL is insufficient on its own. For example, `Unkey` finds `@unkey`, `#unkey` and `unkey.com`, and skips `monkey`. This first check finds candidates. Matching decides which ones count. Byname also checks the destination host of Hacker News stories and expanded Bluesky links when available. The link in the feed still opens the original discussion.

Each network's answer is parsed into one shape: the post, its link, the author's handle and name, the text, when it was posted, and the engagement the network reports. A count the network does not report is empty, not 0. YouTube search gives only a video's age, such as "2 years ago", so its posting time is worked out from the time of the search and marked approximate. YouTube posts are ranked by views. Posts on the other networks are ranked by likes, replies, reposts and score added up.

When a Reddit result has no usable posting date, the feed labels it **First seen**. Sorting and date filters use the time Byname first found it. Repeat searches keep that time until Reddit supplies the posting date. The CSV's **Date source** column distinguishes **First seen**, **Posted** and **Estimated** dates.

## Set it up

Anyone can read **Settings > Social**. An Editor or Admin can change it.

- **Search social networks.** Off by default. Pausing stops new searches. You can still read and review existing posts.
- **Search terms.** By default Byname searches for your brand name and primary domain from **Settings > General**. You can choose up to five terms. Each term can mean an extra paid call on each network. To refine existing results, use **Tune matching**.
- **Networks.** Each network can be turned on or off. All seven start on.
- **Search every.** 1, 3, 6, 12 or 24 hours. The default is 6.
- **Digest.** Daily or weekly, and for weekly the day the week starts. The default is weekly, starting Monday. Days follow the instance's time zone.

The Treg token is set by an Admin under **Settings > Treg**. Treg is the service that runs each question and bills you per answer. See [Treg](engines/treg.md).

## Leave people out

**People to leave out** lists the accounts whose posts Byname hides, grouped by a label such as a person's name or "Our accounts". To give one person handles on several networks, use the same label for each.

1. Under **Leave out an account**, type who it is, pick the network, and give the handle or paste a link to the profile.
2. Click **Leave out**.

Byname stores the handle in lowercase, without `@` and without Reddit's `u/`. A profile link works for every network, such as `https://x.com/name`, `https://www.reddit.com/user/name`, `https://www.linkedin.com/in/name` or `https://bsky.app/profile/name.bsky.social`. A LinkedIn author is known by the slug in their profile link. YouTube search shows only a channel's name, so a YouTube channel is matched by that name with the spaces taken out. A YouTube `@handle` or channel id matches only when it is the same as that name.

Leaving out an account moves its posts to **Hidden**, including past posts. Removing the entry restores the usual matching rules.

## Filter by topic and subreddit

Use **Topics and subreddits** under **Settings > Social** when you need a strict rule that applies even to direct matches.

- **Leave out a topic.** Posts that mention it are hidden. A topic is a word or phrase, matched as a whole word in any case: `weather` matches "Weather", "#weather" and "Weather," but not "weatherproof".
- **Show only these topics.** Posts that mention none of them are hidden, on every network.
- **Leave out a subreddit.** Reddit posts in it are hidden. Give its name, `r/name` or a link to it.
- **Show only these subreddits.** Reddit posts in other subreddits are hidden. Posts on other networks are not affected.

Setting the same topic or subreddit again changes its mode. On a post, **Filter similar** lets you exclude a phrase, subreddit or account. Select words in the post before opening it to fill in the phrase. Check how many relevant and name-only posts the exclusion would hide, including matches on other dates. **Save exclusion** applies it to past and future posts. To count posts mentioning those words instead, choose **Add as a topic** and check the preview.

## The search

The scheduler runs the search as the `social_fetch` job, inside the container, every few hours as set. It searches each network that is on for each term, newest first.

- X, LinkedIn, Threads and Bluesky answer in pages. Byname follows the pages back until it reaches the newest post it already has for that network and term, at most 3 pages a term on X, LinkedIn and Bluesky and 2 on Threads.
- Reddit, Hacker News and YouTube answer with their latest posts in one call, 100 on Reddit and Hacker News and 20 on YouTube.
- Each post is stored once, keyed by its network and the network's own post id. Finding a post again updates its engagement and keeps when it was first seen.
- Each call and the posts it found are stored together, so a search cut off midway keeps the calls it finished, and the next search goes on from the newest post stored.

Social searches share the monthly spend cap under **Settings > Schedule and limits** with AI checks. Before each Treg call Byname adds up this month's checks and social searches. Once the cap is reached, the Treg networks are skipped and the job ends as `capped`. Bluesky still runs, since it costs nothing. If Treg refuses a call, for example for an empty balance, the Treg networks are skipped and the job ends as `refused`. A provider error on one network is recorded on that network, and the other networks carry on.

Bluesky can start asking for sign-in at any time. When it answers `401` or `403`, Byname marks Bluesky **Unavailable** on **Settings > Social** and the **Social** page, skips it for the rest of that search, and notes it on the job. It tries again at the next search. The posts found so far stay.

## The digest

A digest counts relevant posts first seen during the day or week, even if the original posts are older. A new author is someone whose first relevant post on that network falls in the period. A previous name-only or hidden post does not disqualify them.

Expand **Latest digest** on **Social** for the network breakdown, top posts, new authors, and search costs. This view uses today’s matching rules. Notifications capture what counted when the period closed and do not change when you edit the rules.

Byname sends a **Social digest** once for a finished period with searches and at least one new relevant post. The bell, Slack, email and webhooks use the same relevant posts. Name-only matches and excluded posts can appear as separate counts. Their text and authors are left out. See [Notifications](notifications.md).

## REST and MCP

| REST | MCP tool | Scope |
|---|---|---|
| `GET /v1/social/mentions` | `list_social_mentions` | `results:read` |
| `PUT /v1/social/mentions/review` | `review_social_mentions` | `config:write` |
| `POST /v1/social/matching/preview` | `preview_social_matching` | `results:read` |
| `PUT /v1/social/matching` | `update_social_matching` | `config:write` |
| `GET /v1/social/digest` | `get_social_digest` | `results:read` |
| `GET /v1/social/settings` | `get_social_settings` | `results:read` |
| `PUT /v1/social/settings` | `update_social_settings` | `config:write` |
| `GET /v1/social/left-out` | `list_left_out_accounts` | `results:read` |
| `POST /v1/social/left-out` | `leave_out_account` | `config:write` |
| `DELETE /v1/social/left-out/{id}` | `remove_left_out_account` | `config:write` |
| `GET /v1/social/filters` | `list_social_filters` | `results:read` |
| `POST /v1/social/filters` | `add_social_filter` | `config:write` |
| `DELETE /v1/social/filters/{id}` | `remove_social_filter` | `config:write` |

`PUT /v1/social/settings` takes `enabled` to turn social on or off. Leave it out to keep the current setting. `has_posts` stays true while the entity has stored posts, even if the search that found them ended early. `next_fetch_at` is null when social is off, onboarding is not finished, there is no term, or no network that is on can run without a Treg token.

`GET /v1/social/mentions` takes `network`, `since` (a day or a time), `search`, `sort` (`newest` or `engagement`), `limit` (1 to 500, default 100) and `offset`. Set `status` to `relevant` (default), `possible` or `hidden`. Omit `status` and use `include_hidden=true` to get all three. Each post includes `status`, `reason` and `decision`.

To preview an exclusion, use `topic` (a whole word or phrase), `subreddit` (an exact name), or `author` together with `network` (an exact account). The relevant posts returned are examples of what would be hidden. `total` and `possible` tell you how many would move.

Counts cover the selection before status and pagination. `total` counts relevant posts. For compatibility, `hidden` counts all posts outside the main feed, including `possible`. The **Hidden** tab shows `hidden - possible`.

Read `matching` from `GET /v1/social/settings`. Preview and update take the same body, for example `{"mode":"custom","topics":["API keys","rate limiting"]}`. The preview includes the counts, `added` and `removed` totals and `examples` for the proposed changes. Review takes a list of distinct Byname post IDs and decisions, for example `{"reviews":[{"id":23,"decision":"keep"},{"id":45,"decision":"auto"}]}`. All 1 to 100 changes succeed together or none do.

`POST /v1/social/filters` takes `kind` (`topic` or `subreddit`), `mode` (`leave_out` or `only`) and `value`. `GET /v1/social/digest` takes `day`, any day in the period, and without it returns the latest period that has ended. See [Agents](agents.md) for keys and scopes.

## Known gaps

- Hacker News comments are not searched, only stories.
- The X search uses `-is:retweet` to leave retweets out. Byname has not checked against a live call that X's search reads it that way.
- Threads results follow the documented shape of Threads' web search. Treg's catalog example cuts every post, so Byname has not checked the parser against a real Threads answer.
- Sentiment and replying are not part of Byname.
