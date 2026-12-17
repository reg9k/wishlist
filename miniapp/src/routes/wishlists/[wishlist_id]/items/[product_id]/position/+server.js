import { error, json } from "@sveltejs/kit";
import { env } from "$lib/env.js";
import { getToken } from "$lib/server/auth.js";

export async function PUT({ params, cookies, request }) {
    const token = getToken(cookies);

    let body;
    try {
        body = await request.json();
    } catch (e) {
        throw error(400, "Invalid JSON body");
    }

    const payload = {
        after_product_id: body && body.after_product_id !== undefined ? body.after_product_id : null,
        before_product_id: body && body.before_product_id !== undefined ? body.before_product_id : null,
    };

    const headers = {
        'Content-Type': 'application/json',
    };
    if (token) {
        headers['authorization'] = token;
    }

    let req;
    try {
        req = await fetch(
            env.BACKEND_HOST + `/api/wishlists/${encodeURIComponent(params.wishlist_id)}/items/${encodeURIComponent(params.product_id)}/position`,
            {
                headers,
                method: 'PUT',
                body: JSON.stringify(payload),
            }
        );
    } catch (e) {
        throw error(502, { message: "Backend unavailable" });
    }

    let jsonResponse = null;
    try {
        jsonResponse = await req.json();
    } catch (e) {
        jsonResponse = null;
    }

    if (req.status < 200 || req.status >= 300) {
        const status = req.status >= 400 && req.status < 600 ? req.status : 502;
        throw error(status, jsonResponse || { message: "Failed to change item position" });
    }

    return json(jsonResponse !== null ? jsonResponse : { ok: true }, { status: 200 });
}
