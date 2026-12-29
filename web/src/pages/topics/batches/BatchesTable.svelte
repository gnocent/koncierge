<script lang="ts">
  // Topics, axis Lots, as a table: every topic measured, those with nothing to gain too. The rows are all there: they are sorted here.
  import Broken from '../../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { BatchTopic } from '../../../lib/api/writes';
  import { bytes, written } from '../../../lib/format';
  import { count, DASH } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { aimed, attente, gainOf, gainRounded, noGain, sortRows, type SortKey, waitKeys } from './batches';

  let { rows, chosen, stale, onpick }: { rows: BatchTopic[]; chosen: string | undefined; stale: string | undefined; onpick: (topic: string) => void } = $props();

  let sort = $state<SortKey>('gain');
  let down = $state(true);
  const sorted = $derived(sortRows(rows, sort, down));
  const dec = (v: number) => written(v, v % 1 ? 1 : 0);
  const columns: Column<BatchTopic>[] = $derived([
    { id: 'topic', label: t('tboard.lots.col.topic'), sort: 'topic', text: (r) => r.topic },
    { id: 'lot', label: t('tboard.lots.col.lot'), sort: 'lot', num: true, text: (r) => (r.messages_per_lot === undefined ? DASH : t('tboard.lots.lotCell', { m: dec(r.messages_per_lot), b: r.bytes_per_lot === undefined ? DASH : bytes(r.bytes_per_lot) })) },
    { id: 'lots', label: t('tboard.lots.col.rate'), sort: 'lots', num: true, text: (r) => t('tboard.lots.perSecond', { v: written(r.lots, r.lots < 10 ? 1 : 0) }) },
    { id: 'target', label: t('tboard.lots.col.target'), sort: 'target', num: true, text: (r) => { const a = aimed(r); return a ? t('tboard.lots.targetCell', { b: bytes(a.bytes), m: count(a.messages) }) : DASH; } },
    { id: 'gain', label: t('tboard.lots.col.full'), sort: 'gain', num: true, text: (r) => { const g = gainOf(r); return g === undefined ? DASH : noGain(r) ? t('tboard.lots.gainNone') : t('tboard.lots.gainCell', { v: written(r.target_lots!, r.target_lots! < 10 ? 1 : 0), x: written(gainRounded(g), g < 3 ? 1 : 0) }); } },
    { id: 'wait', label: t('tboard.lots.col.wait'), sort: 'wait', num: true, text: (r) => (r.wait_ms === undefined || noGain(r) ? DASH : t(waitKeys(r).cell, { s: written(attente(r.wait_ms), r.wait_ms < 1000 ? 2 : 1) })) },
  ]);
</script>

{#snippet name(r: BatchTopic)}
  <span class="name"><svg width="16" height="16" aria-hidden="true"><DrawPicto name="messages" size={16} x={0} y={0} /></svg><b><Broken text={r.topic} /></b></span>
{/snippet}

<div class="lots">
  <p class="m">{tn('tboard.lots.tableTitle', rows.length, { n: count(rows.length) })} {#if stale}· <span class="warn" data-testid="batches-stale">{stale}</span>{/if}</p>
  <DataTable testid="topics-batches" {columns} rows={sorted} cle={(r) => r.topic} {name} {sort} {down} onsort={(k, d) => ((sort = k as SortKey), (down = d))} choisi={rows.find((r) => r.topic === chosen)?.topic} onchoisi={onpick} />
</div>

<style>
  .lots {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    height: 100%;
    min-height: 0;
  }
  p {
    margin: 0;
    padding: var(--s2) var(--s3) 0;
  }
  .m {
    color: var(--muted);
  }
  .warn {
    color: var(--warn-ink);
    font-weight: 600;
  }
  .name {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    white-space: nowrap;
  }
</style>
