<script>
  import { page } from '$app/stores';

  $: status = $page.status;
  $: message = ($page.error && $page.error.message) || '';
  $: fallback = status === 404
    ? 'Страница не найдена'
    : (status === 401 || status === 403)
      ? 'Нет доступа'
      : 'Что-то пошло не так. Попробуйте ещё раз.';
</script>

<section class="error-page">
  <h1>{status}</h1>
  <p>{message || fallback}</p>
  <a class="error-link" href="/">На главную</a>
</section>

<style>
  .error-page {
    padding: 24px 20px;
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 12px;
  }
  .error-link {
    font-weight: 600;
  }
</style>
