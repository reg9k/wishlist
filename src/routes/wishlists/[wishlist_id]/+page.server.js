import { error, fail } from '@sveltejs/kit';
import { env } from "$lib/env.js";
import { getToken } from "$lib/server/auth.js";

export async function load({ params, parent }) {
    await parent();
    if (params.wishlist_id === '') {
        throw error(404, 'Not found');
    }

    return {
        tgAppUrl: env.TG_MINIAPP_URL,
    };
}

async function changeSubscription({ cookies, params }, action) {
    const token = getToken(cookies);

    let resp;
    try {
        resp = await fetch(env.BACKEND_HOST + '/api/wishlists/' + encodeURIComponent(params.wishlist_id) + '/' + action, {
            method: 'POST',
            headers: {
                authorization: token,
            },
        });
    } catch (e) {
        return fail(502, { error: 'Не удалось связаться с сервером. Попробуйте ещё раз.' });
    }

    if (!resp.ok) {
        return fail(resp.status >= 400 && resp.status < 500 ? resp.status : 502, {
            error: action === 'subscribe'
                ? 'Не удалось подписаться на вишлист'
                : 'Не удалось отписаться от вишлиста',
        });
    }

    return {
        success: true,
        is_subscribed: action === 'subscribe',
    };
}

export const actions = {
    subscribe: (event) => changeSubscription(event, 'subscribe'),
    unsubscribe: (event) => changeSubscription(event, 'unsubscribe'),
};
