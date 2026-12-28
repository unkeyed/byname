#!/usr/bin/env bash
set -euo pipefail

# Balance the database-heavy packages by runtime. New packages run in rest.
packages=$(go list ./...)
selected=()
while IFS= read -r pkg; do
  case "$pkg" in
    */internal/httpapi) group=api ;;
    */internal/checks|*/internal/search|*/internal/notify|*/internal/auth|*/internal/entities) group=checks ;;
    */internal/sources|*/internal/results|*/internal/config|*/internal/discovery|*/internal/changes) group=sources ;;
    *) group=rest ;;
  esac
  if [[ "$group" == "$1" ]]; then
    selected+=("$pkg")
  fi
done <<< "$packages"

if (( ${#selected[@]} == 0 )); then
  echo "Empty Go test group: $1" >&2
  exit 1
fi
go test "${selected[@]}"
