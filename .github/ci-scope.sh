#!/usr/bin/env bash
# Each PR checkout is a merge commit. Compare the result with its base parent,
# including deletions and both paths of renames. Unknown top-level inputs run both checks.
set -euo pipefail

go=false
web=false
while IFS= read -r -d '' path; do
  case "$path" in
    *.go|web/src/api.ts) go=true ;;
  esac
  case "$path" in
    README.md|CONTRIBUTING.md|site/*) ;;
    web/*) web=true ;;
    cmd/*|internal/*|docs/*|e2e/*|go.mod|go.sum) go=true ;;
    *) go=true; web=true ;;
  esac
done
echo "go=$go"
echo "web=$web"
