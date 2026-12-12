<script lang="ts">
  // Past eight clusters the full grid no longer means anything: the clusters to look at come first, one row each with the six sources
  // in columns, and the others fit in small cards of six squares, folded. A filter by name and three blocks (all, to look at, in time).
  import Blocks from './Blocks.svelte';
  import type { HealthCluster } from '../lib/api';
  import { cellBubble, cellClass, cellFigure, cellSub, needsLook, sourceName } from '../lib/healthText';
  import { SOURCES } from '../lib/healthSources';
  import { t } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import type { Pick } from './HealthGrid.svelte';

  let { clusters, picked = null, onpick }: { clusters: HealthCluster[]; picked?: Pick | null; onpick: (p: Pick) => void } = $props();

  let q = $state('');
  let view = $state<'all' | 'look' | 'ok'>('all');
  // The cards that were opened into a row.
  let opened = $state<Record<string, boolean>>({});

  const matches = (c: HealthCluster) => !q.trim() || `${c.name} ${c.id}`.toLowerCase().includes(q.trim().toLowerCase());
  const shown = $derived(clusters.filter((c) => matches(c) && (view === 'all' || (view === 'look') === needsLook(c))));
  const first = $derived(shown.filter((c) => needsLook(c) || opened[c.id]));
  const rest = $derived(shown.filter((c) => !needsLook(c) && !opened[c.id]));
  const choices = $derived([
    { value: 'all' as const, key: 'all', text: t('kh.wide.all') },
    { value: 'look' as const, key: 'look', text: t('kh.wide.look') },
    { value: 'ok' as const, key: 'ok', text: t('kh.wide.ok') },
  ]);
  const dot = (c: HealthCluster, s: (typeof SOURCES)[number]) => c.cells.find((x) => x.source === s);
</script>

<div class="wide" data-testid="health-wide">
  <div class="fl">
    <input type="search" bind:value={q} placeholder={t('kh.wide.filter')} aria-label={t('kh.wide.filter')} data-testid="health-filter" />
    <Blocks label={t('kh.wide.view')} {choices} value={view} onchange={(v) => (view = v)} name="health-view" />
    <span class="muted small">{t('kh.wide.count', { n: shown.length })}</span>
  </div>

  <h3>{t('kh.wide.watch')}</h3>
  {#if !first.length}
    <p class="muted small" data-testid="health-watch-none">{t('kh.wide.watch.none')}</p>
  {:else}
    <div class="lst" data-testid="health-watch">
      <div></div>
      {#each SOURCES as s (s)}<div class="hd">{sourceName(s)}</div>{/each}
      {#each first as cl (cl.id)}
        <div class="rh" data-testid={`health-row-${cl.id}`}>
          <b use:tip={cl.name}>{cl.name}</b>
          <span class="i" use:tip={cl.id}>{cl.id}{#if cl.lost} · {t('kh.cluster.lost')}{/if}</span>
        </div>
        {#each SOURCES as s (s)}
          {@const c = dot(cl, s)}
          {#if c}
            <button
              type="button"
              class="cell {cellClass(c)}"
              class:sel={picked?.cluster === cl.id && picked.source === s}
              data-testid={`health-cell-${cl.id}-${s}`}
              data-state={c.state}
              data-level={c.level}
              use:tip={cellBubble(cl, c)}
              onclick={() => onpick({ cluster: cl.id, source: s })}><b>{cellFigure(c)}</b>{#if cellSub(c)}<span class="cs">{cellSub(c)}</span>{/if}</button
            >
          {:else}<div></div>{/if}
        {/each}
      {/each}
    </div>
  {/if}

  <h3>{t('kh.wide.others')}</h3>
  {#if !rest.length}
    <p class="muted small">{t('kh.wide.none')}</p>
  {:else}
    <div class="wall" data-testid="health-wall">
      {#each rest as cl (cl.id)}
        <button type="button" class="wc" onclick={() => (opened[cl.id] = true)} use:tip={`${cl.name}\n${t('kh.wide.card.open')}`} data-testid={`health-card-${cl.id}`}>
          <span class="n">{cl.name}</span>
          <span class="sq6">
            {#each SOURCES as s (s)}
              {@const c = dot(cl, s)}
              <i class={c ? cellClass(c) : 'nc'}></i>
            {/each}
          </span>
        </button>
      {/each}
    </div>
  {/if}
</div>

<style>
  .fl {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
    margin: var(--s1) 0 var(--s2);
  }
  .fl input {
    width: 18rem;
    max-width: 100%;
  }
  h3 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .lst {
    display: grid;
    grid-template-columns: minmax(12rem, 17rem) repeat(6, minmax(0, 1fr));
    gap: var(--s1);
    align-items: stretch;
  }
  .hd {
    font-size: var(--t1);
    color: var(--muted);
    display: flex;
    align-items: end;
    justify-content: center;
    text-align: center;
  }
  .rh {
    display: grid;
    min-width: 0;
    align-content: center;
    padding: var(--s1) var(--s1);
  }
  .rh b,
  .rh .i {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .rh .i {
    font-family: var(--mono);
    font-size: var(--t1);
    color: var(--muted);
  }
  .cell {
    --c: var(--ok);
    border-radius: var(--r1);
    border: 1px solid color-mix(in srgb, var(--c) 42%, var(--border));
    background: color-mix(in srgb, var(--c) 9%, var(--surface));
    padding: var(--s1) var(--s2);
    text-align: left;
    color: var(--text);
    font-family: inherit;
    font-size: inherit;
    cursor: pointer;
    min-width: 0;
  }
  .cell b {
    font-size: var(--t2);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    overflow-wrap: anywhere;
  }
  .cell.warn,
  .cell.deny {
    --c: var(--warn);
  }
  .cell.bad,
  .cell.never {
    --c: var(--bad);
  }
  .cell.deny,
  .cell.nc {
    border-style: dashed;
  }
  .cell.nc {
    --c: var(--muted);
    background: transparent;
    color: var(--muted);
  }
  .cell.nc b {
    font-size: var(--t1);
    font-weight: 400;
  }
  .cell.never {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--bad) 13%, transparent) 0 6px, transparent 6px 12px);
  }
  .cs {
    display: block;
    overflow-wrap: anywhere;
    font-size: var(--t1);
    color: var(--muted);
    line-height: 1.25;
  }
  .cell.sel {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .wall {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .wc {
    display: grid;
    gap: var(--s1);
    padding: var(--s1) var(--s1) var(--s1);
    border: 1px solid color-mix(in srgb, var(--ok) 38%, var(--border));
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--ok) 7%, var(--surface));
    width: 9.2rem;
    text-align: left;
    cursor: pointer;
    color: var(--text);
  }
  .wc .n {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
  }
  .sq6 {
    display: flex;
    gap: var(--s1);
  }
  .sq6 i {
    flex: 1;
    height: 6px;
    border-radius: var(--r1);
    background: var(--ok);
    opacity: 0.75;
  }
  .sq6 i.nc {
    background: transparent;
    border: 1px dashed var(--muted);
    opacity: 0.7;
  }
</style>
