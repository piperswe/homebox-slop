#!/bin/sh
set -eu

golangci-lint run --disable revive "$@" ./...

# Enforce Revive on new code while leaving existing diagnostics visible when
# running the analyzer without the comparison filter.
base=${HOMEBOX_GO_LINT_BASE:-}
if [ -n "$base" ]; then
  if ! git rev-parse --verify --quiet "$base^{commit}" >/dev/null; then
    base=$(git rev-parse --verify HEAD^ 2>/dev/null || git rev-parse HEAD)
  fi
else
  base=$(git merge-base HEAD origin/main 2>/dev/null || git rev-parse HEAD)
fi
golangci-lint run --enable-only revive --new-from-rev "$base" "$@" ./...
