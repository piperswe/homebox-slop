#!/bin/sh
# Build this checkout and serve it with its own throwaway database.
#   sh serve.sh start <state-dir> [port] [--no-build]
#   sh serve.sh stop  <state-dir>
set -eu

usage() {
  echo "usage: serve.sh start <state-dir> [port] [--no-build] | stop <state-dir>" >&2
  exit 2
}
[ $# -ge 2 ] || usage
action=$1
mkdir -p "$2"
state=$(cd "$2" && pwd)
root=$(cd "$(dirname "$0")" && git rev-parse --show-toplevel)

if [ "$action" = stop ]; then
  # Only the process started here: other sessions may run a server of their own.
  [ -f "$state/pid" ] && kill "$(cat "$state/pid")" 2>/dev/null || true
  rm -f "$state/pid"
  exit 0
fi
[ "$action" = start ] || usage

port=7790
build=1
shift 2
for arg in "$@"; do
  case $arg in
    --no-build) build= ;;
    *) port=$arg ;;
  esac
done
url=http://127.0.0.1:$port
if curl -s -o /dev/null --max-time 1 "$url/api/v1/status"; then
  echo "Port $port already has a server; choose another" >&2
  exit 1
fi

if [ -n "$build" ]; then
  if [ ! -s "$root/frontend/lib/ptouch/pkg/ptouch_wasm_bg.wasm" ]; then
    echo "frontend/lib/ptouch/pkg is missing: run 'task ptouch:build', or copy it from another checkout" >&2
    exit 1
  fi
  echo "Building (log: $state/build.log)"
  (
    cd "$root/frontend"
    [ -d node_modules ] || pnpm install --frozen-lockfile
    pnpm run build
    mkdir -p ../backend/app/api/static/public
    cp -R .output/public/. ../backend/app/api/static/public/
    cd ../backend
    go build -o "$state/homebox" ./app/api
  ) >"$state/build.log" 2>&1 || { tail -30 "$state/build.log" >&2; exit 1; }
fi

mkdir -p "$state/data"
[ -f "$state/pepper" ] || openssl rand -hex 32 >"$state/pepper"
# Demo mode creates demo@example.com / demodemo.
HBOX_WEB_HOST=127.0.0.1 HBOX_WEB_PORT=$port HBOX_MODE=development HBOX_DEMO=true \
  HBOX_AUTH_RATE_LIMIT_ENABLED=false UNSAFE_DISABLE_PASSWORD_PROJECTION=yes_i_am_sure \
  HBOX_AUTH_API_KEY_PEPPER=$(cat "$state/pepper") HBOX_DATABASE_DRIVER=sqlite3 \
  HBOX_DATABASE_SQLITE_PATH="$state/data/homebox.db?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite" \
  HBOX_STORAGE_CONN_STRING="file://$state/data" \
  HBOX_GARAGE_CATALOG_PATH="$root/frontend/test/e2e/fixtures/garage-condition-catalog.json" \
  nohup "$state/homebox" >"$state/server.log" 2>&1 &
echo $! >"$state/pid"

tries=0
until curl -fs -o /dev/null --max-time 2 "$url/api/v1/status"; do
  tries=$((tries + 1))
  if [ $tries -ge 60 ] || ! kill -0 "$(cat "$state/pid")" 2>/dev/null; then
    tail -30 "$state/server.log" >&2
    exit 1
  fi
  sleep 1
done
sleep 5 # Demo data is still being added when the server starts answering.
echo "Serving $url"
