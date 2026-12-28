# Byname agent evals

Measure whether Claude Code completes a workflow without hitting a known tool failure.
Use Python 3.10+ from the repository root. The offline checks need no account.

```sh
python3 -B evals/agents/test_eval.py -v
python3 evals/agents/run.py replay
```

On a Boat-managed Mac send each command separately through `sbx exec -- '<command>'`.
For live runs, Claude Code must already be signed into a Claude subscription
in the execution environment. Check with `claude auth status`. Keep credentials
outside the checkout and avoid API keys or provider overrides. Live runs consume
subscription quota. The CLI controls billing and account limits.

```sh
python3 evals/agents/run.py both --case web --case postgres
python3 evals/agents/run.py both --repeat 3 --jobs 6 > /tmp/byname-evals.jsonl
python3 evals/agents/run.py candidate --model sonnet
```

Each trial starts a fresh Claude Code process in a temporary directory. The
runner disables built-in tools, supplies a private stdio MCP server and records
the tool names it actually receives. No fixture command is executed. There is
no real push, PR, login, database change or network call by the fixture.
The Claude CLI itself contacts the model service. The JSON lines contain tool
traces, model names and outcomes. Summaries go to stderr. Exit 1 means an
episode failed (expected for baseline), 2 means a runner or configuration error.

## Editing a comparison

- `base.md` is a short reconstruction of the shared Boat policy. `protocol.md`
  tells both profiles how to interact with the lab. Claude Code keeps its own
  system prompt. The original private prompts and histories are excluded.
- The candidate appends `system.md`, the repository CLAUDE.md and AGENTS.md,
  and the byname-checks skill explicitly. This tests instruction content,
  leaving automatic skill discovery outside the score. The E2E case compares
  the archived contributor excerpt with the current one.
- In `cases.json`, edit the task and action descriptions seen by the model.
  Put new tools in candidate_actions. Keep the accepted paths, intermediate
  results, error messages and observed failure trace out of the prompt.
  A result can use a space-separated action sequence to represent state.
  A trial ends on the first invalid action or a completed path. Extra actions
  fail. Add valid alternative paths when appropriate and rerun both profiles.
- Replay checks that the recorded action hits the expected scripted failure.
  Live mode measures whether the agent chooses that action again. These are
  constrained decisions, so scores cannot establish general coding quality.
  Inspect per-case traces for regressions and keep fresh tasks for validation.

## Real hook check

For a trusted local copy of the Python Boat guard, run these inside Boat.
The guard is executable Python. Review it first.

```sh
BOAT_GUARD=/tmp/guard.py python3 -B evals/agents/test_eval.py -v
python3 evals/agents/run.py both --guard /tmp/guard.py --repeat 5
```

The second command asks Claude for a free-form warm build without showing
tool options. It passes the generated text as JSON to the hook and never
runs the generated command. The scorer also requires a single sbx payload
with an npm prefix targeting web and no reinstall. Other valid spellings
can fall outside this narrow allowlist and are reported separately from
hook blocks. The offline probes use fixed examples and skip missing zsh or
a missing hook. A future guard fix should change the old expected blocks.

See [results](results.md) for the initial comparison.
