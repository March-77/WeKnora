#!/usr/bin/env bash
set -euo pipefail
for name in WEKNORA_HOST WEKNORA_API_KEY EVALOPS_EMBEDDING_MODEL_ID EVALOPS_CHAT_MODEL_ID EVALOPS_BASELINES EVALOPS_CACHE EVALOPS_PROFILE EVALOPS_CAMPAIGN EVALOPS_STAGE EVALOPS_BUDGET; do
  test -n "${!name:-}" || { echo "missing required variable: $name" >&2; exit 2; }
done
mkdir -p artifacts/ci-evalops
git rev-parse HEAD > artifacts/ci-evalops/code-commit.txt
# The runner contract provides the reviewed cloud deployment and its existing
# campaign state. This entry is manual and requires separate remote permission.
test -f .env || { echo 'ephemeral runner must provision .env' >&2; exit 2; }
docker compose -f docker-compose.yml -f scripts/evalops/ci-compose.yaml up -d --build app frontend > artifacts/ci-evalops/stack.log 2>&1
ready=0
for attempt in $(seq 1 60); do
  if curl --fail --silent --max-time 5 "$WEKNORA_HOST/health" > artifacts/ci-evalops/health.json; then ready=1; break; fi
  sleep 5
done
test "$ready" = 1 || { echo 'evaluation server did not become healthy' >&2; exit 2; }
python scripts/evalops/suite.py prepare --profile "$EVALOPS_PROFILE" \
  --cache "$EVALOPS_CACHE" --output artifacts/ci-evalops/bundles \
  --embedding "$EVALOPS_EMBEDDING_MODEL_ID" --generation "$EVALOPS_CHAT_MODEL_ID" \
  --accept-unverified-license
# No implicit baseline promotion, campaign resets, or CI dataset downloads.
python scripts/evalops/suite.py run --input artifacts/ci-evalops/bundles \
  --output artifacts/ci-evalops/results --baselines "$EVALOPS_BASELINES/$EVALOPS_PROFILE.json" \
  --allow-paid --budget "$EVALOPS_BUDGET" --campaign "$EVALOPS_CAMPAIGN" --stage "$EVALOPS_STAGE"
