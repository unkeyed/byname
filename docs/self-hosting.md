# Self-host Byname

Run Byname and Postgres with Docker Compose, or deploy the app on any host that runs containers.

Byname runs the app and scheduler in one container. If you use Unkey Compute, follow [Deploy Byname to Unkey](deploy-unkey.md).

## Run it with Docker Compose

You need Docker with Compose v2.

1. Clone the repository, create an encryption key, and start the stack:

   ```sh
   git clone https://github.com/unkeyed/byname.git
   cd byname
   echo "ENCRYPTION_KEY=$(openssl rand -base64 32)" >> .env
   docker compose up -d --build --wait
   ```

   `ENCRYPTION_KEY` encrypts the provider keys, the search engine credentials, the secrets of the places notifications go and two-factor seeds that Byname stores, so a database backup alone does not reveal them. Keep `.env` with your other secrets. Compose builds the image, starts Postgres 17 and Byname, and returns when both pass their health checks.

2. Check that Byname is up:

   ```sh
   curl -i http://localhost:8080/healthz
   ```

   The answer is `HTTP/1.1 200 OK`.

3. Print the setup link:

   ```sh
   docker compose logs app | grep -A2 'Open this link'
   ```

   Open the link, enter your name and email, and register a passkey with your fingerprint, face or device PIN. You are the first user and an Admin. The link works once. [Sign-in](sign-in.md) covers providers, roles, two-factor and passwords.

4. Add your brand, domain, competitors and questions. Keep the [recommended AI apps](engines/surfaces.md) or choose **Customize**. Supply a Treg token or your own keys. **Test and continue** tests each active app and model that still needs a test. You can also connect search engines and turn on social mentions.
5. Review the schedule, spend caps and estimated costs per check and per month. Select **Start first check**. Open **This week** to see the [scores](scores.md) and **Next actions**.

Postgres keeps its data in the `db` volume that `docker-compose.yml` declares. `docker compose down` stops the stack and keeps the data. `docker compose down -v` also deletes the data.

### Change the ports

If port 8080 or 5432 is taken, set `BYNAME_PORT` or `BYNAME_DB_PORT` when you start the stack:

```sh
BYNAME_PORT=18080 BYNAME_DB_PORT=15432 docker compose up -d --build --wait
```

### Set other variables

Compose passes `ENCRYPTION_KEY`, `ENCRYPTION_KEY_PREVIOUS`, `PUBLIC_URL`, `SETUP_TOKEN`, `PASSWORD_LOGIN`, `ALLOWED_EMAIL_DOMAINS`, the `GOOGLE_*`, `GITHUB_*` and `OIDC_*` sign-in variables, and `GSC_GOOGLE_CLIENT_ID` and `GSC_GOOGLE_CLIENT_SECRET` from your shell or from a `.env` file next to `docker-compose.yml`. To offer Sign in with Google for Search Console, put the client in `.env` and restart:

```sh
echo 'GSC_GOOGLE_CLIENT_ID=1234-abc.apps.googleusercontent.com' >> .env
echo 'GSC_GOOGLE_CLIENT_SECRET=your-client-secret' >> .env
docker compose up -d --wait
```

For any other variable, create `docker-compose.override.yml`. Compose merges it into `docker-compose.yml` on every `docker compose` command:

```yaml
services:
  app:
    environment:
      UNKEY_ROOT_KEY: your-unkey-root-key
      UNKEY_API_ID: api_123
```

[Configuration](configuration.md) lists every variable. Provider keys, the Treg token and where notifications go are not variables. You enter them in the app, which stores them encrypted.

Compose publishes Byname and Postgres on `127.0.0.1` only. To reach Byname from other machines, put an HTTPS proxy in front of it and set `PUBLIC_URL` to the proxy's URL.

## Run it on any container host

Use the prebuilt image `ghcr.io/unkeyed/byname` on any host that runs containers, such as Fly.io, Railway, Render, Kubernetes, or a VM with Docker. Each release is tagged with its version, for example `ghcr.io/unkeyed/byname:0.1.0`, and the newest release is also `latest`. The image is built for `linux/amd64` and `linux/arm64`.

1. Create a Postgres database that the host can reach, and copy its connection URL.
2. Start the container with `DATABASE_URL`, the HTTPS URL people will open Byname at as `PUBLIC_URL`, and an `ENCRYPTION_KEY` from `openssl rand -base64 32` that you store with your other secrets:

   ```sh
   docker run -d --name byname -p 8080:8080 \
   	-e DATABASE_URL='postgres://user:pass@db.example.com:5432/byname' \
   	-e PUBLIC_URL=https://byname.example.com \
   	-e ENCRYPTION_KEY='your-32-byte-base64-key' \
   	ghcr.io/unkeyed/byname:latest
   ```

3. Point the host's health check at `GET /healthz`. It returns 200 while the process runs and does not query the database.
4. Put HTTPS in front of Byname at `PUBLIC_URL`. If the proxy writes the client address to a header, set `CLIENT_IP_HEADER` to it, so failed sign-ins and other per-address limits apply per client instead of to everyone behind the proxy at once.
5. Open the setup link from the container log (`docker logs byname`) and register a passkey. [The setup link](sign-in.md#the-setup-link) explains it.

The container contract is short:

- Byname listens on `$PORT`, which defaults to `8080`.
- One process serves the web UI, the REST API under `/v1`, the MCP server at `/mcp` and the health checks, and runs the scheduler.
- On `SIGTERM`, Byname stops taking new requests and waits up to 20 seconds for open requests to finish. A check in progress stops queueing calls and resumes on the next start.
- Byname keeps no state on disk. You can run several replicas against one database. Migrations, the setup link, scheduled checks, the search engine sync and the site changes jobs each take a Postgres advisory lock, so a second replica never starts the same check, sync or poll twice.
- One check runs at a time across every replica. The replica running it renews a lease on it every 30 seconds. If that replica crashes, hangs or is replaced by a new deployment, another one takes the check over within 90 seconds and carries on from the last stored answer. A lost database connection pauses a check instead of failing it, and the next pass resumes it.
- Byname compresses the web UI's files and its JSON reports itself, so a proxy does not need to. Leave `Accept-Encoding` as the browser sent it. If the proxy compresses too, it must skip responses that already have a `Content-Encoding`, as most do. Byname leaves sign-in, account and key responses uncompressed on purpose.
- Byname writes JSON logs to stdout.

## Detect a stalled instance

Use `GET /healthz` for liveness. Monitor `GET /readyz` separately for availability. It runs `SELECT 1` through the same connection pool as sign-in, the API and MCP. It returns 200 on success or 503 if the query fails or takes more than a second, including time spent waiting for a connection. Repeated readiness failures while liveness stays green mean the process can answer HTTP but its database path needs attention. A database outage can affect every replica, so keep automatic restarts tied to liveness.

Each response carries an `X-Request-ID`. Search the JSON logs for the matching `request_id` and check the operation and `duration_ms`.

- An `acquire` log shows time spent getting a connection. Compare `in_use` with `max` and check `connecting`. If the pool stays full, look for long queries and lock waits in Postgres. If connections cannot open, check the database's connection limit and which replicas are still running.
- A `query` or `batch` log covers execution and reading the results. Check for blocked statements or unusually expensive reports.
- A `slow sign-in lock` log means sign-in or OAuth waited for another attempt or for the database. If many token exchanges queue together, check that `CLIENT_IP_HEADER` identifies clients correctly behind your trusted proxy. The lock covers each attempt separately. Byname only retries lock acquisition and never replays token rotation.
- A `report queue full` log means heavy reports reached their concurrency limit. Retrying a read after the delay in `Retry-After` is safe. Check the outcome of writes before repeating them, especially an OAuth refresh that rotates a token.
- A `request canceled` log means the caller or a proxy disconnected. Check earlier events for the same request before attributing the failure to that route.

The request pool waits up to three seconds for a connection and allows 15 seconds per database operation. Background jobs have their own pools and longer limits. Historical metrics, cited sources, prompt history and engine reports share up to half the request pool across entities. Excess reports wait for up to six seconds without holding a connection. Identical dashboard reads for the same entity and filters share work until the read finishes. These reads have a 20-second budget including queue time. The web app stops waiting for a read after 25 seconds.

## How the schedule works

The scheduler runs inside the container, so you need no cron service. Every minute it does each of these that is due:

- Starts the AI check when its time comes. You set how many days apart checks run, the time of day and how many times each question is asked under **Settings > Schedule and limits**, with **Pause** and **Check now**. A check missed while no process was running starts on the next start. A check missed while paused does not.
- Syncs each connected search engine, Google Search Console and Bing Webmaster Tools, once a day, and retries an engine an hour after its sync fails. After a sync that succeeds, it raises that engine's **Goal reached** and **Search clicks moved** notifications. After a Google sync, it runs the site changes jobs `recrawl_watch` and `verdicts`. See [Search engines](search.md#the-daily-sync) and [Site changes](changes.md#recrawl-watch).
- Polls the connected GitHub repository for merged pull requests once an hour, as the `site_changes` job.
- Refreshes each AI app's model list once a day.
- Deletes raw provider responses past the retention set under **Settings > General**, once a day.
- Fetches pages that answers newly linked to, to see whether they name you. Pages a site does not serve are [read through Treg](engines/treg.md#reading-cited-pages) when a token is saved.

**Check now** shows what the check will cost, then queues it in the background and never runs it inside the request, so a long check survives a request timeout. It does not move the schedule. **Settings > Schedule and limits** shows the latest check whatever started it, the schedule, **Check now** or **Start first check**, and `GET /v1/settings` has it as `last_check`. Its `next_check` gives the next scheduled check as a day and time in the instance's time zone, how many days away it is, and how often checks run after it.

Nothing that costs money runs before onboarding is finished: no AI check, no social search and no cited page read through Treg, even with the token saved. Model lists, the search engines and GitHub cost nothing, so those jobs run as soon as they are set up. Social searches also wait until someone turns them on under **Settings > Social**. See [Social](social.md).

## Upgrade

Pull or build the new image and restart the container. Byname applies new migrations when it starts and has no command to undo them, so back up the database before you upgrade.

Upgrading from v0.2.0 or earlier, when Search Console was the only search engine, keeps what it stored. The Search Console connection shows on the Google card under **Settings > Search engines**, with the same property and credential. Its synced days, goals and syncs in the jobs log carry over as Google's. You don't connect again, and the first sync after the upgrade does not repeat a notification already sent. Links in notifications sent before the upgrade still open the right page.

With Docker Compose:

```sh
git pull
docker compose up -d --build --wait
```

If `DATABASE_URL` cannot create tables, run `byname migrate` with `MIGRATION_DATABASE_URL` before you start the new version. [`MIGRATION_DATABASE_URL`](configuration.md#migration_database_url) explains it.

## Back up

All state is in Postgres: settings, questions, every answer with its raw response, search engine data, site changes, people and keys. Back it up as you would any Postgres database, for example with `pg_dump`. With Docker Compose:

```sh
docker compose exec -T db pg_dump -U byname byname > byname-backup.sql
```

A backup holds the stored secrets only in encrypted form. Keep `ENCRYPTION_KEY` somewhere other than next to the backup, and keep it: without it, a restored database cannot read its provider keys or the secrets of the places notifications go.

Raw responses are the largest part of the database. To keep it small, set **Raw response retention** under **Settings > General** to a number of days. Answers, the brands they name and their links stay. Only the raw provider body goes.

## Rotate the encryption key

Set `ENCRYPTION_KEY_PREVIOUS` to the current key and `ENCRYPTION_KEY` to a new one, restart, then remove `ENCRYPTION_KEY_PREVIOUS` and restart again. [`ENCRYPTION_KEY`](configuration.md#encryption_key) has the details and what to do if you lose the key.

## Recover a locked-out account

If someone loses every way to sign in, such as their only passkey, run `byname recover` with their email. It needs the same `DATABASE_URL` and `PUBLIC_URL` as the server:

```sh
DATABASE_URL='postgres://...' PUBLIC_URL=https://byname.example.com byname recover ada@example.com
```

With Docker, run `docker run --rm -e DATABASE_URL=... -e PUBLIC_URL=... ghcr.io/unkeyed/byname recover ada@example.com`. From a clone, run `go run ./cmd/byname recover ada@example.com`. The command prints a link that works once, for an hour. Opening it registers a new passkey for that account and signs it out everywhere else. Only someone with the database credentials can run it, and they can change every account anyway.

To avoid needing it, give every account two ways to sign in, such as a passkey on a laptop and one on a phone. **Settings > Account** warns while an account has only one.
