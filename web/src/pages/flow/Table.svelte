<script lang="ts">
  // The table of the Flow screen, one layout an axis. The lines and their order are those of `table.ts`; a click chooses.
  import DataTable, { type Column } from '../../components/frame/DataTable.svelte';
  import Pic from '../../components/group/draw/DrawPicto.svelte';
  import Strip from '../../components/group/draw/Strip.svelte';
  import type { Flow } from '../../lib/api/flow';
  import { fitMiddle } from '../../lib/fitText';
  import { agePaint } from '../../lib/groupDraw';
  import { count, kilo, per, span } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { slopeSay } from './slope';
  import type { ListAxis, Lu } from './address';
  import { floorRate } from './issues';
  import { chosenRow, lateBase, litRows, flowRows, shownColumns, SORTED, type Col, type Rated, type Row } from './table';
  import { lagColumns } from '../../components/streams/lagRead';
  import { reading } from '../../lib/readout';
  import { weighed } from '../../lib/volume';

  let {
    flow,
    axis,
    lu,
    period,
    mute,
    links,
    onpick,
  }: {
    flow: Flow;
    axis: ListAxis;
    lu: Lu | null;
    /** The period of the foot, in words. */
    period: string;
    mute: boolean;
    /** Where the lines of the others lead. */
    links: { topics: string };
    onpick: (lu: Lu) => void;
  } = $props();

  let sorted = $state<{ axis: ListAxis; col: Col; down: boolean }>();
  const sort = $derived(sorted?.axis === axis ? sorted : { axis, col: SORTED[axis], down: true });
  const rows = $derived(flowRows(flow, axis, sort.col, sort.down));
  let width = $state(1100);
  const narrow = $derived(width < 1100);
  // Names are cut in their middle, the whole of each is in its tooltip.
  const fit = (s: string, wide: number, bold = false) => fitMiddle(s, wide, `${bold ? '600 ' : ''}14px sans-serif`);

  const LABEL: Record<Exclude<Col, 'name' | 'day'>, Parameters<typeof t>[0]> = {
    topics: 'flowp.col.topics',
    noReader: 'flowp.col.noReader',
    producers: 'flowp.col.producers',
    produced: 'flowp.col.produced',
    reads: 'flowp.col.reads',
    late: 'flowp.col.late',
    unread: 'flowp.col.unread',
    group: 'flowp.col.group',
    members: 'flowp.col.members',
    read: 'flowp.col.read',
    oldest: 'flowp.col.oldest',
    rack: 'flowp.col.rack',
    copied: 'flowp.col.copied',
    total: 'flowp.col.total',
    ofMedian: 'flowp.col.ofMedian',
    led: 'flowp.col.led',
    state: 'flowp.col.state',
  };
  function label(id: Col): string {
    if (id === 'name') return t(axis === 'family' ? 'flowp.col.family' : axis === 'topic' ? 'flowp.col.topic' : 'flowp.col.broker');
    if (id === 'day') return period;
    return t(id === 'producers' && narrow ? 'flowp.col.producersShort' : LABEL[id]);
  }
  const NUMERIC: Col[] = ['topics', 'noReader', 'producers', 'produced', 'reads', 'late', 'unread', 'read', 'oldest', 'copied', 'total', 'ofMedian', 'led'];

  const big = (v: number) => (v >= 1e4 ? kilo(v) : per(v));
  const rate = (v: number | null | undefined, partial = false) => (v === null || v === undefined || mute ? '—' : (floorRate(v, partial, big) ?? '—'));
  const figure = (v: number | null | undefined) => (v === null || v === undefined ? '—' : count(v));
  function text(id: Col, r: Row): string {
    switch (id) {
      case 'produced':
        return rate(r.produced, r.partial);
      case 'read':
        return r.readUnknown ? t('flowp.line.unmeasured') : `${r.approx ? '≈ ' : ''}${rate(r.read, axis === 'broker' ? r.partial : r.readPartial)}`;
      case 'copied':
        return rate(r.copied, r.partial);
      case 'total':
        return rate(r.total, r.partial);
      case 'rack':
        return r.rack || t('flowp.broker.noRack');
      case 'ofMedian':
        return r.ofMedian === null || r.ofMedian === undefined || mute ? '—' : `× ${per(r.ofMedian)}`;
      case 'state':
        return r.state === 'down' ? t('flowp.broker.down') : r.state === 'empty' ? t('flowp.broker.empty') : '';
      case 'topics':
      case 'noReader':
      case 'producers':
      case 'reads':
      case 'led':
      case 'unread':
        return r.rest && (id === 'producers' || id === 'reads') && r[id] === undefined ? '' : figure(r[id]);
      default:
        return '';
    }
  }

  const who = (m: NonNullable<Row['members']>[number]) => (m.host ? `${m.name} · ${m.host}` : m.name);
  const restName = (r: Row) => tn('flowp.table.rest', r.count, { n: count(r.count) });

  const shown = $derived(shownColumns(axis, width));
  const columns = $derived(
    shown.map(
      (id): Column<Row> => ({
        id,
        label: label(id),
        sort: id === 'day' ? undefined : id,
        num: NUMERIC.includes(id),
        text: (r) => text(id, r),
        cell: CELLS[id],
      }),
    ),
  );
  const CELLS: Partial<Record<Col, Column<Row>['cell']>> = { group: groupCell, members: membersCell, unread: unreadCell, oldest: oldestCell, day: dayCell, late: lateCell, ofMedian: timesCell, state: stateCell, produced: producedCell, read: readCell, copied: copiedCell, total: totalCell };

  const choisi = $derived(chosenRow(rows, lu));
  // A consumer group has one line a topic: the others are lit with the first.
  const lit = $derived(new Set(litRows(rows, lu)));
  function choose(key: string) {
    const l = rows.find((r) => r.key === key)?.lu;
    if (l) onpick(l);
  }
</script>

{#snippet name(r: Row)}
  {#if r.rest}
    {#if axis === 'broker'}{restName(r)}{:else}<a href={links.topics} data-testid="flow-rest">{restName(r)}</a>{/if}
  {:else}
    <span class="who">
      <svg width="16" height="16" aria-hidden="true"><Pic name={axis === 'family' ? 'folder' : axis === 'topic' ? 'messages' : 'rack'} x={0} y={0} size={16} /></svg>
      <b use:tip={r.name}>{axis === 'broker' ? t('flowp.broker.name', { n: r.name }) : fit(r.name, narrow ? 190 : 260, true)}</b>
    </span>
  {/if}
{/snippet}

{#snippet groupCell(r: Row)}
  {#if r.group !== undefined}
    <span class="who"><svg width="16" height="16" aria-hidden="true"><Pic name="people" x={0} y={0} size={16} /></svg><span use:tip={shown.includes('members') || !r.members?.length ? r.group : [r.group, ...r.members.map(who)].join('\n')}>{fit(r.group, narrow ? 170 : 240)}</span></span>
  {:else if !r.rest}
    <span class="muted">{t('flowp.table.noReader')}</span>
  {/if}
{/snippet}

{#snippet membersCell(r: Row)}
  {#if r.members?.length}
    {@const more = (r.membersTotal ?? r.members.length) - 1}
    <span class="who" use:tip={r.members.map(who).join('\n')}><span>{fit(who(r.members[0]), width < 1500 ? 200 : 300)}</span>{#if more > 0}<span class="muted">+{count(more)}</span>{/if}</span>
  {:else if r.group !== undefined}—{/if}
{/snippet}

{#snippet unreadCell(r: Row)}
  {#if r.group === undefined && axis === 'topic' && !r.rest}—{:else}
    <span class:bad={(r.late ?? 0) > 0 || r.stopped || !!r.halted} use:tip={r.trend ? slopeSay({ trend: r.trend === 'up' ? 'rising' : 'falling', net_pct: r.net }, t) ?? undefined : undefined}>{figure(r.unread)}{r.trend === 'up' ? ' ↗' : r.trend === 'down' ? ' ↘' : ''}</span>
  {/if}
{/snippet}

{#snippet oldestCell(r: Row)}
  {#if r.rest}
    {#if r.late}<span class="bad">{tn('flowp.line.lateReads', r.late, { n: count(r.late) })}</span>{/if}
  {:else if r.group === undefined}
    —
  {:else if r.stopped}
    <b class="bad">{t('flowp.line.stopped')}{r.age === null || r.age === undefined ? '' : `, ${span(r.age)}`}</b>
  {:else if r.late}
    <b class={r.bad ? 'bad' : 'warn'}>{r.age === null || r.age === undefined ? '—' : span(r.age)}</b>
  {:else if r.unjudged}
    <span class="muted">{t('flowp.line.unmeasured')}</span>
  {:else if mute}
    <span class="muted">—</span>
  {:else}
    <span class="ok">{t('flowp.line.upToDate')}</span>
  {/if}
{/snippet}

{#snippet dayCell(r: Row)}
  {@const cells = r.groupId ? flow.behind_series?.[r.groupId]?.cells : undefined}
  {#if r.groupId}
    <svg width="110" height="12" aria-hidden="true">
      {#if cells?.length}<g use:reading={lagColumns(0, 110, (flow.series_from ?? 0) * 1000, (flow.series_step ?? 0) * 1000 * cells.length, cells)}><Strip paints={cells.map((s) => agePaint(s))} x0={0} x1={110} y={1} h={10} /></g>{:else}<rect y="1" width="110" height="10" rx="3" fill="url(#gd-missing)" />{/if}
    </svg>
  {/if}
{/snippet}

{#snippet lateCell(r: Row)}
  <span class="share">
    <svg width="70" height="10" aria-hidden="true">
      <rect width="70" height="10" rx="3" fill={lateBase(r.reads, mute)} />
      {#if r.late}<rect width={(70 * r.late) / (r.reads || 1)} height="10" rx="3" fill="url(#fl-late)" />{/if}
      {#if r.halted && !mute}<rect x={(70 * (r.late ?? 0)) / (r.reads || 1)} width={(70 * Math.min(r.halted, (r.reads ?? 0) - (r.late ?? 0))) / (r.reads || 1)} height="10" rx="3" fill="url(#gd-stripe-bad)" />{/if}
    </svg>
    {#if r.halted}<b class="bad" data-testid="flow-halted">{r.late ? `${figure(r.late)}, ` : ''}{tn('flowp.line.halted', r.halted, { n: count(r.halted) })}</b>{:else}<b class:bad={!!r.late}>{figure(r.late)}</b>{/if}
  </span>
{/snippet}

<!-- A rate says its bytes in its bubble, where they are known. -->
{#snippet rated(r: Row, id: Rated)}
  {@const said = text(id, r)}
  {@const w = mute || (id === 'read' && r.readUnknown) ? undefined : r.weights?.[id]}
  <span use:tip={w ? weighed(`${said} msg/s`, w) : undefined}>{said}</span>
{/snippet}
{#snippet producedCell(r: Row)}{@render rated(r, 'produced')}{/snippet}
{#snippet readCell(r: Row)}{@render rated(r, 'read')}{/snippet}
{#snippet copiedCell(r: Row)}{@render rated(r, 'copied')}{/snippet}
{#snippet totalCell(r: Row)}{@render rated(r, 'total')}{/snippet}
{#snippet timesCell(r: Row)}<span class:warn={r.state === 'uneven'}>{text('ofMedian', r)}</span>{/snippet}
{#snippet stateCell(r: Row)}<span class:bad={r.state === 'down'} class:muted={r.state === 'empty'}>{text('state', r)}</span>{/snippet}

<div class="flow-table" bind:clientWidth={width}>
  {#if rows.length}
    <DataTable {columns} {rows} cle={(r) => r.key} {name} sort={sort.col} down={sort.down} onsort={(k, d) => (sorted = { axis, col: k as Col, down: d })} testid="flow-table" {choisi} onchoisi={choose} rowClass={(r) => (lit.has(r.key) && r.key !== choisi ? 'also-chosen' : undefined)} />
  {:else}
    <p class="muted none">{t('flowp.table.empty')}</p>
  {/if}
</div>

<style>
  .flow-table :global(tr.also-chosen) {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .flow-table {
    height: 100%;
    min-height: 0;
    font-size: var(--t2);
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
  .who,
  .share {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    min-width: 0;
    vertical-align: middle;
  }
  .share {
    justify-content: flex-end;
  }
  /* As wide as « 1 arrêtée »: the bars stay under one another. */
  .share b {
    min-width: 9ch;
    text-align: right;
  }
  svg {
    display: block;
    flex: none;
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
