import { json } from '@sveltejs/kit';
import { INIT_COOKIE, isValidInitToken, setSessionCookies } from '$lib/server/auth.js';

function sameOrigin(request) {
	const origin = request.headers.get('origin');
	if (!origin) return true;
	const host = (request.headers.get('host') || '').split(',')[0].trim().toLowerCase().replace(/:\d+$/, '');
	try {
		return new URL(origin).hostname.toLowerCase() === host;
	} catch (e) {
		return false;
	}
}

// Receives Telegram initData (base64) in the POST body from app.html, stores it in
// an HttpOnly cookie and never echoes it back. Body/CORS guards stop cross-site
// form-based login CSRF (JSON content type cannot be sent cross-origin without CORS).
export async function POST({ request, cookies, url }) {
	const contentType = (request.headers.get('content-type') || '').toLowerCase();
	if (!contentType.includes('application/json')) {
		return json({ error: 'expected application/json' }, { status: 415 });
	}
	if (!sameOrigin(request)) {
		return json({ error: 'forbidden' }, { status: 403 });
	}

	let body;
	try {
		body = await request.json();
	} catch (e) {
		return json({ error: 'invalid json' }, { status: 400 });
	}

	const init = body && typeof body.init === 'string' ? body.init.trim() : '';
	if (!isValidInitToken(init)) {
		return json({ error: 'invalid init' }, { status: 400 });
	}

	const current = cookies.get(INIT_COOKIE) || '';
	if (current === init) {
		return json({ ok: true, changed: false }, { status: 200, headers: { 'cache-control': 'no-store' } });
	}
	setSessionCookies(cookies, url, request, init);
	return json({ ok: true, changed: true }, { status: 200, headers: { 'cache-control': 'no-store' } });
}
