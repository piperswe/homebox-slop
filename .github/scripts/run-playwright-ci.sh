#!/usr/bin/env bash
set -euo pipefail

if [[ -n "$RUNTIME_DIGEST" ]]; then
  echo 'Pulling the published Playwright runtime.'
  docker pull "$RUNTIME_DIGEST"
  image="$RUNTIME_DIGEST"
else
  echo 'Loading the shared fallback runtime.'
  docker load --input "$RUNNER_TEMP/playwright-runtime.tar.zst"
  image="$RUNTIME_IMAGE"
fi

tar -xzf "$RUNNER_TEMP/api.tar.gz" -C "$RUNNER_TEMP" go/bin/api
tar -xzf "$RUNNER_TEMP/playwright-deps.tar.gz" -C "$RUNNER_TEMP"
mkdir -p "$RUNNER_TEMP/blob-report"

case "$DETAIL_MODE" in
  adaptive) adaptive=true ;;
  legacy) adaptive=false ;;
  *) echo "Unknown presentation mode: $DETAIL_MODE" >&2; exit 1 ;;
esac

docker run --rm --init --ipc=host --workdir /app/frontend \
  --env HBOX_ADAPTIVE_ITEM_DETAIL="$adaptive" --env HBOX_FORCE_LEGACY_ITEM_DETAIL=false \
  --env E2E_DETAIL_MODE="$DETAIL_MODE" --env PLAYWRIGHT_BLOB_OUTPUT_NAME="report-$DETAIL_MODE-$SHARD_INDEX.zip" \
  --env CI=true --env PLAYWRIGHT_BLOB_OUTPUT_DIR=/reports \
  --env E2E_API_BINARY=/app/homebox --env HBOX_LOG_LEVEL=debug \
  --env HBOX_OPTIONS_ALLOW_REGISTRATION=true \
  --mount "type=bind,source=$RUNNER_TEMP/blob-report,target=/reports" \
  --mount "type=bind,source=$RUNNER_TEMP/go/bin/api,target=/app/homebox,readonly" \
  --mount "type=bind,source=$RUNNER_TEMP/app/frontend/node_modules,target=/app/frontend/node_modules,readonly" \
  --mount "type=bind,source=$PWD/frontend/package.json,target=/app/frontend/package.json,readonly" \
  --mount "type=bind,source=$PWD/frontend/lib/api/types/data-contracts.ts,target=/app/frontend/lib/api/types/data-contracts.ts,readonly" \
  --mount "type=bind,source=$PWD/frontend/public/no-image.jpg,target=/app/frontend/public/no-image.jpg,readonly" \
  --mount "type=bind,source=$PWD/frontend/test,target=/app/frontend/test,readonly" \
  "$image" sh -ec '
    installed=$(node -p "require(\"./node_modules/@playwright/test/package.json\").version")
    if [ "$installed" != "$PLAYWRIGHT_RUNTIME_VERSION" ]; then
      echo "Playwright dependency $installed does not match runtime $PLAYWRIGHT_RUNTIME_VERSION" >&2
      exit 1
    fi
    exec sh ./test/run-playwright.sh --shard="$1"
  ' -- "$SHARD_INDEX/$SHARD_TOTAL"
