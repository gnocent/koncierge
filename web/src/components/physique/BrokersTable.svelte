<script lang="ts">
  // The view « Tableau » of the home (v34 P1 a21, rule 12): one row per broker, no bare figure (a bar or a mini-curve stands beside each), a sort on each
  // column. It reads nothing: the map, the figures of the cards and the series of the blades are those the map already reads. A click on a row opens the
  // card of the broker, as a click on its blade does.
  import type { ClusterMap, MapBroker } from '../../lib/api';
  import type { Health } from '../../lib/brokerHealth.svelte';
  import { num, pct } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { lamesFor } from '../../lib/physique/lames.svelte';
  import { eachBroker } from '../../lib/reading.svelte';
  import { bytesPerSecond } from '../../lib/volume';
  import Spark from '../Spark.svelte';

  export type Col = 'id' | 'rack' | 'machine' | 'state' | 'disk' | 'in' | 'out' | 'leaders';

  let {
    map,
    health = null,
    curve,
    sort,
    desc,
    onsort,
    onopen,
    openId = null,
  }: {
    map: ClusterMap;
    health?: Health | null;
    curve: { cluster: string; at?: number; win?: string | null };
    sort: Col;
    desc: boolean;
    onsort: (col: Col) => void;
    onopen: (id: number) => void;
    openId?: number | null;
  } = $props();

  type Row = {
    b: MapBroker;
    rack: string;
    machine: string;
    state: 'ok' | 'lost' | 'fenced' | 'stale';
    disk: number | null;
    inn: number | null;
    out: number | null;
    inEst: boolean;
    outEst: boolean;
    leaders: number | null;
  };
  const STATES = ['ok', 'stale', 'fenced', 'lost'];
  const rows = $derived.by(() => {
    const out: Row[] = [];
    eachBroker(map, (b, machine, rack) => {
      const f = health?.figures.get(b.id);
      const lost = b.lost && !b.fenced;
      const idle = lost;
      out.push({
        b,
        rack,
        machine,
        state: b.fenced ? 'fenced' : lost ? 'lost' : b.stale_since && !b.lost ? 'stale' : 'ok',
        disk: idle ? null : (f?.disk ?? null),
        inn: idle ? null : (f?.produced ?? null),
        out: idle ? null : (f?.read ?? null),
        inEst: !!f?.producedEstimated,
        outEst: !!f?.readEstimated,
        leaders: idle || b.replicas <= 0 ? null : b.leaders / b.replicas,
      });
    });
    const key = (r: Row): string | number | null =>
      sort === 'id' ? r.b.id : sort === 'rack' ? r.rack : sort === 'machine' ? r.machine : sort === 'state' ? STATES.indexOf(r.state) : sort === 'disk' ? r.disk : sort === 'in' ? r.inn : sort === 'out' ? r.out : r.leaders;
    const dir = desc ? -1 : 1;
    return out.sort((x, y) => {
      const [a, b] = [key(x), key(y)];
      // A figure that is not there goes last whatever the direction; ties fall back on the id so the order is stable.
      if (a === null || b === null) return a === b ? x.b.id - y.b.id : a === null ? 1 : -1;
      const c = typeof a === 'string' ? a.localeCompare(b as string) : a - (b as number);
      return c !== 0 ? c * dir : x.b.id - y.b.id;
    });
  });
  const top = $derived({ in: health?.max.produced ?? 0, out: health?.max.read ?? 0 });
  const share = (n: number | null, max: number) => (n === null ? null : max > 0 ? Math.min(1, n / max) : 0);

  // The mini-curves: every broker of the table is on screen or near it, the reader of the view gathers them in one read.
  const lames = $derived(lamesFor(curve.cluster, curve.at, curve.win));
  $effect(() => {
    const [l, ids] = [lames, rows.map((r) => r.b.id)];
    for (const id of ids) l.show(id);
    return () => ids.forEach((id) => l.hide(id));
  });

  const HEADS: { id: Col; key: Key; num?: boolean }[] = [
    { id: 'id', key: 'phys.tbl.broker' },
    { id: 'rack', key: 'phys.tbl.rack' },
    { id: 'machine', key: 'phys.tbl.machine' },
    { id: 'state', key: 'phys.tbl.state' },
    { id: 'disk', key: 'phys.tbl.disk' },
    { id: 'in', key: 'phys.tbl.in' },
    { id: 'out', key: 'phys.tbl.out' },
    { id: 'leaders', key: 'phys.tbl.leaders' },
  ];
</script>

{#snippet meter(share: number | null, text: string)}
  <span class="meter"><span class="track" aria-hidden="true">{#if share !== null}<i style:width="{Math.round(share * 100)}%"></i>{/if}</span><span class="val">{text}</span></span>
{/snippet}

<div class="tbl" data-testid="brokers-table-wrap">
  <table class="data" aria-label={t('phys.tbl.label')} data-testid="brokers-table">
    <thead>
      <tr>
        {#each HEADS as h (h.id)}
          <th aria-sort={h.id === sort ? (desc ? 'descending' : 'ascending') : undefined}>
            <button type="button" class="plain" aria-label={t('phys.tbl.sort', { col: t(h.key) })} onclick={() => onsort(h.id)} data-testid={`brokers-sort-${h.id}`}>{t(h.key)}{h.id === sort ? (desc ? ' ▼' : ' ▲') : ''}</button>
          </th>
        {/each}
        <th>{t('phys.tbl.curve')}</th>
      </tr>
    </thead>
    <tbody>
      {#each rows as r (r.b.id)}
        {@const cells = lames.curves.get(r.b.id) ?? null}
        <tr class:open={openId === r.b.id} onclick={() => onopen(r.b.id)} data-testid={`brokers-row-${r.b.id}`} data-broker={r.b.id}>
          <td class="id"><button type="button" class="plain" aria-label={t('phys.tbl.open', { id: r.b.id })} onclick={(e) => { e.stopPropagation(); onopen(r.b.id); }} data-testid={`brokers-open-${r.b.id}`}>{r.b.id}</button></td>
          <td class="name">{r.rack || t('phys.sheet.noRack')}</td>
          <td class="name">{r.machine}</td>
          <td><span class="pill {r.state}" data-state={r.state}>{t(`phys.sheet.state.${r.state}` as Key)}</span></td>
          <td>{@render meter(r.disk, r.disk === null ? '—' : pct(r.disk * 100))}</td>
          <td>{@render meter(share(r.inn, top.in), r.inn === null ? '—' : `${r.inEst ? '≈ ' : ''}${bytesPerSecond(r.inn)}`)}</td>
          <td>{@render meter(share(r.out, top.out), r.out === null ? '—' : `${r.outEst ? '≈ ' : ''}${bytesPerSecond(r.out)}`)}</td>
          <td>{@render meter(r.leaders, r.leaders === null ? '—' : `${num(r.b.leaders)} / ${num(r.b.replicas)}`)}</td>
          <td class="curve">{#if cells}<Spark {cells} from={lames.from} step={lames.step} w={96} h={18} testid={`brokers-spark-${r.b.id}`} />{/if}</td>
        </tr>
      {/each}
    </tbody>
  </table>
</div>

<style>
  .tbl {
    min-width: 0;
    overflow-x: auto;
  }
  table {
    font-size: var(--t2);
  }
  tbody tr {
    cursor: pointer;
  }
  tbody tr.open {
    background: var(--accent-soft);
  }
  td {
    vertical-align: middle;
  }
  .name {
    max-width: 14ch;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .plain {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    cursor: pointer;
  }
  th .plain {
    font-weight: 600;
  }
  .id .plain {
    color: var(--accent);
    font-weight: 600;
  }
  .meter {
    display: grid;
    grid-template-columns: minmax(3rem, 1fr) auto;
    align-items: center;
    gap: var(--s2);
  }
  .track {
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .track i {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .val {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .pill {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: var(--r1);
    border: 1px solid var(--border-strong);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .pill.lost,
  .pill.fenced {
    border-color: var(--bad);
    color: var(--bad-ink);
  }
  .pill.stale {
    border-color: var(--mute);
  }
</style>
