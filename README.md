[![Byname. When buyers ask AI, does it say your name? An observatory overlooks a mountain valley at night.](site/src/assets/observatory-share.jpg)](https://byname.dev)

<p align="center">
  <a href="https://byname.dev/#questions">Sample report</a> ·
  <a href="https://byname.dev/#tour">Tour</a> ·
  <a href="#get-started">Get started</a> ·
  <a href="https://byname.dev/docs/">Docs</a>
</p>

# Byname

Byname is an open source AI visibility tracker (AEO / GEO) you host yourself. It runs your buyers’ questions through ChatGPT, Google AI Mode and other AI apps on a schedule. Each saved answer shows where your product ranked, which competitors appeared, which pages the app cited and what the call cost.

In this example, four apps answered 50 questions about project management. **This week** shows that 138 of the 200 answers named Northstar and 68 linked to its site.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/images/this-week-phone-dark.webp" />
  <source media="(max-width: 600px)" srcset="docs/images/this-week-phone.webp" />
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/this-week-dark.webp" />
  <img src="docs/images/this-week.webp" alt="Northstar’s weekly report. AI apps named it in 69% of answers, linked to its site in 34% and gave it 42% of tracked brand mentions." />
</picture>

## Get started

Run Byname locally with Docker Compose or [deploy on Unkey](#deploy-on-unkey). The app and scheduler share one container and store results in Postgres. You pay for hosting and [provider calls](https://byname.dev/cost).

### Run locally with Docker Compose

You’ll need Git, OpenSSL and Docker Compose v2. Start in a fresh directory.

```sh
git clone https://github.com/unkeyed/byname.git
cd byname
echo "ENCRYPTION_KEY=$(openssl rand -base64 32)" >> .env
docker compose up -d --build --wait
docker compose logs app | grep -A2 'Open this link'
```

Open the one-time link in the logs and register a passkey for the first admin account. Then [run your first check](#run-your-first-check).

**Back up `.env` securely.** Byname needs the same `ENCRYPTION_KEY` to read stored credentials after a restart or restore.

The [self-hosting guide](docs/self-hosting.md) covers the prebuilt image, custom ports, upgrades and backups.

### Deploy on Unkey

You’ll need an Unkey Compute plan and the GitHub CLI signed in to your account. In Claude Code, add Unkey’s MCP server.

```sh
claude mcp add --transport http unkey https://mcp.unkey.com
```

Run `/mcp`, choose **unkey** and select **Authenticate**. Copy the [deploy prompt](https://byname.dev/#deploy) into your agent. It forks Byname, deploys your fork and gives you a one-time setup link. You can create or connect a PlanetScale Postgres database through Unkey, or bring your own Postgres URL.

[Read the prompt](https://byname.dev/deploy-prompt.md) · [Deploy by hand](docs/deploy-unkey.md)

### Run your first check

1. **Add your brand, domain and questions.** Write questions a buyer might ask before they know your name. By default, Byname [excludes questions that name you from your scores](docs/scores.md#questions-that-name-your-brand). You can add competitors now or later.
2. **Start with the recommended [AI apps](docs/engines/surfaces.md).** Byname selects ChatGPT, Gemini and Google AI Mode where available. The apps choose their own models. Add a [Treg token](docs/engines/treg.md#add-the-token), check the estimated cost and select **Test and continue**. Use **Customize** to change apps or connect your own [scraping provider](docs/engines/scraping-providers.md), [model provider](docs/engines/model-providers.md) or [gateway](docs/engines/gateways.md).
3. **Set a schedule and spend caps.** Review the estimated cost per check and per month, then select **Start first check**. Results appear on **This week**.

Each answer shows whether it came from the real app, the same model without the full tool, or a stand-in. Byname charts these [accuracy labels](docs/engines/surfaces.md#accuracy-labels) separately and flags calls that report no cost.

## From a missed question to a citation

> How do you plan a sprint across time zones?

In Northstar’s example report, **Next actions** flags this question because all four apps left Northstar out. They recommended Linear and Asana.

Open **AI answers → Missed questions** and select **Read answers** to see what each app said. Expand **Evidence and next steps** to find cited pages that mention competitors. **Prompt for your agent** turns the answers and sources into a writing brief.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/images/missed-phone-dark.webp" />
  <source media="(max-width: 600px)" srcset="docs/images/missed-phone.webp" />
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/missed-dark.webp" />
  <img src="docs/images/missed.webp" alt="The sprint planning question with Evidence and next steps open. A cited guide lists Linear and Asana but leaves Northstar out." />
</picture>

### Track the page you publish

Once your page is live, select **Link a published page**, paste its URL and select **Save**. The [Handled tab](docs/handled.md) counts every subsequent answer that links to the page, even for other questions.

In this example, eight answers across three questions linked to Northstar’s guide. On the original sprint planning question, three of four answers now name Northstar, up from zero.

<picture>
  <source media="(max-width: 600px) and (prefers-color-scheme: dark)" srcset="docs/images/handled-phone-dark.webp" />
  <source media="(max-width: 600px)" srcset="docs/images/handled-phone.webp" />
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/handled-dark.webp" />
  <img src="docs/images/handled.webp" alt="Eight answers across three questions linked to Northstar’s guide. On the sprint planning question, mentions went from zero of four answers to three of four." />
</picture>

## Connect an agent

Admins can copy the MCP connection details from **Settings → AI client access**. For Claude Code, replace the example URL with your Byname address.

```sh
claude mcp add --transport http byname https://byname.example.com/mcp
```

Run `/mcp`, choose **byname** and select **Authenticate**. Sign in through your browser. **Read results** (`results:read`) is enough to ask questions like this one.

> Which AI apps stopped mentioning us since the last check? Show me the questions, who they recommended instead and the pages they cited.

The [agents guide](docs/agents.md) covers Cursor, Claude Desktop, connections to individual brands and scoped API keys for the REST API.

## More reports and integrations

On desktop, press `⌘ K` or `Ctrl K` to jump to a report or setting.

| Guide | What you can do |
| --- | --- |
| [Competitors](docs/other-brands.md) | Discover brands AI apps recommend and see [how mentions count](docs/scores.md). |
| [Search traffic](docs/search.md) | Compare Google Search Console and Bing Webmaster Tools data with AI visibility. |
| [Site changes](docs/changes.md) | Track edits from GitHub and compare pages after Google recrawls them. |
| [AI crawlers](docs/crawlers.md) | Use request logs to see which pages AI crawlers visit and why. |
| [Social](docs/social.md) | Find mentions across seven networks and review ambiguous matches. |
| [Notifications](docs/notifications.md) | Get alerts by email, Slack or webhook when answers change. |
| [MCP checker](docs/mcp-server.md) | Grade your own MCP server and see how to make its tools easier to discover. |
| [Configuration](docs/configuration.md) | Configure your instance and manage [sign-in and team roles](docs/sign-in.md). |

## Contributing

[CONTRIBUTING.md](CONTRIBUTING.md) explains how to run Byname from source, run the tests and add an AI app.

## License

[MIT](LICENSE). Provided by [Unkey](https://www.unkey.com).
