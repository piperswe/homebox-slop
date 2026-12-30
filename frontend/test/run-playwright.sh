#!/bin/sh
set -eu

frontend_dir=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)
e2e_tmp=$(mktemp -d "${TMPDIR:-/tmp}/homebox-playwright.XXXXXX")
e2e_api_pid=

cleanup() {
  if [ -n "$e2e_api_pid" ]; then
    kill "$e2e_api_pid" 2>/dev/null || true
    wait "$e2e_api_pid" 2>/dev/null || true
  fi
  rm -rf -- "$e2e_tmp"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

port=${HOMEBOX_TEST_PORT:-7745}
base_url=http://127.0.0.1:$port
if curl -s -o /dev/null --max-time 1 "$base_url/api/v1/status"; then
  echo "Port $port already has an HTTP server" >&2
  exit 1
fi

api_binary=${E2E_API_BINARY:-"$e2e_tmp/homebox-playwright-api"}
if [ -z "${E2E_API_BINARY:-}" ]; then
  echo "Building the Playwright API server"
  (cd "$frontend_dir/../backend" && go build -o "$api_binary" ./app/api)
fi

echo "Starting the Playwright API server with the Garage condition fixture"
HBOX_WEB_HOST=127.0.0.1 HBOX_WEB_PORT="$port" \
  HBOX_MODE=development HBOX_DEMO=true HBOX_AUTH_RATE_LIMIT_ENABLED=false UNSAFE_DISABLE_PASSWORD_PROJECTION=yes_i_am_sure \
  HBOX_AUTH_API_KEY_PEPPER="${HBOX_AUTH_API_KEY_PEPPER:-$(openssl rand -base64 48)}" \
  HBOX_DATABASE_DRIVER=sqlite3 \
  HBOX_DATABASE_SQLITE_PATH="$e2e_tmp/homebox.db?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite" \
  HBOX_STORAGE_CONN_STRING="file://$e2e_tmp" \
  HBOX_GARAGE_CATALOG_PATH="$frontend_dir/test/e2e/fixtures/garage-condition-catalog.json" \
  "$api_binary" >"$e2e_tmp/api.log" 2>&1 &
e2e_api_pid=$!

attempt=0
while :; do
  if ! kill -0 "$e2e_api_pid" 2>/dev/null; then
    echo "The Playwright API server exited during startup" >&2
    cat "$e2e_tmp/api.log" >&2
    exit 1
  fi
  if curl -fs -o /dev/null --max-time 2 "$base_url/api/v1/status"; then
    break
  fi
  attempt=$((attempt + 1))
  if [ "$attempt" -ge 180 ]; then
    echo "The Playwright API server did not become ready within 180 attempts" >&2
    cat "$e2e_tmp/api.log" >&2
    exit 1
  fi
  sleep 1
done

echo "Playwright API server ready at $base_url"
# Upstream demo seeding completes asynchronously after the server is listening.
sleep 10
cd "$frontend_dir"
E2E_GARAGE_CONDITION_CATALOG=true E2E_BASE_URL="$base_url" \
  ./node_modules/.bin/playwright test -c ./test/playwright.config.ts "$@"
