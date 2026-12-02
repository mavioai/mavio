#!/usr/bin/env bash
# The Compose files' smoke test, on the local Docker engine: runs
# compose.yaml under a throwaway project without publishing its ports, so
# that it runs beside a deployment on the same host, with the image
# MAVIO_IMAGE:MAVIO_VERSION (built from this repository when missing), and
# checks that the server becomes healthy on PostgreSQL, serves the web UI
# and answers discovery with the advertised address; then removes the
# project and its volumes.
set -euo pipefail

dir=$(cd "$(dirname "$0")/.." && pwd)
project=mavio-smoke-$$
tmp=$(mktemp -d)

cat >"$tmp/.env" <<ENV
COMPOSE_FILE=$dir/compose.yaml:$tmp/compose.smoke.yaml
COMPOSE_PROJECT_NAME=$project
MAVIO_IMAGE=${MAVIO_IMAGE:-mavio-smoke}
MAVIO_VERSION=${MAVIO_VERSION:-smoke}
MAVIO_PULL_POLICY=${MAVIO_PULL_POLICY:-missing}
POSTGRES_PASSWORD=$(openssl rand -hex 16)
MAVIO_ADVERTISE_ADDR=192.0.2.10
MEDIA_DIR=$tmp/media
DOWNLOADS_DIR=$tmp/downloads
ENV
cat >"$tmp/compose.smoke.yaml" <<'YAML'
services:
  mavio:
    ports: !reset []
YAML
mkdir -p "$tmp/media" "$tmp/downloads"

compose() { docker compose --project-directory "$dir" --env-file "$tmp/.env" "$@"; }

cleanup() {
	status=$?
	if [ "$status" -ne 0 ]; then
		compose ps -a || true
		compose logs --tail=50 || true
	fi
	compose down -v --remove-orphans >/dev/null 2>&1 || true
	rm -rf "$tmp"
	exit "$status"
}
trap cleanup EXIT

compose up -d --wait --wait-timeout 300

compose exec -T mavio curl -fsS -H 'Content-Type: application/json' -d '{}' \
	http://127.0.0.1:8686/mavio.system.v1.SystemService/GetHealth | grep -q STATUS_SERVING
compose exec -T mavio curl -fsS -o /dev/null http://127.0.0.1:8686/
# The server's schema is in PostgreSQL.
compose exec -T postgres psql -U mavio -d mavio -Atc 'SELECT count(*) FROM users' >/dev/null
# Discovery answers with the advertised address.
compose exec -T mavio bash -c 'exec 3<>/dev/udp/127.0.0.1/7359 && printf "who is MavioServer?" >&3 && { timeout 3 cat <&3 || true; }' |
	grep -q '"address":"http://192.0.2.10:8686"'
echo "smoke test passed"
