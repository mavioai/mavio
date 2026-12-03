# syntax=docker/dockerfile:1
#
# The development mavio.dev for the Compose deployment's compose.mavio-dev.yaml
# (docs/mavio-dev.md §6): `cf dev` serving the website in workerd through
# Vite, with the dependencies installed for Linux in the image. mavio.dev
# itself is deployed to Cloudflare Workers, not from this image. Build from
# the repository root; the sources are copied in, so a change to them is
# picked up by `docker compose up -d --build mavio-dev`.

ARG NODE_VERSION=26.11.1

FROM node:${NODE_VERSION}-trixie-slim
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/root/.local/share/pnpm/store \
	npm install -g "$(node -p 'require("./package.json").packageManager')" \
	&& pnpm install --frozen-lockfile --filter @mavio/website...
WORKDIR /src/apps/website
# Applies the migrations, then serves the site at DEV_ORIGIN.
CMD ["sh", "-c", "pnpm exec drizzle-kit migrate && exec pnpm dev"]
