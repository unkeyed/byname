---
name: byname-checks
description: Choose Byname build, test, and UI fixture commands for a local checkout or Boat VM.
---

Run commands in the project's configured environment. On a Mac using Boat,
send one simple command per sbx exec call. Its guard can misread separators
inside quotes. Avoid shell chains even inside the payload.

- For a clean React build use `sbx exec -- 'make web'`. This installs locked
  dependencies. For a warm rebuild use `sbx exec -- 'npm --prefix web run build'`.
- For Go tests use `sbx exec -- 'make test-with-db'` on a fresh VM with the
  default Compose ports. This waits for Postgres before running make test.
  When doing these steps manually, run version checks, database startup and
  tests separately. For an existing test server use TEST_DATABASE_URL and make test.
- For the binary with UI, make build already orders both builds.
- For HTTP E2E use the isolated stack in CONTRIBUTING.md. Only that disposable
  instance should allow private IPs for its MCP self-check.
- Mock entity pages using web/src/api.ts. Identity and entity list requests
  are shared at /v1/me and /v1/entities. Settings use /e/<slug>/v1/settings.
- On zsh, find files with a quoted name pattern when a match is optional.
  Verify a screenshot's current path and timestamp after sync before opening it.
  If a file is missing, check the producer's output location before recapturing.
