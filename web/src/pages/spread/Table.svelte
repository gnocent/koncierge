<script lang="ts">
  // The same figures as the drawing, a row a broker (or a rack), sorted by the heads; the worst measure comes first.
  import { useZoom } from '../../lib/zoomContext';
  import DataTable, { type Column as Head } from '../../components/frame/DataTable.svelte';
  import DrawPicto from '../../components/group/draw/DrawPicto.svelte';
  import { t, tn } from '../../lib/i18n';
  import { COLUMNS, floored, gapText, range, type Column, type RackFacts, type SpreadFacts } from './facts';
  import type { LotCell } from '../../lib/api';

  interface Row {
    key: string;
    name: string;
    rack: string;
    id: number;
    cells: Partial<Record<Column, LotCell>>;
    /** Absent: not read. */
    settings: number | undefined;
    /** A rack: by measure, the brokers it has no value of. */
    partial?: Partial<Record<Column, number>>;
    lost?: boolean;
    state?: string;
  }

  let {
    facts,
    racks,
    say,
    onpick,
    openId,
  }: {
    facts: SpreadFacts;
    /** Given to compare the racks instead of the brokers. */
    racks: RackFacts | null;
    say: (m: Column, v: number | undefined) => string;
    onpick: (id: number) => void;
    openId: number | undefined;
  } = $props();

  let chosen = $state<{ by: string; down: boolean } | null>(null);
  const sort = $derived(chosen?.by ?? facts.worst?.measure ?? 'bytes_in');
  const down = $derived(chosen?.down ?? true);

  const rows = $derived.by(() => {
    const all: Row[] = racks
      ? racks.rows.map((r, i) => ({ key: r.name, name: r.name, rack: r.name, id: i, cells: r.cells, settings: 0, partial: r.partial }))
      : facts.racks.flatMap((r) => r.lines).map((l) => ({ key: String(l.id), name: t('spreadScreen.fig.broker', { id: l.id }), rack: l.rack, id: l.id, cells: l.cells, settings: facts.settings && l.state !== 'lost' && l.state !== 'fenced' ? l.settings.length : undefined, state: l.state, lost: l.state === 'lost' || l.state === 'fenced' }));
    const of = (r: Row) => (sort === 'name' ? r.id : sort === 'rack' ? r.rack : sort === 'settings' ? (r.settings ?? -1) : (r.cells[sort as Column]?.value ?? -1));
    return all.sort((a, b) => {
      const [x, y] = [of(a), of(b)];
      const order = typeof x === 'string' ? x.localeCompare(y as string) : x - (y as number);
      return (down ? -order : order) || a.id - b.id;
    });
  });

  const cell = (r: Row, m: Column) => {
    const c = r.cells[m];
    if (!c) return t(r.lost ? 'spreadScreen.table.lost' : 'spreadScreen.notRead');
    const v = `${c.estimated ? '≈ ' : ''}${say(m, c.value)}`;
    return floored(m, c, r.partial?.[m]) ? t('spreadScreen.floor', { v }) : v;
  };
  const gapHint = (r: Row, m: Column, all: Row[]) => {
    const of = range(all.flatMap((x) => ((x.state ?? 'ok') === 'ok' && x.cells[m] && !floored(m, x.cells[m], x.partial?.[m]) ? [x.cells[m]!.value] : [])));
    const value = r.cells[m]?.value;
    const gap = of && value !== undefined && (r.state ?? 'ok') === 'ok' ? gapText(value, of.mean) : undefined;
    return gap ? t('spreadScreen.table.gap', { gap, mean: say(m, of!.mean), min: say(m, of!.min), max: say(m, of!.max) }) : undefined;
  };
  const columns = $derived<Head<Row>[]>([
    { id: 'name', sort: 'name', label: racks ? t('spreadScreen.table.rack') : t('spreadScreen.table.broker'), text: (r) => r.name },
    ...(racks ? [] : [{ id: 'rack', sort: 'rack', label: t('spreadScreen.table.rack'), text: (r: Row) => r.rack }]),
    ...COLUMNS.map((m) => ({ id: m, sort: m, num: true, label: t(`spreadScreen.col.${m}`), text: (r: Row) => cell(r, m), hint: (r: Row, all: Row[]) => gapHint(r, m, all), tone: (r: Row) => r.cells[m]?.level })),
    ...(racks ? [] : [{ id: 'settings', sort: 'settings', num: true, label: t('spreadScreen.col.settings'), text: (r: Row) => (r.settings === undefined ? t('spreadScreen.notRead') : r.settings ? tn('spreadScreen.gap', r.settings) : t('spreadScreen.table.alike')), tone: (r: Row) => (r.settings ? 'warn' : undefined) }]),
  ]);
  const zoomOf = useZoom();
  const glass = $derived(openId === undefined || openId === null ? undefined : zoomOf(openId));
</script>

{#snippet name(r: Row)}<span class="obj"><svg width="16" height="16" aria-hidden="true"><DrawPicto name={racks ? 'rack' : 'broker'} x={0} y={0} size={16} /></svg><b>{r.name}</b></span>{/snippet}

<DataTable zoom={glass && openId !== undefined && openId !== null ? { key: String(openId), name: glass.name, open: glass.open } : undefined} {columns} {rows} cle={(r) => r.key} {name} {sort} {down} onsort={(by, d) => (chosen = { by, down: d })} testid="spread-table" choisi={racks || openId === undefined ? undefined : String(openId)} onchoisi={racks ? undefined : (k) => onpick(Number(k))} />

<style>
  .obj {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
  }
</style>
