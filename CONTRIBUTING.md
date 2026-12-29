# Contributing to Byname

This page covers running Byname from source, the checks a change has to pass, the house rules, and the most common contribution: a new surface or provider.

## How the code fits together

- One Go binary, `cmd/byname`, runs the scheduler and serves the React UI, the REST API under `/v1` and the MCP server at `/mcp`. `/healthz` checks the process and `/readyz` checks database access through the request pool. A path under `/e/<slug>` is the same path in that entity, and a path without it is the first entity's. `byname migrate` and `byname recover` are subcommands of the same binary.
- Postgres holds all state. Byname applies its migrations from `internal/db/migrations` when it starts.
- Each brand an instance tracks is an entity. The first entity's tables are in the install's own schema, the first on the role's `search_path`: `public` unless `DATABASE_URL` or the role sets another. In Go, `db.Home` is that schema. Every later entity has its own schema, `entity_<id>`, with a copy of every table except the shared ones: people and how they sign in, API keys, OAuth and the provider keys, all listed in `db.SharedTables`. `db.In` binds a pool to one entity. `internal/entities` builds each entity's services on its bound pool, starts its scheduler and alert delivery once, and brings an entity another replica added live on its next refresh.
- The service packages do every read and write: `internal/config` (settings, brands, questions, surfaces, credentials, onboarding), `internal/checks` (queueing and running checks), `internal/results` (everything the result pages read, and `run_sources`, which it adds up in the background for the sources report), `internal/discovery` (brands answers name that you don't track), `internal/logos` (brand logos), `internal/search` (Google Search Console and Bing Webmaster Tools), `internal/changes` (site changes, recrawl watch and verdicts), `internal/social` (social mentions and digests), `internal/notify` (alerts and channels), `internal/sources` (cited pages), `internal/instance` (whether the instance is set up, and what it costs) and `internal/auth` (people, keys and OAuth).
- `internal/httpapi/server.go` holds the one route table. `internal/mcpserver` registers each MCP tool. Both call the same service methods, so REST, MCP and the UI see the same thing.
- `internal/engines` asks one question on one surface. `registry.go` is the one list of surfaces and their pinned endpoints, and `routes.go` the one list of routes and adapters.
- `internal/scheduler` runs every minute: due checks, the daily search engine sync with the site changes follow-up after it, the hourly GitHub poll, the daily model list refresh, social searches, reading answers for other brands, logo lookups, raw response pruning and cited-source fetching.

## Run Byname from source

You need Go 1.26, Node.js 24, and Docker.

```sh
make dev
```

`make dev` starts Postgres in Docker on port 5432 and runs the Go server on <http://localhost:8080>. It keeps an `ENCRYPTION_KEY` in `.byname-dev-key`, which git ignores, so secrets you store while developing stay readable across restarts. On an empty database it prints a setup link. Open it and register a passkey to create your account.

The Go binary embeds the web UI from `web/dist`. To work on the UI, run Vite in a second terminal:

```sh
cd web
npm ci
npm run dev
```

Open <http://localhost:5173>. Vite reloads the UI on every change and forwards `/v1`, `/auth`, `/mcp` and `/healthz` to the Go server on port 8080. Passkeys need `PUBLIC_URL` to match the address in your browser, so set `PUBLIC_URL=http://localhost:5173` for the server when you sign in through Vite.

To build the binary with the UI inside, run `make build`. The result is `bin/byname`.

When iterating on Go code, run `make web-fast` before compiling to reuse an unchanged UI. The first run does a clean web build. Later runs compare the contents of the web sources, lockfile and built files, plus the Node version, platform, architecture, `NODE_ENV` and `VITE_*` variables. Use `make web` for a clean rebuild after changing external tools or npm settings. Release builds always build from scratch.

To try checks without paying for calls, point Byname at a fake Treg with `TREG_BASE_URL`. [Configuration](docs/configuration.md#development-and-test-overrides) lists every override for tests and local development. Never set them in production.

## Check your change

CI runs lint on every pull request and selects the remaining checks based on the files that changed. A push to main runs them all.

```sh
make lint                 # gofmt, go vet (also on the e2e package), the web unit tests and the repo's grep rules
make test                 # unit tests and Postgres tests
cd web && npm run build   # TypeScript check and production build
```

`make test` needs Postgres. `make dev` starts it, or run `docker compose up -d --wait db`. Each test gets its own freshly migrated database, named `byname_test_<random>`, which it drops afterwards. If Postgres is unreachable, the tests fail instead of skipping. To use another server, set `TEST_DATABASE_URL` to a role that can create databases:

```sh
TEST_DATABASE_URL='postgres://byname:byname@localhost:55432/byname?sslmode=disable' go test -count=1 ./...
```

While iterating, use `make test GO_PACKAGES='./internal/auth ./internal/httpapi'` to run just the affected packages. Run the full `make test` before submitting. `make test GO_TEST_SKIP=<regexp>` skips tests by name.

If your workspace sync excludes `dist`, these Make targets restore the empty embed placeholder automatically. For direct Go commands, run `make web/dist/.gitkeep` once. No Node install or UI build is needed for Go tests.

For repeated uncached database tests, `make test-fast` starts a separate Postgres 17 container on a free loopback port. It uses up to 1 GiB of RAM for disposable data. Each run migrates one fresh template, then gives each test a private copy. Upgrade and custom-schema tests still migrate from scratch. Use the regular `make test` for CI parity and migration changes.

Run a package with `make test-fast PKG=./internal/social` or select tests with `TEST_FLAGS='-run TestFetch -count=1'`. The container stays warm between runs. Stop it with `docker compose stop test-db` to release the memory and discard its data.

For the default local Compose database, `make test-with-db` starts Postgres, waits for it to be ready and runs `make test`.

The end-to-end tests drive a running Byname over HTTP. Use a fresh, isolated test stack. The MCP grading test calls the instance’s own private address. Enable private IP access only for this disposable stack. It needs an `ENCRYPTION_KEY` in `.env`:

```sh
grep -q ENCRYPTION_KEY .env 2>/dev/null || echo "ENCRYPTION_KEY=$(openssl rand -base64 32)" >> .env
SOURCES_ALLOW_PRIVATE_IPS=true docker compose up -d --build --wait
make e2e E2E_SETUP_TOKEN=<token from the setup link>
```

The suite creates its account with a software passkey and saves the passkey, so later runs need no token. `e2e/doc.go` lists the other variables. The e2e tests carry the `e2e` build tag, so `go test ./...` skips them.

The site in `site/` is an Astro app that serves the landing page and renders `docs/*.md`. Its build fails on a doc missing from the sidebar, a broken link between docs, or a missing heading:

```sh
cd site
npm ci
npm run build   # or npm run dev to preview at localhost:4321
```

The build generates social cards and crawls the standalone site on a temporary loopback port. Run `npm run check-seo` in `site/` to recheck the last build. It checks the sitemap, crawler access, internal links, metadata, structured data and image sizes without contacting production.

After building, run `npx playwright install chromium webkit` once in `site/` or `web/`, then `npm run check-ui` in each directory you built. On a fresh Linux host, add `--with-deps` to the install command. Both suites start a local server.

- The site checks menus, the guide outline and the screenshot viewer. Changes to `site/` or `docs/` run these checks in CI.
- The app checks the entity switcher, navigation, report tabs and team controls with fixture responses. Changes to `web/` run these checks in CI.

For a new post or comparison, add its title, summary and dates to `site/src/lib/reading.ts`. Set each guide’s preview title and optional report screenshot in `site/src/lib/pages.ts`. Each entry in `cardLines` is one line of the social card. The last line appears in blue.

Social cards use the local fonts and hero artwork in `site/src/lib/render-card.ts`. When changing the artwork, update the image version in `site/src/lib/seo.ts` so new shares get a fresh URL. Build the site and copy `site/dist/client/og/home.jpg` to `docs/images/byname.jpg` for the README.

## Follow the house rules

- Keep SQL in the service packages named in [How the code fits together](#how-the-code-fits-together), and in `internal/db`.
- Make each HTTP handler and each MCP tool call one service method. A handler decodes, calls, and encodes. Any logic beyond that belongs in the service.
- Make every write an upsert on a natural key, so a retry, a replay or a second replica ends in the same state.
- Never edit a migration that has been released. Add a new numbered file instead, on one of two tracks:
  - A change to a table every entity has, such as `brand` or `surface`, goes in `internal/db/migrations/entity`. Byname applies it to the install's own schema and to every `entity_<id>` schema, and records it per entity in `entity_migration`. Write it without schema names.
  - A change to a shared table goes in `internal/db/migrations`, the global track, applied once and recorded in `schema_migrations`.

  A file that waits more than 0.3 seconds for a lock is rolled back and run again from the start. Put the statements that lock existing tables before any slow backfill, so a retry does not repeat the backfill.

  `TestEntityBaselineMatchesPublic` fails when a global migration changes an entity's table. `internal/db/migrations/entity/000_baseline.sql` is generated by `make entity-baseline` and is never edited by hand.
- Key an advisory lock with `db.EntityLock` unless the work is shared by every entity, as sign-in is.
- When you add or change a route in `internal/httpapi/server.go`, update `internal/httpapi/openapi.yaml`. `TestRoutesMatchOpenAPI` fails when the two disagree. Every route needs an access class (`TestEveryRouteHasAnAccessClass`), and every route an API key can call needs an MCP tool with the same scope (`TestEveryAPIKeyRouteHasAnMCPTool`).
- Encrypt every secret with `internal/secretbox`, never return one from any API, and let only a signed-in Admin set it.
- Assert behavior against real Postgres. Fake external services with recorded or documented response shapes.
- Finish reading or close query rows before asking the pool for another connection, including through a helper. A deferred close protects error paths, but the connection stays checked out until the rows are consumed or closed. Run `go test -run '^$' -bench Dashboard -benchmem ./internal/results` to measure report time, allocations and connection use against a populated database.
- Keep each commit to one purpose, and say why in its message.

## Add a surface or a provider

A surface is a row in a table, so adding one touches a few known places and nothing else. Onboarding, **Settings > AI apps**, the REST API and MCP all read the registry.

1. Add the surface key to `internal/engines/engines.go`, and a row to `registry` in `internal/engines/registry.go` with its title, pinned endpoint and default fidelity. A new provider family gets its own file, such as `internal/engines/serpapi.go`, with the request builder and the parser for its native response.
2. Add an entity migration in `internal/db/migrations/entity` that allows the new key in the `surface` table's `CHECK` constraint. Released migrations stay untouched, so this is a new file.
3. Add at least one real response body as `internal/engines/testdata/<family>/<endpoint id>.json`, or a hand-made one as `<endpoint id>.<case>.synthetic.json`, and the expected parse as `<name>.want.json` next to it. `TestEveryEndpointHasFixtures` fails until you do, and `go test ./internal/engines -update` writes the `.want.json` files from the parser for you to review.
4. Document it: add the surface to the table in `docs/engines/surfaces.md`, or a page under `docs/engines/` for a new route family, and add that page to the sidebar in `site/src/lib/site.ts`.

A direct model provider or gateway is a row in `adapters` in `internal/engines/routes.go` plus its own file, with fixtures under `testdata/<provider>/`.

## Add a search engine

A search engine is one adapter file and one entry in a registry. Connecting, the daily sync, storage, goals, notifications, the REST API and MCP read the registry, so they need no change.

1. Write `internal/search/<engine>.go`, with `google.go` and `bing.go` as examples. Its `providerSpec` gives the title, the ways to connect, the engine's calendar, how many days one row of searches covers (`StepDays`) and `Notes` on how its numbers differ. Its adapter has three methods: `verify` checks a pasted key, `sites` lists the sites the key can read, and `pull` parses the engine's API into reports. The adapter never touches SQL.
2. Add a `Provider` value and the spec to `registry` in `internal/search/search.go`. The value is stored in every row, so it never changes once released.
3. Add a fake of the engine's API to `internal/search/searchtest`, built from its documented response shapes, and test the sync against it. Add a `*_BASE_URL` override in `cmd/byname/main.go` that points the adapter at the fake, with a warning at start.
4. Document the engine in `docs/search.md`, and the override in `docs/configuration.md`.

## Release

Maintainers release by pushing a version tag:

```sh
git tag v0.1.0
git push origin v0.1.0
```

`.github/workflows/release.yml` builds the image for `linux/amd64` and `linux/arm64` and pushes it to `ghcr.io/unkeyed/byname` with the version (`0.1.0`), the minor version (`0.1`), and `latest`. A pre-release tag such as `v0.2.0-rc.1` gets only its own version.

Unkey and `docker pull` need the image without credentials. After the first release, check that the package's visibility is **Public** in the package settings on GitHub.
