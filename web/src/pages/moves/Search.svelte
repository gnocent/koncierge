<script lang="ts">
  // « Broker, machine, topic… » at the head of the drawing of a crowd; once a broker is opened, its chip, which closes it.
  import { t } from '../../lib/i18n';
  import type { Lu } from './address';
  import { SQUARE_STATES, type Model } from './model';
  import { find } from './zoomModel';

  let { model, opened, onfind, onclose }: { model: Model; opened?: number; onfind: (lu: Lu) => void; onclose?: () => void } = $props();

  let typed = $state('');
  let missed = $state(false);
  const names = $derived([
    ...model.receivers.map((r) => t('movesp.draw.broker', { id: r.broker })),
    ...new Set([...model.receivers, ...model.givers].map((b) => b.host)),
    ...new Set(model.receivers.flatMap((r) => SQUARE_STATES.flatMap((s) => r.queue[s].map((p) => p.topic)))),
  ]);
  function go() {
    const lu = typed.trim() ? find(model, typed) : null;
    missed = !!typed.trim() && !lu;
    if (!lu) return;
    typed = '';
    onfind(lu);
  }
</script>

<div class="search">
  {#if opened !== undefined}
    <button type="button" class="chip" data-testid="move-zoom-close" onclick={onclose}>{t('movesp.draw.broker', { id: opened })} ✕</button>
  {/if}
  <input type="search" list="moves-search-names" bind:value={typed} onchange={go} oninput={() => (missed = false)} class:missed placeholder={opened === undefined ? t('movesp.search') : ''} aria-label={t('movesp.search')} aria-invalid={missed} data-testid="move-search" />
  <datalist id="moves-search-names">
    {#each names.slice(0, 2000) as n (n)}<option value={n}></option>{/each}
  </datalist>
</div>

<style>
  .search {
    display: flex;
    gap: var(--s1);
    height: 100%;
  }
  input {
    flex: 1;
    width: 0;
    min-width: 0;
    font-size: var(--t2);
  }
  input.missed {
    border-color: var(--warn);
  }
  .chip {
    border: 1px solid var(--accent);
    border-radius: var(--r1);
    background: var(--surface);
    color: var(--accent);
    font-family: inherit;
    font-size: var(--t2);
    white-space: nowrap;
    cursor: pointer;
  }
</style>
