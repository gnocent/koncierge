<script lang="ts">
  // The table of the map: a bar or a curve beside every figure, a sort on each head, a click chooses the broker.
  import DrawDefs from '../../../components/group/draw/DrawDefs.svelte';
  import DrawMark from '../../../components/group/draw/DrawMark.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import DataTable, { type Column } from '../../../components/frame/DataTable.svelte';
  import { rateWords } from '../../../lib/flow';
  import { pct } from '../../../lib/format';
  import type { Exposures } from '../../../lib/api/home';
  import { TINTS, rackTint } from '../../../lib/groupDraw';
  import { count, DASH, when } from '../../../lib/groupSay';
  import { t, type Key } from '../../../lib/i18n';
  import { router } from '../../../lib/router.svelte';
  import { bytesPerSecond } from '../../../lib/volume';
  import type { Writes } from '../../../lib/api/writes';
  import { duration, perSecond, stepSaid } from '../../../lib/writes/said';
  import type { BoardAxis, Read } from '../board/address';
  import type { Facts } from '../board/facts';
  import type { BoardReading } from '../board/read.svelte';
  import { loadTone, wavePaths } from '../board/tiles';
  import { sorted, sortedWrites, tableRows, writeRows, type TableRow, type WriteRow } from './table';

  interface Props { facts: Facts; board: BoardReading; exposure: Exposures | null; unit: 'bytes' | 'msgs'; /** The axis looked at: Write has its own columns. */ axis?: BoardAxis; writes?: Writes | null; chosen: Read | null; /** The chosen broker that a second click opens. */ open?: Read | null; onchoose: (read: Read) => void }
  let { facts, board, exposure, unit, axis = 'flow', writes = null, chosen, open = null, onchoose }: Props = $props();

  const all = $derived(tableRows(facts, board.grids, exposure, unit));
  const rows = $derived(sorted(all, router.query.get('sort'), router.query.get('dir')));
  const names = $derived(facts.racks.map((r) => r.name));
  const most = (of: (r: TableRow) => number | null) => Math.max(0, ...all.map((r) => of(r) ?? 0));
  const mostIn = $derived(most((r) => r.in));
  const mostOut = $derived(most((r) => r.out));
  const mostWave = $derived(Math.max(1, ...all.flatMap((r) => [...r.up, ...r.down]).map((v) => v ?? 0)));

  const rate = (v: number | null, floor = false) => (v === null ? DASH : unit === 'msgs' ? rateWords(v) : `${floor ? '≥ ' : ''}${bytesPerSecond(v)}`);
  const part = (v: number | null) => (v === null ? DASH : pct(v * 100));
  const num = (v: number | null) => (v === null ? DASH : count(v));
  const estimated = (on: boolean) => (on ? t('pb.table.estimated') : undefined);

  const writing = $derived(axis === 'write');
  const writeAll = $derived(writing ? writeRows(facts, writes) : []);
  const writeSorted = $derived(sortedWrites(writeAll, router.query.get('sort'), router.query.get('dir')));
  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => t(`${k}.${n <= 1 ? 'one' : 'other'}` as Key, { n, ...v }) };
  const said = (v: string | null) => v ?? DASH;
  const writeColumns: Column<WriteRow>[] = $derived(
    ([
      { id: 'id', text: (r) => r.id, num: false },
      { id: 'rack', text: (r) => r.rack || DASH, fold: true },
      { id: 'machine', text: (r) => r.machine, fold: 'panel' },
      { id: 'state', text: (r) => t(`pb.table.state.${r.state}` as Key) },
      { id: 'write', text: (r) => said(duration(r.write)), num: true },
      { id: 'usual', text: (r) => said(duration(r.usual)), num: true, fold: 'wide' },
      { id: 'step', text: (r) => said(stepSaid(r.step ?? undefined, words)), fold: 'panel' },
      { id: 'waits', text: (r) => (r.waits === null ? DASH : t('wr.col.broker', { id: r.waits })), num: true },
      { id: 'lots', text: (r) => said(perSecond(r.lots, words)), num: true, fold: true },
      { id: 'partitions', text: (r) => said(perSecond(r.partitions, words)), num: true, fold: 'wide' },
    ] as Omit<Column<WriteRow>, 'label'>[]).map((c) => ({ ...c, label: t((c.id === 'id' || c.id === 'rack' || c.id === 'machine' || c.id === 'state' ? `pb.col.${c.id}` : `wr.col.${c.id}`) as Key), sort: c.id })),
  );

  const columns: Column<TableRow>[] = $derived(
    ([
      { id: 'id', text: (r) => r.id, num: false },
      { id: 'rack', text: (r) => r.rack || DASH, cell: rack, fold: true },
      { id: 'machine', text: (r) => r.machine, fold: 'panel' },
      { id: 'state', text: (r) => r.state, cell: state },
      { id: 'in', text: (r) => rate(r.in, r.inFloor), cell: produced, num: true, gesture: 'produced', hint: (r) => estimated(r.inEstimated) },
      { id: 'out', text: (r) => rate(r.out, r.outFloor), cell: read, num: true, gesture: 'read', hint: (r) => (r.outWhy ? t(r.outWhy) : undefined), fold: true },
      { id: 'disk', text: (r) => part(r.disk), cell: disk, num: true, fold: true },
      { id: 'leaders', text: (r) => num(r.leaders), num: true, fold: 'panel' },
      { id: 'replicas', text: (r) => num(r.replicas), num: true, fold: 'wide' },
      { id: 'cpu', text: (r) => part(r.cpu), cell: cpu, num: true, hint: (r) => (r.cpuWhy ? t(r.cpuWhy) : undefined), fold: 'wide' },
      { id: 'day', text: () => '', cell: day, fold: 'wide' },
      { id: 'loss', text: () => '', cell: loss },
    ] as Omit<Column<TableRow>, 'label'>[]).map((c) => ({ ...c, label: t(`pb.col.${c.id}` as Key), sort: c.id === 'day' ? undefined : c.id })),
  );
</script>

{#snippet meter(share: number, colour: string, value: string, tone = '')}
  <span class="meter"><svg width="48" height="10" aria-hidden="true"><rect class="track" width="48" height="10" rx="3" /><rect width={48 * Math.min(1, share)} height="10" rx="3" fill={colour} /></svg><span class={tone}>{value}</span></span>
{/snippet}
{#snippet rack(r: TableRow)}
  <span class="rk" style:background={TINTS[rackTint(r.rack, names)]}></span>{r.rack || DASH}
{/snippet}
{#snippet state(r: TableRow)}
  <span class={r.state === 'lost' || r.state === 'fenced' || r.state === 'late' ? 'bad' : r.state === 'ok' ? '' : 'muted'} data-state={r.state}>{t(`pb.table.state.${r.state}` as Key)}</span>
{/snippet}
{#snippet produced(r: TableRow)}
  {@render meter(r.in === null || !mostIn ? 0 : r.in / mostIn, 'url(#gd-produced)', rate(r.in, r.inFloor), r.inHot ? 'warn' : '')}
{/snippet}
{#snippet read(r: TableRow)}
  {@render meter(r.out === null || !mostOut ? 0 : r.out / mostOut, 'url(#gd-read)', rate(r.out, r.outFloor), r.outHot ? 'warn' : '')}
{/snippet}
{#snippet disk(r: TableRow)}
  {@render meter(r.disk ?? 0, TINTS[r.diskTone || 'kept'], part(r.disk), r.diskTone)}
{/snippet}
{#snippet cpu(r: TableRow)}
  <span class={r.cpu === null ? 'muted' : loadTone(r.cpu)}>{part(r.cpu)}</span>
{/snippet}
{#snippet day(r: TableRow)}
  <svg class="day" width="72" height="22" aria-hidden="true">
    {#each wavePaths(r.up, 0, 72, 11, 10, mostWave, 1) as p (p.line)}<path d={p.area} fill="url(#gd-produced)" /><path class="line in" d={p.line} />{/each}
    {#each wavePaths(r.down, 0, 72, 11, 10, mostWave, -1) as p (p.line)}<path d={p.area} fill="url(#gd-read)" /><path class="line out" d={p.line} />{/each}
  </svg>
{/snippet}
{#snippet mark(state: 'ok' | 'bad')}
  <svg class="tick" width="15" height="15" viewBox="0 0 15 15"><DrawMark x={7.5} y={7.5} r={6.5} {state} label={t(state === 'ok' ? 'frame.mark.ok' : 'frame.mark.bad')} /></svg>
{/snippet}
{#snippet loss(r: TableRow)}
  {#if r.state === 'lost'}
    <span class="muted">{r.lostSince === undefined ? DASH : t('pb.tile.since', { time: when(r.lostSince / 1000, (board.date ?? Date.now()) / 1000) })}</span>
  {:else if !r.loss}
    <span class="muted">{DASH}</span>
  {:else if r.loss.offline || r.loss.readOnly}
    <span class="bad">{@render mark('bad')} {[r.loss.offline ? t('pb.table.offline', { n: count(r.loss.offline) }) : '', r.loss.readOnly ? t('pb.table.readOnly', { n: count(r.loss.readOnly) }) : ''].filter(Boolean).join(', ')}</span>
  {:else if r.stop === 'no'}
    <span class="bad">{@render mark('bad')} {t('pb.table.quorum')}</span>
  {:else if r.stop === 'unknown'}
    <span class="muted">{t('pb.table.unknown')}</span>
  {:else}
    <span>{@render mark('ok')} {r.before ? t('pb.table.noMore', { n: count(r.before) }) : t('pb.table.safe')}</span>
  {/if}
{/snippet}
{#snippet name(r: { id: number })}
  <span class="broker"><svg width="16" height="16" aria-hidden="true"><DrawPicto name="broker" x={0} y={0} size={16} /></svg><b>{r.id}</b></span>
{/snippet}

<DrawDefs />
<div class="list">
  {#if writing}
    <DataTable
      columns={writeColumns}
      rows={writeSorted}
      cle={(r) => String(r.id)}
      {name}
      sort={router.query.get('sort') ?? 'write'}
      down={router.query.get('dir') !== 'asc'}
      onsort={(sort, down) => router.set({ sort, dir: down ? null : 'asc' })}
      testid="board-table"
      rowAttrs={(r) => ({ 'data-testid': `board-row-${r.id}` })}
      choisi={chosen?.kind === 'broker' ? chosen.name : undefined}
      onchoisi={(id) => onchoose({ kind: 'broker', name: id })}
      zoom={open?.kind === 'broker' ? { key: open.name, name: t('pb.tile.name', { id: open.name }), open: true } : undefined}
    />
  {:else}
  <DataTable
    {columns}
    {rows}
    cle={(r) => String(r.id)}
    {name}
    sort={router.query.get('sort') ?? 'in'}
    down={router.query.get('dir') !== 'asc'}
    onsort={(sort, down) => router.set({ sort, dir: down ? null : 'asc' })}
    testid="board-table"
    rowAttrs={(r) => ({ 'data-testid': `board-row-${r.id}` })}
    choisi={chosen?.kind === 'broker' ? chosen.name : undefined}
    onchoisi={(id) => onchoose({ kind: 'broker', name: id })}
    zoom={open?.kind === 'broker' ? { key: open.name, name: t('pb.tile.name', { id: open.name }), open: true } : undefined}
  />
  {/if}
</div>

<style>
  .list {
    height: 100%;
    overflow: auto;
  }
  /* Every column is a figure or a short word: none takes the room of the others. */
  .list :global(table.dense td:first-child) {
    width: auto;
    min-width: 6ch;
  }
  .list :global(table.dense td) {
    font-size: var(--t2);
    height: 32px;
    vertical-align: middle;
  }
  .broker,
  .meter {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
  }
  .rk {
    display: inline-block;
    width: 6px;
    height: 16px;
    margin-right: var(--s2);
    border-radius: var(--r1);
    vertical-align: middle;
  }
  /* On a phone the figures stay, their bars leave the room to the last column. */
  @media (max-width: 420px) {
    .meter svg {
      display: none;
    }
  }
  .track {
    fill: color-mix(in srgb, var(--muted) 12%, var(--surface));
  }
  .day {
    vertical-align: middle;
  }
  .line {
    fill: none;
    stroke-width: 1.2;
  }
  .line.in {
    stroke: var(--series-1);
  }
  .line.out {
    stroke: var(--series-2);
  }
  .bad {
    color: var(--bad-ink);
  }
  .warn {
    color: var(--warn-ink);
  }
  .tick {
    vertical-align: -3px;
  }
</style>
