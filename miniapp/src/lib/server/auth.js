import { env } from '$lib/env.js';

export const INIT_COOKIE = 'tg_init_data';
export const INIT_COOKIE_MAX_AGE = 60 * 60; // 1h — matches backend default INIT_DATA_TTL_SECONDS (no sliding renewal)

function hostnameOf(request) {
	const host = (request && request.headers.get('host')) || '';
	return host.split(',')[0].trim().toLowerCase().replace(/:\d+$/, '');
}

function isLocalOrIpHostname(hostname) {
	if (!hostname) return true;
	if (hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '::1' || hostname === '[::1]') return true;
	if (/^\d{1,3}(\.\d{1,3}){3}$/.test(hostname)) return true; // IPv4 literal (dev over tailscale IP)
	return false;
}

// `Secure` is set for real hostnames (tunnel/prod HTTPS). Dev is also reachable as
// http://<tailscale-ip>:8090 where a Secure cookie would be dropped by browsers, so
// IP/localhost hosts get a non-Secure cookie instead.
export function isSecureRequest(url, request) {
	if (url && url.protocol === 'https:') return true;
	const hostname = hostnameOf(request);
	return !isLocalOrIpHostname(hostname);
}

export function sessionCookieOptions(url, request, { httpOnly = true } = {}) {
	const secure = isSecureRequest(url, request);
	return {
		path: '/',
		httpOnly,
		secure,
		// Lax keeps CSRF protection for cross-site POSTs; Telegram WebView opens the
		// mini app as a top-level document, so the cookie is sent on same-site requests.
		sameSite: 'lax',
		maxAge: INIT_COOKIE_MAX_AGE
	};
}

export function isValidInitToken(value) {
	return typeof value === 'string' && /^[A-Za-z0-9+/=_-]{16,4096}$/.test(value);
}

export function getToken(cookies) {
	let token = cookies.get(INIT_COOKIE) || undefined;
	if (env.TG_DEV_INIT_DATA_BASE64) {
		token = env.TG_DEV_INIT_DATA_BASE64;
	}
	return token;
}

export function setSessionCookies(cookies, url, request, init) {
	cookies.set(INIT_COOKIE, init, sessionCookieOptions(url, request, { httpOnly: true }));
}

// SvelteKit only attaches `cookies.set` to responses produced via `resolve`. A hook
// returning its own redirect must carry the Set-Cookie headers explicitly.
export function serializeSessionCookies(cookies, url, request, init) {
	return [
		cookies.serialize(INIT_COOKIE, init, sessionCookieOptions(url, request, { httpOnly: true }))
	];
}
