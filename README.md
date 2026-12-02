# Mavio

> English | [简体中文](README.zh-CN.md)

Mavio is a self-hosted media server with a Go server at its core: a single `CGO_ENABLED=0` binary plus `jellyfin-ffmpeg`, strongly typed Protobuf / Connect APIs, SQLite and PostgreSQL support, and sandboxed WASM and child-process plugins.

Status: early development (P6 server assembly and distribution). See the [roadmap](docs/roadmap.md).

## Documentation

| Document | Contents |
| :--- | :--- |
| [Architecture](docs/architecture.md) | System design: technology choices, repository structure, storage, imaging, plugins, media pipeline, library scanning |
| [Domain Model](docs/domain.md) | Entities, enumerations, hierarchies, rules and repository ports of `libs/core` |
| [Development](docs/development.md) | Toolchain, Nx, Go module conventions, code generation, code quality, CI, releases |
| [Testing](docs/testing.md) | Test layers, porting tests from Jellyfin, test media |
| [Roadmap](docs/roadmap.md) | Phases, completion criteria, current status, risks |
| [AGENTS.md](AGENTS.md) | Working rules for AI coding agents and contributors |

## Quick Start

```bash
mise install
pnpm install
pnpm nx run-many -t build test
```

Run the development server, with the development player at http://localhost:18686/dev/player and, for a new server, the catalog of the first-party plugins built from the checkout; `--dev-library` adds the sample library:

```bash
pnpm nx run plugindist:catalog
pnpm nx run server:dev
pnpm nx run fixtures:dev-library && pnpm nx run server:dev -- --dev-library ../../.fixtures/dev-library
```

Or as a container, with media mounted under `/media`, from the released image:

```bash
docker run -p 8686:8686 -v mavio:/home/mavio/.mavio -v /path/to/media:/media:ro ghcr.io/mavioai/mavio
```

or built from the checkout:

```bash
docker buildx build -f apps/server/Dockerfile -t mavio --load .
docker run -p 8686:8686 -v mavio:/home/mavio/.mavio -v /path/to/media:/media:ro mavio
```

Or with Docker Compose, the server with PostgreSQL and the plugins' container dependencies:

```bash
cd deploy/compose && cp .env.example .env   # set POSTGRES_PASSWORD, MAVIO_ADVERTISE_ADDR, MEDIA_DIR, COMPOSE_FILE
docker compose up -d
```

The binaries of every release, for Linux, macOS and Windows, are on [GitHub's releases](https://github.com/mavioai/mavio/releases).

## License

[GPL-3.0](LICENSE)
