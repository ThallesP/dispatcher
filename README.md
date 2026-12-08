# Dispatcher

[![Deploy on Railway](https://railway.com/button.svg)](https://railway.com/deploy/dispatcher?utm_medium=integration&utm_source=button&utm_campaign=dispatcher)

This repository is the source of the [Dispatcher template on Railway](https://railway.com/deploy/dispatcher).

A [Laravel Go](https://laravel.com/go) API + React Router SPA, shipped as a single binary.

- `bootstrap/app.go` — wiring: routes, middleware, database, schedule, services.
- `routes/api.go` — every `/api/*` route; `handlers/` holds one package per area.
- `models/` and `database/migrations/` — the tables and the migrations that create them.
- `actions/` — work shared by handlers and the schedule (snapshots, payout sync, auto-withdraw).
- `commands/schedule.go` — the hourly collector, the weekly summary, and auto-withdraw.
- `spa/` — serves the built frontend (embedded via `go:embed`), with an `index.html` fallback for client-side routes.
- `web/` — React Router v7 app in SPA mode (Vite is its build tool; it outputs static files to `web/build/client`).

## Development

Two terminals:

```sh
cp .env.example .env
make dev-api   # migrations, the scheduler, and the Go API on http://localhost:8090
make dev-web   # frontend on http://localhost:5173, proxies /api to the Go server
```

Work against http://localhost:5173 — you get Vite HMR, and API calls hit Go.

## Production

```sh
make build                     # npm run build, then go build (frontend embedded)
./dispatcher migrate --force   # create or update the tables
./dispatcher schedule:work &   # hourly collection, weekly summary, auto-withdraw
./dispatcher                   # serves everything on :8090 (override with PORT)
```

Note: `go build` embeds `web/build/client`, so the frontend must be built first — `make build` handles the order. The Docker image runs all three steps through `docker-entrypoint.sh`.

## Database

SQLite through Laravel Go's models and query builder. `DATABASE_URL` names the file (`sqlite:///data/dispatcher.sqlite` in the Docker image), and `dispatcher migrate --force` creates the tables before the server starts. The driver is pure Go, so the server builds with `CGO_ENABLED=0`.

Deployments made before the move kept their data in DuckDB. On boot, `import-duckdb` copies `DB_PATH` (`/data/dispatcher.duckdb`) into the empty SQLite database in one transaction, then renames the DuckDB file to `dispatcher.duckdb.imported` so it never runs twice. It is the only part of the image that links DuckDB, and it goes away in a later release.

## Sessions

The auth cookie carries the whole Railway OAuth grant — access token, refresh
token, expiry — sealed with AES-GCM under the OAuth client secret. There is no
session table: Railway stays the only authority on who you are.

A Railway access token lasts about an hour, which is how long a login used to
last. `login.Required` refreshes the grant when the access token is spent,
re-seals the cookie, and carries on, so a login lives for as long as Railway
honours the refresh token. Parallel requests that arrive on an expired token
share a single refresh. Every request is still validated against Railway, so
losing workspace access ends the session at once, and the refreshed token is
also written to the stored workspace credentials that background jobs use.

The cookie is encrypted rather than signed so a leaked cookie cannot be
replayed against Railway's own API, and it is `HttpOnly`, `SameSite=Lax`, and
`Secure` whenever `CALLBACK_URL` is HTTPS. Its lifetime is 400 days, the
ceiling browsers accept; `dispatcherctl` stores the same value and adopts the
renewed session whenever Dispatcher rotates it. Logging out drops the cookie,
and re-registering the OAuth client invalidates every session, since the client
secret is the encryption key.

Dispatcher registers its own OAuth client with Railway on first login. If
Railway later revokes it (`invalid_client` on login), Dispatcher drops it and
sends the browser back through login with a freshly registered one. Like any
new client, that signs everyone out (CLI included), and background jobs resume
after the first login.

## Notifications

Notification targets send payout requests, template health drops, and weekly template summaries to Discord, Slack, ntfy, or a custom HTTP webhook. Targets use editable Go text/templates and can be tested before they are enabled.

Background collection, auto-withdraw, weekly summaries, and notification delivery run in `schedule:work`, next to the web server in the same container. The two processes share locks through the database cache (`CACHE_STORE=database`), so a manual refresh never races the hourly collector and two withdrawals never overlap. Running multiple replicas still duplicates scheduled work and notifications.

## CLI

`dispatcherctl` is a small, standalone HTTP client intended for agents and
scripts. It queries a running Dispatcher instance, never its database file or
Railway directly. Authenticated commands use the same Railway OAuth flow and
session as the browser app; there are no separate API tokens. The health check
remains public just like `/api/health`.

Install the latest CLI release on Linux or macOS:

```sh
curl -fsSL https://raw.githubusercontent.com/ThallesP/dispatcher/main/install.sh | sh
```

The installer verifies the release checksum and installs to `/usr/local/bin`
when it is writable, otherwise to `~/.local/bin`. Set
`DISPATCHER_INSTALL_DIR` to choose another directory, or
`DISPATCHER_VERSION=v0.1.0` to install a specific release.

You can also build or install from source:

```sh
make build-cli
# Or: make install-cli

./dispatcherctl login       # asks for the Dispatcher URL, then opens Railway OAuth
./dispatcherctl whoami

./dispatcherctl summary
./dispatcherctl templates
./dispatcherctl payouts --days 90
./dispatcherctl projects umami-analytics --days 90   # a template's id or code
./dispatcherctl notifications
./dispatcherctl withdraw-settings
./dispatcherctl withdraw-accounts
```

The first `login` asks for the Dispatcher instance URL and saves it after OAuth
succeeds. Later commands and logins reuse that URL automatically. `--url` and
`DISPATCHER_URL` override the saved instance; a successful login through an
override makes it the new default.

During login Dispatcher creates a short-lived pending login and returns a
Railway authorization URL. The CLI opens that URL (or prints it in a headless
environment) and polls Dispatcher while the browser completes the existing
OAuth callback. Browser and CLI login share the same Railway authorization URL
builder, code exchange, workspace-access check, saved credentials, and
`login.Required` cookie middleware. The only CLI-specific part is how the completed
session reaches the terminal. Sessions renew themselves, so a CLI login lasts
until Railway revokes the grant. That result is bound to a verifier held only by
the CLI, so the browser never receives the Railway session itself. This also
works when the CLI and browser are on different machines. Sessions are stored
with owner-only permissions in the operating system's user config directory.
Use `dispatcherctl logout` to remove the session for an instance.

The dashboard's **CLI** button walks through the same setup from the other
side. **Generate login command** sends the browser through Railway's consent
screen and comes back with a ready-made command:

```sh
dispatcherctl --url https://your-dispatcher.up.railway.app login --token …
```

Running it logs the CLI in with nothing to open or poll. The consent mints a
fresh grant for the CLI rather than copying the browser's. Railway rotates
refresh tokens and rejects a rotated one, so two clients sharing one grant
would log each other out. Dispatcher parks that grant behind a random token
that is single use and expires after ten minutes. The token reaches the
dashboard in an `HttpOnly` cookie scoped to the pickup endpoint, so it never
appears in a URL, browser history, or logs. The dashboard masks it on screen,
which keeps it safe to screen-share, and only the copy button carries it. A
command left in shell history is dead once it has run.

Responses are JSON and are pretty-printed by default. Pass `--compact` before
the command for machine-friendly JSONL output. `get` makes it possible to query
new read endpoints without waiting for a CLI release:

```sh
./dispatcherctl --compact get analytics/templates
```

The dashboard endpoints are shaped for charts: latest values, top-five folds,
the most recent payouts. When an agent needs something they do not cover,
`raw` returns the rows Dispatcher has collected, with every column and no
aggregation, newest first:

```sh
./dispatcherctl raw snapshots --template umami-analytics --days 30
./dispatcherctl raw snapshots --since 2026-09-01 --until 2026-09-08 --limit 5000
./dispatcherctl raw payouts
```

`snapshots` is the hourly template history (projects, earnings, health, support
health, and the rest of what Railway reports), and `payouts` is every mirrored
withdrawal. `--days` or `--since`/`--until` bound the window, and `--limit` caps
the rows (default 1000, max 10000). A response with `"truncated": true` matched
more rows than the limit allowed, so narrow the window to reach older rows.
Only collected data is exposed, never credentials.

Run `dispatcherctl help` for the full command list. A remote Dispatcher URL must
use HTTPS for login; plain HTTP is accepted only for loopback development. Set
`DISPATCHER_CONFIG` or pass `--config` to override the credentials-file path.

To stamp a release version into the binary:

```sh
make build-cli CLI_VERSION=v0.1.0
./dispatcherctl version
```

Pushing a `v*` tag runs the CLI release workflow and publishes the archives
used by the installer.

## CDN and caching

Railway's CDN sits in front of the service, and it caches from the origin's own
headers — the cache rules live in `spa/spa.go`, not in a dashboard:

| Response | `Cache-Control` | Why |
| --- | --- | --- |
| `/assets/*` | `public, max-age=31536000, immutable` | Vite fingerprints the filename, so a URL's content never changes; a deploy publishes new URLs |
| `index.html` (incl. the client-route fallback) | `no-cache` | The shell keeps its URL across deploys, so it must be revalidated or it would keep pointing at deleted assets |
| `favicon.*` and other unhashed files | `public, max-age=3600, stale-while-revalidate=86400` | Same URL across deploys, but stale for an hour is harmless |
| `/api/*` | `no-store` | Per-user data behind the session cookie, plus OAuth redirects |
| Missing files | `no-store` | A 404 from a bad deploy should not be pinned at the edge |

Every static response also carries an ETag hashed from its bytes at startup, so
a revalidation costs a 304 instead of a re-download.

Two rules the SPA fallback depends on: `/analytics` and friends answer with the
shell or a 404 depending on `Accept`, so those responses send `Vary: Accept`;
and the shell is only ever `no-cache`, which is what keeps a deploy from
serving an old `index.html` that references assets the new build removed. A
purge is not needed on deploy — asset URLs change and the shell revalidates.

## Adding things

- **API route**: register it in `routes/api.go` (behind `authed` unless it is public) and implement it in a package under `handlers/`.
- **Model**: add a struct in `models/` and a migration in `database/migrations/`, listed in `migrations.All`.
- **Page**: add a file under `web/src/routes/` and register it in `web/src/routes.ts`.

## Community

Questions, ideas or just want to talk? Come say hi on [Discord](https://discord.gg/pF5wfWZMSH).
