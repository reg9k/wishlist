// FE-09: guarded access to the Telegram WebApp SDK and a single owner for the
// BackButton handler. The SDK script can be missing/blocked (plain browser, dev),
// so every call site checks instead of touching window.Telegram.WebApp directly.

export function getWebApp() {
    if (typeof window === 'undefined') return null;
    const tg = window.Telegram && window.Telegram.WebApp;
    return tg || null;
}

export function isTelegramWebApp() {
    const wa = getWebApp();
    return !!(wa && wa.initData);
}

export function showAlertSafe(message) {
    const wa = getWebApp();
    if (wa && typeof wa.showAlert === 'function') {
        try {
            wa.showAlert(message);
            return;
        } catch (e) {}
    }
    if (typeof window !== 'undefined' && typeof window.alert === 'function') {
        window.alert(message);
    }
}

export function showPopupSafe(params, callback) {
    const wa = getWebApp();
    if (wa && typeof wa.showPopup === 'function') {
        try {
            return wa.showPopup(params, callback);
        } catch (e) {}
    }
    if (typeof window !== 'undefined' && typeof window.confirm === 'function') {
        const title = (params && params.title) ? params.title + '\n\n' : '';
        const ok = window.confirm(title + ((params && params.message) || ''));
        if (typeof callback === 'function') callback(ok ? 'yes' : null);
    }
    return Promise.resolve();
}

// Only one page owns the BackButton at a time. Each page registers its handler in
// onMount and returns the dispose function from onMount, so Svelte removes it on
// navigation/unmount. A page without a BackButton handler (the wishlist list, which
// is the mini-app root) calls clearBackButton().
let activeBack = null;

export function setBackButton(handler) {
    const wa = getWebApp();
    const bb = wa && wa.BackButton;
    if (!bb || typeof bb.onClick !== 'function') {
        return () => {};
    }

    // Legacy global from the previous implementation: drop any handler it still holds.
    if (typeof window !== 'undefined' && window.backButtonFunction) {
        try { bb.offClick(window.backButtonFunction); } catch (e) {}
        window.backButtonFunction = null;
    }
    if (activeBack && typeof activeBack.handler === 'function') {
        try { bb.offClick(activeBack.handler); } catch (e) {}
    }

    const entry = { handler };
    activeBack = entry;

    if (typeof handler === 'function') {
        bb.onClick(handler);
        bb.show();
    } else {
        bb.hide();
    }

    return function disposeBackButton() {
        if (typeof handler === 'function') {
            try { bb.offClick(handler); } catch (e) {}
        }
        // Another page already registered its own handler — do not hide/reset it.
        if (activeBack !== entry) return;
        activeBack = null;
        try { bb.hide(); } catch (e) {}
    };
}

export function clearBackButton() {
    return setBackButton(null);
}
