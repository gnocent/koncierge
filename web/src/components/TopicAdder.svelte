<script lang="ts">
  // « + add a topic » of a move of partitions: a dashed chip that opens a search over the
  // topics of the cluster, a handful at a time, those not yet in the move. A click on a
  // name hands it over; the move reads its partitions.
  import { onMount } from 'svelte';
  import { api } from '../lib/api';
  import { t, tn } from '../lib/i18n';

  let {
    cluster,
    taken,
    onadd,
    open = $bindable(false),
    q = $bindable(''),
  }: {
    cluster: string;
    /** The topics already in the move. */
    taken: string[];
    onadd: (name: string) => void;
    /** Whether the search is open, and what it holds: the owner keeps them, because it draws this adder at two places and the move from one topic to several goes from the one to the other. */
    open?: boolean;
    q?: string;
  } = $props();

  // The names shown: enough to choose among, the search narrows the rest.
  const SHOWN = 12;
  const WAIT = 200;

  let found = $state<{ names: string[]; total: number } | null>(null);
  let search = $state<HTMLInputElement>();

  // The owner moves this adder when the move goes from one topic to several, and the one drawn anew
  // finds the search already open: its field takes the focus, to go on adding.
  onMount(() => {
    if (open) search?.focus();
  });

  $effect(() => {
    if (!open) return;
    const ctrl = new AbortController();
    const query = q.trim();
    const timer = setTimeout(() => {
      // Those taken may fill the page: ask for as many more.
      api.topics(cluster, { q: query || undefined, nature: 'all', limit: SHOWN + taken.length, offset: 0 }, ctrl.signal).then(
        (page) => (found = { names: (page.items ?? []).map((x) => x.name), total: page.total }),
        () => {},
      );
    }, WAIT);
    return () => {
      clearTimeout(timer);
      ctrl.abort();
    };
  });

  const shown = $derived((found?.names ?? []).filter((n) => !taken.includes(n)).slice(0, SHOWN));
</script>

<div class="adder">
  <button type="button" class="chip add" aria-expanded={open} onclick={() => (open = !open)} data-testid="parts-add">{t('placement.parts.add')}</button>
  {#if open}
    <div class="panel-in" data-testid="parts-add-panel">
      <input type="search" bind:this={search} bind:value={q} placeholder={t('placement.parts.filter')} aria-label={t('placement.parts.filter')} autocomplete="off" data-testid="parts-add-search" />
      {#if found}
        <span class="q" data-testid="parts-add-count">{tn('placement.parts.matches', found.total)}</span>
        <div class="names" role="group" aria-label={t('placement.parts.add')}>
          {#each shown as name (name)}
            <button type="button" onclick={() => onadd(name)} data-testid={`parts-add-${name}`}>{name}</button>
          {:else}
            <span class="q">{t('placement.parts.noMatch')}</span>
          {/each}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .adder {
    display: contents;
  }
  .chip {
    display: inline-flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.03rem 0.55rem;
    border: 1px dashed var(--border-strong);
    border-radius: 999px;
    font-size: 0.82rem;
    background: var(--panel);
  }
  .panel-in {
    flex: 1 1 100%;
    max-width: 40rem;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.3rem 0.8rem;
    padding: 0.4rem 0.5rem;
    border: 1px dashed var(--border-strong);
    border-radius: var(--radius);
  }
  .panel-in input {
    width: 14rem;
  }
  .q {
    font-size: 0.76rem;
    color: var(--muted);
  }
  .names {
    flex: 1 1 100%;
    display: flex;
    flex-wrap: wrap;
    gap: 3px;
  }
  .names button {
    height: 1.9rem;
    padding: 0 0.6rem;
    border-radius: 5px;
    font-size: 0.86rem;
  }
</style>
