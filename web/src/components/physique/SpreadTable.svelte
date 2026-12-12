<script lang="ts">
  // The gaps as a table (v34 P5c q10): one row per broker, one column per measure; each cell holds its value and the bar of its gap to the mean (the level of
  // `gapBars`). A measure with no figure says why. It reads nothing: the rows are those of `exportRows`.
  import { bytesPerSecond } from '../../lib/heat';
  import { num, pct } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { SPREAD_MEASURES, type SpreadMeasure } from '../../lib/brokerSpread';
  import { gapBars } from '../../lib/physique/spread';

  let {
    rows,
    agents,
    brokerHref,
    onopen,
    openId,
  }: {
    rows: Record<string, unknown>[];
    agents: boolean;
    brokerHref: (id: number) => string;
    /** A click on the number of a broker opens its card; without it the number is a plain link. */
    onopen?: (id: number) => void;
    openId?: number | null;
  } = $props();
  const click = (e: MouseEvent, id: number) => {
    if (!onopen || e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || e.altKey) return;
    e.preventDefault();
    onopen(id);
  };

  type Col = 'broker' | 'rack' | SpreadMeasure;
  let sort = $state<Col>('broker');
  let desc = $state(false);
  const pick = (c: Col) => {
    desc = c === sort ? !desc : false;
    sort = c;
  };
  const fmt = (m: SpreadMeasure, v: number): string => (m === 'disk' || m === 'cpu' || m === 'ram' ? pct(v * 100) : m === 'produced' || m === 'read' ? bytesPerSecond(v) : num(Math.round(v)));
  const valueOf = (r: Record<string, unknown>, c: Col): number | string | null => (c === 'rack' ? (r.rack as string) : (r[c] as number | null));
  // A figure sorts as it is, a row with none goes last whatever the direction; ties by number.
  const sorted = $derived.by(() => {
    const dir = desc ? -1 : 1;
    return [...rows].sort((x, y) => {
      const a = valueOf(x, sort);
      const b = valueOf(y, sort);
      if (a === null || b === null) return a === b ? (x.broker as number) - (y.broker as number) : a === null ? 1 : -1;
      if (a === b) return (x.broker as number) - (y.broker as number);
      return (typeof a === 'string' ? a.localeCompare(b as string) : (a as number) - (b as number)) * dir;
    });
  });
  const cols = $derived<[Col, string][]>([['broker', t('spread.col.broker')], ['rack', t('spread.col.rack')], ...SPREAD_MEASURES.map((m) => [m, t(`evo.m.${m}` as Key)] as [Col, string])]);
  const none = (r: Record<string, unknown>, m: SpreadMeasure) => (!r.online ? t('spread.lost') : (m === 'cpu' || m === 'ram') && !agents ? t('phys.spread.table.noagent') : t('spread.noFigure'));
  const gapText = (g: number) => `${g > 0 ? '+' : g < 0 ? '−' : ''}${Math.abs(Math.round(g * 100))} %`;
  const bar = (v: number, g: number | null) => gapBars([{ key: '', value: v, online: true, estimated: false, gap: g }])[0];
</script>

<div class="tbl" class:scroll={rows.length > 20} data-testid="spread-table-wrap">
  <table class="data" aria-label={t('phys.spread.table.label')} data-testid="spread-table">
    <thead>
      <tr>
        {#each cols as [id, label] (id)}
          <th aria-sort={id === sort ? (desc ? 'descending' : 'ascending') : undefined}>
            <button type="button" class="plain" aria-label={t('phys.spread.table.sort', { col: label })} onclick={() => pick(id)} data-testid={`spread-table-sort-${id}`}>{label}{id === sort ? (desc ? ' ▼' : ' ▲') : ''}</button>
          </th>
        {/each}
      </tr>
    </thead>
    <tbody>
      {#each sorted as r (r.broker)}
        <tr data-testid={`spread-table-row-${r.broker}`} data-broker={r.broker} class:open={openId === r.broker}>
          <td class="id"><a href={brokerHref(r.broker as number)} onclick={(e) => click(e, r.broker as number)} data-menu-node={onopen ? `b:${r.broker}` : undefined} data-testid={`spread-table-open-${r.broker}`}>{r.broker}</a></td>
          <td class="name">{r.rack || t('phys.sheet.noRack')}</td>
          {#each SPREAD_MEASURES as m (m)}
            {@const v = r[m] as number | null}
            {@const g = r[`${m}_gap`] as number | null}
            <td data-testid={`spread-table-${m}-${r.broker}`}>
              {#if v === null || !r.online}
                <span class="muted">{none(r, m)}</span>
              {:else}
                {@const b = bar(v, g)}
                <span class="cell">
                  <span class="val">{(r[`${m}_estimated`] ? '≈ ' : '') + fmt(m, v)}</span>
                  <span class="track" aria-hidden="true" data-level={b.level}>
                    {#if b.side}<i class="{b.side} {b.level}" style:width="{b.width * 50}%"></i>{/if}<s></s>
                  </span>
                  <span class="gap" data-gap={g === null ? '' : g.toFixed(4)}>{g === null ? '—' : gapText(g)}</span>
                </span>
              {/if}
            </td>
          {/each}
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
  .tbl.scroll {
    max-height: 28rem;
    overflow-y: auto;
  }
  table {
    font-size: var(--t2);
  }
  td {
    vertical-align: middle;
  }
  .plain {
    padding: 0;
    border: 0;
    background: none;
    color: inherit;
    font-family: inherit;
    font-weight: 600;
    cursor: pointer;
  }
  .id a {
    color: var(--accent);
    font-weight: 600;
  }
  tr.open {
    background: var(--layer);
  }
  .name {
    max-width: 14ch;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cell {
    display: grid;
    grid-template-columns: minmax(5rem, auto) 3.5rem 3rem;
    align-items: center;
    gap: var(--s2);
  }
  .val,
  .gap {
    font-variant-numeric: tabular-nums;
    white-space: nowrap;
  }
  .gap {
    text-align: right;
    color: var(--muted);
  }
  .track {
    position: relative;
    height: 6px;
    border-radius: var(--r1);
    background: var(--border);
  }
  .track i {
    position: absolute;
    top: 0;
    bottom: 0;
    border-radius: var(--r1);
    background: var(--series-1, var(--accent));
  }
  .track i.over {
    left: 50%;
  }
  .track i.under {
    right: 50%;
  }
  .track i.warm {
    background: var(--warn);
  }
  .track i.hot {
    background: var(--bad);
  }
  .track s {
    position: absolute;
    top: -2px;
    bottom: -2px;
    left: 50%;
    width: 0;
    border-left: 1px dashed var(--muted);
  }
</style>
