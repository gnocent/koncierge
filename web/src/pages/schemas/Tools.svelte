<script lang="ts">
  // The row of tools over the subjects: the text filter, a chip a level with its count, the other filters, the axis of the drawing and
  // the table; under it, the page of the table and what is not read yet. Everything goes to the address: the screen holds it.
  import { innerWidth } from 'svelte/reactivity/window';
  import Blocks from '../../components/Blocks.svelte';
  import FilterLine from '../../components/frame/FilterLine.svelte';
  import type { SchemaPage } from '../../lib/api/ecosystem';
  import { num, timeOfDay } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import type { Axis } from './board';

  let { page, readAt, q, onsearch, levels, onlevel, groups, actives, onfilter, testids, axis, onaxis, asTable, ontable, offset, limit, onoffset }: {
    page: SchemaPage;
    /** When the page was received, for a reading without its own date, ms. */
    readAt: number;
    q: string;
    onsearch: (value: string) => void;
    /** The levels asked for. */
    levels: string[];
    onlevel: (level: string) => void;
    groups: { id: string; titre: string; options: { id: string; titre: string }[] }[];
    actives: string[];
    onfilter: (next: string[]) => void;
    testids: Record<string, string>;
    axis: Axis;
    onaxis: (axis: Axis) => void;
    asTable: boolean;
    ontable: (on: boolean) => void;
    offset: number;
    limit: number;
    onoffset: (offset: number) => void;
  } = $props();

  const LEVELS = ['BACKWARD', 'FORWARD', 'FULL', 'NONE'];
  const chips = $derived(LEVELS.map((l) => ({ level: l, n: page.levels?.[l] ?? 0 })).filter((c) => c.n || levels.includes(c.level)));
  const narrow = $derived((innerWidth.current ?? 1440) <= 1280);
  const axes = $derived((['changed', 'name', 'versions'] as const).map((v) => ({ value: v, text: v === 'changed' && narrow ? t('sch.tools.date') : t(`sujets.sort.${v}`), testid: `schemas-sort-${v}` })));
  const total = $derived(page.total);
  const partial = $derived(!page.reading && (page.detail_known ?? 0) < (page.listed ?? 0));
</script>

<div class="head">
  <div class="row">
    <div class="find"><FilterLine compact libre={{ titre: t('sch.tools.filter'), valeur: q, onchange: onsearch, testid: 'schemas-filter' }} groupes={groups} actifs={actives} onchange={onfilter} {testids} /></div>
    {#each chips as c (c.level)}
      <button type="button" class="chip" aria-pressed={levels.includes(c.level)} onclick={() => onlevel(c.level)} data-testid={`schemas-level-${c.level}`}>{c.level} <b>{num(c.n)}</b></button>
    {/each}
    <span class="spacer"></span>
    <Blocks label={t('sujets.sort.label')} choices={axes} value={axis} onchange={onaxis} name="schemas-sort" bare />
    <button type="button" class="chip" aria-pressed={asTable} onclick={() => ontable(!asTable)} data-testid={asTable ? 'schemas-as-blocks' : 'schemas-as-table'}>{t('sujets.view.table')}</button>
  </div>
  {#if asTable}
    <div class="row">
      <span class="muted range" data-testid="schemas-range">{total ? t('org.range', { from: num(offset + 1), to: num(Math.min(offset + limit, total)), total: num(total) }) : t('org.none')}</span>
      <span class="spacer"></span>
      <button type="button" disabled={offset === 0} onclick={() => onoffset(Math.max(0, offset - limit))} aria-label={t('org.prev')} data-testid="schemas-prev">‹</button>
      <button type="button" disabled={offset + limit >= total} onclick={() => onoffset(offset + limit)} aria-label={t('org.next')} data-testid="schemas-next">›</button>
    </div>
  {/if}
  {#if partial}
    <p class="muted progress" data-testid="schemas-progress">
      {t('sreg.progress', { at: timeOfDay(page.read_at ?? readAt), known: num(page.detail_known ?? 0), listed: num(page.listed ?? 0) })}
    </p>
    <div class="bar" aria-hidden="true"><i style:width={`${Math.round(((page.detail_known ?? 0) / Math.max(1, page.listed ?? 1)) * 100)}%`}></i></div>
  {/if}
</div>

<style>
  .head {
    flex: 1;
    min-width: 0;
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    padding-bottom: var(--s1);
  }
  .chip {
    white-space: nowrap;
  }
  .chip[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
  }
  .find {
    flex: 0 1 15rem;
    min-width: 10rem;
  }
  .spacer {
    flex: 1;
  }
  .progress {
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .bar {
    height: 5px;
    margin-bottom: var(--s1);
    border-radius: 999px;
    background: var(--layer);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--series-1);
  }
</style>
