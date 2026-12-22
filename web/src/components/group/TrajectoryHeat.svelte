<script lang="ts">
  // The third band of the trajectory of a group: its partitions in time, grouped by an axis. One row per partition, one cell per column
  // of the band above (same window, same columns, same left edge); the colour is the lag in time (lib/lagtime.ts) by step of the scale of
  // the product, with a light sheen so that no cell is a flat fill. The most behind topics are read (one `lagGrid` each, in parallel).
  import { api, type GroupAxes, type GroupUsual, type LagGrid, type Position } from '../../lib/api';
  import { duration, pct } from '../../lib/format';
  import { t, type Key } from '../../lib/i18n';
  import { groupPositions, lagTier, unowned, type AxisCtx } from '../../lib/groupAxes';
  import { lagSeconds, readRef } from '../../lib/lagtime';
  import { MAX_ROWS } from '../../pages/group/shared';

  interface Props {
    cluster: string;
    name: string;
    at: number | undefined;
    by: string;
    positions: Position[];
    ctx: AxisCtx;
    axes?: GroupAxes | null;
    usual?: GroupUsual;
    /** The columns of the band above: first column (Unix s), seconds a column, count. */
    from: number;
    step: number;
    cols: number;
    /** Left edge and width of the window, total width of the drawing (the same as the bands above). */
    x0: number;
    winW: number;
    width: number;
    /** How many topics the group reads in all (the page of positions holds only some of them). */
    topicsTotal?: number;
  }
  let { cluster, name, at, by, positions, ctx, axes = null, usual, from, step, cols, x0, winW, width, topicsTotal = 0 }: Props = $props();

  const TOPICS = 8;
  const RH = 12;
  const HEAD = 16;
  const GAP = 6;
  const TOP = 22;
  // The steps of the scale of the lag in time, on scale A of the heatmaps (green to red).
  const TIER = ['var(--hm-a0)', 'var(--hm-a12)', 'var(--hm-a22)', 'var(--hm-a31)', 'var(--hm-a39)'];
  const NEUTRAL = 'var(--surface-2)';

  // The most behind topics, by the lag of the positions the group holds on them.
  const topicOrder = $derived.by(() => {
    const sum = new Map<string, number>();
    for (const p of positions) sum.set(p.topic, (sum.get(p.topic) ?? 0) + (p.lag ?? 0));
    return [...sum.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0])).map(([k]) => k);
  });
  const shownTopics = $derived(topicOrder.slice(0, TOPICS));
  const topicsKey = $derived(shownTopics.join('\u0000'));

  let grids = $state.raw<Map<string, LagGrid>>(new Map());
  let loading = $state(true);
  let failed = $state(false);

  $effect(() => {
    const [c, g, d, f, s, n, key] = [cluster, name, at, from, step, cols, topicsKey];
    const list = key ? key.split('\u0000') : [];
    const ctl = new AbortController();
    if (!list.length) {
      grids = new Map();
      loading = false;
      failed = false;
      return;
    }
    loading = true;
    failed = false;
    const period = { from: f * 1000, to: (f + s * n) * 1000, cols: n, rates: 'read' as const };
    Promise.all(list.map((tp) => api.lagGrid(c, g, tp, d, ctl.signal, period)))
      .then((got) => {
        grids = new Map(got.map((r) => [r.topic, r]));
        loading = false;
      })
      .catch(() => {
        if (ctl.signal.aborted) return;
        grids = new Map();
        failed = true;
        loading = false;
      });
    return () => ctl.abort();
  });

  interface Cell {
    cells: (number | null)[];
    sec: number | null;
  }
  /** The seconds of lag per cell: the lag over the read rate of one partition of the topic (the usual of the group shared by what it reads of it). */
  const convert = $derived.by(() => {
    const total = positions.length || 1;
    const out = new Map<string, { rate: number | null }>();
    for (const [tp, gr] of grids) {
      const held = positions.filter((p) => p.topic === tp).length;
      const ref = readRef({ usual, share: held / total, period: gr.read_rate });
      out.set(tp, { rate: ref && gr.partitions > 0 ? ref.rate / gr.partitions : null });
    }
    return out;
  });
  const noRate = $derived([...convert.values()].some((c) => c.rate == null));

  const cellsOf = (p: Position): Cell | null => {
    const row = grids.get(p.topic)?.rows?.find((r) => r.partition === p.partition);
    if (!row) return null;
    const rate = convert.get(p.topic)?.rate ?? null;
    let last: number | null = null;
    for (let i = row.cells.length - 1; i >= 0; i--) if (row.cells[i] != null) { last = row.cells[i]; break; }
    return { cells: row.cells, sec: last == null ? null : lagSeconds(last, rate) };
  };

  const layout = $derived.by(() => {
    const pos = positions.filter((p) => shownTopics.includes(p.topic));
    const groups = groupPositions(pos, by, ctx, axes?.axes.find((a) => a.axis === by));
    const multi = shownTopics.length > 1;
    let y = TOP;
    let rows = 0;
    let dropped = 0;
    const out: { key: string; label: string; n: number; share: number | null; y: number; rows: { y: number; topic: string; text: string; cell: Cell }[] }[] = [];
    for (const g of groups) {
      const sorted = [...g.positions].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0));
      const kept: { p: Position; cell: Cell }[] = [];
      for (const p of sorted) {
        const cell = cellsOf(p);
        if (!cell || rows >= MAX_ROWS) {
          dropped++;
          continue;
        }
        rows++;
        kept.push({ p, cell });
      }
      if (!kept.length) continue;
      const v = axes?.axes.find((a) => a.axis === by)?.values.find((x) => x.key === g.key);
      const head = y;
      y += HEAD;
      const rs = kept.map(({ p, cell }) => {
        const r = { y, topic: p.topic, text: `${multi ? `${p.topic}/` : ''}p${p.partition}${cell.sec != null && cell.sec > 0 ? ` · ${duration(cell.sec * 1000)}` : ''}`, cell };
        y += RH;
        return r;
      });
      out.push({ key: g.key, label: g.label || t(unowned(g.positions) ? 'group.map.axis.noMember' : 'group.trajectory.heat.noValue'), n: g.positions.length, share: v ? v.share * 100 : null, y: head, rows: rs });
      y += GAP;
    }
    return { groups: out, height: y, dropped };
  });

  const cw = $derived(winW / cols);
  const colorOf = (v: number | null, tp: string): string => {
    if (v == null) return NEUTRAL;
    if (v === 0) return TIER[0];
    const k = lagTier(lagSeconds(v, convert.get(tp)?.rate ?? null));
    return k == null ? NEUTRAL : TIER[k];
  };
  // The topics of the group (all of them, whatever the page of positions loaded), not those of the page.
  const moreTopics = $derived(Math.max(topicOrder.length, topicsTotal) - shownTopics.length);
  const readMode = $derived(axes?.mode === 'read');
</script>

<div class="th" data-testid="group-trajectory-heat">
  {#if loading && !grids.size}
    <p class="note" data-testid="group-trajectory-heat-loading">{t('group.trajectory.heat.loading')}</p>
  {:else if failed}
    <p class="note err" data-testid="group-trajectory-heat-error">{t('group.trajectory.heat.error')}</p>
  {:else if !layout.groups.length}
    <p class="note" data-testid="group-trajectory-heat-empty">{t('group.trajectory.heat.empty')}</p>
  {:else}
    <svg viewBox={`0 0 ${width} ${layout.height + 4}`} role="img" aria-label={t('group.trajectory.heat.title')}>
      <defs>
        <linearGradient id="th-sheen" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#fff" stop-opacity=".34" /><stop offset=".45" stop-color="#fff" stop-opacity=".06" /><stop offset="1" stop-color="#000" stop-opacity=".10" /></linearGradient>
      </defs>
      <text x={x0} y={TOP - 8} class="ln">{t('group.trajectory.heat.title')}</text>
      <text x={x0 + 150} y={TOP - 8} class="lns">{t('group.trajectory.heat.sub', { axis: t(`group.axes.${by}` as Key) })}</text>
      {#each layout.groups as g (g.key)}
        <text x={x0} y={g.y + 11} class="gk" data-testid="group-trajectory-heat-group" data-key={g.key}>
          {g.label}<tspan class="gs"> · {g.share != null ? t(readMode ? 'group.trajectory.heat.groupRead' : 'group.trajectory.heat.group', { n: g.n, share: pct(g.share) }) : `${g.n} part.`}</tspan>
        </text>
        {#each g.rows as r (r.y)}
          {#each r.cell.cells as v, i (i)}
            <rect x={x0 + i * cw} y={r.y} width={Math.max(1, cw - 0.6)} height={RH - 1} fill={colorOf(v, r.topic)} />
          {/each}
          <rect x={x0} y={r.y} width={winW} height={RH - 1} fill="url(#th-sheen)" />
          <text x={x0 + winW + 6} y={r.y + RH - 3} class="ax">{r.text}</text>
        {/each}
      {/each}
    </svg>
    {#if noRate}<p class="note">{t('group.trajectory.heat.noRate')}</p>{/if}
    {#if moreTopics > 0}<p class="note" data-testid="group-trajectory-heat-more-topics">{t('group.trajectory.heat.moreTopics', { n: moreTopics })}</p>{/if}
    {#if layout.dropped > 0}<p class="note" data-testid="group-trajectory-heat-more-rows">{t('group.trajectory.heat.moreRows', { n: layout.dropped })}</p>{/if}
  {/if}
</div>

<style>
  svg {
    width: 100%;
    height: auto;
    display: block;
  }
  .note {
    color: var(--muted);
    font-size: var(--t2);
    margin: 0;
  }
  .err {
    color: var(--bad);
  }
  .ln {
    font-size: var(--t1);
    font-weight: 600;
    fill: currentColor;
  }
  .lns,
  .ax,
  .gs {
    font-size: var(--t1);
    fill: var(--muted);
  }
  .gk {
    font-size: var(--t1);
    font-weight: 600;
    fill: var(--text);
  }
</style>
