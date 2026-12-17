<script>
  import { onMount } from "svelte";
  import { goto as gotoRoute, invalidateAll } from "$app/navigation";
  import { withInit } from "$lib/nav.js";
  import { applyAction, deserialize } from "$app/forms";
  import { _ } from "$lib/i18n";
  import { setBackButton, isTelegramWebApp } from "$lib/telegram.js";

  export let data;
  export let form;

  let mainButton = null;
  let loading = false;
  let titleObj;
  let formEl;

  $: hasParsed = !!data.parsed;
  $: imageMime = (() => {
    const b64 = data.parsed && data.parsed.image_base64 ? data.parsed.image_base64 : "";
    if (b64.indexOf("UklGR") === 0) return "image/webp";
    if (b64.indexOf("/9j/") === 0) return "image/jpeg";
    if (b64.indexOf("iVBOR") === 0) return "image/png";
    if (b64.indexOf("R0lGOD") === 0) return "image/gif";
    return "image/jpeg";
  })();
  $: previewSrc = data.parsed && data.parsed.image_base64
    ? (data.parsed.image_base64.indexOf("data:") === 0
        ? data.parsed.image_base64
        : "data:" + imageMime + ";base64," + data.parsed.image_base64)
    : "";
  $: parsedPriceAmount = data.parsed && data.parsed.price
    ? (data.parsed.price.amount !== undefined && data.parsed.price.amount !== null
        ? data.parsed.price.amount
        : (data.parsed.price.number || ""))
    : "";
  $: parsedPriceCurrency = data.parsed && data.parsed.price && data.parsed.price.currency
    ? data.parsed.price.currency
    : "RUB";

  $: if (mainButton) {
    if (hasParsed) {
      mainButton.setParams({
        text: $_('app.save'),
      });
      if (window.mainButtonFunction) {
        mainButton.offClick(window.mainButtonFunction);
      }
      mainButton.onClick(submitForm);
      window.mainButtonFunction = submitForm;
      mainButton.show();
    } else {
      mainButton.hide();
    }
  }

  const startLoading = () => {
    loading = true;
    if (mainButton) {
      mainButton.showProgress();
      mainButton.disable();
    }
  };
  const finishLoading = () => {
    loading = false;
    if (mainButton) {
      mainButton.enable();
      mainButton.hideProgress();
    }
  };

  async function handleSubmit(formNode) {
    startLoading();
    try {
      const formData = new FormData(formNode);
      const response = await fetch(formNode.action, {
        method: "POST",
        body: formData,
      });
      const result = deserialize(await response.text());
      if (result.type === "success") {
        await invalidateAll();
      }
      await applyAction(result);
    } finally {
      finishLoading();
    }
  }

  const submitForm = (e) => {
    if (titleObj) {
      titleObj.required = true;
      if (titleObj.value === "") {
        titleObj.reportValidity();
        return;
      }
    }
    let targetForm;
    if (e) {
      targetForm = e.currentTarget;
    } else {
      targetForm = formEl;
    }
    if (!targetForm || !targetForm.checkValidity()) {
      return;
    }
    handleSubmit(targetForm);
  };

  onMount(() => {
    // Клиентское обогащение: WB-API отдаёт цену с IP пользователя (серверный IP заблокирован)
    try {
      const parsed = data.parsed;
      const link = data.productUrl || '';
      const hasPrice = parsed && parsed.price && (parsed.price.amount || parsed.price.number);
      if (parsed && parsed.source === 'wildberries' && !hasPrice && link) {
        const m = link.match(/catalog\/(\d+)/);
        if (m) {
          const nm = m[1];
          fetch('https://card.wb.ru/cards/v2/detail?appType=1&curr=rub&dest=-1257786&spp=30&nm=' + nm)
            .then((r) => (r.ok ? r.json() : null))
            .then((j) => {
              const prod = j && j.data && j.data.products && j.data.products[0];
              if (!prod) return;
              let kop = null;
              if (prod.sizes && prod.sizes[0] && prod.sizes[0].price) {
                kop = prod.sizes[0].price.product;
              }
              if (!kop && prod.salePriceU) kop = prod.salePriceU;
              if (!kop && prod.priceU) kop = prod.priceU;
              if (!kop) return;
              const amount = (kop / 100).toFixed(2);
              const input = document.querySelector('input[name="price_amount"]');
              if (input && !input.value) {
                input.value = amount;
                input.dispatchEvent(new Event('input', { bubbles: true }));
              }
              const cur = document.querySelector('select[name="price_currency"]');
              if (cur) { cur.value = 'RUB'; cur.dispatchEvent(new Event('change', { bubbles: true })); }
            })
            .catch(() => {});
        }
      }
    } catch (e) {}
    if (isTelegramWebApp()) {
      const tgApp = window.Telegram.WebApp;
      mainButton = tgApp.MainButton;

      const back = () => {
        mainButton.hide();
        gotoRoute(withInit("/wishlists/" + data.wishlist.id));
      };
      // FE-09: dispose the BackButton handler when the page is destroyed.
      return setBackButton(back);
    }
  });
</script>

<section>
  <h1>{$_('app.add_wish')}</h1>
  {#if data.wishlist}
    <p class="wishlist-title">{data.wishlist.title}</p>
  {/if}

  <form method="get" class="link-form">
    <label class="hint-text">
      <p>{$_('app.product_link')}</p>
      <input
        name="u"
        type="url"
        inputmode="url"
        spellcheck="false"
        placeholder="https://..."
        value={data.productUrl}
        required
      />
    </label>
    <button type="submit" class="border-button recognize-button">
      {$_('app.recognize')}
    </button>
  </form>

  {#if data.parseError}
    <p class="error-text">{data.parseError}</p>
    {#if data.wishlist}
      <a class="manual-link" href={withInit(`/wishlists/${data.wishlist.id}/items/new/edit`)}>
        {$_('app.add_manually')}
      </a>
    {/if}
  {:else if !data.parsed}
    <p class="hint-text intro-text">{$_('app.parse_hint')}</p>
  {/if}

  {#if data.parsed}
    {#if form && form.error}
      <p class="error-text">{form.error}</p>
    {/if}

    <form
      name="form"
      method="post"
      bind:this={formEl}
      on:submit|preventDefault={submitForm}
    >
      {#if previewSrc}
        <div class="image-preview">
          <img alt="product" src={previewSrc} />
        </div>
      {/if}

      <label class="hint-text">
        <p>{$_('app.title')}</p>
        <input
          maxlength="200"
          readonly={loading}
          name="title"
          bind:this={titleObj}
          value={data.parsed.title || ""}
        />
      </label>

      <label class="hint-text">
        <p>{$_('app.description')}</p>
        <textarea
          readonly={loading}
          aria-multiline="true"
          name="description"
          rows="4"
        >{data.parsed.description || ""}</textarea>
      </label>

      <div class="price-row">
        <label class="hint-text price-amount">
          <p>{$_('app.price')}</p>
          <input
            readonly={loading}
            name="price_amount"
            type="text"
            inputmode="decimal"
            placeholder="1999.00"
            value={parsedPriceAmount}
          />
        </label>
        <label class="hint-text price-currency">
          <p>{$_('app.currency')}</p>
          <select
            name="price_currency"
            disabled={loading}
            value={parsedPriceCurrency}
          >
            <option value="RUB">RUB ₽</option>
            <option value="USD">USD $</option>
            <option value="EUR">EUR €</option>
          </select>
        </label>
      </div>

      <input type="hidden" name="url" value={data.parsed.url || data.productUrl || ""} />
      <input type="hidden" name="image_base64" value={data.parsed.image_base64 || ""} />
      {#if data.wishlist}
        <input type="hidden" name="wishlist_id" value={data.wishlist.id} />
      {/if}

      {#if !mainButton}
        <button type="submit" disabled={loading}>
          {loading ? $_('app.saving') : $_('app.save')}
        </button>
      {/if}
    </form>
  {/if}
</section>

<style>
  h1 {
    margin-bottom: 0.3rem;
  }
  .wishlist-title {
    margin-bottom: 1rem;
    font-size: 0.95rem;
  }
  label {
    display: block;
    margin-bottom: 1rem;
  }
  label p {
    margin: 0 0 0.25rem 4px;
  }
  .link-form {
    margin-bottom: 1rem;
  }
  .recognize-button {
    margin-top: 0.2rem;
  }
  .intro-text {
    padding-top: 0.5rem;
  }
  .error-text {
    color: #e53935;
    margin-bottom: 0.8rem;
    text-align: center;
  }
  .manual-link {
    display: block;
    text-align: center;
    margin-bottom: 1rem;
    color: var(--tg-theme-link-color);
  }
  .image-preview {
    display: flex;
    justify-content: center;
    margin-bottom: 1rem;
  }
  .image-preview img {
    max-width: 100%;
    max-height: 220px;
    border-radius: 10px;
    object-fit: contain;
    border: 1px solid var(--tg-theme-secondary-bg-color);
  }
  .price-row {
    display: flex;
    gap: 0.7rem;
  }
  .price-amount {
    flex: 2 1 60%;
  }
  .price-currency {
    flex: 1 1 40%;
  }
  select {
    width: 100%;
    background-color: var(--tg-theme-secondary-bg-color);
    padding: 0.5em 0.8em;
    outline: none;
    border: 1px solid var(--tg-theme-secondary-bg-color);
    border-radius: 8px;
    font-size: 1rem;
    color: var(--tg-theme-text-color);
    min-height: 40px;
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
</style>
