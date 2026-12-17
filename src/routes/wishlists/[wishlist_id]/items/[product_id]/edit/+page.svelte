<script>
  import { goto as gotoRoute, invalidateAll } from "$app/navigation";
  import { withInit } from "$lib/nav.js";
  import { applyAction, deserialize } from "$app/forms";
  import { _ } from "$lib/i18n";
  import { onMount } from "svelte";
  import ImgCompressedInput from "$lib/ImgCompressedInput.svelte";
  import { setBackButton, isTelegramWebApp } from "$lib/telegram.js";

  export let data;

  let mainButton = false;
  $: if (mainButton) {
    mainButton.setParams({
      text: $_('app.save'),
    });
    if (window.mainButtonFunction) {
      mainButton.offClick(window.mainButtonFunction);
    }

    mainButton.onClick(submitForm);
    window.mainButtonFunction = submitForm;
    mainButton.show();
  }

  let loading = false;

  const startLoading = () => {
    loading = true;
    if (mainButton) {
      mainButton.showProgress();
    }
  };
  const finishLoading = () => {
    loading = false;
    if (mainButton) {
      mainButton.enable();
      mainButton.hideProgress();
      mainButton.hide();
    }
  };

  async function handleSubmit(form) {
    startLoading();

    const data = new FormData(form);

    const response = await fetch(form.action, {
      method: "POST",
      body: data,
    });

    const result = deserialize(await response.text());

    if (result.type === "success") {
      // rerun all `load` functions, following the successful update
      await invalidateAll();
    }

    await applyAction(result);
    finishLoading();
  }

  let titleObj;
  const submitForm = (e) => {
    titleObj.required = true
    if (titleObj.value === "") {
      titleObj.reportValidity()
      return
    }
    let form;
    if (e) {
      form = e.currentTarget;
    } else {
      form = document.getElementsByName("form")[0];
    }
    if (!form.checkValidity()) {
      return
    }
    handleSubmit(form);
  };

  onMount(() => {
    if (!isTelegramWebApp()) return;
    const tgApp = window.Telegram.WebApp;
    mainButton = tgApp.MainButton;

    const back = () => {
      if (mainButton) mainButton.hide();
      if (data.productId === "new") {
        gotoRoute(withInit("/wishlists/" + data.wishlist.wishlist.id));
      } else {
        gotoRoute(withInit("/wishlists/" + data.wishlist.wishlist.id + "/items/" + data.productId));
      }
    };
    // FE-09: dispose the BackButton handler when the page is destroyed.
    return setBackButton(back);
  });

  let productId = data.productId === "new" ? "" : data.productId;
  let item = data.itemsByProductId[productId];

  if (!item) {
    // FE-05: neutral empty defaults for a new wish — no demo product, price or image.
    item = {
      product: {
        id: "",
        title: "",
        price_from: "",
        description: "",
        url: "",
        image: {
          link: ""
        },
      },
      is_booking_available: true,
    };
  }
  let action = "create";
  if (productId) {
      action = "update";
  }

  const priceSource = item.product.price_from;
  let priceAmount = "";
  let priceCurrency = "RUB";
  if (priceSource !== undefined && priceSource !== null && priceSource !== "") {
    if (typeof priceSource === "object") {
      const raw = priceSource.amount !== undefined && priceSource.amount !== null
        ? priceSource.amount
        : priceSource.number;
      if (raw !== undefined && raw !== null && raw !== "") {
        priceAmount = String(raw);
      }
      if (priceSource.currency) {
        priceCurrency = String(priceSource.currency).toUpperCase();
      }
    } else {
      priceAmount = String(priceSource);
    }
  }

  let descriptionField;
  const resizeTextarea = () => {
    descriptionField.style.height = "auto";
    descriptionField.style.height = descriptionField.scrollHeight + "px";
    descriptionField.scrollTop = descriptionField.scrollHeight;
  }
  $: if (descriptionField) {
    resizeTextarea();
  }

  let fileInput;
  let image = item.product.image && item.product.image['link'] ? item.product.image['link'] : "";
  const onFileSelected = (imageObj) => {
    let reader = new FileReader();
    reader.readAsDataURL(imageObj);
    reader.onload = e => {
      image = e.target.result;
    };
  }
</script>

<section>
  <h1>{productId ? $_('app.edit') : $_('app.add_wish')}</h1>

  <form
    name="form"
    method="post"
    on:submit|preventDefault={submitForm}
    action="?/{action}"
  >
    <input type="hidden" name="wishlist_id" value={data.wishlist.wishlist.id} />
    <input type="hidden" name="product_id" value={productId} />

    <div class="image-box">
      <div class="image">
        {#if image}
          <img alt="product" height="100" src="{image}"/>
        {:else}
          <div class="image-placeholder" aria-hidden="true">
            <svg width="40" height="40" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round">
              <rect x="3" y="4" width="18" height="16" rx="2" />
              <circle cx="8.5" cy="9.5" r="1.5" />
              <path d="M21 16l-5-5-4 4-2-2-7 7" />
            </svg>
          </div>
        {/if}
      </div>
      <button class="upload-button" type="button" disabled={loading} on:click={() => { fileInput.click();}} >
        Choose new Image...
      </button>
    </div>
    <ImgCompressedInput name="image" onCompressed={onFileSelected} bind:fileInput={fileInput}/>

    <label class="hint-text">
      <p>{$_('app.title')}</p>
      <input
        maxlength="40"
        readonly={loading}
        name="title"
        bind:this={titleObj}
        placeholder={item.product.title || $_('app.title')}
        value="{productId ? item.product.title : ''}"
      />
    </label>

    <label class="hint-text">
      <p>URL</p>
      <input
        readonly={loading}
        name="url"
        type="url"
        pattern="https://.*"
        spellcheck="false"
        placeholder="https://example.com/..."
        value="{productId ? item.product.url : ''}"
      />
    </label>

    <label class="hint-text">
      <p>{$_('app.description')}</p>
      <textarea
        readonly={loading}
        aria-multiline="true"
        name="description"
        bind:this={descriptionField}
        on:input={resizeTextarea}
        placeholder={item.product.description ? item.product.description + "..." : $_('app.description')}
      >{productId ? item.product.description : ''}</textarea>
    </label>

    <div class="price-row">
      <label class="hint-text price-amount">
        <p>{$_("app.price")}</p>
        <input
          readonly={loading}
          name="price_amount"
          type="number"
          inputmode="decimal"
          min="0"
          step="0.01"
          placeholder="0.00"
          value={priceAmount}
        />
      </label>
      <label class="hint-text price-currency">
        <p>{$_("app.currency")}</p>
        <select name="price_currency" bind:value={priceCurrency} disabled={loading}>
          <option value="RUB">RUB — ₽</option>
          <option value="USD">USD — $</option>
          <option value="EUR">EUR — €</option>
        </select>
      </label>
    </div>

    <label class="label-checkbox">
      <span class="hint-text">{$_('app.booking_available')}</span>
      <input
        class="checkbox no-visible"
        type="checkbox"
        readonly={loading}
        name="is_booking_available"
        checked={item.is_booking_available}
      />
      <div class="switch" />
    </label>

    {#if !mainButton}
      <button disabled={loading}>{loading ? "Saving..." : "Save"}</button>
    {/if}
  </form>
</section>

<style>
  h1 {
    margin-bottom: 1rem;
  }
  label {
    display: block;
    margin-bottom: 1rem;
  }
  p {
    margin: 0 0 0.2rem;
  }
  span {
    align-items: center;
  }
  .label-checkbox {
    position: relative;
    font-size: 1rem;
    display: flex;
    align-items: center;
    gap: 1em;
    -webkit-tap-highlight-color: transparent;
  }

  .checkbox:checked {
    background-color: var(--tg-theme-button-color);
  }
  .no-visible {
    opacity: 0;
    position: absolute;
  }
  .switch {
    position: relative;
    display: inline-block;
    height: 1.5em;
    width: 3em;
    background-color: var(--tg-theme-hint-color);
    border-radius: 999px;
    top: -50%;
    transition: 0.2s;
  }
  .switch::before {
    content: "";
    position: absolute;
    margin: 0.15em;
    height: 1.2em;
    width: 1.2em;
    border-radius: 999px;
    background-color: var(--tg-theme-button-text-color);
    transition: 0.2s;
  }
  .checkbox:checked + .switch {
    background-color: var(--tg-theme-button-color);
  }
  .checkbox:checked + .switch::before {
    transform: translateX(1.5em);
  }
  label p {
    margin-left: 4px;
  }
  label span {
    margin-left: 4px;
  }
  .upload-file {
    display: none;
  }
  .image-box {
    display: flex;
    justify-content: left;
    align-items: center;
    margin-bottom: 1rem;
    gap: 1rem;
  }
  .image {
    height: 100px;
    max-width: 250px;
    border-radius: 10px;
    overflow: hidden;
    border: 1px solid var(--tg-theme-hint-color);
  }
  .image-placeholder {
    height: 100px;
    width: 150px;
    display: flex;
    align-items: center;
    justify-content: center;
    color: var(--tg-theme-hint-color);
    background-color: var(--tg-theme-secondary-bg-color);
  }
  .upload-button {
    border: none;
    background: none;
    color: var(--tg-theme-button-color);
  }
  .price-row {
    display: flex;
    gap: 0.75rem;
    align-items: flex-end;
  }
  .price-row .price-amount {
    flex: 1 1 auto;
    min-width: 0;
  }
  .price-row .price-currency {
    flex: 0 0 8.5rem;
  }
  .price-row select {
    width: 100%;
  }
</style>
