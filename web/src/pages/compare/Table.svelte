<script lang="ts">
  // Before and after, as a table: every changed partition, its replicas and ISR at both dates, its leader.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import type { DiffList, DiffPartition } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { tableRows, type TableSort } from './model';

  let { partitions, href }: { partitions: DiffList<DiffPartition>; href: (p: DiffPartition) => string } = $props();

  let sort = $state<TableSort>('leader');
  let down = $state(true);
  const rows = $derived(tableRows(partitions.items ?? [], sort, down));
  const cle = (p: DiffPartition) => `${p.topic}/${p.partition}`;
  const columns = $derived<Column<DiffPartition>[]>([
    { id: 'partition', label: t('chrono.partition'), sort: 'partition', text: cle },
    { id: 'was', label: t('comparep.table.was'), text: (p) => ids(p.replicas_from), cell: was },
    { id: 'is', label: t('comparep.table.is'), text: (p) => ids(p.replicas_to), cell: is },
    { id: 'leader', label: t('chrono.leader'), sort: 'leader', text: (p) => p.leader_to, cell: leader },
    { id: 'isr', label: t('chrono.isr'), text: (p) => `${ids(p.isr_from)} → ${ids(p.isr_to)}` },
  ]);
  const ids = (v: number[] | null) => v?.join(', ') || '—';
</script>

<!-- A broker that is on one side only is written in bold. -->
{#snippet list(v: number[] | null, other: number[] | null)}
  {#each v ?? [] as id, i (i)}{i ? ', ' : ''}{#if other?.includes(id)}{id}{:else}<b>{id}</b>{/if}{:else}—{/each}
{/snippet}
{#snippet was(p: DiffPartition)}<span class="before">{@render list(p.replicas_from, p.replicas_to)}</span>{/snippet}
{#snippet is(p: DiffPartition)}{@render list(p.replicas_to, p.replicas_from)}{/snippet}
{#snippet leader(p: DiffPartition)}
  {#if p.leader_from === p.leader_to}<span class="before">{t('comparep.draw.broker', { id: p.leader_to })}</span>{:else}{t('comparep.draw.broker', { id: p.leader_from })} → <b>{t('comparep.draw.broker', { id: p.leader_to })}</b>{/if}
{/snippet}
{#snippet name(p: DiffPartition)}
  <a class="part" href={href(p)}><DrawPicto name="messages" x={0} y={0} /><b><Broken text={p.topic} /></b> p{p.partition}</a>
{/snippet}

{#if partitions.total}
  <div class="table">
    <DataTable {columns} {rows} {cle} {name} {sort} {down} onsort={(s, d) => ([sort, down] = [s as TableSort, d])} testid="compare-partitions" />
  </div>
  {#if partitions.total > rows.length}<p class="more" data-testid="compare-partitions-more">{t('comparep.table.cut', { n: num(rows.length), total: num(partitions.total) })}</p>{/if}
{:else}
  <p class="more" data-testid="compare-partitions-none">{t('compare.noPartitions')}</p>
{/if}

<style>
  .table {
    display: flex;
    flex-direction: column;
    max-height: max(20rem, 60vh);
    min-height: 0;
  }
  .part {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    white-space: nowrap;
  }
  .before {
    color: var(--muted);
  }
  .more {
    margin: var(--s2) 0 0;
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
