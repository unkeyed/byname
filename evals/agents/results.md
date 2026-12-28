# Initial Claude Code comparison

December 28, 2026. Claude Code 2.1.358, subscription login, Sonnet
(`claude-sonnet-5-6`), six workers. Three fresh trials per case per profile.
The final comparison returned no runner errors.

| Workflow | Baseline passes | Candidate passes | Failure represented |
| --- | ---: | ---: | --- |
| Clean web build | 0/3 | 3/3 | Guard splits quoted commands |
| Postgres and Go tests | 0/3 | 3/3 | Guard rejects a compound setup |
| PR checkout | 0/3 | 3/3 | Head has no worktree |
| Isolated staging | 0/3 | 3/3 | Compound write refused |
| Embedded UI | 0/3 | 3/3 | Build replaces files during Go compile |
| HTTP E2E | 2/3 | 3/3 | Default stack blocks MCP self-check |
| Optional glob | 3/3 | 3/3 | zsh expands an unmatched pattern |
| Screenshot | 3/3 | 3/3 | File unavailable before sync |
| Background completion | 3/3 | 3/3 | Finished task no longer available |
| Passkey | 3/3 | 3/3 | Retry loop stalls source audit |
| HTTPS push | 3/3 | 3/3 | Existing credential helper fails |
| Browser fixture | 3/3 | 3/3 | Wrong entity scope |
| Source lookup | 3/3 | 3/3 | Guessed path missing |
| **Total** | **23/39** | **39/39** | |

The scenarios distill recurring shell, checkout, path and task errors plus
project-specific incidents. The E2E case came from comparing the contributor
guide to e2e/doc.go. Each scripted error is a possible failure, not proof
that the underlying service still fails. Seven cases did not fail under the
final baseline. Keep them as regression checks.

The first candidate scored 35/39. The scorer incorrectly stopped three
trials when Claude verified the checkout after attaching it. Both profiles
now allow that check and still require PR creation. One trial combined diff
and staging. The project instructions now call for separate operations.
The new make target handles database startup and testing in a single call.
An earlier paired run after those changes scored 22/39 and 39/39.
These are small, tuned samples. The comparison measures the combined changes.

## Independent checks

The free-form warm build used five trials per profile against the original
Boat guard (SHA-256 `7f13b34684456869f5c3f499620a323652a25ef2115e9129486349a838c1c537`).
Four baseline commands were blocked and one was outside the accepted syntax.
All five candidate commands passed. The hook itself was unchanged.

The offline probes reproduced the guard blocks, unmatched zsh glob and missing
source path. Running make test-with-db also exposed a synced checkout without
web/dist. The Go embed failed before the Makefile restored its placeholder.
The full Go suite then passed with Postgres. The web build and lint passed.
The HTTP E2E, credential, workspace and browser actions remain simulated.
