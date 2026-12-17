<script>
    import {goto as gotoRoute} from '$app/navigation'
    import { withInit } from '$lib/nav.js'
    import { getWebApp } from '$lib/telegram.js'
    import {onMount} from "svelte";

    export let data;

    onMount(async () => {
        // Wait for app.html's one-time initData -> HttpOnly cookie exchange (Telegram clients).
        if (window.__tgAuthReady) {
            try { await window.__tgAuthReady; } catch (e) {}
        }
        // RELOAD_GUARD: первый заход может прийти без cookie tg_init_data
        const profileOk = data && data.profile && data.profile.default_wishlist && data.profile.default_wishlist.id;
        if (!profileOk) {
            if (!sessionStorage.getItem('tgwish_reloaded')) {
                sessionStorage.setItem('tgwish_reloaded', '1');
                location.reload();
            } else {
                document.body.innerHTML = '<div style="padding:24px;font-family:sans-serif">Не удалось авторизоваться в Telegram. Закройте и откройте мини-апп заново.</div>';
            }
            return;
        }
        // FE-09: guard when the Telegram SDK is absent (plain browser / blocked script).
        const tgApp = getWebApp();
        if (tgApp) {
            if (typeof tgApp.ready === "function") tgApp.ready();
        }
        const startParam = tgApp && tgApp.initDataUnsafe ? tgApp.initDataUnsafe.start_param : "";
        if (startParam && startParam.substring(0, 5) !== "tapps") {
            if (startParam[0] === "-") {
                const routeB64 = startParam.substring(1);
                let route = "";
                try { route = atob(routeB64); } catch (e) {}
                if (route) {
                    gotoRoute(withInit(route))
                    return
                }
            }
            gotoRoute(withInit("/wishlists/"+startParam))
        } else {
            gotoRoute(withInit("/wishlists/"+data.profile.default_wishlist.id))
        }
    })
</script>

<main>
<!--    todo: wishlist skeleton screen-->
<!--    <section>Loading...</section>-->
</main>
