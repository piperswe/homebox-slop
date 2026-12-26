#!/usr/bin/env bash
set -euo pipefail

image=$1
expected_sha=${2:-}
work_dir=$(mktemp -d)
container=

cleanup() {
  if [[ -n "$container" ]]; then
    docker rm --force --volumes "$container" >/dev/null
  fi
  rm -rf "$work_dir"
}
trap cleanup EXIT

container=$(docker create --publish 127.0.0.1::7745 --health-interval 1s \
  --env HBOX_AUTH_API_KEY_PEPPER=dev-only-pepper-not-for-production-use-32b+ \
  "$image" --web-port=7745)

if [[ -n "$expected_sha" ]]; then
  docker cp "$container:/app/api" "$work_dir/api"
  printf '%s  %s\n' "$expected_sha" "$work_dir/api" | sha256sum -c -
fi

docker start "$container" >/dev/null
address=$(docker port "$container" 7745/tcp)
for ((attempt = 1; attempt <= 30; attempt++)); do
  if [[ $(docker inspect --format '{{.State.Health.Status}}' "$container") == healthy ]] &&
    curl --fail --silent --max-time 2 "http://$address/api/v1/status"; then
    exit 0
  fi
  if [[ $(docker inspect --format '{{.State.Running}}' "$container") != true ]]; then
    break
  fi
  sleep 1
done

docker inspect --format '{{json .State.Health}}' "$container" >&2
docker logs "$container" >&2
echo "HomeBox API did not become healthy in $image" >&2
exit 1
