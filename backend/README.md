# go-wishlist — Telegram Wishlist Backend

Backend API, Telegram bot and product-link parser for a Telegram Mini App wishlist: create wishlists, share them with friends, and let friends reserve gifts.

> **Fork.** This repository is a fork of [grulex/go-wishlist](https://github.com/grulex/go-wishlist) with additional features, security hardening and reliability work. The upstream project and this fork are MIT-licensed; the original copyright notice (c) 2023 grulex is retained in [LICENSE](LICENSE).

## Features

**Wishlists and gifts**

- Telegram-authenticated users, one default wishlist plus any number of additional wishlists, sharing through the mini app, subscriptions to friends' wishlists and custom avatars.
- Wishlist items with title, description, price and currency, product URL and photo; the owner can add, edit and remove items.
- Gift reservation (`book` / `unbook`) by subscribers.
- Manual item ordering (drag and drop in the mini app) with a unique position inside each wishlist.
- Optional "wishlist rating": the owner can show or hide position numbers on item photos.

**Product links**

- Title, description, price and image extraction for Wildberries, Ozon, Yandex Market and AliExpress links, including `ali.click` short links.
- Marketplace pages are rendered by an optional [browser-parser relay](https://github.com/reg9k/marketplace-parser) (`BROWSER_PARSER_URL`); other links are fetched over plain HTTP.
- SSRF protection for the parser's outbound HTTP requests: private, loopback, link-local, CGNAT/tailnet, ULA, 6to4 and NAT64 addresses are rejected, DNS is re-checked at dial time and every redirect hop is validated.
- `/api/parse_link` is rate-limited per user (10 requests per minute, burst 10 by default) and image downloads are size-capped.

**Telegram bot**

- `/start` greeting with a button that opens the mini app, inline mode for sharing a wishlist, and automatic parsing of product links sent to the bot.
- Bounded parse queue (two workers, per-chat FIFO), HTML escaping and message chunking, `429 retry_after` handling and a supervisor that restarts polling with backoff instead of leaving the bot silently dead.

**Security and reliability**

- Telegram `initData` validation: constant-time HMAC check and `auth_date` TTL (1 hour by default, `INIT_DATA_TTL_SECONDS`).
- Request body limits, HTTP read/write timeouts and graceful shutdown on SIGINT/SIGTERM.
- Wishlist mutations (ordering, booking, adding and removing items) run in transactions under per-wishlist locks; removing an item also deletes orphaned products, images and files in the same transaction.
- Database integrity (migration `3_db_integrity.sql`): foreign keys with explicit `ON DELETE` behaviour, a deferrable unique `(wishlist_id, position)` constraint and at most one default wishlist per user.
- `GET /health` checks the database; `scripts/db-roles.sh` creates or updates a least-privilege application role (DML only, no DDL).

## Architecture

```
cmd/main/        entry point: config, database, service container, HTTP server, bot supervisor
http/            gorilla/mux server, middleware (auth, body limit, rate limit) and use cases
pkg/             domain packages (auth, user, wishlist, product, image, file, subscribe,
                 notify, eventmanager, txctx), each with its service and storage
marketparse/     marketplace URL detection, HTTP fallback parsers, SSRF-safe clients,
                 browser-parser relay client
bot/             Telegram bot handlers and the bounded parse queue
db/              PostgreSQL connection helper
container/       service wiring (PostgreSQL or in-memory)
config/          environment configuration (.env is loaded from the working directory)
sql/             base schema (0_init.sql) and migrations 1-3
scripts/         migration runner and database role helper
scrapper/        HTML scraping helpers
translate/       bot message translations
```

The service uses PostgreSQL via `sqlx`/`pgx`. If `PG_HOST` is empty it falls back to in-memory storages, which is convenient for local experiments but does not persist data.

## Quick start (Docker Compose)

Requirements: Docker Engine and Docker Compose v2.24+ (the override file uses the `!override` YAML tag). Go 1.21+ is only needed if you run or build the service outside Docker.

```bash
cp .env.example .env
# Set TELEGRAM_BOT_TOKEN and TELEGRAM_MINI_APP_URL; the PG_* defaults work with Compose.

docker compose build
docker compose up -d postgresdb
until docker exec postgres_container pg_isready -U postgres -d wishlist >/dev/null 2>&1; do sleep 1; done

# The Postgres entrypoint already ran sql/0_init.sql. Record it so migrate.sh skips it,
# then apply the incremental migrations.
docker exec -i postgres_container psql -U postgres -d wishlist <<'SQL'
CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());
INSERT INTO schema_migrations(version) VALUES ('0_init.sql') ON CONFLICT DO NOTHING;
SQL
scripts/migrate.sh postgres_container wishlist

docker compose up -d
```

The API is now available at <http://127.0.0.1:8080>:

```bash
curl http://127.0.0.1:8080/health
```

`docker compose up` merges `docker-compose.override.yaml`, which binds the app to `127.0.0.1:8080` and does not publish PostgreSQL. The Compose stack runs `postgres:latest` with a database volume in `./pg_data` and applies `sql/0_init.sql` on first start.

`docker-compose.yaml` forwards only `PG_*`, `TELEGRAM_BOT_TOKEN` and `TELEGRAM_MINI_APP_URL` to the app container. Add any other variables you need (for example `BROWSER_PARSER_URL` or `TELEGRAM_STORAGE_*`) to its `environment` block or to `docker-compose.override.yaml`.

## Database and migrations

| File | Purpose |
| --- | --- |
| `sql/0_init.sql` | Base schema: tables, indexes and the default image. Run once on an empty database. |
| `sql/1_wishlist_item_position.sql` | Manual ordering (`wishlist_item.position`). |
| `sql/2_wishlist_show_rating.sql` | Per-wishlist `show_rating` flag. |
| `sql/3_db_integrity.sql` | Cleans orphan rows, adds foreign keys, deferrable unique position and the single-default-wishlist index. |

`scripts/migrate.sh <pg_container> <database>` applies unapplied `sql/*.sql` files in name order and records them in `schema_migrations`. The script skips files that are already recorded and runs `psql` inside the given Postgres container; pass the container and database explicitly (for example, `scripts/migrate.sh postgres_container wishlist`).

The runner assumes that `0_init.sql` is either not applied yet or already recorded in `schema_migrations`. For a database created by the Compose entrypoint, record it first as shown in [Quick start](#quick-start-docker-compose).

For a least-privilege setup, create an application role instead of connecting as `postgres`:

```bash
APP_DB_PASSWORD='change-me' scripts/db-roles.sh <pg_container> <database> <role>
```

The role gets `CONNECT`, `USAGE` on the `public` schema and DML on tables/sequences only (no DDL, no superuser, no `TEMP`); `schema_migrations` stays read-only.

## Configuration

The service reads environment variables and also loads `.env` from the working directory (existing environment variables take precedence).

| Variable | Required | Description |
| --- | --- | --- |
| `TELEGRAM_BOT_TOKEN` | yes | Token from @BotFather. Used for bot polling and to validate the HMAC of WebApp `initData`. Startup fails when it is empty. |
| `TELEGRAM_MINI_APP_URL` | recommended | Public mini app link used by the bot, e.g. `https://t.me/YourBot/YourApp`. |
| `PG_HOST` | optional | PostgreSQL host. When empty, in-memory storages are used. Compose sets it to `postgresdb`. |
| `PG_PORT` | with Postgres | PostgreSQL port (`5432` in `.env.example`). |
| `PG_USER` | with Postgres | PostgreSQL user (`postgres` in `.env.example`). |
| `PG_PASSWORD` | with Postgres | PostgreSQL password. |
| `PG_DATABASE` | with Postgres | Database name (`wishlist` in `.env.example`). |
| `TELEGRAM_STORAGE_BOT_TOKEN` | optional | Bot token used to store uploaded files in Telegram. |
| `TELEGRAM_STORAGE_CHAT_ID` | optional | Chat ID for Telegram file storage. Telegram storage is enabled only when both storage variables are set. |
| `BROWSER_PARSER_URL` | optional | Base URL of the browser-parser relay. Needed for marketplace link parsing; see [Marketplace parsing](#marketplace-parsing). |
| `INIT_DATA_TTL_SECONDS` | optional | Maximum age of `initData` in seconds. Default: `3600`. |
| `PARSE_LINK_RATE_PER_MINUTE` | optional | Per-user request rate for `/api/parse_link`. Default: `10`; a non-positive value disables the limiter. |
| `PARSE_LINK_RATE_BURST` | optional | Token bucket burst for `/api/parse_link`. Default: `10`. |
| `DISABLE_TELEGRAM_BOT` | optional | Set to `1` to start the HTTP API without bot polling. `TELEGRAM_BOT_TOKEN` must still be non-empty. |

## HTTP API

All endpoints except `/health` live under `/api` and expect the Telegram WebApp `initData` (base64-encoded) in the `Authorization` header for authenticated requests.

| Method | Path | Description |
| --- | --- | --- |
| `GET` | `/health` | Liveness/readiness; pings the database. |
| `GET` | `/api/profile` | Current user, default wishlist and subscriptions. |
| `GET`, `PUT` | `/api/wishlists/{id}` | Read or update a wishlist (title, description, avatar, default flag, `show_rating`). |
| `POST` | `/api/wishlists/{id}/subscribe` | Subscribe to a wishlist. |
| `POST` | `/api/wishlists/{id}/unsubscribe` | Unsubscribe from a wishlist. |
| `GET`, `POST` | `/api/wishlists/{id}/items` | List items or add a wish. |
| `PUT`, `DELETE` | `/api/wishlists/{id}/items/{productId}` | Update or remove a wish. |
| `PUT` | `/api/wishlists/{id}/items/{productId}/position` | Move a wish relative to `after_product_id` / `before_product_id`. |
| `PUT`, `DELETE` | `/api/wishlists/{id}/items/{productId}/book` | Reserve or release a gift. |
| `GET` | `/api/parse_link?url=...` | Parse a product link into title, description, price and image. |
| `GET` | `/api/images/{link_base64}` | Serve a stored or remote image. |

## Marketplace parsing

Wildberries, Ozon, Yandex Market and AliExpress hosts are recognised in `marketparse/`. For these hosts the backend calls the browser-parser relay at:

```text
GET {BROWSER_PARSER_URL}/parse?url=<urlencoded product URL>
```

The relay is a separate service ([reg9k/marketplace-parser](https://github.com/reg9k/marketplace-parser)) and is expected to return JSON:

```json
{
  "title": "...",
  "description": "...",
  "price": { "amount": "1299.00", "currency": "RUB" },
  "image_url": "https://...",
  "image_base64": "...",
  "source": "browser",
  "url": "https://..."
}
```

The client timeout is 90 seconds. If the relay is not configured or fails for a marketplace link, `GET /api/parse_link` returns `502 parser_unavailable` (or `504 parser_timeout`). Non-marketplace links are parsed by the built-in HTTP fallback without the relay.

## Running without Compose

1. Create a PostgreSQL database and apply `sql/0_init.sql`, then run the numbered migrations (for example with `scripts/migrate.sh`).
2. Build the image: `docker build -t go-wishlist .`
3. Run it with the environment variables from the [Configuration](#configuration) section, making sure `PG_HOST` points to a PostgreSQL instance reachable from the container:

```bash
docker run --rm -p 8080:8080 --env-file .env go-wishlist
```

The server always listens on `:8080` inside the container.

## Tests

```bash
go test ./...
```

Unit tests need no database. PostgreSQL integration tests (`pkg/wishlist/storage/postgres`) are skipped unless `PG_HOST` is set; they expect a migrated database:

```bash
PG_HOST=localhost PG_PORT=5432 PG_USER=postgres PG_PASSWORD=pgPassword PG_DATABASE=wishlist \
  go test ./pkg/wishlist/storage/postgres/...
```

The browser-parser integration test is skipped unless `BROWSER_PARSE_TEST=1` and `BROWSER_PARSER_URL` points to a running relay.

## Companion mini app

The frontend is [miniapp/](../miniapp/), a SvelteKit Telegram Mini App (also a fork of a grulex project). It forwards Telegram `initData` to this API and is configured with `BACKEND_HOST` pointing at this backend.

## License

MIT — see [LICENSE](LICENSE).

This project is a fork of [grulex/go-wishlist](https://github.com/grulex/go-wishlist). The original copyright notice, (c) 2023 grulex, and the MIT license text are retained.
