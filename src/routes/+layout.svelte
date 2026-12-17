<script>
  import { navigating } from "$app/stores";
  import DefaultTheme from "./DefaultTheme.svelte";
  import { setupI18n, _ } from '$lib/i18n';
  import { onMount } from "svelte";
  import tinycolor from 'tinycolor2';
  import { getWebApp } from '$lib/telegram.js';

  let isOpenedByTelegram = false;
  onMount(() => {
    // FE-09: guard everything Telegram-related — the SDK may be absent/blocked.
    const wa = getWebApp();
    isOpenedByTelegram = !!(wa && wa.platform !== "unknown");
    let lang = wa && wa.initDataUnsafe && wa.initDataUnsafe.user && wa.initDataUnsafe.user.language_code;
    if (!lang) {
      lang = 'en'
    }
    setupI18n({ withLocale: lang });

    if (!wa) return;

    const resolveBackgroundColor = () => {
      let bgColor = window.getComputedStyle(document.documentElement).getPropertyValue('--tg-theme-bg-color');
      let bgSecondaryColor = window.getComputedStyle(document.documentElement).getPropertyValue('--tg-theme-secondary-bg-color');
      bgColor = tinycolor(bgColor);
      bgSecondaryColor = tinycolor(bgSecondaryColor);
      if (bgColor.getBrightness() < bgSecondaryColor.getBrightness()) {
        document.documentElement.style.setProperty('--tg-theme-bg-color', bgSecondaryColor.toString());
        document.documentElement.style.setProperty('--tg-theme-secondary-bg-color', bgColor.toString());
        if (typeof wa.setHeaderColor === 'function') {
          wa.setHeaderColor('secondary_bg_color');
        }
      }
    };
    resolveBackgroundColor();

    if (typeof wa.onEvent === "function") {
      wa.onEvent("themeChanged", resolveBackgroundColor);
    }
    return () => {
      if (typeof wa.offEvent === "function") {
        wa.offEvent("themeChanged", resolveBackgroundColor);
      }
    };
  });
</script>

<main>
  {#if $navigating}
    <section>{$_('app.loading')}...</section>
  {:else}
    <slot />
  {/if}
  {#if !isOpenedByTelegram}
    <DefaultTheme />
  {/if}
</main>
