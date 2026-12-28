<script lang="ts">
  // The table of the axis Bout en bout: the chain of the drawing, one line a topic and consumer group. The lines and their order are those
  // of `pathTable.ts`; a click chooses (the second one, in the page, keeps only that), as in the table of the other axes.
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import type { Flow } from '../../lib/api/flow';
  import { fitMiddle } from '../../lib/fitText';
  import { count, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { weighed } from '../../lib/volume';
  import type { Weight } from '../../lib/weight';
  import type { Lu } from './address';
  import { floorRate } from './issues';
  import { chosenPathRow, litPathRows, chainRows, NARROW_COLUMNS, PATH_COLUMNS, PATH_SORTED, sortPathRows, type PathCol, type PathRow } from './pathTable';

  let { flow, lu, mute, onpick }: { flow: Flow; lu: Lu | null; mute: boolean; onpick: (lu: Lu) => void } = $props();

  let sorted = $state<{ col: PathCol; down: boolean }>();
  const sort = $derived(sorted ?? { col: PATH_SORTED, down: true });
  const rows = $derived(sortPathRows(chainRows(flow), sort.col, sort.down));
  const fit = (s: string, wide: number, bold = false) => fitMiddle(s, wide, `${bold ? '600 ' : ''}14px sans-serif`);

  const LABEL: Record<PathCol, Parameters<typeof t>[0]> = {
    producers: 'flowp.col.producers',
    topic: 'flowp.col.topic',
    written: 'flowp.col.written',
    brokers: 'flowp.col.brokers',
    consumers: 'flowp.col.consumers',
    group: 'flowp.col.group',
    read: 'flowp.col.readSec',
    lag: 'flowp.col.lag',
  };
  const NUMERIC: PathCol[] = ['written', 'brokers', 'consumers', 'read', 'lag'];
  const rate = (v: number | null | undefined, partial = false, approx = false) => (v === null || v === undefined || mute ? '—' : `${approx ? '≈ ' : ''}${floorRate(v, partial && !approx, per) ?? '—'} msg/s`);
  const figure = (v: number | null | undefined) => (v === null || v === undefined ? '—' : count(v));
  function producers(r: PathRow): string {
    if (r.writers.length) return r.writers.length > 1 ? `${r.writers[0]} ${t('flowp.path.writers', { n: r.writers.length - 1 })}` : r.writers[0];
    return r.producers === null ? t('flowp.path.uncounted') : r.producers === 0 ? t('flowp.path.noProducer') : figure(r.producers);
  }
  const topicName = (r: PathRow) => (r.topicRest ? tn('flowp.line.restTopics', r.topicCount, { n: count(r.topicCount) }) : r.topic);
  const groupName = (r: PathRow) => (r.groupRest ? tn('flowp.line.restGroups', r.groupCount ?? 1, { n: count(r.groupCount ?? 1) }) : (r.group ?? ''));
  const nobody = (r: PathRow) => (r.nobody === 'all' ? t('flowp.path.nobodyReads') : r.nobody === 'part' ? tn('flowp.line.noReaderTopics', r.nobodyCount ?? 0, { n: count(r.nobodyCount ?? 0) }) : '—');
  function lag(r: PathRow): string {
    if (r.group === undefined) return '';
    if (mute) return '—';
    if (r.stopped) return t('flowp.line.stopped');
    if (r.state === 'ok') return t('flowp.line.upToDate');
    if (!r.state) return t('flowp.line.unmeasured');
    return r.late === null || r.late === undefined ? t('flowp.line.unmeasured') : span(r.late);
  }
  function text(id: PathCol, r: PathRow): string {
    switch (id) {
      case 'producers':
        return producers(r);
      case 'topic':
        return topicName(r);
      case 'written':
        return rate(r.written, r.partial);
      case 'brokers':
        return figure(r.brokers);
      case 'consumers':
        return r.group === undefined ? '—' : figure(r.consumers);
      case 'group':
        return r.group === undefined ? nobody(r) : groupName(r);
      case 'read':
        return r.group === undefined ? '' : rate(r.read, r.readPartial, r.approx);
      default:
        return lag(r);
    }
  }
  // On a phone the first column, the one that never leaves, is the topic: what reads it and its lag stay beside it.
  let width = $state(0);
  const narrow = $derived(width > 0 && width < 640);
  const FOLDS: Partial<Record<PathCol, Column<PathRow>['fold']>> = { producers: 'wide', brokers: 'wide', consumers: 'wide', written: 'panel', read: 'panel' };
  const columns = $derived(
    (narrow ? NARROW_COLUMNS : PATH_COLUMNS).map(
      (id): Column<PathRow> => ({
        id,
        label: t(LABEL[id]),
        sort: id,
        num: NUMERIC.includes(id),
        fold: FOLDS[id],
        text: (r) => text(id, r),
        cell: id === 'topic' ? topicCell : id === 'group' ? groupCell : id === 'lag' ? lagCell : id === 'written' ? writtenCell : id === 'read' ? readCell : undefined,
      }),
    ),
  );

  const choisi = $derived(chosenPathRow(rows, lu));
  const lit = $derived(new Set(litPathRows(rows, lu)));
  function choose(key: string) {
    const r = rows.find((x) => x.key === key);
    const l = r?.groupLu ?? r?.topicLu;
    if (l) onpick(l);
  }
</script>

{#snippet name(r: PathRow)}<span use:tip={r.writers.length ? r.writers.join('\n') : undefined}>{producers(r)}</span>{/snippet}

{#snippet topicCell(r: PathRow)}
  <span class="who">
    <svg width="8" height="14" aria-hidden="true"><rect width="5" height="14" rx="2" fill="var({r.color})" /></svg>
    {#if r.topicLu}<button type="button" class="link" onclick={() => onpick(r.topicLu!)} use:tip={r.topic} data-testid="flow-path-topic">{fit(r.topic, narrow ? 120 : 260)}</button>{:else}<span>{topicName(r)}</span>{/if}
  </span>
{/snippet}

{#snippet groupCell(r: PathRow)}
  {#if r.group === undefined}
    <span class="muted">{nobody(r)}</span>
  {:else if r.groupLu}
    <button type="button" class="link" onclick={() => onpick(r.groupLu!)} use:tip={r.group} data-testid="flow-path-group">{fit(r.group, narrow ? 110 : 240)}</button>
  {:else}
    <span>{groupName(r)}</span>
  {/if}
{/snippet}

<!-- A rate says its bytes in its bubble, where they are known. -->
{#snippet rated(said: string, w: Weight | undefined, floor: boolean | undefined)}<span use:tip={!mute && w?.sum ? weighed(said, w, floor) : undefined}>{said}</span>{/snippet}
{#snippet writtenCell(r: PathRow)}{@render rated(text('written', r), r.weight, r.partial)}{/snippet}
{#snippet readCell(r: PathRow)}{@render rated(text('read', r), r.read === undefined ? undefined : r.readWeight, r.readPartial && !r.approx)}{/snippet}

{#snippet lagCell(r: PathRow)}
  {#if r.group !== undefined}<b class={mute || (!r.stopped && !r.state) ? 'muted' : r.stopped || r.state === 'bad' ? 'bad' : r.state === 'warn' ? 'warn' : 'ok'}>{lag(r)}</b>{/if}
{/snippet}

<div class="flow-table" data-testid="flow-path-table" bind:clientWidth={width}>
  {#if rows.length}
    <DataTable {columns} {rows} cle={(r) => r.key} name={narrow ? topicCell : name} sort={sort.col} down={sort.down} onsort={(k, d) => (sorted = { col: k as PathCol, down: d })} testid="flow-table" {choisi} onchoisi={choose} rowClass={(r) => (lit.has(r.key) && r.key !== choisi ? 'also-chosen' : undefined)} />
  {:else}
    <p class="muted none">{t('flowp.table.empty')}</p>
  {/if}
</div>

<style>
  .flow-table {
    height: 100%;
    min-height: 0;
    font-size: var(--t2);
  }
  .flow-table :global(tr.also-chosen) {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .none {
    padding: var(--s3);
  }
  .flow-table :global(table.data.dense th),
  .flow-table :global(table.data.dense td) {
    padding: var(--s1) var(--s2);
    white-space: nowrap;
  }
  .flow-table :global(table.data.dense td) {
    font-size: var(--t2);
    height: 2rem;
    vertical-align: middle;
  }
  .flow-table :global(table.data.dense td:first-child) {
    width: auto;
    min-width: 0;
    word-break: normal;
    white-space: nowrap;
  }
  .flow-table :global(tr.chosen) {
    outline: none;
  }
  .flow-table :global(tr.chosen td) {
    background: linear-gradient(color-mix(in srgb, var(--accent) 11%, var(--surface)), color-mix(in srgb, var(--accent) 17%, var(--surface)));
  }
  .flow-table :global(tr:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .who {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
  }
  svg {
    display: block;
    flex: none;
  }
  .link {
    all: unset;
    cursor: pointer;
  }
  .link:hover,
  .link:focus-visible {
    text-decoration: underline;
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .ok {
    color: var(--ok-ink);
  }
</style>
