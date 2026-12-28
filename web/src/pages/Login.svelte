<script lang="ts">
  import { ApiError } from '../lib/api';
  import BrandMark from '../components/BrandMark.svelte';
  import { session } from '../lib/session.svelte';
  import { t } from '../lib/i18n';

  let user = $state('');
  let password = $state('');
  let error = $state('');
  let busy = $state(false);

  // OIDC mode: one button that navigates to the provider; the form of the rescue account folds below it.
  const oidc = $derived(session.info?.mode === 'oidc');
  const ERRORS = ['denied', 'account', 'cancelled', 'provider', 'flow', 'state', 'token', 'failed'] as const;
  type ErrorCode = (typeof ERRORS)[number];
  // The code of the return of the provider (/login?error=<code>): a code that is not in the table is shown as `failed`, never as it is.
  const code: ErrorCode | '' = (() => {
    const raw = new URLSearchParams(location.search).get('error');
    if (raw === null) return '';
    return (ERRORS as readonly string[]).includes(raw) ? (raw as ErrorCode) : 'failed';
  })();
  const another = code === 'denied' || code === 'account';
  const retry = code === 'cancelled' || code === 'flow' || code === 'state' || code === 'provider';
  // The provider is in question: the rescue form opens by itself.
  let rescueOpen = $state(code === 'provider' || code === 'token' || code === 'failed');
  /** The provider's host, followed by its path when it has one (two realms of the same provider stay apart). */
  const issuer = $derived.by(() => {
    const raw = session.info?.oidc_issuer ?? '';
    try {
      const u = new URL(raw);
      return u.host + u.pathname.replace(/\/+$/, '');
    } catch {
      return raw;
    }
  });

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
{#snippet fields()}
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
{/snippet}

{#if oidc}
  <div class="card login" data-testid="login-oidc">
    <h1>{t('login.title')}</h1>
    {#if code}<p class="bad" role="alert" data-testid="login-oidc-error">{t(`login.err.${code}`)}</p>{/if}
    <a class="sso" href={another ? '/api/v1/login/oidc?other=1' : '/api/v1/login/oidc'} title={issuer} data-testid="login-oidc-button">
      {#if another}
        <span>{t('login.oidc.other')}</span>
      {:else}
        <span class="lead">{t(retry ? 'login.oidc.retry' : 'login.oidc.signin')}</span>
        <small class="who">{t('login.oidc.with', { provider: issuer })}</small>
      {/if}
    </a>
    {#if !code}<p class="muted hint">{t('login.oidc.hint')}</p>{/if}
    <details class="rescue" bind:open={rescueOpen} data-testid="login-rescue">
      <summary>{t('login.rescue')}</summary>
      <form onsubmit={submit}>{@render fields()}</form>
    </details>
  </div>
{:else}
  <form class="card login" onsubmit={submit}>
    <h1>{t('login.title')}</h1>
    {@render fields()}
  </form>
{/if}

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
    line-height: 1.1;
    letter-spacing: -0.02em;
    color: var(--text);
  }
  /* The mark follows the name: a little taller than its capital, at every width. */
  .brand :global(.mark) {
    width: 1.12em;
    height: 1.12em;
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
  .sso {
    display: flex;
    align-items: baseline;
    justify-content: center;
    gap: var(--s2);
    padding: var(--s2) var(--s3);
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 82%, #fff), var(--accent));
    box-shadow: inset 0 1px 0 var(--hairline);
    color: #fff;
    font-weight: 600;
    text-decoration: none;
  }
  .sso .lead {
    flex: none;
  }
  .sso .who {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-weight: 400;
  }
  .hint {
    margin: 0;
    text-align: center;
  }
  .rescue {
    border-top: 1px dashed var(--border);
    padding-top: var(--s2);
  }
  .rescue summary {
    cursor: pointer;
    color: var(--accent);
  }
  .rescue form {
    display: flex;
    flex-direction: column;
    gap: var(--s3);
    margin-top: var(--s3);
  }
</style>
