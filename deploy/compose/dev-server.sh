#!/bin/sh
# Builds the server from the checkout for the Docker engine's Linux and
# runs it in this deployment in place of the image's (compose.server-dev.yaml),
# recreating the server's container; the web UI and the assistant's grammar
# it embeds are built first by `pnpm nx run server:compose`. Back up the
# database before running a server whose migrations the deployment has not
# had. `docker compose up -d` returns to the image's server.
set -eu
cd "$(dirname "$0")"
arch=$(docker version --format '{{.Server.Arch}}')
mkdir -p bin
(cd ../../apps/server && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o ../../deploy/compose/bin/mavio ./cmd/mavio)
files=$(sed -n 's/^COMPOSE_FILE=//p' .env 2>/dev/null)
COMPOSE_FILE="${files:-compose.yaml}:compose.server-dev.yaml" docker compose up -d --force-recreate --no-deps mavio
