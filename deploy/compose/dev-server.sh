#!/bin/sh
# Builds the server from the checkout for the Docker engine's Linux and
# runs it in this deployment in place of the image's (compose.server-dev.yaml),
# recreating the server's container; the web UI and the assistant's grammar
# it embeds are built first by `pnpm nx run server:compose`. Back up the
# database before running a server whose migrations the deployment has not
# had. `docker compose up -d` returns to the image's server.
#
# With MAVIO_RCLONE_SRC set to a checkout of mavioai/rclone, its rclone is
# built too and run in place of the image's (compose.rclone-dev.yaml),
# stamped with the release the server requires (rclone.Version).
set -eu
cd "$(dirname "$0")"
arch=$(docker version --format '{{.Server.Arch}}')
mkdir -p bin
(cd ../../apps/server && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o ../../deploy/compose/bin/mavio ./cmd/mavio)
dev=compose.server-dev.yaml
if [ -n "${MAVIO_RCLONE_SRC:-}" ]; then
	out=$PWD/bin/rclone
	version=$(sed -n 's/^const Version = "\(.*\)"$/\1/p' ../../libs/rclone/client.go)
	(cd "$MAVIO_RCLONE_SRC" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath \
		-ldflags "-s -X github.com/rclone/rclone/fs.Version=$version" -o "$out" .)
	dev=$dev:compose.rclone-dev.yaml
fi
files=$(sed -n 's/^COMPOSE_FILE=//p' .env 2>/dev/null)
COMPOSE_FILE="${files:-compose.yaml}:$dev" docker compose up -d --force-recreate --no-deps mavio
