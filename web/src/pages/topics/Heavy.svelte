<script lang="ts">
  import type { Next } from '../../lib/again.svelte';
  // The table of the partitioning: the heaviest partitions of the cluster, with their leader. The rows are all there: they are sorted here.
  import Broken from '../../components/frame/Broken.svelte';
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { bytes } from '../../lib/format';
  import { count, DASH, per } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { HeavyRow } from './split';

  let { rows, chosen, onpick, next }: { rows: HeavyRow[]; chosen: string | undefined; onpick: (topic: string) => void; /** What a second click on the chosen topic does: the magnifying glass. */ next?: Next } = $props();

  type Figure = 'size' | 'produced' | 'read';
  let sort = $state<string>('size');
  let down = $state(true);
  const sorted = $derived([...rows].sort((a, b) => ((a[sort as Figure] ?? -1) - (b[sort as Figure] ?? -1)) * (down ? -1 : 1)));
  const top = $derived(Object.fromEntries((['size', 'produced', 'read'] as const).map((k) => [k, Math.max(1e-9, ...rows.map((r) => r[k] ?? 0))])) as Record<Figure, number>);
  const said = (k: Figure, v: number | undefined) => (v === undefined ? DASH : k === 'size' ? bytes(v) : per(v));
  const columns: Column<HeavyRow>[] = $derived([
    { id: 'partition', label: t('tboard.heavy.partition'), text: (r) => `${r.topic} p${r.partition}` },
    { id: 'leader', label: t('tboard.heavy.leader'), text: (r) => t('tboard.heavy.broker', { n: r.leader }) },
    { id: 'size', label: t('tboard.heavy.size'), sort: 'size', num: false, text: (r) => said('size', r.size), cell: sizeCell },
    { id: 'produced', label: t('tboard.heavy.produced'), sort: 'produced', text: (r) => said('produced', r.produced), cell: producedCell },
    { id: 'read', label: t('tboard.heavy.read'), sort: 'read', text: (r) => said('read', r.read), cell: readCell },
  ]);
</script>

{#snippet bar(k: Figure, r: HeavyRow)}
  {#if r[k] === undefined}
    <span class="m">{DASH}</span>
  {:else}
    <span class="mini"><span class="track {k}"><span style:width="{(r[k]! / top[k]) * 100}%"></span></span>{said(k, r[k])}</span>
  {/if}
{/snippet}
{#snippet sizeCell(r: HeavyRow)}{@render bar('size', r)}{/snippet}
{#snippet producedCell(r: HeavyRow)}{@render bar('produced', r)}{/snippet}
{#snippet readCell(r: HeavyRow)}{@render bar('read', r)}{/snippet}
{#snippet name(r: HeavyRow)}
  <span class="name"><svg width="16" height="16" aria-hidden="true"><DrawPicto name="messages" size={16} x={0} y={0} /></svg><b><Broken text={r.topic} /></b> p{r.partition}</span>
{/snippet}

<div class="heavy">
  <p class="m">{tn('tboard.heavy.title', rows.length, { n: count(rows.length) })}</p>
  <DataTable testid="topics-heavy" {columns} rows={sorted} cle={(r) => r.key} {name} {sort} {down} onsort={(k, d) => ((sort = k), (down = d))} choisi={rows.find((r) => r.topic === chosen)?.key} zoom={next && rows.find((r) => r.topic === chosen) ? { key: rows.find((r) => r.topic === chosen)!.key, ...next } : undefined} onchoisi={(k) => onpick(k.slice(0, k.lastIndexOf('|')))} />
</div>

<style>
  .heavy {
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
  .name,
  .mini {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    white-space: nowrap;
  }
  .track {
    display: inline-block;
    width: clamp(60px, 9vw, 130px);
    height: 10px;
    background: color-mix(in srgb, var(--muted) 14%, transparent);
    overflow: hidden;
  }
  .track span {
    display: block;
    height: 100%;
  }
  .size span {
    background: linear-gradient(color-mix(in srgb, var(--kept) 25%, transparent), color-mix(in srgb, var(--kept) 60%, transparent));
  }
  .produced span {
    background: linear-gradient(color-mix(in srgb, var(--series-1) 30%, transparent), color-mix(in srgb, var(--series-1) 70%, transparent));
  }
  .read span {
    background: linear-gradient(color-mix(in srgb, var(--series-2) 25%, transparent), color-mix(in srgb, var(--series-2) 60%, transparent));
  }
</style>
