import { env } from '$lib/env.js';
import { getToken } from '$lib/server/auth.js';

const BACKEND = env.BACKEND_HOST || 'http://backend:8080';

function mapWishlist(wishlist) {
    if (!wishlist) {
        return null;
    }
    return {
        id: wishlist.id,
        title: wishlist.title || '',
        description: wishlist.description || '',
        avatar: wishlist.avatar || null,
        is_my_wishlist: !!wishlist.is_my_wishlist,
    };
}

export async function load({ cookies, parent }) {
    const token = getToken(cookies);

    let profile = null;
    try {
        const parentData = await parent();
        profile = parentData ? parentData.profile : null;
    } catch (e) {
        profile = null;
    }

    if (!profile || !profile.user) {
        try {
            const resp = await fetch(BACKEND + '/api/profile', {
                headers: {
                    authorization: token,
                },
            });
            profile = resp.ok ? await resp.json() : null;
        } catch (e) {
            profile = null;
        }
    }

    const subscribes = profile && Array.isArray(profile.subscribes) ? profile.subscribes : [];

    const loaded = await Promise.all(subscribes.map(async (subscribe) => {
        const id = subscribe && subscribe.id;
        if (!id) {
            return null;
        }
        try {
            const resp = await fetch(BACKEND + '/api/wishlists/' + encodeURIComponent(id), {
                headers: {
                    authorization: token,
                },
            });
            if (!resp.ok) {
                return null;
            }
            const json = await resp.json();
            return mapWishlist(json.wishlist);
        } catch (e) {
            return null;
        }
    }));

    const friends = [];
    const myWishlists = [];
    for (const wishlist of loaded) {
        if (!wishlist) {
            continue;
        }
        if (wishlist.is_my_wishlist) {
            myWishlists.push(wishlist);
        } else {
            friends.push(wishlist);
        }
    }

    if (profile && profile.default_wishlist) {
        const defaultWishlist = mapWishlist(profile.default_wishlist);
        if (defaultWishlist && !myWishlists.some((w) => w.id === defaultWishlist.id)) {
            myWishlists.unshift(defaultWishlist);
        }
    }

    return {
        friends,
        myWishlists,
    };
}
