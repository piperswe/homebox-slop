#!/usr/bin/env bash
set -euo pipefail

recipe=.github/docker/playwright.Dockerfile
version=$(sed -n 's/^ARG PLAYWRIGHT_VERSION=//p' Dockerfile)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
key=$(printf '%s\n' "$version" | cat "$recipe" - | sha256sum | cut -c1-32)
repository=$(printf '%s\n' "$GITHUB_REPOSITORY" | tr '[:upper:]' '[:lower:]')
image="ghcr.io/$repository:ci-playwright-$key"

case "$1" in
  image) echo "$image" ;;
  build)
    docker build --platform linux/amd64 --build-arg "PLAYWRIGHT_VERSION=$version" -f "$recipe" -t "$image" .
    ;;
  *) exit 2 ;;
esac
