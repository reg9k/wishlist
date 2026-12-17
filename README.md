# Telegram Wishlist Mini App

[English](#english) | [Русский](#русский)

## English

A Telegram Mini App for wishlists: create lists of wishes, share them with friends through Telegram, and let friends reserve gifts without spoiling the surprise. This repository is a monorepo that combines the Go backend (REST API, Telegram bot, marketplace link parser, PostgreSQL migrations) with the SvelteKit mini app frontend, ready to run together with Docker Compose.

### Repository structure

| Path | What it is |
| --- | --- |
| [`backend/`](backend/) | Go backend: HTTP API, Telegram bot, product-link parser, PostgreSQL schema and migrations |
| [`miniapp/`](miniapp/) | SvelteKit Telegram Mini App frontend (SSR, Telegram sign-in, wishlists, gift booking) |
| [`backend/README.md`](backend/README.md) | Backend documentation: features, configuration, HTTP API, marketplace parsing, tests |
| [`miniapp/README.md`](miniapp/README.md) | Frontend documentation and the full Docker Compose stack description |

### Features

- Telegram-authenticated users, several wishlists, sharing through the mini app, subscriptions to friends' wishlists and custom avatars.
- Wishlist items with title, description, price, currency, product link and photo; add a wish by product link with automatic parsing or manually.
- Gift booking and unbooking by friends; manual drag-and-drop ordering; an optional wishlist rating that shows or hides position numbers.
- Product-link parsing for Wildberries, Ozon, Yandex Market and AliExpress, including `ali.click` short links.
- Telegram bot with inline sharing and a bounded link-parsing queue.
- Security and reliability: Telegram `initData` validation with TTL, SSRF protection, per-user rate limiting, transactional database integrity, a least-privilege database role, and SSR/CSRF hardening in the mini app.

### Origin and attribution

This repository combines two MIT-licensed projects by **grulex** with our own changes:

- [`grulex/go-wishlist`](https://github.com/grulex/go-wishlist) → [`backend/`](backend/)
- [`grulex/telegram-wishlist-miniapp`](https://github.com/grulex/telegram-wishlist-miniapp) → [`miniapp/`](miniapp/)

The original copyright notice, (c) 2023 grulex, and the MIT license text are retained in [`backend/LICENSE`](backend/LICENSE), [`miniapp/LICENSE`](miniapp/LICENSE) and the root [`LICENSE`](LICENSE). The git history of both upstream projects is preserved in this repository.

### What we changed

Compared with upstream, this fork adds and hardens:

- **Marketplace parser** for Wildberries, Ozon, Yandex Market and AliExpress, including `ali.click` short links, with a [browser-parser relay](https://github.com/reg9k/marketplace-parser) for marketplace pages.
- **Manual item ordering** (drag and drop) with a unique position inside each wishlist.
- **Wishlist rating toggle** (`show_rating`): the owner can show or hide position numbers on item photos.
- **Telegram auth hardening**: `initData` HMAC validation plus an `auth_date` TTL; in the mini app the token is exchanged server-side for an HttpOnly session cookie, so `initData` never stays in the URL.
- **SSRF protection** for product-link fetching in the marketplace parser (private, loopback, CGNAT/tailnet, ULA, 6to4 and NAT64 addresses are rejected, DNS is re-checked at dial time, and every redirect hop is validated) and a **rate limit** on `/api/parse_link`.
- **Transactional database integrity**: foreign keys with explicit `ON DELETE` behaviour, a deferrable unique `(wishlist_id, position)` constraint and a single default wishlist per user.
- **Least-privilege database role** helper (`scripts/db-roles.sh`) so the app can run without DDL rights.
- **Bot reliability**: bounded parse queue with per-chat FIFO, `429 retry_after` handling and a supervisor that restarts polling with backoff.
- **Mini app SSR/CSRF hardening**: backend errors mapped to 403/404/502/504 instead of 500s, bounded fetch timeouts, sanitized description HTML, CSRF origin check and guarded BackButton handling.

### Quick start

- Backend: see [`backend/README.md`](backend/README.md) for configuration, the HTTP API, marketplace parsing and tests.
- Frontend: see [`miniapp/README.md`](miniapp/README.md) for development setup, environment variables and Telegram BotFather setup.
- Full stack: the [Full stack with Docker Compose](miniapp/README.md#full-stack-with-docker-compose) section of [`miniapp/README.md`](miniapp/README.md) describes the stack (PostgreSQL, backend, mini app and nginx). In this repository the backend lives in `../backend` relative to `miniapp/`.

### License

MIT — see [`LICENSE`](LICENSE). Original copyright (c) 2023 grulex.

---

## Русский

Telegram Mini App для вишлистов: создавайте списки желаний, делитесь ими с друзьями в Telegram и позволяйте друзьям бронировать подарки, не раскрывая сюрприз. Этот репозиторий — monorepo, объединяющий Go-бэкенд (REST API, Telegram-бот, парсер ссылок маркетплейсов, миграции PostgreSQL) и SvelteKit-фронтенд мини-аппа; весь стек поднимается вместе через Docker Compose.

### Структура репозитория

| Путь | Что это |
| --- | --- |
| [`backend/`](backend/) | Go-бэкенд: HTTP API, Telegram-бот, парсер ссылок, схема и миграции PostgreSQL |
| [`miniapp/`](miniapp/) | SvelteKit-фронтенд Telegram Mini App (SSR, вход через Telegram, вишлисты, бронирование подарков) |
| [`backend/README.md`](backend/README.md) | Документация бэкенда: возможности, конфигурация, HTTP API, парсинг маркетплейсов, тесты |
| [`miniapp/README.md`](miniapp/README.md) | Документация фронтенда и описание полного стека Docker Compose |

### Возможности

- Пользователи с авторизацией через Telegram, несколько вишлистов, шаринг через мини-апп, подписки на вишлисты друзей и аватары.
- Позиции вишлиста с названием, описанием, ценой, валютой, ссылкой на товар и фото; добавление по ссылке с автоматическим парсингом или вручную.
- Бронирование и освобождение подарков друзьями; ручная сортировка перетаскиванием; опциональный рейтинг вишлиста, показывающий или скрывающий номера позиций.
- Парсинг ссылок Wildberries, Ozon, Яндекс Маркета и AliExpress, включая короткие ссылки `ali.click`.
- Telegram-бот с inline-шарингом и очередью разбора ссылок с ограничением.
- Безопасность и надёжность: проверка Telegram `initData` с TTL, SSRF-защита, рейт-лимит на пользователя, транзакционная целостность БД, роль БД с минимальными правами, SSR/CSRF-харденинг мини-аппа.

### Происхождение и атрибуция

Репозиторий объединяет два MIT-проекта автора **grulex** с нашими доработками:

- [`grulex/go-wishlist`](https://github.com/grulex/go-wishlist) → [`backend/`](backend/)
- [`grulex/telegram-wishlist-miniapp`](https://github.com/grulex/telegram-wishlist-miniapp) → [`miniapp/`](miniapp/)

Оригинальный копирайт (c) 2023 grulex и текст MIT-лицензии сохранены в [`backend/LICENSE`](backend/LICENSE), [`miniapp/LICENSE`](miniapp/LICENSE) и корневом [`LICENSE`](LICENSE). История git обоих upstream-проектов сохранена в этом репозитории.

### Что мы изменили

По сравнению с upstream добавлено и усилено:

- **Парсер маркетплейсов** для Wildberries, Ozon, Яндекс Маркета и AliExpress, включая короткие ссылки `ali.click`, с [браузерным relay](https://github.com/reg9k/marketplace-parser) для страниц маркетплейсов.
- **Ручная сортировка позиций** (drag and drop) с уникальной позицией внутри вишлиста.
- **Переключатель рейтинга вишлиста** (`show_rating`): владелец может показывать или скрывать номера позиций на фото товаров.
- **Усиление авторизации Telegram**: проверка HMAC для `initData` и TTL для `auth_date`; в мини-аппе токен обменивается на сервере на HttpOnly cookie-сессию, поэтому `initData` не остаётся в URL.
- **SSRF-защита** при разборе ссылок на товары в парсере маркетплейсов (приватные, loopback, CGNAT/tailnet, ULA, 6to4 и NAT64 адреса отклоняются, DNS перепроверяется при dial, каждый редирект валидируется) и **рейт-лимит** на `/api/parse_link`.
- **Транзакционная целостность БД**: внешние ключи с явным `ON DELETE`, отложенный уникальный ключ `(wishlist_id, position)` и один default-вишлист на пользователя.
- **Роль БД с минимальными правами** — скрипт `scripts/db-roles.sh`, чтобы приложение работало без прав на DDL.
- **Надёжность бота**: очередь разбора с ограничением и FIFO на чат, обработка `429 retry_after` и супервизор, перезапускающий polling с backoff.
- **SSR/CSRF-харденинг мини-аппа**: ошибки бэкенда маппятся в 403/404/502/504 вместо 500, ограниченные таймауты fetch, санитизация HTML описаний, проверка CSRF origin и защищённая обработка BackButton.

### Быстрый старт

- Бэкенд: см. [`backend/README.md`](backend/README.md) — конфигурация, HTTP API, парсинг маркетплейсов и тесты.
- Фронтенд: см. [`miniapp/README.md`](miniapp/README.md) — настройка для разработки, переменные окружения и настройка бота в BotFather.
- Полный стек: раздел [Full stack with Docker Compose](miniapp/README.md#full-stack-with-docker-compose) в [`miniapp/README.md`](miniapp/README.md) описывает стек (PostgreSQL, бэкенд, мини-апп и nginx). В этом репозитории бэкенд лежит в `../backend` относительно `miniapp/`.

### Лицензия

MIT — см. [`LICENSE`](LICENSE). Оригинальный копирайт (c) 2023 grulex.
