#!/usr/bin/env bash
set -euo pipefail
compiler=$1
shift
exec "$HOMEBOX_SCCACHE_EXECUTABLE" "$HOMEBOX_CLANG_WRAPPERS/${compiler##*/}" "$@"
