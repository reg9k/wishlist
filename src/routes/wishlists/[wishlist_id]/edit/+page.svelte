<script>
  import { goto as gotoRoute, invalidateAll } from "$app/navigation";
  import { withInit } from "$lib/nav.js";
  import { _ } from "$lib/i18n";
  import { applyAction, deserialize } from "$app/forms";

  import { onMount } from "svelte";
  import ImgCompressedInput from "$lib/ImgCompressedInput.svelte";
  import { setBackButton, isTelegramWebApp } from "$lib/telegram.js";
  export let data;

  let showRating = data.wishlist.wishlist.show_rating === true;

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
      mainButton.disable();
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

  const submitForm = (e) => {
    let form;
    if (e) {
      form = e.currentTarget;
    } else {
      form = document.getElementsByName("form")[0];
    }
    handleSubmit(form);
  };

  onMount(() => {
    if (!isTelegramWebApp()) return;
    const tgApp = window.Telegram.WebApp;
    mainButton = tgApp.MainButton;

    const back = () => {
      mainButton.hide();
      gotoRoute(withInit("/wishlists/" + data.wishlist.wishlist.id));
    };
    // FE-09: dispose the BackButton handler when the page is destroyed.
    return setBackButton(back);
  });

  async function handleSubmit(form) {
    startLoading();

    const data = new FormData(form);

    const response = await fetch(form.action, {
      method: "POST",
      body: data,
    });

    /** @type {import('@sveltejs/kit').ActionResult} */
    const result = deserialize(await response.text());

    if (result.type === "success") {
      // rerun all `load` functions, following the successful update
      await invalidateAll();
    }

    await applyAction(result);
    finishLoading();
  }

  let fileInput;
  let avatar = data.wishlist.wishlist.avatar?.link;
  const onFileSelected = (imageObj) => {
    let reader = new FileReader();
    reader.readAsDataURL(imageObj);
    reader.onload = e => {
      avatar = e.target.result
    };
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
</script>

<section>
  <h1>{$_('app.edit')}</h1>
  <form name="form" method="post" on:submit|preventDefault={submitForm}>
    <div class="image-box">
      <div class="image">
        <img src="{avatar}" height="100" alt="Avatar" />
      </div>
      <button class="upload-button" type="button" disabled={loading} on:click={() => { fileInput.click();}} >
        Choose new Image...
      </button>
    </div>
    <ImgCompressedInput name="image" onCompressed={onFileSelected} bind:fileInput={fileInput}/>

    <label class="hint-text">
      <p>{$_('app.title')}</p>
      <input
        maxlength="30"
        readonly={loading}
        name="title"
        value={data.wishlist.wishlist.title}
      />
    </label>
    <label class="hint-text">
      <p>{$_('app.description')}</p>
      <textarea readonly={loading} aria-multiline="true" name="description"
                bind:this={descriptionField} on:input={resizeTextarea}
        >{data.wishlist.wishlist.description}</textarea
      >
    </label>
    <label class="rating-row">
      <span class="rating-text">
        <span class="rating-title">{$_('app.rating_title')}</span>
        <span class="rating-hint" id="rating-hint">{$_('app.rating_hint')}</span>
      </span>
      <span class="switch">
        <input
          type="checkbox"
          name="show_rating"
          value="true"
          bind:checked={showRating}
          aria-label={$_('app.rating_title')}
          aria-describedby="rating-hint"
        />
        <span class="switch-track" aria-hidden="true"></span>
      </span>
    </label>
    <input type="hidden" name="id" value={data.wishlist.wishlist.id} />
    <input
      type="hidden"
      name="is_default"
      value={data.wishlist.wishlist.is_default}
    />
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
  label p {
    margin-left: 4px;
  }
  .image-box {
    display: flex;
    justify-content: center;
    align-items: center;
    margin-bottom: 1rem;
    gap: 1rem;
  }
  .image {
    width: 100px;
    height: 100px;
    border-radius: 50%;
    overflow: hidden;
    border: 1px solid var(--tg-theme-hint-color);
  }
  .upload-button {
    border: none;
    background: none;
    color: var(--tg-theme-button-color);
  }
  .rating-row {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 1rem;
    margin-bottom: 1rem;
    cursor: pointer;
    -webkit-tap-highlight-color: transparent;
  }
  .rating-text {
    display: flex;
    flex-direction: column;
    gap: 2px;
    min-width: 0;
  }
  .rating-title {
    font-size: 16px;
    font-weight: 500;
    line-height: 1.25;
    color: var(--tg-theme-text-color);
  }
  .rating-hint {
    font-size: 13px;
    line-height: 1.25;
    color: var(--tg-theme-hint-color);
  }
  .switch {
    position: relative;
    flex: 0 0 auto;
    width: 46px;
    height: 28px;
  }
  .switch input {
    position: absolute;
    inset: 0;
    width: 100%;
    height: 100%;
    margin: 0;
    padding: 0;
    border: none;
    border-radius: 0;
    background: transparent;
    box-sizing: border-box;
    opacity: 0;
    cursor: pointer;
    z-index: 1;
  }
  .switch input:focus {
    border: none;
  }
  .switch-track {
    position: absolute;
    inset: 0;
    border-radius: 999px;
    background-color: var(--tg-theme-hint-color);
    opacity: 0.55;
    transition: background-color 0.2s ease, opacity 0.2s ease;
    pointer-events: none;
  }
  .switch-track::after {
    content: "";
    position: absolute;
    top: 3px;
    left: 3px;
    width: 22px;
    height: 22px;
    border-radius: 50%;
    background-color: #fff;
    box-shadow: 0 1px 3px rgba(0, 0, 0, 0.3);
    transition: transform 0.2s ease;
  }
  .switch input:checked + .switch-track {
    background-color: var(--tg-theme-button-color);
    opacity: 1;
  }
  .switch input:checked + .switch-track::after {
    transform: translateX(18px);
  }
  .switch input:focus-visible + .switch-track {
    outline: 2px solid var(--tg-theme-button-color);
    outline-offset: 2px;
  }
</style>
