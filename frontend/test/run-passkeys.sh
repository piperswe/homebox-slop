#!/bin/sh
set -eu

frontend_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
passkeys_tmp=$(mktemp -d "${TMPDIR:-/tmp}/homebox-passkeys.XXXXXX")
api_pid=

cleanup() {
  if [ -n "$api_pid" ]; then
    kill "$api_pid" 2>/dev/null || true
    wait "$api_pid" 2>/dev/null || true
  fi
  rm -rf -- "$passkeys_tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

port=${HOMEBOX_TEST_PORT:-7745}
base_url="http://localhost:$port"
# Never run against an existing server. The dedicated API must bind localhost.
if curl -s -o /dev/null --max-time 1 "$base_url/api/v1/status"; then
  echo "Test port $port already has an HTTP server" >&2
  exit 1
fi

api_binary="$passkeys_tmp/homebox-passkeys-e2e"
(cd "$frontend_dir/../backend" && go build -o "$api_binary" ./app/api)

HBOX_WEB_HOST=127.0.0.1 HBOX_WEB_PORT="$port" \
  HBOX_MODE=development HBOX_DEMO=false HBOX_AUTH_RATE_LIMIT_ENABLED=false \
  HBOX_AUTH_API_KEY_PEPPER="$(openssl rand -base64 48)" \
  HBOX_DATABASE_DRIVER=sqlite3 \
  HBOX_DATABASE_SQLITE_PATH="$passkeys_tmp/homebox.db?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite" \
  HBOX_STORAGE_CONN_STRING="file://$passkeys_tmp" \
  HBOX_OPTIONS_ALLOW_REGISTRATION=true HBOX_OPTIONS_ALLOW_LOCAL_LOGIN=true \
  HBOX_AUTH_PASSKEYS_ENABLED=true HBOX_AUTH_PASSKEYS_RP_ID=localhost \
  HBOX_AUTH_PASSKEYS_RP_ORIGINS="$base_url" HBOX_MCP_ENABLED=true \
  "$api_binary" >"$passkeys_tmp/api.log" 2>&1 &
api_pid=$!

attempt=0
while :; do
  if ! kill -0 "$api_pid" 2>/dev/null; then
    echo "The passkey API server exited during startup" >&2
    cat "$passkeys_tmp/api.log" >&2
    exit 1
  fi
  if curl -fs -o /dev/null --max-time 2 "$base_url/api/v1/status" && kill -0 "$api_pid" 2>/dev/null; then
    break
  fi
  attempt=$((attempt + 1))
  if [ "$attempt" -ge 180 ]; then
    echo "The passkey API server did not become ready" >&2
    cat "$passkeys_tmp/api.log" >&2
    exit 1
  fi
  sleep 1
done

cd "$frontend_dir"
# This script owns its server; do not enable the global broad process teardown.
unset TEST_SHUTDOWN_API_SERVER
E2E_PASSKEYS=true E2E_BASE_URL="$base_url" \
  pnpm exec playwright test -c ./test/playwright.config.ts --project=chromium passkeys.browser.spec.ts "$@"
