#!/usr/bin/env bash
set -euo pipefail
endpoint="${BASE_URL:-http://127.0.0.1:8080}"
codes=()
for ((i=0; i<${1:-40}; i++)); do
  code=$(curl -fsS -X POST "$endpoint/api/links" -H 'Content-Type: application/json' \
    --data '{"target":"https://example.org/redirect-demo"}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["code"])')
  codes+=("$code")
  curl -fsS -o /dev/null "$endpoint/r/$code"
done
(IFS=,; printf '%s\n' "${codes[*]}")
