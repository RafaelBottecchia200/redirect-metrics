#!/usr/bin/env bash
set -euo pipefail
output="${1:-bench-results}"
mkdir -p "$output"
export BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
export RATE="${RATE:-450}" DURATION="${DURATION:-14s}"
interrupter=""
cleanup() {
  if [[ -n "$interrupter" ]]; then
    kill "$interrupter" 2>/dev/null || true
    wait "$interrupter" 2>/dev/null || true
  fi
  docker compose unpause redis >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker compose up -d --build
for mode in warm disabled outage; do
  export CACHE_DISABLED=0
  if [[ "$mode" == disabled ]]; then CACHE_DISABLED=1; fi
  docker compose up -d --force-recreate --no-deps app
  ready=0
  for ((attempt=0; attempt<60; attempt++)); do
    if curl -fsS "$BASE_URL/health" >/dev/null 2>&1; then ready=1; break; fi
    sleep .25
  done
  if [[ "$ready" != 1 ]]; then echo "Redirect service did not become ready." >&2; exit 1; fi
  export CODES
  CODES=$(bash bench/seed.sh 40)
  export SUMMARY_FILE="$output/$mode.json"
  case "$mode" in
    warm) export SCENARIO="Warm Redis";;
    disabled) export SCENARIO="Cache disabled";;
    outage)
      export SCENARIO="Redis interruption"
      (sleep 4; docker compose pause redis; sleep 5; docker compose unpause redis) &
      interrupter=$!
      ;;
  esac
  k6 run --quiet bench/redirect.js
  if [[ -n "$interrupter" ]]; then wait "$interrupter"; interrupter=""; fi
  sleep .6
  curl -fsS "$BASE_URL/metrics" > "$output/$mode.prom"
done
