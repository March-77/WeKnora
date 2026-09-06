#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
REPO_ROOT=$(CDPATH= cd -- "$SCRIPT_DIR/.." && pwd)
BENCHMARK_DIR="$REPO_ROOT/benchmarks/evalops-smoke"
SOURCE_CONFIG=${EVALOPS_CONFIG:-benchmark.yaml}
ARTIFACT_DIR=${EVALOPS_ARTIFACT_DIR:-$REPO_ROOT/artifacts/evalops-smoke}

require_env() {
  if [ -z "${!1:-}" ]; then
    echo "missing required environment variable: $1" >&2
    exit 2
  fi
}

require_env WEKNORA_HOST
require_env WEKNORA_API_KEY
require_env EVALOPS_EMBEDDING_MODEL_ID
require_env EVALOPS_CHAT_MODEL_ID

case "$EVALOPS_EMBEDDING_MODEL_ID$EVALOPS_CHAT_MODEL_ID" in
  *[!A-Za-z0-9._:-]*)
    echo "model IDs may contain only letters, numbers, dot, underscore, colon, and hyphen" >&2
    exit 2
    ;;
esac

if [ "${EVALOPS_BUILD_STACK:-0}" = "1" ]; then
  if [ ! -f "$REPO_ROOT/.env" ]; then
    echo "EVALOPS_BUILD_STACK=1 requires a configured $REPO_ROOT/.env" >&2
    exit 2
  fi
  (cd "$REPO_ROOT" && docker compose up -d --build app frontend)
fi

TEMP_CONFIG=$(mktemp "$BENCHMARK_DIR/.evalops-acceptance.XXXXXX.yaml")
TEMP_WIKI_REQUEST=""
cleanup() {
  rm -f -- "$TEMP_CONFIG"
  if [ -n "$TEMP_WIKI_REQUEST" ]; then
    rm -f -- "$TEMP_WIKI_REQUEST"
  fi
}
trap cleanup EXIT INT TERM

sed \
  -e "s/REPLACE_WITH_EMBEDDING_MODEL_ID/$EVALOPS_EMBEDDING_MODEL_ID/g" \
  -e "s/REPLACE_WITH_CHAT_MODEL_ID/$EVALOPS_CHAT_MODEL_ID/g" \
  "$BENCHMARK_DIR/$SOURCE_CONFIG" >"$TEMP_CONFIG"

cd "$REPO_ROOT/cli"
RUN_ARGS=(eval run --config "$TEMP_CONFIG" --wait --output "$ARTIFACT_DIR" --format json)
if [ -n "${EVALOPS_BASELINE_RUN_ID:-}" ]; then
  RUN_ARGS+=(--baseline "$EVALOPS_BASELINE_RUN_ID")
fi
go run . "${RUN_ARGS[@]}"

# For the budgeted production embedding/Wiki experiment, use
# scripts/evalops/cache_experiment.py with --execute and a reviewed budget.
