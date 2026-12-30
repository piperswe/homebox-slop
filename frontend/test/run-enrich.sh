#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
tmp=$(mktemp -d "${TMPDIR:-/tmp}/homebox-enrich.XXXXXX")
api=
model=
stop() {
  if [ -n "$1" ]; then
    kill "$1" 2>/dev/null || true
    wait "$1" 2>/dev/null || true
  fi
}
cleanup() {
  stop "$api"
  stop "$model"
  rm -rf -- "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

export E2E_BASE_URL=http://127.0.0.1:7746
if curl -s -o /dev/null --max-time 1 "$E2E_BASE_URL/api/v1/status"; then
  echo "Port 7746 already has an HTTP server" >&2
  exit 1
fi
if [ -z "${E2E_API_BINARY:-}" ] || [ -z "${E2E_AITEST_BINARY:-}" ]; then
  E2E_API_BINARY="$tmp/api"
  E2E_AITEST_BINARY="$tmp/aitest"
  (cd ../backend && go build -o "$E2E_AITEST_BINARY" ./app/tools/aitest && go build -tags enrichtest -o "$E2E_API_BINARY" ./app/api)
fi
"$E2E_AITEST_BINARY" -script test/enrich-model.json >"$tmp/url" &
model=$!
export HBOX_AUTH_API_KEY_PEPPER="$(openssl rand -base64 48)"
start() {
  HBOX_WEB_HOST=127.0.0.1 HBOX_WEB_PORT=7746 HBOX_MODE=development HBOX_DEMO=false \
    HBOX_OPTIONS_ALLOW_REGISTRATION="$1" HBOX_OPTIONS_ALLOW_LOCAL_LOGIN=true HBOX_AUTH_RATE_LIMIT_ENABLED=false \
    HBOX_DATABASE_DRIVER=sqlite3 HBOX_STORAGE_CONN_STRING="file://$tmp" \
    HBOX_DATABASE_SQLITE_PATH="$tmp/homebox.db?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite" \
    "$E2E_API_BINARY" >"$tmp/api.log" 2>&1 &
  api=$!
  for i in $(seq 1 180); do
    if ! kill -0 "$api" || ! kill -0 "$model"; then break; fi
    if curl -fs -o /dev/null --max-time 2 "$E2E_BASE_URL/api/v1/status" && [ -s "$tmp/url" ]; then return; fi
    sleep 1
  done
  cat "$tmp/api.log" >&2
  exit 1
}
start true
export E2E_ENRICH_PASSWORD="$(openssl rand -hex 24)"
curl -fsS "$E2E_BASE_URL/api/v1/users/register" -H 'Content-Type: application/json' \
  -d '{"name":"Workshop owner","email":"owner@example.com","password":"'"$E2E_ENRICH_PASSWORD"'"}'
stop "$api"
api=
start false
E2E_ENRICH=true E2E_ENRICH_URL="$(cat "$tmp/url")" pnpm exec playwright test -c test/playwright.enrich.config.ts "$@"
