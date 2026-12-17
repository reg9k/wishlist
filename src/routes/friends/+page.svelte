<script>
  import Icon from 'svelte-icons-pack/Icon.svelte';
  import BsChevronRight from "svelte-icons-pack/bs/BsChevronRight";
  import BsPeople from "svelte-icons-pack/bs/BsPeople";
  import { getMinSize } from "$lib/resizer.js";
  import { _ } from "$lib/i18n";
  import { onMount } from "svelte";
  import { goto } from "$app/navigation";
  import { withInit } from "$lib/nav.js";
  import { setBackButton, isTelegramWebApp } from "$lib/telegram.js";

  const goBack = () => {
    if (typeof history !== "undefined" && history.length > 1) history.back();
    else goto(withInit("/"));
  };

  onMount(() => {
    if (!isTelegramWebApp()) return;
    // FE-09: handler is disposed by the returned cleanup on unmount/navigation.
    return setBackButton(goBack);
  });

  export let data;

  const initial = (title) => {
    const value = (title || "").trim();
    return value ? value.charAt(0).toUpperCase() : "?";
  };
</script>

<section>
  <button class="back-link" on:click={goBack}>← Назад</button>
  <h1>{$_('app.friends')}</h1>

  <div class="block">
    <h2>{$_('app.my_wishlists')}</h2>
    {#if data.myWishlists.length !== 0}
      {#each data.myWishlists as wishlist}
        <a class="card" href={withInit(`/wishlists/${wishlist.id}`)}>
          <div class="avatar">
            {#if wishlist.avatar && wishlist.avatar.link}
              <img
                alt={wishlist.title}
                src={getMinSize(wishlist.avatar.link, wishlist.avatar.sizes, 100)}
              />
            {:else}
              {initial(wishlist.title)}
            {/if}
          </div>
          <div class="card-text">
            <p class="card-title">{wishlist.title}</p>
            {#if wishlist.description}
              <p class="card-description">{wishlist.description}</p>
            {/if}
          </div>
          <Icon src={BsChevronRight} size="25" className="chevron-item" />
        </a>
      {/each}
    {:else}
      <p class="empty-text">{$_('app.no_my_wishlists')}</p>
    {/if}
  </div>

  <div class="block">
    <h2>{$_('app.friends')}</h2>
    {#if data.friends.length !== 0}
      {#each data.friends as wishlist}
        <a class="card" href={withInit(`/wishlists/${wishlist.id}`)}>
          <div class="avatar">
            {#if wishlist.avatar && wishlist.avatar.link}
              <img
                alt={wishlist.title}
                src={getMinSize(wishlist.avatar.link, wishlist.avatar.sizes, 100)}
              />
            {:else}
              {initial(wishlist.title)}
            {/if}
          </div>
          <div class="card-text">
            <p class="card-title">{wishlist.title}</p>
            {#if wishlist.description}
              <p class="card-description">{wishlist.description}</p>
            {/if}
          </div>
          <Icon src={BsChevronRight} size="25" className="chevron-item" />
        </a>
      {/each}
    {:else}
      <div class="empty">
        <div class="empty-icon">
          <Icon src={BsPeople} size="40" />
        </div>
        <p class="empty-text">{$_('app.no_friends')}</p>
      </div>
    {/if}
  </div>
</section>

<style>
  .back-link {
    background: none;
    border: none;
    padding: 12px 0 4px;
    font-size: 16px;
    color: var(--tg-theme-link-color);
    cursor: pointer;
  }

  h1 {
    margin-bottom: 1rem;
  }
  h2 {
    font-size: 18px;
    margin-bottom: 0.7rem;
  }
  .block {
    margin-bottom: 1.6rem;
  }
  .card {
    display: flex;
    align-items: center;
    gap: 0.8rem;
    width: 100%;
    padding: 0.75rem 0;
    color: var(--tg-theme-text-color);
    border-top: 1px solid var(--tg-theme-secondary-bg-color);
  }
  .avatar {
    flex: 0 0 auto;
    width: 48px;
    height: 48px;
    border-radius: 50%;
    overflow: hidden;
    background-color: var(--tg-theme-secondary-bg-color);
    color: var(--tg-theme-hint-color);
    display: flex;
    align-items: center;
    justify-content: center;
    font-size: 1.2rem;
    font-weight: 600;
  }
  .avatar img {
    width: 100%;
    height: 100%;
    object-fit: cover;
  }
  .card-text {
    flex: 1 1 auto;
    min-width: 0;
  }
  .card-title {
    margin: 0;
    color: var(--tg-theme-text-color);
    font-weight: 600;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .card-description {
    margin: 0.2rem 0 0;
    font-size: 0.85rem;
    color: var(--tg-theme-hint-color);
    display: -webkit-box;
    -webkit-line-clamp: 1;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .empty {
    text-align: center;
    padding: 1.5rem 0;
  }
  .empty-icon {
    color: var(--tg-theme-hint-color);
    opacity: 0.6;
    margin-bottom: 0.5rem;
  }
  .empty-text {
    text-align: center;
    line-height: 1.4;
  }
</style>
