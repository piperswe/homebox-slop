#!/usr/bin/env bash
set -euo pipefail

# Unknown paths and failed comparisons take the full validation path.
changed=$(mktemp)
trap 'rm -f "$changed"' EXIT
if ! git diff --no-renames --name-only -z "$1...$2" -- > "$changed"; then
  echo full
  exit
fi

profile=docs
while IFS= read -r -d '' path; do
  case "$path" in
    docs/src/content/docs/*|docs/src/assets/*|README.md|CONTRIBUTING.md|CHANGELOG.md) ;;
    frontend/components/LabelTemplate/starters.json) profile=full; break ;;
    frontend/*) profile=frontend ;;
    *) profile=full; break ;;
  esac
done < "$changed"
echo "$profile"
