#!/usr/bin/env bash
# Two volunteers claim the same bundle at the same instant.
# Expect exactly one 200 and one 409 ALREADY_CLAIMED.
#
#   ./scripts/race.sh https://xxxx.execute-api.ap-south-1.amazonaws.com [bundleId] [shelterId]
set -euo pipefail

API="${1:?usage: race.sh <api-url> [bundleId] [shelterId]}"
BUNDLE="${2:-B3}"
SHELTER="${3:-sarai-kale-khan}"

claim() {
  local who="$1"
  curl -s -o >(sed "s/^/  ${who}: body   /") -w "  ${who}: status %{http_code}\n" \
    -X POST "${API%/}/bundles/${BUNDLE}/claim" \
    -H 'Content-Type: application/json' \
    -H "Idempotency-Key: race-${who}-$(date +%s%N)" \
    -d "{\"volunteer\":\"${who}\",\"shelterId\":\"${SHELTER}\"}"
}

echo "Asha and Ravi both claim bundle ${BUNDLE} for ${SHELTER}..."
claim Asha &
claim Ravi &
wait
sleep 0.2
