#!/bin/sh
# Build this checkout and serve it with its own throwaway database, in the
# foreground: the app stops when this command does.
#   sh serve.sh <run-dir> [port] [--no-build]
# Everything about the run is in <run-dir>. The other scripts read the address
# and the password from there, so they cannot reach any other HomeBox server.
set -eu
umask 077

if [ $# -lt 1 ]; then
  echo "usage: serve.sh <run-dir> [port] [--no-build]" >&2
  exit 2
fi
mkdir -p "$1"
run=$(cd "$1" && pwd)
root=$(cd "$(dirname "$0")" && git rev-parse --show-toplevel)
shift
port=7790
build=1
for arg in "$@"; do
  case $arg in
    --no-build) build= ;;
    *[!0-9]* | "") echo "not a port: $arg" >&2; exit 2 ;;
    *) port=$arg ;;
  esac
done

if [ ! -f "$run/.ui-usability-audit" ]; then
  if [ -n "$(ls -A "$run")" ]; then
    echo "$run holds other files; use a new folder" >&2
    exit 1
  fi
  openssl rand -hex 32 >"$run/pepper"
  openssl rand -hex 16 >"$run/password"
  touch "$run/.ui-usability-audit" # marks the folder as made here
fi
process="^$(printf %s "$run/homebox" | sed 's/[][\.*^$+?(){}|]/\\&/g')\$"
if pgrep -f "$process" >/dev/null; then
  echo "This run is already being served" >&2
  exit 1
fi

if [ -n "$build" ]; then
  if [ ! -s "$root/frontend/lib/ptouch/pkg/ptouch_wasm_bg.wasm" ]; then
    echo "frontend/lib/ptouch/pkg is missing: run 'task ptouch:build', or copy it from another checkout" >&2
    exit 1
  fi
  echo "Building (log: $run/build.log)"
  public=backend/app/api/static/public
  # One && chain: 'set -e' does nothing on the left of '||'.
  (
    cd "$root/frontend" &&
      { [ -d node_modules ] || pnpm install --frozen-lockfile; } &&
      pnpm run build &&
      cd "$root" &&
      git clean -fdxq "$public" && # untracked files only: an earlier build
      cp -R frontend/.output/public/. "$public/" &&
      cd backend &&
      go build -o "$run/homebox" ./app/api
  ) >"$run/build.log" 2>&1 || {
    tail -30 "$run/build.log" >&2
    exit 1
  }
  [ -f "$root/$public/attachment-decoders/manifest.json" ] ||
    echo "Note: no attachment decoders, so some file previews fail. 'task attachment-decoders:build' adds them."
fi

printf '{ "url": "http://127.0.0.1:%s", "password": "%s" }\n' "$port" "$(cat "$run/password")" >"$run/run.json"
mkdir -p "$run/data"
cd "$run"
echo "Serving http://127.0.0.1:$port as demo@example.com, password in $run/password"
echo "Stop with Ctrl-C, or: pkill -f '$process'"
# A clean environment: HBOX_* settings of the caller, such as HBOX_*_FILE, could
# otherwise point the app at a real database.
exec env -i PATH="$PATH" HOME="$HOME" TMPDIR="${TMPDIR:-/tmp}" \
  HBOX_WEB_HOST=127.0.0.1 HBOX_WEB_PORT="$port" HBOX_MODE=development HBOX_LOG_LEVEL=warn \
  HBOX_DEMO=true HBOX_DEMO_PASSWORD="$(cat "$run/password")" \
  HBOX_AUTH_RATE_LIMIT_ENABLED=false UNSAFE_DISABLE_PASSWORD_PROJECTION=yes_i_am_sure \
  HBOX_AUTH_API_KEY_PEPPER="$(cat "$run/pepper")" HBOX_DATABASE_DRIVER=sqlite3 \
  HBOX_DATABASE_SQLITE_PATH="$run/data/homebox.db?_pragma=busy_timeout=5000&_pragma=journal_mode=WAL&_fk=1&_time_format=sqlite" \
  HBOX_STORAGE_CONN_STRING="file://$run/data" \
  HBOX_GARAGE_CATALOG_PATH="$root/frontend/test/e2e/fixtures/garage-condition-catalog.json" \
  "$run/homebox"
