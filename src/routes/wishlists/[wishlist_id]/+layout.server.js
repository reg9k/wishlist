import { error } from '@sveltejs/kit';
import { env } from "$lib/env.js";
import { safetySanitizeWithLinks } from "$lib/safety_html.js";
import { getToken } from "$lib/server/auth.js";

const BACKEND = env.BACKEND_HOST || 'http://backend:8080';
const SSR_FETCH_TIMEOUT_MS = 10000;

function backendError(status, what) {
    if (status === 404) {
        throw error(404, what === 'wishlist' ? 'Вишлист не найден' : 'Элементы вишлиста не найдены');
    }
    if (status === 401) {
        throw error(401, 'Не удалось авторизоваться. Закройте и откройте мини-апп заново.');
    }
    if (status === 403) {
        throw error(403, 'Нет доступа к этому вишлисту');
    }
    if (status >= 400 && status < 500) {
        throw error(status, 'Не удалось загрузить вишлист');
    }
    throw error(502, 'Сервис временно недоступен. Попробуйте позже.');
}

async function fetchJson(path, token, what) {
    let resp;
    try {
        resp = await fetch(BACKEND + path, {
            headers: {
                'authorization': token,
            },
            signal: AbortSignal.timeout(SSR_FETCH_TIMEOUT_MS),
        });
    } catch (e) {
        throw error(504, 'Сервис временно недоступен. Попробуйте позже.');
    }
    if (!resp.ok) {
        backendError(resp.status, what);
    }
    try {
        return await resp.json();
    } catch (e) {
        throw error(502, 'Некорректный ответ сервера');
    }
}

export async function load({ params, cookies, parent }) {
    await parent(); // todo? maybe we should not wait for parent? now it for registration, when executing first request
    // FE-01: token comes only from the HttpOnly cookie.
    const token = getToken(cookies);
    if (params.wishlist_id === '') {
        throw error(404, 'Not found');
    }

    const wishlistId = encodeURIComponent(params.wishlist_id);
    const wishlist = await fetchJson('/api/wishlists/' + wishlistId, token, 'wishlist');
    const items = await fetchJson('/api/wishlists/' + wishlistId + '/items', token, 'items');

    if (!wishlist || !wishlist.wishlist) {
        throw error(502, 'Некорректный ответ сервера');
    }
    if (!items || typeof items !== 'object') {
        throw error(502, 'Некорректный ответ сервера');
    }

    items.items = Array.isArray(items.items) ? items.items : [];
    const itemsByProductId = {};
    for (const item of items.items) {
        if (item && item.product) {
            item.product.descriptionHtml = safetySanitizeWithLinks(item.product.description);
        }
        if (item && item.id) {
            itemsByProductId[item.id.product_id] = item;
        }
    }

    wishlist.wishlist.descriptionHtml = safetySanitizeWithLinks(wishlist.wishlist.description);
    return {
        wishlist: wishlist,
        items: items,
        itemsByProductId: itemsByProductId,
    };
}
