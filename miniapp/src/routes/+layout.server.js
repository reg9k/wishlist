import { env } from '$lib/env.js';
import { getToken } from '$lib/server/auth.js';

const BACKEND = env.BACKEND_HOST || 'http://backend:8080';
const SSR_FETCH_TIMEOUT_MS = 10000;

export async function load({ cookies }) {
    // FE-01: token comes only from the HttpOnly cookie (set by hooks.server.js / auth/session).
    const token = getToken(cookies);

    let profile = null;
    if (token) {
        try {
            const resp = await fetch(BACKEND + '/api/profile', {
                headers: {
                    'authorization': token,
                },
                signal: AbortSignal.timeout(SSR_FETCH_TIMEOUT_MS),
            });
            if (resp.ok) {
                const json = await resp.json();
                if (json && typeof json === 'object') {
                    profile = json;
                }
            }
        } catch (e) {
            // FE-03: backend/profile failure must not turn the whole page into a 500.
            profile = null;
        }
    }

    return {
        profile,
    };
}
