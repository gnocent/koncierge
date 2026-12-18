<script lang="ts">
  import { ApiError } from '../lib/api';
  import BrandMark from '../components/BrandMark.svelte';
  import { session } from '../lib/session.svelte';
  import { t } from '../lib/i18n';

  let user = $state('');
  let password = $state('');
  let error = $state('');
  let busy = $state(false);

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      await session.login(user, password);
      password = '';
    } catch (err) {
      error =
        err instanceof ApiError && err.status === 429
          ? t('login.throttled')
          : err instanceof ApiError && err.status === 503
            ? t('login.unavailable')
            : t('login.invalid');
    } finally {
      busy = false;
    }
  }
</script>

<div class="welcome">
  <p class="brand"><BrandMark size={76} /> <span>{t('app.title')}</span></p>
  <p class="muted">{t('app.subtitle')}</p>
</div>
<form class="card login" onsubmit={submit}>
  <h1>{t('login.title')}</h1>
  <label>
    <span>{t('login.user')}</span>
    <input type="text" autocomplete="username" bind:value={user} required />
  </label>
  <label>
    <span>{t('login.password')}</span>
    <input type="password" autocomplete="current-password" bind:value={password} required />
  </label>
  {#if error}<p class="bad" role="alert">{error}</p>{/if}
  <button type="submit" disabled={busy}>{t('login.submit')}</button>
</form>

<style>
  .welcome {
    text-align: center;
    margin-top: var(--s5);
  }
  .welcome p {
    margin: var(--s1) 0;
  }
  .brand {
    display: inline-flex;
    align-items: center;
    gap: var(--s3);
    font-size: var(--t6);
    font-weight: 700;
    letter-spacing: -0.02em;
    color: var(--text);
  }
  .login {
    max-width: 360px;
    margin: var(--s5) auto 0;
    display: flex;
    flex-direction: column;
    gap: var(--s3);
  }
  label {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  .bad {
    color: var(--bad-ink);
    margin: 0;
  }
</style>
