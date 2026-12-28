<script lang="ts">
  // The journal of the History tab: what disturbed the consumer group, the latest first. A line chooses what it tells; nothing opens in it,
  // but the line that holds the other rebalances.
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import type { GroupDetail } from '../../../lib/api/groups';
  import type { GroupModel } from '../../../lib/groupModel';
  import { t, tn } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import type { HistoryFacts } from './facts';
  import type { Shown } from './frame';
  import { samePick, type HistoryPick, type Told } from './pick';
  import { journal, type Line } from './table';

  let {
    model,
    facts,
    moves,
    group,
    choice,
    shown,
    narrow,
    onpick,
  }: {
    model: GroupModel;
    facts: HistoryFacts;
    moves: Told[];
    group: GroupDetail;
    /** What the right column shows: its line is lit. */
    choice: HistoryPick | null;
    shown?: Shown;
    narrow: boolean;
    onpick: (p: HistoryPick) => void;
  } = $props();

  const told = $derived(journal({ model, facts, moves, group, shown, narrow, words: { t, tn } }));

  const isLit = (l: Line) => (choice?.kind === 'moment' ? l.moment !== null && l.moment === least : samePick(l.pick, choice));
  const least = $derived(Math.min(...told.lines.flatMap((l) => (l.moment === null ? [] : [l.moment]))));
  // The line of the other rebalances opens by itself when the chosen one is in it.
  let asked = $state<boolean | null>(null);
  const open = $derived(asked ?? told.lines.some((l) => l.folded.some(isLit)));
  const lines = $derived(told.lines.flatMap((l) => (l.genre === 'others' && open ? [l, ...l.folded] : [l])));
  const lit = $derived(lines.find(isLit)?.key);

  function choose(key: string) {
    if (key === 'others') asked = !open;
    else {
      const pick = lines.find((l) => l.key === key)?.pick;
      if (pick) onpick(pick);
    }
  }

  const isMove = (l: Line) => l.pick?.kind === 'move';
  const rowAttrs = (l: Line): Record<string, string> => ({
    ...(isMove(l) && l.pick?.kind === 'move' ? { 'data-testid': 'group-rebalance', 'data-id': l.pick.id, 'data-type': l.type } : { 'data-testid': 'group-change', 'data-type': l.type }),
    ...(l.genre === 'others' ? { 'aria-expanded': String(open) } : {}),
  });
  const rowClass = (l: Line) => (l.genre === 'calm' || l.genre === 'uncollected' ? 'quiet' : undefined);

  // ── sizes: on a wider screen than that of reference the bar takes a little of what is left, each column of numbers a fifth
  let width = $state(1131);
  const wider = $derived(Math.max(0, width - 1131));
  const bar = $derived(Math.round((narrow ? 40 : 64) + wider * 0.15));
  const num = (w: number) => Math.round(w + wider / 5);

  const columns = $derived.by(() => {
    const col = (id: string, label: string, cell?: Column<Line>['cell'], more: Partial<Column<Line>> = {}): Column<Line> => ({ id, label, text: () => '', cell, ...more });
    return [
      col('hour', `${t('ghistoryTab.table.col.hour')} ↓`),
      col('what', t('ghistoryTab.table.col.what'), whatCell),
      col('story', t('ghistoryTab.table.col.story'), storyCell, { hint: (l) => `${l.long ? `${l.long}. ` : ''}${l.lead}${l.rest}` }),
      col('took', t('ghistoryTab.table.col.took'), tookCell),
      ...(told.dated
        ? [col('members', t('ghistoryTab.table.col.members'), membersCell, { num: true }), col('stable', t('ghistoryTab.table.col.stable'), stableCell, { num: true }), col('generation', t('ghistoryTab.table.col.generation'), generationCell, { num: true })]
        : []),
    ];
  });
  // Under the table, live only: the events of this moment are not all there.
  const live = $derived(!router.query.get('at'));
</script>

{#snippet name(l: Line)}
  <span class:muted={l.genre === 'calm' || l.genre === 'uncollected'}>{l.when}</span>
{/snippet}

{#snippet whatCell(l: Line)}
  <span class="what" class:muted={l.genre === 'calm' || l.genre === 'uncollected'}>
    {#if l.chip}<svg class="chip" width="16" height="14" aria-hidden="true"><rect x="4" width="8" height="14" rx="1.5" fill="url(#gh-{l.chip})" /></svg>
    {:else if l.pic}<CurveIcon name={l.pic} size={16} testid="group-fact-icon" />{/if}
    {l.what}{l.genre === 'others' ? (open ? ' ▴' : ' ▾') : ''}
  </span>
{/snippet}

{#snippet storyCell(l: Line)}
  <span class:muted={l.genre === 'calm' || l.genre === 'uncollected'}>{#if l.lead}<b class:bad={l.bad}>{l.lead}</b>{/if}{l.rest}</span>
{/snippet}

{#snippet tookCell(l: Line)}
  {#if l.tookText}
    <span class="took">
      {#if l.bar && l.took !== null && told.most}
        <svg width={bar} height="10" aria-hidden="true">
          <rect class="track" width={bar} height="10" rx="3" />
          <rect width={Math.max(l.took > 0 ? 2 : 0, bar * Math.min(1, l.took / told.most))} height="10" rx="3" fill="url(#gh-took)" />
        </svg>
      {/if}
      <span data-testid={isMove(l) ? 'group-rebalance-took' : undefined} class:muted={l.took === null}>{l.tookText}{#if l.ongoing}<span class="muted">, {t('ghistoryTab.table.ongoing')}</span>{/if}</span>
    </span>
  {/if}
{/snippet}

{#snippet membersCell(l: Line)}
  <span data-testid={isMove(l) ? 'group-rebalance-counts' : undefined}>{l.members}</span>
{/snippet}

{#snippet stableCell(l: Line)}
  <span class:bad={l.restless} class:muted={l.stable === t('ghistoryTab.table.ongoing')}>{l.stable}</span>
{/snippet}

{#snippet generationCell(l: Line)}
  <span data-testid={isMove(l) ? 'group-rebalance-generation' : undefined}>{l.generation}</span>
{/snippet}

<svg class="defs" width="0" height="0" aria-hidden="true" focusable="false">
  <defs>
    <linearGradient id="gh-come" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="come-low" /><stop offset="1" class="come-high" /></linearGradient>
    <linearGradient id="gh-go" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="go-high" /><stop offset="1" class="go-low" /></linearGradient>
    <linearGradient id="gh-seen" x1="0" x2="0" y1="0" y2="1"><stop offset="0" class="seen-low" /><stop offset="1" class="seen-high" /></linearGradient>
    <linearGradient id="gh-took" x1="0" x2="1" y1="0" y2="0"><stop offset="0" class="took-low" /><stop offset="1" class="go-high" /></linearGradient>
  </defs>
</svg>

<div class="journal" bind:clientWidth={width} style:--what="108px" style:--took="{told.dated ? 48 + bar : Math.round(190 + wider / 2)}px" style:--members="{num(70)}px" style:--stable="{num(92)}px" style:--generation="{num(84)}px">
  <div class="rows">
    <DataTable {columns} rows={lines} cle={(l) => l.key} {name} sort="" down={false} onsort={() => {}} testid="group-rebalance-list" {rowAttrs} {rowClass} choisi={lit} onchoisi={choose} />
  </div>
  {#if live}<p class="after">{t('ghistoryTab.table.open')}</p>{/if}
</div>

<style>
  .defs {
    position: absolute;
    overflow: hidden;
  }
  .come-low {
    stop-color: color-mix(in srgb, var(--warn) 50%, var(--surface));
  }
  .come-high {
    stop-color: var(--warn);
  }
  .go-high {
    stop-color: var(--bad);
  }
  .go-low {
    stop-color: color-mix(in srgb, var(--bad) 55%, var(--surface));
  }
  .seen-low {
    stop-color: color-mix(in srgb, var(--muted) 55%, var(--surface));
  }
  .seen-high {
    stop-color: var(--muted);
  }
  .took-low {
    stop-color: color-mix(in srgb, var(--bad) 40%, var(--surface));
  }
  .track {
    fill: color-mix(in srgb, var(--series-1) 9%, var(--surface));
  }
  .journal {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
  }
  .rows {
    flex: 0 1 auto;
    min-height: 0;
    display: flex;
    flex-direction: column;
  }
  .rows > :global(.scroll) {
    min-height: 0;
  }
  .journal :global(table.data.dense th),
  .journal :global(table.data.dense td) {
    padding: 0 var(--s2);
    white-space: nowrap;
  }
  .journal :global(table.data.dense th) {
    height: 34px;
    vertical-align: middle;
    font-weight: 400;
    color: var(--muted);
  }
  .journal :global(table.data.dense td) {
    height: 32px;
    vertical-align: middle;
  }
  .journal :global(table.data.dense :is(th, td):first-child) {
    width: 104px;
    min-width: 104px;
    padding-left: var(--s3);
    word-break: normal;
    white-space: nowrap;
  }
  .journal :global(table.data.dense :is(th, td):last-child) {
    padding-right: var(--s3);
  }
  .journal :global(th[data-head='what']) {
    width: var(--what);
  }
  .journal :global(th[data-head='took']) {
    width: var(--took);
  }
  .journal :global(th[data-head='members']) {
    width: var(--members);
  }
  .journal :global(th[data-head='stable']) {
    width: var(--stable);
  }
  .journal :global(th[data-head='generation']) {
    width: var(--generation);
  }
  /* The sentence takes what is left, and is cut when it is too long: its bubble says it whole. */
  .journal :global(th[data-head='story']) {
    width: 100%;
  }
  .journal :global(td[data-col='story']) {
    max-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .journal :global(tr.quiet) {
    cursor: default;
  }
  .journal :global(tr.chosen) {
    outline: none;
  }
  .journal :global(tr.chosen td) {
    background: linear-gradient(color-mix(in srgb, var(--accent) 11%, var(--surface)), color-mix(in srgb, var(--accent) 17%, var(--surface)));
  }
  .journal :global(tr:focus-visible) {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .what,
  .took {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    vertical-align: middle;
  }
  .chip,
  .took svg {
    flex: none;
  }
  .bad {
    color: var(--bad-ink);
    font-weight: 700;
  }
  .muted {
    color: var(--muted);
  }
  .after {
    flex: none;
    margin: var(--s2) var(--s3);
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
