#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"

check() {
  local expected="go=$1"$'\n'"web=$2"$'\n'"site=$3"
  shift 3
  local actual
  actual=$(printf '%s\0' "$@" | bash ci-scope.sh)
  if [[ "$actual" != "$expected" ]]; then
    printf 'For %s, expected %s, got %s\n' "$*" "$expected" "$actual" >&2
    exit 1
  fi
}

check false false false README.md
check false false true site/src/index.astro README.md
check true false true docs/agents.md
check true false false internal/db/jobs_test.go
check false true false web/src/pages/Settings.tsx
check true true false web/src/api.ts
check true true false web/embed.go
check true true false internal/config/monthcap.json web/src/costs.ts
check true true true .github/workflows/ci.yml
check true true true 'unknown input'
