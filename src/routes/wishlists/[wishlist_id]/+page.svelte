<script>
  import { onDestroy, onMount } from "svelte";
  import { goto as gotoRoute, invalidateAll } from "$app/navigation";
  import { withInit } from "$lib/nav.js";
  import { _ } from "$lib/i18n";
  import { clearBackButton, showAlertSafe } from "$lib/telegram.js";
  import AddSvg from "$lib/svg/AddSvg.svelte";
  import PresentSvg from "$lib/svg/PresentSvg.svelte";
  import Icon from 'svelte-icons-pack/Icon.svelte';
  import BsFiles from "svelte-icons-pack/bs/BsFiles";
  import BsUpload from "svelte-icons-pack/bs/BsUpload";
  import BsChevronRight from "svelte-icons-pack/bs/BsChevronRight";
  import BsPencilSquare from "svelte-icons-pack/bs/BsPencilSquare";
  import BsPeople from "svelte-icons-pack/bs/BsPeople";
  import {getMinSize} from "$lib/resizer.js";

  export let data;

  // FE-09: the wishlist list is the mini-app root. Remove any BackButton handler
  // left over from item/add/edit pages and hide the button on mount; the returned
  // dispose function also hides it when leaving the page (unless a newer page has
  // already registered its own handler).
  onMount(() => clearBackButton());

  let newWish = () =>
    gotoRoute(withInit(`/wishlists/${data.wishlist.wishlist.id}/add`));
  let editWishlist = () =>
    gotoRoute(withInit(`/wishlists/${data.wishlist.wishlist.id}/edit`));
  const share = () => {
    const link = data.tgAppUrl + "?startapp=" + data.wishlist.wishlist.id;
    const title = data.wishlist.wishlist.title || "";
    const shareUrl =
      "https://t.me/share/url?url=" +
      encodeURIComponent(link) +
      "&text=" +
      encodeURIComponent(title);
    const wa = window.Telegram && window.Telegram.WebApp;
    if (wa && typeof wa.openTelegramLink === "function") {
      wa.openTelegramLink(shareUrl);
    } else {
      window.open(shareUrl, "_blank");
    }
  };
  const copyLink = () => {
    navigator.clipboard.writeText(
      data.tgAppUrl + `?startapp=${data.wishlist.wishlist.id}`
    );
    showAlertSafe($_('app.link_copied'));
  };
  const goMyWishlist = () => {
    const id = data.profile && data.profile.default_wishlist && data.profile.default_wishlist.id;
    if (id) gotoRoute(withInit('/wishlists/' + id));
    else gotoRoute(withInit('/'));
  };

  let isOwner = data.wishlist.wishlist.is_my_wishlist;

  let subscribeLoading = false;
  let subscribeError = "";
  const toggleSubscription = async () => {
    if (subscribeLoading) {
      return;
    }
    subscribeLoading = true;
    subscribeError = "";
    const action = data.wishlist.is_subscribed ? "unsubscribe" : "subscribe";
    const formData = new FormData();
    try {
      const resp = await fetch(`?/${action}`, {
        method: "POST",
        headers: {
          "x-sveltekit-action": "true",
        },
        body: formData,
      });
      if (!resp.ok) {
        subscribeError = action === "subscribe"
          ? "Не удалось подписаться"
          : "Не удалось отписаться";
      }
      await invalidateAll();
    } catch (e) {
      subscribeError = "Не удалось связаться с сервером";
    } finally {
      subscribeLoading = false;
    }
  };

  const currencySymbols = {
    RUB: "₽",
    USD: "$",
    EUR: "€",
  };
  const formatPrice = (price) => {
    if (!price) {
      return "";
    }
    const rawAmount = (price.amount !== undefined && price.amount !== null && price.amount !== "")
      ? price.amount
      : price.number;
    if (rawAmount === undefined || rawAmount === null || rawAmount === "") {
      return "";
    }
    const amount = Number(rawAmount);
    if (!Number.isFinite(amount)) {
      return "";
    }
    let formatted;
    try {
      formatted = new Intl.NumberFormat("ru-RU", {
        minimumFractionDigits: Number.isInteger(amount) ? 0 : 2,
        maximumFractionDigits: 2,
      }).format(amount);
    } catch (e) {
      formatted = String(amount);
    }
    const currency = (price.currency || "").toUpperCase();
    const symbol = currencySymbols[currency];
    return symbol ? formatted + " " + symbol : formatted + (currency ? " " + currency : "");
  };

  const descriptionLines = data.wishlist.wishlist.descriptionHtml
    .split(/\n|\r\n/g)
    .map((v, i) => {
      return { html: v };
    });

  // --- Drag & drop reordering (owner only, pointer events + long press) ---
  const LONG_PRESS_MS = 250;
  const PRESS_TOLERANCE_PX = 10;
  const AUTO_SCROLL_EDGE_PX = 90;
  const AUTO_SCROLL_MAX_SPEED = 18;

  let items = data.items.items;
  let lastServerItems = data.items.items;
  let listEl;
  let dragging = false;
  let dragId = null;
  let dragEl = null;
  let dragTranslate = 0;
  let pointerId = null;
  let pointerY = 0;
  let grabOffsetY = 0;
  let dragOrigin = null;
  let rafId = 0;
  let pressTimer = null;
  let press = null;
  let saving = false;
  let clickBlockUntil = 0;

  // Pick up fresh server data (e.g. after invalidateAll) without clobbering a drag in progress.
  $: if (data.items && data.items.items !== lastServerItems) {
    lastServerItems = data.items.items;
    if (!dragging && !saving) {
      items = data.items.items;
    }
  }

  function getRowElements() {
    if (!listEl) return [];
    return Array.from(listEl.children).filter(
      (el) => el.classList && el.classList.contains("item-wrap")
    );
  }

  function removePressListeners() {
    window.removeEventListener("pointermove", handlePressMove);
    window.removeEventListener("pointerup", handlePressEnd);
    window.removeEventListener("pointercancel", handlePressEnd);
    window.removeEventListener("scroll", handlePressScroll);
  }

  function cancelPress() {
    if (pressTimer) {
      clearTimeout(pressTimer);
      pressTimer = null;
    }
    if (press) {
      press = null;
      removePressListeners();
    }
  }

  function handlePointerDown(e, index) {
    if (!isOwner || saving || dragging) return;
    if (e.pointerType === "mouse" && e.button !== 0) return;
    const target = e.target;
    if (target && target.closest && target.closest(".item-edit-link")) return;
    cancelPress();
    press = {
      pointerId: e.pointerId,
      index,
      el: e.currentTarget,
      startX: e.clientX,
      startY: e.clientY,
    };
    window.addEventListener("pointermove", handlePressMove, { passive: true });
    window.addEventListener("pointerup", handlePressEnd);
    window.addEventListener("pointercancel", handlePressEnd);
    window.addEventListener("scroll", handlePressScroll, { passive: true });
    pressTimer = setTimeout(() => {
      pressTimer = null;
      if (press) beginDrag();
    }, LONG_PRESS_MS);
  }

  function handlePressMove(e) {
    if (!press || e.pointerId !== press.pointerId) return;
    const dx = e.clientX - press.startX;
    const dy = e.clientY - press.startY;
    // Finger moved before the long-press threshold: let the page scroll / tap through.
    if (dx * dx + dy * dy > PRESS_TOLERANCE_PX * PRESS_TOLERANCE_PX) {
      cancelPress();
    }
  }

  function handlePressEnd(e) {
    if (!press || (e.pointerId !== undefined && e.pointerId !== press.pointerId)) return;
    cancelPress();
  }

  function handlePressScroll() {
    cancelPress();
  }

  function beginDrag() {
    if (!press) return;
    const { index, el, pointerId: pid, startY } = press;
    if (pressTimer) {
      clearTimeout(pressTimer);
      pressTimer = null;
    }
    removePressListeners();
    press = null;
    const item = items[index];
    if (!item || !el) return;

    const rect = el.getBoundingClientRect();
    dragging = true;
    dragId = item.product.id;
    dragEl = el;
    pointerId = pid;
    pointerY = startY;
    grabOffsetY = startY - rect.top;
    dragTranslate = 0;
    dragOrigin = items.slice();
    clickBlockUntil = Number.MAX_SAFE_INTEGER;

    el.style.transform = "translate3d(0, 0, 0) scale(1.02)";
    try {
      el.setPointerCapture(pid);
    } catch (err) {}

    window.addEventListener("pointermove", handleDragMove, { passive: true });
    window.addEventListener("pointerup", handleDragEnd);
    window.addEventListener("pointercancel", handleDragEnd);
    window.addEventListener("touchmove", preventTouchMove, { passive: false });
    window.addEventListener("contextmenu", preventContextMenu);

    try {
      const wa = window.Telegram && window.Telegram.WebApp;
      if (wa && wa.HapticFeedback && wa.HapticFeedback.impactOccurred) {
        wa.HapticFeedback.impactOccurred("medium");
      }
    } catch (err) {}

    rafId = requestAnimationFrame(dragFrame);
  }

  function handleDragMove(e) {
    if (!dragging || e.pointerId !== pointerId) return;
    pointerY = e.clientY;
  }

  function preventTouchMove(e) {
    if (dragging) e.preventDefault();
  }

  function preventContextMenu(e) {
    if (dragging) e.preventDefault();
  }

  function dragFrame() {
    if (!dragging || !dragEl) return;

    // Auto-scroll when the finger is close to the top/bottom edge of the viewport.
    const vh = window.innerHeight || document.documentElement.clientHeight;
    let speed = 0;
    if (pointerY < AUTO_SCROLL_EDGE_PX) {
      speed = -Math.min(
        AUTO_SCROLL_MAX_SPEED,
        4 + Math.round(((AUTO_SCROLL_EDGE_PX - pointerY) / AUTO_SCROLL_EDGE_PX) * (AUTO_SCROLL_MAX_SPEED - 4))
      );
    } else if (pointerY > vh - AUTO_SCROLL_EDGE_PX) {
      speed = Math.min(
        AUTO_SCROLL_MAX_SPEED,
        4 + Math.round(((pointerY - (vh - AUTO_SCROLL_EDGE_PX)) / AUTO_SCROLL_EDGE_PX) * (AUTO_SCROLL_MAX_SPEED - 4))
      );
    }
    if (speed !== 0) {
      window.scrollBy(0, speed);
    }

    // Keep the dragged row visually under the finger (also after DOM reorder/scroll).
    const rect = dragEl.getBoundingClientRect();
    const layoutTop = rect.top - dragTranslate;
    dragTranslate = pointerY - grabOffsetY - layoutTop;
    dragEl.style.transform = `translate3d(0, ${dragTranslate}px, 0) scale(1.02)`;

    // Live reorder: the target index is the number of other rows whose middle is above the finger.
    const rows = getRowElements().filter((el) => el !== dragEl);
    let target = 0;
    for (const row of rows) {
      const r = row.getBoundingClientRect();
      if (pointerY > r.top + r.height / 2) target++;
      else break;
    }
    const curIndex = items.findIndex((it) => it.product.id === dragId);
    if (curIndex !== -1 && target !== curIndex) {
      const next = items.slice();
      const [moved] = next.splice(curIndex, 1);
      next.splice(target, 0, moved);
      items = next;
    }

    rafId = requestAnimationFrame(dragFrame);
  }

  function handleDragEnd(e) {
    if (!dragging) return;
    if (e.pointerId !== undefined && e.pointerId !== pointerId) return;
    finishDrag();
  }

  function finishDrag() {
    if (!dragging || !dragEl) return;
    const el = dragEl;
    const pid = pointerId;
    const movedId = dragId;
    const origin = dragOrigin;

    dragging = false;
    cancelAnimationFrame(rafId);
    rafId = 0;
    window.removeEventListener("pointermove", handleDragMove);
    window.removeEventListener("pointerup", handleDragEnd);
    window.removeEventListener("pointercancel", handleDragEnd);
    window.removeEventListener("touchmove", preventTouchMove);
    window.removeEventListener("contextmenu", preventContextMenu);
    try {
      if (pid !== null && el.hasPointerCapture && el.hasPointerCapture(pid)) {
        el.releasePointerCapture(pid);
      }
    } catch (err) {}
    el.style.transform = "";

    dragEl = null;
    dragId = null;
    dragTranslate = 0;
    pointerId = null;
    dragOrigin = null;
    clickBlockUntil = Date.now() + 400;

    if (!origin || !movedId) return;
    const unchanged =
      origin.length === items.length &&
      origin.every((it, i) => it.product.id === items[i].product.id);
    if (unchanged) return;

    const idx = items.findIndex((it) => it.product.id === movedId);
    if (idx === -1) return;
    const afterId = idx > 0 ? items[idx - 1].product.id : null;
    const beforeId = idx < items.length - 1 ? items[idx + 1].product.id : null;

    savePosition(movedId, afterId, beforeId, origin);
  }

  function showShortAlert(message) {
    try {
      const wa = window.Telegram && window.Telegram.WebApp;
      if (wa && typeof wa.showAlert === "function") {
        wa.showAlert(message);
        return;
      }
    } catch (err) {}
    window.alert(message);
  }

  async function savePosition(productId, afterId, beforeId, origin) {
    saving = true;
    try {
      const wishlistId = data.wishlist.wishlist.id;
      const url =
        `/wishlists/${encodeURIComponent(wishlistId)}/items/${encodeURIComponent(productId)}/position`;
      const resp = await fetch(url, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          after_product_id: afterId,
          before_product_id: beforeId,
        }),
      });
      if (!resp.ok) {
        let details = "";
        try {
          const body = await resp.json();
          details = (body && (body.message || body.error)) || "";
        } catch (err) {}
        throw new Error(details || `HTTP ${resp.status}`);
      }
    } catch (err) {
      // Optimistic reorder failed: put the previous order back.
      items = origin;
      showShortAlert("Не удалось сохранить порядок. Попробуйте ещё раз.");
    } finally {
      saving = false;
    }
  }

  function handleListClickCapture(e) {
    if (dragging || Date.now() < clickBlockUntil) {
      e.preventDefault();
      e.stopPropagation();
    }
  }

  function handleListContextMenu(e) {
    if (dragging) e.preventDefault();
  }

  onDestroy(() => {
    cancelPress();
    if (dragging) {
      cancelAnimationFrame(rafId);
      window.removeEventListener("pointermove", handleDragMove);
      window.removeEventListener("pointerup", handleDragEnd);
      window.removeEventListener("pointercancel", handleDragEnd);
      window.removeEventListener("touchmove", preventTouchMove);
      window.removeEventListener("contextmenu", preventContextMenu);
      if (dragEl) dragEl.style.transform = "";
      dragging = false;
    }
  });
</script>

<div class="flex-column">
  <section class="header relative">
    {#if isOwner}
      <button class="edit-btn absolute" on:click={editWishlist}> {$_('app.edit_link')} </button>
    {/if}
    <div class="flex content-center">
      {#if data.wishlist.wishlist.avatar?.link}
        <div class="img br-50 wh-100">
          <img alt="avatar user" src={getMinSize(data.wishlist.wishlist.avatar.link, data.wishlist.wishlist.avatar.sizes, 100)} />
        </div>
      {/if}
    </div>
    <h1>{data.wishlist.wishlist.title}</h1>
    {#if data.wishlist.wishlist.description !== ""}
      {#each descriptionLines as { html }}
        <p>{@html html}</p>
      {/each}
    {/if}
  </section>

  <section class="share-section">
    <button class="no-fill-button btn-text" on:click={copyLink}>
      <Icon src={BsFiles} size="25"/>
      {$_('app.copy_link')}
    </button>
    <button class="no-fill-button btn-text" on:click={share}>
      <Icon src={BsUpload} size="25"/>
      {$_('app.share')}
    </button>
    <a class="no-fill-button btn-text" href={withInit("/friends")}>
      <Icon src={BsPeople} size="25"/>
      {$_('app.friends')}
    </a>
  </section>

  {#if !isOwner}
    <section class="subscribe-section">
      <button
        class="border-button subscribe-button"
        on:click={toggleSubscription}
        disabled={subscribeLoading}
      >
        {#if subscribeLoading}
          <span class="custom-loader" />
        {:else}
          {data.wishlist.is_subscribed ? $_('app.unsubscribe') : $_('app.subscribe')}
        {/if}
      </button>
      {#if subscribeError}
        <p class="error-text">{subscribeError}</p>
      {/if}
    </section>
  {/if}

  <section class="wishes-section">
    <div class="flex content-between items-center mb-16">
      <h2>{$_('app.wishes')}</h2>
      {#if isOwner}
        <button class="no-fill-button add-wish-button" on:click={newWish}>
          <AddSvg />
          <span>{$_('app.add_wish_action')}</span>
        </button>
      {/if}
    </div>
    {#if items.length !== 0}
      <div
        class="items-list"
        bind:this={listEl}
        on:click|capture={handleListClickCapture}
        on:contextmenu={handleListContextMenu}
        on:dragstart|preventDefault
      >
      {#each items as item, i (item.product.id)}
        <div
          class="item-wrap"
          class:sortable={isOwner}
          class:dragging={dragId === item.product.id}
          on:pointerdown={(e) => handlePointerDown(e, i)}
        >
        {#if data.wishlist.wishlist.show_rating === true}
          <span class="rank-badge" class:rank-top={i === 0}>{i + 1}</span>
        {/if}
        <a
          class="list-link list-item"
          draggable="false"
          href={withInit(`/wishlists/${data.wishlist.wishlist.id}/items/${item.product.id}`)}
        >
          <div class="img">
            {#if (item.product.image?.['link'])}
              <img alt="product" src={getMinSize(item.product.image['link'], item.product.image['sizes'], 100)} />
            {:else}
              <PresentSvg />
            {/if}
          </div>
          <div class="item-text">
            <div class="flex content-between gap-1">
              <p class="title-item">{item.product.title}</p>
              {#if item.is_booked}
                <p class="booked-item">
                  {#if item.is_booked_by_current_user}
                    <span class="tg-theme-button-color">{$_('app.booked_by_you')}</span>
                  {:else}
                    {$_('app.booked')}
                  {/if}
                </p>
              {/if}
            </div>
            {#if formatPrice(item.product.price_from)}
              <p class="price-item">{formatPrice(item.product.price_from)}</p>
            {/if}
            <p class="description-item">{item.product.description}</p>
          </div>
          <Icon src={BsChevronRight} size="25" className="chevron-item"/>
        </a>
        {#if isOwner}
          <a
            class="item-edit-link"
            href={withInit(`/wishlists/${data.wishlist.wishlist.id}/items/${item.product.id}/edit`)}
            title={$_('app.edit')}
            aria-label={$_('app.edit')}
          >
            <Icon src={BsPencilSquare} size="18" />
          </a>
        {/if}
        </div>
      {/each}
      </div>
    {:else}
      {#if isOwner }
        <p class="bad-description">{$_('app.you_didnt_add_wishes')}</p>
        <button class="border-button" on:click={newWish}>
          <AddSvg />
          {$_('app.create_first_wish')}
        </button>
      {:else}
        <p class="bad-description">{$_('app.didnt_add_wishes')}</p>
      {/if}
    {/if}
  </section>

  <div class="decot-dark flex-shrink" />

  {#if !isOwner}
    <button class="no-fill-button create-button" on:click={goMyWishlist}>
      {$_('app.go_my_list')}
    </button>
  {/if}
</div>

<style>
  .relative {
    position: relative;
  }
  .wishes-section {
    padding-top: 10px;
  }
  .absolute {
    position: absolute;
    top: 0px;
    right: 20px;
    color: var(--tg-theme-button-color);
    font-size: 16px;
    padding: 1rem 0 24px 14px;
  }
  .edit-btn {
    background-color: var(--tg-theme-bg-color);
    min-height: 0;
  }
  .edit-btn:active {
    color: var(--tg-theme-link-color);
  }
  .header {
    padding-top: 1rem;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .header h1 {
    text-align: center;
  }
  .flex {
    display: flex;
  }
  .items-start {
    align-items: start;
  }
  .items-center {
    align-items: center;
    min-height: 40px;
  }
  .content-between {
    justify-content: space-between;
  }
  .content-center {
    justify-content: center;
  }
  .header p {
    max-height: none;
  }
  .wh-100 {
    width: 100px;
    height: 100px;
  }
  .mb-16 {
    margin-bottom: 6px;
  }
  .gap-1 {
    gap: 1rem;
  }
  .img {
    border-radius: 0.6rem;
    display: flex;
    justify-content: center;
    align-items: center;
  }
  .img img {
    object-fit: cover;
  }
  .share-section {
    display: flex;
    justify-content: space-between;
    gap: 0.5rem;
    background-color: var(--tg-theme-secondary-bg-color);
  }
  .share-section > button {
    border-radius: 12px;
    flex: 1 1 100%;
    padding: 16px 0;
  }
  .share-section > a {
    border-radius: 12px;
    flex: 1 1 100%;
    padding: 16px 0;
  }
  .subscribe-section {
    padding-top: 10px;
  }
  .subscribe-button {
    width: 100%;
    margin-bottom: 0;
  }
  .error-text {
    color: #e53935;
    text-align: center;
    font-size: 13px;
    padding-top: 6px;
  }
  .add-wish-button {
    display: flex;
    align-items: center;
    gap: 6px;
    color: var(--tg-theme-button-color);
    font-size: 14px;
  }
  .add-wish-button path {
    fill: var(--tg-theme-button-color);
  }
  .price-item {
    color: var(--tg-theme-text-color);
    font-size: 14px;
    font-weight: 600;
    margin: 0;
    max-height: none;
  }
  .list-link {
    display: flex;
    gap: 1rem;
    width: 100%;
    align-items: center;
  }
  .list-item {
    max-width: 100%;
    overflow: auto;
    padding-top: 1rem;
    display: flex;
    gap: 0.5rem;
    color: var(--tg-theme-text-color);
    border-top: 1px solid var(--tg-theme-secondary-bg-color);
  }
  /* .list-item .title-item {
    margin-bottom: 1em;
  } */
  .item-wrap:not(:last-child) .list-item {
    padding-bottom: 1rem;
  }
  .item-wrap:last-child .list-item {
    padding-bottom: 0.5rem;
  }
  .item-text {
    width: 100%;
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
  }
  .list-item p {
    margin: 0;
    word-break: break-word;
    max-height: 3.6em;
    overflow: hidden;
    position: relative;
  }
  .list-item .title-item {
    color: var(--tg-theme-text-color);
    max-height: 1.5em;
  }
  .description-item {
    color: var(--tg-theme-hint-color);
    font-size: 14px;
    display: -webkit-box;
    -webkit-line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .title-item {
    display: -webkit-box;
    -webkit-line-clamp: 1;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .booked-item {
    line-height: 1.1rem;
    font-size: 0.7rem;
    max-height: 1em;
    overflow: hidden;
    display: block;
    flex: 0 0 auto;
  }
  .decot-dark {
    width: 100%;
    min-height: 8px;
    background-color: var(--tg-theme-secondary-bg-color);
  }
  .create-button {
    color: var(--tg-theme-button-color);
    font-weight: 400;
    font-size: 1rem;
    padding: 0.7rem 0 0.8rem;
    min-height: 1rem;
    border-radius: 8px 8px 0 0;
  }
  .flex-column {
    min-height: 100dvh;
    display: flex;
    flex-direction: column;
  }
  .flex-shrink {
    flex: 1 0 100%;
  }
  .br-50 {
    border-radius: 50%;
  }
  .tg-theme-button-color {
    color: var(--tg-theme-button-color);
  }
  .border-button {
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 1rem;
    border: 2px solid var(--tg-theme-button-color);
    border-radius: 12px;
    color: var(--tg-theme-button-color);
    background-color: var(--tg-theme-bg-color);
    width: 100%;
    padding: 0.7rem 0;
    font-size: 1.1rem;
    margin-bottom: 0.5rem;
  }
  .bad-description {
    text-align: center;
    margin-bottom: 1rem;
    padding-top: 1rem;
    border-top: 1px solid var(--tg-theme-secondary-bg-color);
  }
  p {
    max-height: 5.3em;
    overflow: hidden;
  }
  section:last-child {
    padding-bottom: 0;
  }
  .item-wrap {
    position: relative;
  }
  .item-wrap.sortable {
    -webkit-user-select: none;
    user-select: none;
    -webkit-touch-callout: none;
    touch-action: pan-y;
    transition: box-shadow 0.15s ease, opacity 0.15s ease;
  }
  .item-wrap.dragging {
    touch-action: none;
    z-index: 20;
    opacity: 0.94;
    border-radius: 12px;
    background-color: var(--tg-theme-bg-color);
    box-shadow: 0 10px 28px rgba(0, 0, 0, 0.28), 0 2px 6px rgba(0, 0, 0, 0.18);
    will-change: transform;
  }
  .item-edit-link {
    position: absolute;
    right: 2.4rem;
    top: 50%;
    transform: translateY(-50%);
    display: flex;
    align-items: center;
    justify-content: center;
    width: 2rem;
    height: 2rem;
    color: var(--tg-theme-hint-color);
    z-index: 1;
  }
  .item-edit-link:active {
    color: var(--tg-theme-button-color);
  }

  .rank-badge {
    position: absolute;
    left: -0.36rem;
    top: 1.35rem;
    min-width: 1.5rem;
    height: 1.5rem;
    padding: 0 0.25rem;
    border-radius: 999px;
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 0.72rem;
    font-weight: 700;
    line-height: 1;
    font-variant-numeric: tabular-nums;
    color: var(--tg-theme-hint-color);
    background-color: var(--tg-theme-secondary-bg-color);
    box-shadow: 0 0 0 2px var(--tg-theme-bg-color);
    box-sizing: border-box;
    z-index: 2;
    pointer-events: none;
  }
  .rank-badge.rank-top {
    color: #fff;
    background-color: var(--tg-theme-button-color);
  }
</style>
