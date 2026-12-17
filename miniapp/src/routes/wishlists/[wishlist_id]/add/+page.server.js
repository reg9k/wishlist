import { fail, redirect } from '@sveltejs/kit';
import { env } from '$lib/env.js';
import { getToken } from '$lib/server/auth.js';

const BACKEND = env.BACKEND_HOST || 'http://backend:8080';
const PARSE_TIMEOUT_MS = 60000;

export async function load({ params, cookies, url, parent }) {
    const token = getToken(cookies);
    const parentData = await parent();
    const wishlist = parentData && parentData.wishlist ? parentData.wishlist.wishlist : null;

    let parsed = null;
    let parseError = null;
    const link = (url.searchParams.get('u') || '').trim();

    if (link) {
        try {
            const resp = await fetch(BACKEND + '/api/parse_link?url=' + encodeURIComponent(link), {
                headers: {
                    authorization: token,
                },
                // FE-02: never let a dead parser hang SSR into a Cloudflare 504.
                signal: AbortSignal.timeout(PARSE_TIMEOUT_MS),
            });
            if (resp.ok) {
                parsed = await resp.json();
            } else {
                parseError = 'Не удалось распознать ссылку. Попробуйте другую ссылку или добавьте желание вручную.';
            }
        } catch (e) {
            const timedOut = e && (e.name === 'TimeoutError' || e.name === 'AbortError');
            parseError = timedOut
                ? 'Сервис распознавания ссылок не отвечает. Добавьте желание вручную или попробуйте позже.'
                : 'Сервис распознавания ссылок недоступен. Попробуйте позже или добавьте желание вручную.';
        }
    }

    return {
        wishlist,
        parsed,
        parseError,
        productUrl: link,
    };
}

export const actions = {
    default: async ({ request, cookies, params }) => {
        const form = await request.formData();
        const token = getToken(cookies);

        const title = (form.get('title') || '').toString().trim();
        const description = (form.get('description') || '').toString();
        const productUrl = (form.get('url') || '').toString().trim();

        if (!title) {
            return fail(400, { error: 'Укажите название желания' });
        }

        const product = {
            title,
            description,
            url: productUrl,
        };

        const amountRaw = (form.get('price_amount') || '').toString().trim().replace(',', '.');
        const currency = ((form.get('price_currency') || 'RUB').toString().trim().toUpperCase() || 'RUB');
        if (amountRaw !== '') {
            const amount = Number(amountRaw);
            if (!Number.isFinite(amount) || amount < 0) {
                return fail(400, { error: 'Некорректная цена' });
            }
            product.price_from = {
                amount: amount.toFixed(2),
                // backend currency.Amount expects "number"; send both to stay
                // compatible with the documented {amount,currency} contract
                number: amount.toFixed(2),
                currency,
            };
        }

        let imageBase64 = (form.get('image_base64') || '').toString().trim();
        const dataUrlMatch = imageBase64.match(/^data:[^;]+;base64,(.*)$/s);
        if (dataUrlMatch) {
            imageBase64 = dataUrlMatch[1];
        }
        if (imageBase64) {
            product.image = {
                src: imageBase64,
            };
        }

        let resp;
        try {
            resp = await fetch(BACKEND + '/api/wishlists/' + encodeURIComponent(params.wishlist_id) + '/items', {
                method: 'POST',
                headers: {
                    authorization: token,
                    'Content-Type': 'application/json',
                },
                body: JSON.stringify({
                    product,
                    is_booking_available: true,
                }),
            });
        } catch (e) {
            return fail(502, { error: 'Не удалось связаться с сервером. Попробуйте ещё раз.' });
        }

        if (!resp.ok) {
            let message = 'Не удалось сохранить желание';
            try {
                const json = await resp.json();
                message = (json && json.error && json.error.message) || json.message || message;
            } catch (e) {
                // ignore non-json error body
            }
            return fail(resp.status >= 400 && resp.status < 500 ? resp.status : 502, { error: message });
        }

        throw redirect(303, '/wishlists/' + params.wishlist_id);
    },
};
