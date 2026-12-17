import { error } from "@sveltejs/kit";
import { env } from "$lib/env.js";
import { getToken } from "$lib/server/auth.js";

export async function DELETE({ params, cookies }) {
    const token = getToken(cookies);
    let req = await fetch(env.BACKEND_HOST+`/api/wishlists/${params.wishlist_id}/items/${params.product_id}`, {
        headers: {
            'authorization': token,
        },
        method: 'DELETE',
    });
    let status = req.status
    let jsonResponse = await req.json()
    if (status !== 200) {
        throw error(status, jsonResponse)
    }
    return new Response('Deleted', { status: 200 });
}

export async function POST({ params, cookies, request }) {
    const token = getToken(cookies);
    const rJson = await request.json()
    if (rJson.action === 'book') {
        let req = await fetch(env.BACKEND_HOST+`/api/wishlists/${params.wishlist_id}/items/${params.product_id}/book`, {
            headers: {
                'authorization': token,
            },
            method: 'PUT',
        });
        let status = req.status
        let jsonResponse = await req.json()
        if (status !== 200) {
            throw error(status, jsonResponse)
        }
        return new Response('Booked', { status: 200 });
    } else if (rJson.action === 'unbook') {
        let req = await fetch(env.BACKEND_HOST+`/api/wishlists/${params.wishlist_id}/items/${params.product_id}/book`, {
            headers: {
                'authorization': token,
            },
            method: 'DELETE',
        });
        let status = req.status
        let jsonResponse = await req.json()
        if (status !== 200) {
            throw error(status, jsonResponse)
        }
        return new Response('Unbooked', { status: 200 });
    } else if (rJson.action === 'copy') {
        const targetWishlistId = rJson.target_wishlist_id
        let req = await fetch(env.BACKEND_HOST+`/api/wishlists/${targetWishlistId}/items`, {
            headers: {
                'authorization': token,
                'Content-Type': 'application/json',
            },
            method: 'POST',
            body: JSON.stringify({
                product: {
                    id: params.product_id,
                },
                is_booking_available: rJson.is_booking_available,
            }),
        });
        let status = req.status
        let jsonResponse = await req.json()
        if (status !== 200) {
            throw error(status, jsonResponse)
        }
        return new Response('Copied', { status: 200 });
    }
}
