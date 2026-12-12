<script lang="ts">
  // One connector of the list as a tile: a single link to its page, the picture of its type, its name cut in the middle, the bar of its tasks by state and its state.
  import CurveIcon from '../CurveIcon.svelte';
  import { connectTile } from '../../lib/connectTiles';
  import { tone } from '../../lib/connect';
  import type { ConnectorItem } from '../../lib/api/ecosystem';
  import { num, timeOfDay } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';

  let { item, href, stateText, word, chosen = false }: { item: ConnectorItem; href: string; stateText: string; word: (state: string) => string; chosen?: boolean } = $props();

  const tile = $derived(connectTile(item));
  const total = $derived(tile.segments.reduce((s, x) => s + x.count, 0));
  // The count of each state of the tasks, in words: the bar never carries a state by its colour alone.
  const counts = $derived(tile.segments.map((x) => `${num(x.count)} ${word(x.state).toLowerCase()}`).join(' · '));
  // The rejects as the table shows them (ConnectorRejects), from the same data of the list; no link here, the tile is one.
  const dlq = $derived(item.dlq);
  const unread = $derived(!!dlq && (!dlq.read || dlq.stale));
  const last3 = $derived((dlq?.hourly ?? []).slice(-3).reduce((a, b) => a + b, 0));
</script>

<a class="tile" {href} data-testid="connector-tile" data-connector={item.name} data-connect={item.connect} data-niveau={tile.niveau} aria-current={chosen ? 'true' : undefined}>
  <span class="head">
    <CurveIcon name={tile.type === 'source' ? 'plug' : 'cylinder'} size={20} testid="connector-tile-type" />
    <span class="name mono" title={item.name} data-testid="connector-tile-name">{tile.name.text}</span>
  </span>
  <span class="bar" aria-hidden="true" data-testid="connector-tile-tasks" title={counts}>
    {#each tile.segments as seg (seg.state)}<i class="seg {tone(seg.state)}" style="width:{(100 * seg.count) / total}%"></i>{/each}
  </span>
  {#if counts}<span class="counts muted" data-testid="connector-tile-counts">{counts}</span>{/if}
  <span class="state {tone(item.state)}" data-testid="connector-tile-state" data-state={item.state}>{stateText}<span class="muted">{' · '}{t(`connect.type.${tile.type}` as Key)}</span></span>
  {#if dlq?.topic}
    {#if unread}
      <span class="rej muted" data-testid="connector-tile-rejects-unread">{dlq.exists === false ? t('connect.rej.noQueue') : dlq.last_point ? t('connect.rej.unreadSince', { at: timeOfDay(dlq.last_point) }) : t('connect.rej.unreadYet')}</span>
    {:else if dlq.in_24h > 0}
      <span class="rej" data-testid="connector-tile-rejects" data-in24h={dlq.in_24h} title={t(dlq.since ? 'connect.rej.titleSince' : 'connect.rej.title', { n: num(dlq.in_24h), h: num(last3) })}>
        {#if dlq.since}{t('connect.rej.since', { n: num(dlq.in_24h), at: timeOfDay(dlq.since) })}{:else}<b>{num(dlq.in_24h)}</b> {t('connect.rej.in24h')}{/if}
      </span>
    {/if}
  {/if}
</a>

<style>
  .tile {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    padding: var(--s3);
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--surface);
    color: var(--text);
    text-decoration: none;
    min-width: 0;
  }
  .tile:hover {
    border-color: var(--accent);
  }
  .tile[aria-current='true'] {
    border-color: var(--accent);
    box-shadow: 0 0 0 1px var(--accent);
  }
  .tile[data-niveau='bad'] {
    border-left: var(--s1) solid var(--bad);
  }
  .head {
    display: flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  .name {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: var(--t2);
  }
  .bar {
    display: flex;
    gap: 0;
    height: var(--s2);
  }
  .seg {
    display: block;
    min-width: var(--s1);
    border-radius: var(--r1);
    background: var(--border-strong);
  }
  .seg + .seg {
    border-left: 1px solid var(--surface);
  }
  .seg.ok {
    background: var(--ok);
  }
  .seg.bad {
    background: var(--bad);
  }
  .seg.warn {
    background: var(--warn);
  }
  .seg.idle {
    background: var(--series-4);
  }
  .state,
  .counts,
  .rej {
    font-size: var(--t1);
  }
  .rej {
    color: var(--bad-ink);
  }
  .rej.muted {
    color: var(--muted);
  }
  .state.ok {
    color: var(--ok-ink);
  }
  .state.bad {
    color: var(--bad-ink);
  }
  .state.warn {
    color: var(--warn-ink);
  }
  .muted {
    color: var(--muted);
  }
</style>
