import { isValidInitToken, serializeSessionCookies } from '$lib/server/auth.js';

function cleanSearch(search) {
	const params = new URLSearchParams(search);
	params.delete('init');
	const qs = params.toString();
	return qs ? '?' + qs : '';
}

export async function handle({ event, resolve }) {
	const { request, url, cookies } = event;
	const isPageRequest = (request.method === 'GET' || request.method === 'HEAD') && !url.pathname.startsWith('/_app/');

	// FE-01: initData must never stay in the address bar, history, SSR payload or
	// access logs. Store it in an HttpOnly cookie and redirect to the clean URL.
	if (isPageRequest && url.searchParams.has('init')) {
		const init = url.searchParams.get('init');
		const headers = new Headers({
			location: url.pathname + cleanSearch(url.search),
			'cache-control': 'no-store',
			'referrer-policy': 'no-referrer',
			'x-content-type-options': 'nosniff'
		});
		if (isValidInitToken(init)) {
			for (const cookie of serializeSessionCookies(cookies, url, request, init)) {
				headers.append('set-cookie', cookie);
			}
		}
		return new Response(null, { status: 303, headers });
	}


	const response = await resolve(event);
	try {
		response.headers.set('referrer-policy', 'no-referrer');
		response.headers.set('x-content-type-options', 'nosniff');
	} catch (e) {
		// immutable headers on some responses — not critical
	}
	return response;
}

export async function handleError({ error })  {
    const message = error.message.replace(/\n/g, ' ');
    console.error(`Error occurred: ${message}`);
}
