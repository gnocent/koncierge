<script lang="ts">
  // The personal tokens of the account, which an outside assistant presents
  // to /mcp: created (shown once), listed, revoked.
  import { PANEL, onEscape } from '../lib/keys';
  import { onMount } from 'svelte';
  import { sessionApi, type ApiToken } from '../lib/api';
  import { copyText } from '../lib/clipboard';
  import { dateTime } from '../lib/format';
  import { t } from '../lib/i18n';

  let { onclose }: { onclose: () => void } = $props();

  let list = $state<ApiToken[]>([]);
  let name = $state('');
  let fresh = $state('');
  let copied = $state('');
  let busy = $state(false);
  let error = $state('');
  const address = `${location.origin}/mcp`;

  async function load() {
    try {
      list = await sessionApi.tokens();
    } catch (err) {
      error = (err as Error).message;
    }
  }
  onMount(load);

  async function create(e: Event) {
    e.preventDefault();
    busy = true;
    error = '';
    try {
      fresh = (await sessionApi.createToken(name.trim())).token;
      name = '';
      await load();
    } catch (err) {
      error = (err as Error).message;
    } finally {
      busy = false;
    }
  }

  async function revoke(id: number) {
    if (busy) return;
    busy = true;
    error = '';
    try {
      await sessionApi.revokeToken(id);
      await load();
    } catch (err) {
      error = (err as Error).message;
    } finally {
      busy = false;
    }
  }

  async function copy(what: string, text: string) {
    copied = (await copyText(text)) ? what : '';
  }
  $effect(() =>
    onEscape(PANEL, () => {
      onclose();
      return true;
    }),
  );

</script>

<div class="veil" role="presentation" onclick={(e) => e.target === e.currentTarget && onclose()}>
  <div class="card dialog" role="dialog" aria-label={t('user.tokens')} data-testid="tokens-dialog">
    <h2>{t('user.tokens')}</h2>
    <p class="muted">{t('tokens.help')}</p>
    <div class="field">
      <span class="muted">{t('tokens.address')}</span>
      <div class="row copy">
        <code data-testid="tokens-address">{address}</code>
        <button type="button" onclick={() => copy('address', address)}>{copied === 'address' ? t('tokens.copied') : t('tokens.copy')}</button>
      </div>
      <span class="muted">{t('tokens.header')}</span>
      <code>Authorization: Bearer kc_…</code>
    </div>
    {#if fresh}
      <div class="fresh" data-testid="tokens-fresh">
        <p>{t('tokens.created')}</p>
        <div class="row copy">
          <code>{fresh}</code>
          <button type="button" onclick={() => copy('fresh', fresh)}>{copied === 'fresh' ? t('tokens.copied') : t('tokens.copy')}</button>
        </div>
      </div>
    {/if}
    <form class="row" onsubmit={create}>
      <input aria-label={t('tokens.name')} placeholder={t('tokens.namePlaceholder')} maxlength="64" bind:value={name} data-testid="tokens-name" />
      <button type="submit" aria-pressed="true" disabled={busy || !name.trim()}>{t('tokens.create')}</button>
    </form>
    {#if error}<p class="bad">{error}</p>{/if}
    <ul data-testid="tokens-list">
      {#each list as tok (tok.id)}
        <li>
          <span class="name">{tok.name}</span>
          <span class="muted">
            {tok.last_used_ms ? t('tokens.used', { when: dateTime(tok.last_used_ms) }) : t('tokens.unused')} ·
            {t('tokens.expires', { when: dateTime(tok.expires_ms) })}
          </span>
          <button type="button" disabled={busy} onclick={() => revoke(tok.id)}>{t('tokens.revoke')}</button>
        </li>
      {:else}
        <li class="muted">{t('tokens.none')}</li>
      {/each}
    </ul>
    <div class="row actions"><button type="button" onclick={onclose}>{t('common.close')}</button></div>
  </div>
</div>

<style>
  .veil {
    position: fixed;
    inset: 0;
    z-index: 50;
    display: grid;
    place-items: center;
    background: rgb(0 0 0 / 45%);
  }
  .dialog {
    width: min(36rem, calc(100vw - 2rem));
    max-height: calc(100vh - 2rem);
    overflow: auto;
    background: var(--surface);
    box-shadow: var(--shadow-3);
    display: flex;
    flex-direction: column;
    gap: 0.7rem;
  }
  h2,
  p {
    margin: 0;
  }
  .field {
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
  }
  code {
    font-size: 0.85rem;
    overflow-wrap: anywhere;
  }
  .copy {
    align-items: center;
    gap: 0.5rem;
  }
  .copy code {
    flex: 1;
  }
  .fresh {
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
    padding: 0.5rem 0.6rem;
    border: 1px solid var(--accent);
    border-radius: var(--radius);
  }
  form input {
    flex: 1;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 0.35rem;
  }
  li {
    display: flex;
    align-items: center;
    gap: 0.6rem;
  }
  li .name {
    font-weight: 500;
  }
  li button {
    margin-left: auto;
  }
  .actions {
    justify-content: flex-end;
  }
  .bad {
    color: var(--bad-ink);
  }
</style>
