#!/usr/bin/env bash
# Builds the Next.js static export against the deployed API and publishes it to
# the Amplify Hosting app created by the SAM stack (manual zip deployment).
#
#   ./scripts/deploy-web.sh [stack-name] [region]
set -euo pipefail

STACK="${1:-blanket-run}"
REGION="${2:-ap-south-1}"
ROOT="$(cd "$(dirname "$0")/.." && pwd)"

output() {
  aws cloudformation describe-stacks --stack-name "$STACK" --region "$REGION" \
    --query "Stacks[0].Outputs[?OutputKey=='$1'].OutputValue" --output text
}

API_URL="$(output ApiUrl)"
APP_ID="$(output AmplifyAppId)"
WEB_URL="$(output WebUrl)"
BRANCH=main

echo "Building web against ${API_URL}"
cd "$ROOT/web"
npm ci --silent
NEXT_PUBLIC_API_URL="$API_URL" npm run build

ZIP="$(mktemp -d)/site.zip"
(cd out && zip -qr "$ZIP" .)

echo "Uploading to Amplify app ${APP_ID} (${BRANCH})"
read -r JOB_ID UPLOAD_URL < <(aws amplify create-deployment --app-id "$APP_ID" --branch-name "$BRANCH" \
  --region "$REGION" --query '[jobId, zipUploadUrl]' --output text)
curl -sS --fail -T "$ZIP" "$UPLOAD_URL"
aws amplify start-deployment --app-id "$APP_ID" --branch-name "$BRANCH" --job-id "$JOB_ID" \
  --region "$REGION" >/dev/null

for _ in $(seq 1 60); do
  STATUS="$(aws amplify get-job --app-id "$APP_ID" --branch-name "$BRANCH" --job-id "$JOB_ID" \
    --region "$REGION" --query 'job.summary.status' --output text)"
  case "$STATUS" in
    SUCCEED) echo "Live: ${WEB_URL}"; exit 0 ;;
    FAILED|CANCELLED) echo "Amplify job ${JOB_ID} ${STATUS}" >&2; exit 1 ;;
  esac
  sleep 3
done
echo "Timed out waiting for Amplify job ${JOB_ID}" >&2
exit 1
