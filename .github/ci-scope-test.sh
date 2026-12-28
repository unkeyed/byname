#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

check() {
  local expected="go=$1"$'\n'"web=$2"
  shift 2
  local actual
  actual=$(printf '%s\0' "$@" | bash ci-scope.sh)
  if [[ "$actual" != "$expected" ]]; then
    printf 'For %s, expected %s, got %s\n' "$*" "$expected" "$actual" >&2
    exit 1
  fi
}

check false false site/src/index.astro README.md
check true false internal/db/jobs_test.go docs/agents.md
check false true web/src/pages/Settings.tsx
check true true web/src/api.ts
check true true web/embed.go
check true true internal/config/monthcap.json web/src/costs.ts
check true true .github/workflows/ci.yml
check true true 'unknown input'
