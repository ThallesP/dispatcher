# Frontend: React Router SPA built to static assets in web/build/client.
# Bun installs deps (bun.lock), but the build must run under Node — the
# react-router CLI breaks on the Bun runtime (babel traverse interop).
FROM node:22-slim AS web
COPY --from=oven/bun:1 /usr/local/bin/bun /usr/local/bin/bun
WORKDIR /src/web
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
RUN bun run build

# Backend: a pure Go Laravel Go binary that embeds the frontend build, plus the
# one-shot importer that moves an existing DuckDB database into SQLite (it links
# DuckDB's C library, so it alone needs CGO).
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
RUN CGO_ENABLED=0 go build -o /dispatcher .
RUN CGO_ENABLED=1 go build -o /import-duckdb ./cmd/import-duckdb

FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && mkdir /data
COPY --from=build /dispatcher /usr/local/bin/dispatcher
COPY --from=build /import-duckdb /usr/local/bin/import-duckdb
COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
# Keep the database in a mounted volume so it survives redeploys. DB_PATH names
# the DuckDB file of deployments made before the move to SQLite.
ENV DATABASE_URL=sqlite:///data/dispatcher.sqlite \
    DB_PATH=/data/dispatcher.duckdb \
    CACHE_STORE=database
CMD ["docker-entrypoint.sh"]
