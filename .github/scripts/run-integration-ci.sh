#!/usr/bin/env bash
set -euo pipefail

api=${HOMEBOX_CI_API_BINARY:-backend/api}
port=${HOMEBOX_TEST_PORT:-7745}
export HBOX_WEB_HOST=127.0.0.1 HBOX_WEB_PORT="$port"
url="http://127.0.0.1:$port/api/v1/status"

if curl -s --max-time 2 -o /dev/null "$url"; then
  echo "An HTTP server already occupies test port $port" >&2
  exit 1
fi
if [[ -z "${HOMEBOX_CI_API_BINARY:-}" ]]; then
  (cd backend && go build ./app/api)
fi

log=$(mktemp)
"$api" > "$log" 2>&1 &
pid=$!
cleanup() {
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  rm -f "$log"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

for ((attempt = 0; attempt < 30; attempt++)); do
  if ! kill -0 "$pid" 2>/dev/null; then break; fi
  if curl -fs --max-time 2 -o /dev/null "$url" && kill -0 "$pid" 2>/dev/null; then
    cd frontend
    if pnpm run test:ci; then exit 0; fi
    tail -n 100 "$log" >&2
    exit 1
  fi
  sleep 1
done
echo "HomeBox API did not become ready at $url" >&2
cat "$log" >&2
exit 1
