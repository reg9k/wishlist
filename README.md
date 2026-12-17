# telegram-wishlist-miniapp

Telegram Mini App for wishlists: create lists of wishes, share them with friends, and let friends reserve gifts while keeping the surprise.

> **Fork.** This repository is a fork of [grulex/telegram-wishlist-miniapp](https://github.com/grulex/telegram-wishlist-miniapp) with additional features and hardening. The upstream project and this fork are MIT-licensed; the original copyright notice (c) 2023 grulex is retained in [LICENSE](LICENSE).

## Features

- **Telegram sign-in.** The WebApp's `initData` is exchanged server-side for an HttpOnly session cookie (one hour, matching the backend `initData` TTL) and refreshed on every launch. `initData` never stays in the address bar, page HTML or browser history; `?init=...` links are redirected to the clean URL.
- **Wishlists.** Own and friends' wishlists, subscriptions, a default wishlist, and editing of title, description, avatar and default flag.
- **Wishes.** Title, photo, price and currency, description and product link. Add a wish by product link (title, price and photo are recognised through the backend `/api/parse_link`) or manually; upload a photo with client-side compression; edit or delete a wish.
- **Gift booking.** Reserve a gift or release the reservation, mark a wish as available for booking, and copy a wish to your own wishlist ("Want too!").
- **Ordering and rating.** The owner can drag wishes to reorder them; the order is stored by the backend. An optional "Wishlist rating" toggle on the edit page shows or hides position numbers on item photos.
- **Sharing.** Builds links of the form `TG_MINIAPP_URL?startapp=<wishlist_id>`, copies them to the clipboard, opens a Telegram share link, and routes a `startapp` deep link to the right wishlist.
- **Localization and theme.** English and Russian strings, rendered during SSR as well as on the client; Telegram theme colours with light/dark adjustment; guarded BackButton handling.
- **SSR hardening.** Backend errors are mapped to 403/404/502/504 error pages instead of 500s, fetch timeouts are bounded (10 seconds; 60 seconds for link parsing with a manual-entry fallback), description HTML is sanitized to links only, and external URLs are restricted to `http(s)`.
- **Security.** CSRF origin check enabled, HttpOnly/SameSite=Lax session cookie, safe handling of the Telegram SDK when it is missing or blocked (with `TG_DEV_INIT_DATA_BASE64` set, the app can also be used in a plain browser for development).

## Stack

- [SvelteKit](https://kit.svelte.dev/) 1.x with Svelte 4, Vite 4 and `@sveltejs/adapter-node`
- `svelte-i18n` for translations, `sanitize-html` for description sanitizing, `compressorjs` for image compression
- Node.js 18+ (the Docker images use `node:18-alpine` and `node:20-alpine`)

## Getting started

The backend is required: [go-wishlist](https://github.com/reg9k/go-wishlist) (a fork of `grulex/go-wishlist`). It must be reachable from this app at `BACKEND_HOST`.

```bash
cp .env.example .env
# Set BACKEND_HOST and TG_MINIAPP_URL, then:
npm install
npm run dev
```

The dev server is available at <http://localhost:5173>. In development, `vite-plugin-localtunnel` also opens a public HTTPS tunnel using `TUNNEL_SUBDOMAIN` (default `wishlist`) and prints its URL; use that URL in BotFather while developing, because Telegram requires HTTPS for Mini Apps.

### Environment variables

| Variable | Required | Description |
| --- | --- | --- |
| `BACKEND_HOST` | yes | Base URL of the go-wishlist backend, without a trailing slash (e.g. `http://localhost:8080`). |
| `TG_MINIAPP_URL` | yes | Public mini app link used to build share links, e.g. `https://t.me/YourBot/YourApp` (no trailing slash). |
| `TUNNEL_SUBDOMAIN` | optional | Development only: subdomain for the localtunnel HTTPS URL. Pick something unique to avoid collisions (default `wishlist`). |
| `PORT` | optional | Dev server port (default `5173`). In production the Node server also reads it; adapter-node defaults to `3000`. |
| `TG_DEV_INIT_DATA_BASE64` | optional | Development only: base64-encoded Telegram `initData` used instead of the session cookie, for running in a regular browser against a dev bot. Leave empty in production. |
| `ORIGIN` | production | Public origin of the app (e.g. `https://miniapp.example.com`). Not listed in `.env.example`; required by adapter-node so the enabled CSRF origin check and form actions see the same origin the browser uses. |

### Telegram setup (BotFather)

1. Create a bot with `/newbot`, then enable **Inline Mode** in the bot settings (needed for sharing).
2. Create a Mini App for the bot with `/newapp` and use your HTTPS URL (the development tunnel or the deployed app) as the Web App URL.
3. Set the bot's menu button to the same URL.
4. Put the resulting `https://t.me/<bot>/<app>` link into `TG_MINIAPP_URL` for this app and `TELEGRAM_MINI_APP_URL` for the backend, then restart both.

### How authentication works

- Inside Telegram, `src/app.html` base64-encodes `Telegram.WebApp.initData` and POSTs it to `/auth/session`; the server stores it in the `tg_init_data` HttpOnly cookie (one hour) and the page reloads once if the value changed. Server loads and form actions send that token to the backend in the `Authorization` header.
- Opening the app with `?init=<base64 initData>` validates the token shape, sets the same cookie and redirects (303) to the URL without the `init` parameter.
- For plain-browser development, set `TG_DEV_INIT_DATA_BASE64`; it takes precedence over the cookie.

## Docker

Build the production image:

```bash
docker build -t telegram-wishlist-miniapp .
```

Run it, publishing container port `3000` on host port `3001`:

```bash
docker run -d --init --restart=always -p 3001:3000 \
  -e BACKEND_HOST='https://backend.example.com' \
  -e TG_MINIAPP_URL='https://t.me/YourBot/YourApp' \
  -e ORIGIN='https://miniapp.example.com' \
  telegram-wishlist-miniapp
```

The image runs `node build` (adapter-node), exposes port `3000` and allows request bodies up to 20 MB. `Dockerfile.vps` builds the same server on `node:20-alpine` and is the image used by `compose.yaml`.

## Full stack with Docker Compose

`compose.yaml` is a reference stack that runs PostgreSQL 16, the go-wishlist backend, this mini app (via `Dockerfile.vps`) and an nginx front on `127.0.0.1:8082`:

```text
<workspace>/
├── go-wishlist/                  # sibling checkout; the backend is built from here
└── telegram-wishlist-miniapp/    # this repository
```

Prerequisites and details:

- `go-wishlist/.env` must exist (the backend service uses it as `env_file`); Compose overrides `PG_HOST` to `pgwish` and points `BROWSER_PARSER_URL` at a parser relay on the Docker host (override it in `compose.yaml` if your relay lives elsewhere).
- Set `DB_PASSWORD` in the environment or in this repository's `.env`; use the same value as `PG_PASSWORD` in `go-wishlist/.env`.
- Set `PORT=80` and `ORIGIN=<public URL>` in this repository's `.env`: `nginx-front.conf` proxies to `miniapp:80`, not to adapter-node's default port 3000.
- Run `docker compose up -d --build`. The frontend is at <http://127.0.0.1:8082>; nginx proxies `/api/` to the backend and everything else to the mini app.
- PostgreSQL is initialised from `../go-wishlist/sql/0_init.sql`; apply the numbered backend migrations (`sql/1` to `sql/3`) after the first start, as described in the backend README.

## Scripts

`package.json` defines `dev` (Vite dev server), `build` (production build into `build/`) and `preview` (Vite preview). There is no automated test suite or linter configured; run `npm run build` to verify the production build.

## License

MIT — see [LICENSE](LICENSE).

This project is a fork of [grulex/telegram-wishlist-miniapp](https://github.com/grulex/telegram-wishlist-miniapp). The original copyright notice, (c) 2023 grulex, and the MIT license text are retained.
