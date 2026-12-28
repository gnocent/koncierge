<script lang="ts">
  // A version that takes a guard away (a masking rule, an exemption added, a family of approval, the address a secret is sent to) is
  // valid, but is not written before it is confirmed: what weakens is listed, in a sentence for each kind, and the box has to be ticked.
  // When an entry can send a secret somewhere else (`needs_password`), the confirmation is not enough: the current password of whoever
  // saves is asked in the box too. It lives in this component and nowhere else, as long as the box is open: `take` hands it over once,
  // for one request, and empties the field in the same breath; closing the box drops it. Never in the address, the storage nor the console.
  import { t, tk } from '../lib/i18n';
  import Guard from '../pages/settings/Guard.svelte';
  import { passwordAsked, type Weakening } from '../lib/settings';

  let {
    weaker,
    confirmed = $bindable(false),
    password = true,
  }: {
    weaker: Weakening[];
    confirmed: boolean;
    /** False when the write carries the current password already (the proof of the directory): the box does not ask for it twice. */
    password?: boolean;
  } = $props();

  let current = $state('');
  const asks = $derived(password && passwordAsked(weaker));
  // The server found more than what was shown: the entries that the last request did not confirm are marked, and said.
  const more = $derived(weaker.some((w) => w.unconfirmed));

  /** Whether what the box has to ask is typed: the page enables Save on it. */
  export function ready() {
    return !asks || current !== '';
  }

  /** The password, once: it is taken out of the field, which is emptied. Undefined when none is asked. */
  export function take(): string | undefined {
    if (!asks || current === '') return undefined;
    const v = current;
    current = '';
    return v;
  }
</script>

<div class="warnbox" role="alert" data-testid="settings-weaker">
  <div class="body">
    <b>{t('settings.weaker.title')}</b>
    {#if more}<span class="more" data-testid="settings-weaker-more">{t('settings.weaker.more')}</span>{/if}
    <ul>
      {#each weaker as w (w.kind + w.section + w.detail)}
        <li data-weaker={w.kind} data-unconfirmed={w.unconfirmed ? 'true' : undefined} class:fresh={w.unconfirmed}>
          {#if w.unconfirmed}<span class="tag new">{t('settings.weaker.new')}</span>{/if}
          {tk(`settings.weaker.${w.kind}`, {}, w.kind)} <span class="mono">{w.detail}</span> <span class="muted">({tk(`settings.name.${w.section}`)})</span>
          {#if w.needs_password}<span class="tag">{t('settings.weaker.password')}</span>{/if}
        </li>
      {/each}
    </ul>
    <Guard {weaker} />
    {#if asks}
      <label class="pw">
        <span>{t('settings.weaker.passwordTitle')}</span>
        <input type="password" bind:value={current} autocomplete="current-password" aria-label={t('settings.weaker.passwordLabel')} data-testid="settings-weaker-password" />
        <span class="muted small">{t('settings.weaker.passwordNote')}</span>
      </label>
    {/if}
    <label class="confirm">
      <input type="checkbox" bind:checked={confirmed} data-testid="settings-weaker-confirm" />
      <span>{t('settings.weaker.confirm')}</span>
    </label>
    <span class="muted small">{t('settings.weaker.without')}</span>
  </div>
</div>

<style>
  .warnbox {
    padding: var(--s3);
    background: var(--surface);
    border: 2px solid var(--bad);
    border-radius: var(--r1);
    font-size: var(--t2);
    min-width: 0;
  }
  .body {
    display: grid;
    gap: var(--s1);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  ul {
    margin: 0;
    padding-left: var(--s4);
    display: grid;
    gap: var(--s1);
  }
  .confirm {
    display: flex;
    gap: var(--s2);
    align-items: center;
    font-weight: 600;
    font-size: var(--t3);
  }
  .confirm input {
    flex: none;
    width: 1.15rem;
    height: 1.15rem;
  }
  .small {
    font-size: var(--t1);
  }
  .tag {
    display: inline-block;
    font-size: var(--t1);
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--note-border);
    background: var(--note);
    color: var(--warn-ink);
    font-weight: 600;
    white-space: nowrap;
  }
  .more {
    font-weight: 600;
    color: var(--warn-ink);
  }
  li.fresh {
    font-weight: 600;
    background: var(--note);
    border-radius: var(--r1);
    padding: var(--s1) var(--s1);
    margin-left: calc(-1 * var(--s1));
    list-style-position: inside;
  }
  .pw {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
  }
  .pw input {
    width: 100%;
    max-width: 22rem;
    min-width: 0;
  }
  .muted {
    color: inherit;
    opacity: 0.8;
  }
</style>
