<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `ranking`: one rank curve per object, rank 1 on top, broken where the rank is unknown (never joined across a gap). Thin grey
  // lines; those that rose, or fell two ranks or more, between the start and the end of the window are in the colour of the measure, their
  // name in bold; those only pushed down one rank are a stronger grey. The name sits at the last known rank, on the right, with the value of
  // now and the rank it had.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { locale } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { fewest, reading, span as dated, type ReadLine, type Reading } from '../../lib/readout';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `rk${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const FONT = 12; // the smallest size of the charter
  const AXIS_H = 18;
  const PAD = 8;
  const NAME = 13;
  const font = $derived(`${NAME}px ${face}`);
  const bold = $derived(`600 ${NAME}px ${face}`);
  const rk = $derived(data.ranking);
  const rows = $derived(rk?.rows ?? []);
  const cols = $derived(rows.reduce((n, r) => Math.max(n, r.ranks.length), 0));
  const maxRank = $derived(rows.reduce((n, r) => r.ranks.reduce<number>((m, v) => (v == null ? m : Math.max(m, v)), n), 1));
  const known = $derived(rows.some((r) => r.ranks.some((v) => v != null)));
  // At the smallest size the curves lose their names and their legend.
  const small = $derived(h > 0 && (h < 130 || w < 240));
  /** The first and the last known rank of a row, when they differ. */
  const wasOf = (ranks: (number | null)[]) => {
    const known = ranks.filter((v): v is number => v != null);
    return known.length > 1 && known[0] !== known[known.length - 1] ? known[0] : null;
  };
  const wasText = (n: number) => (n === 1 ? t('dashboard.ranking.wasFirst') : t('dashboard.ranking.was', { rank: n }));
  const movers = $derived(rows.filter((r) => wasOf(r.ranks) != null).length);
  /** Who really moved: rose, or fell two ranks or more. Being pushed down one rank is not a move of its own. */
  const stands = (ranks: (number | null)[]) => {
    const was = wasOf(ranks);
    const now = [...ranks].reverse().find((v) => v != null);
    return was != null && now != null && (now < was || now - was >= 2);
  };
  const said = (v: number | null | undefined) => {
    if (v == null) return '';
    if (unit === 'messages/s') return t('dashboard.ranking.rate', { v: figure(v, unit) });
    return unit === 'messages' ? tn('dashboard.ranking.messages', Math.round(v)) : figure(v, unit);
  };
  const small12 = $derived(`${FONT}px ${face}`);
  /** The width of a label, its value left out when `valued` is false. */
  const labelW = (r: (typeof rows)[number], valued: boolean) => {
    const was = wasOf(r.ranks);
    const value = valued ? said(r.values[cols - 1]) : '';
    return textWidth(objectLabel(r.name), stands(r.ranks) ? bold : font) + (value ? textWidth(value, small12) + 8 : 0) + (was == null ? 0 : textWidth(wasText(was), small12) + 8);
  };
  const need = (valued: boolean) => Math.ceil(Math.max(0, ...rows.map((r) => labelW(r, valued)))) + 16;
  // The values are written when every label holds with its own on six tenths of the width.
  const valued = $derived(!small && need(true) <= w * 0.6);
  // The column of the names fits the longest one with its old rank, half of the width at most.
  const nameW = $derived(small ? 0 : valued ? need(true) : Math.min(need(false), Math.round(w / 2)));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(rk?.unit ?? data.unit));
  const X0 = 22;
  const X1 = $derived(Math.max(X0 + 1, w - nameW - 12));
  // The bubble says every curve at the step under the pointer, the one of the row aimed at in bold.
  const gapX = $derived(cols > 1 ? (X1 - X0) / (cols - 1) : X1 - X0);
  function readAt(i: number, aimed: string): Reading {
    const lines = curves.map((c): ReadLine => {
      const rank = c.ranks[i];
      const v = c.values[i];
      const name = rank == null ? objectLabel(c.name) : `${objectLabel(c.name)} · ${t('dashboard.ranking.rank', { n: String(rank) })}`;
      return { key: c.name, colour: c.color, name, value: v == null ? null : figure(v, unit), rank: v ?? undefined, on: c.name === aimed };
    });
    return { when: dated(((rk?.from ?? 0) + i * (rk?.step ?? 3600)) * 1000, (rk?.step ?? 3600) * 1000), ...fewest(lines) };
  }
  const top = PAD;
  const bodyH = $derived(Math.max(1, h - AXIS_H - PAD));
  const xOf = (i: number) => (cols > 1 ? X0 + (i * (X1 - X0)) / (cols - 1) : X0);
  const yOf = (r: number) => top + (maxRank > 1 ? ((r - 1) * (bodyH - PAD)) / (maxRank - 1) : 0);
  const num = (n: number) => Math.round(n * 10) / 10;

  // One path per run of known ranks: cubic steps with horizontal tangents, so the curve is smooth and never overshoots a rank.
  const curves = $derived.by(() => {
    if (!known || cols === 0) return [];
    return rows.map((r) => {
      const runs: string[] = [];
      const dots: { x: number; y: number }[] = [];
      let d = '';
      let n = 0;
      let px = 0;
      let py = 0;
      const flush = () => {
        if (n === 1) dots.push({ x: px, y: py });
        if (d) runs.push(d);
        d = '';
        n = 0;
      };
      let last = -1;
      for (let i = 0; i < cols; i++) {
        const v = r.ranks[i];
        if (v == null) {
          flush();
          continue;
        }
        const x = xOf(i);
        const y = yOf(v);
        if (n === 0) d = `M${num(x)},${num(y)}`;
        else {
          const mx = (px + x) / 2;
          d += `C${num(mx)},${num(py)} ${num(mx)},${num(y)} ${num(x)},${num(y)}`;
        }
        px = x;
        py = y;
        n++;
        last = i;
      }
      flush();
      const lastRank = last >= 0 ? (r.ranks[last] as number) : 0;
      const was = wasOf(r.ranks);
      const value = [...r.values].reverse().find((v) => v != null) ?? undefined;
      const kind = stands(r.ranks) ? 'moved' : was == null ? 'still' : 'pushed';
      const color = kind === 'moved' ? paintOf(inkOf(block.measure), value).line : 'var(--muted)';
      return { name: r.name, ranks: r.ranks, values: r.values, was, kind, color, runs, dots, last, lastRank, lx: last >= 0 ? xOf(last) : 0, ly: last >= 0 ? yOf(lastRank) : 0, g: `${uid}-${rows.indexOf(r)}` };
    });
  });
  // Two names at the same last rank and the same last column would overlap: the later one drops one line.
  const labelY = (k: number) => {
    const c = curves[k];
    let n = 0;
    for (let j = 0; j < k; j++) if (curves[j].last >= 0 && curves[j].last === c.last && curves[j].lastRank === c.lastRank) n++;
    return c.ly + 4.5 + n * (NAME + 1);
  };
  // A rank label is written only when its line is tall enough; otherwise one rank in k, so that two labels never touch.
  const rankEvery = $derived(maxRank > 1 ? Math.max(1, Math.ceil((FONT + 2) / ((bodyH - PAD) / (maxRank - 1)))) : 1);
  const rankTicks = $derived(Array.from({ length: Math.min(maxRank, 10) }, (_, i) => i + 1).filter((r) => (r - 1) % rankEvery === 0));

  const say = (sec: number) => (sec >= 86400 ? t('dashboard.ranking.days', { n: (Math.round((sec / 86400) * 10) / 10).toLocaleString(locale(), { maximumFractionDigits: 1 }) }) : sec >= 3600 ? `${(Math.round((sec / 3600) * 10) / 10).toLocaleString(locale(), { maximumFractionDigits: 1 })} h` : `${Math.max(1, Math.round(sec / 60))} min`);
  const span = $derived(rk ? Math.max(0, cols - 1) * rk.step : 0);
  // A tick is kept only when it is at least its width + 8 px from the next kept one; "now" always stays, the others give way to it.
  const ticks = $derived.by(() => {
    const all = [
      { x: X0, anchor: 'start', text: t('dashboard.ranking.ago', { span: say(span) }) },
      { x: (X0 + X1) / 2, anchor: 'middle', text: t('dashboard.ranking.ago', { span: say(span / 2) }) },
      { x: X1, anchor: 'end', text: t('dashboard.ranking.now') },
    ] as const;
    const wide = (tk: (typeof all)[number]) => textWidth(tk.text, `${FONT}px ${face}`);
    const range = (tk: (typeof all)[number]) => (tk.anchor === 'start' ? [tk.x, tk.x + wide(tk)] : tk.anchor === 'end' ? [tk.x - wide(tk), tk.x] : [tk.x - wide(tk) / 2, tk.x + wide(tk) / 2]);
    const kept: (typeof all)[number][] = [all[2]];
    for (const tk of [all[1], all[0]]) {
      const [a, b] = range(tk);
      if (kept.every((k) => {
        const [c, d] = range(k);
        return b + 8 <= c || d + 8 <= a;
      })) kept.push(tk);
    }
    return kept;
  });
  const per = $derived(rk?.step && rk.step >= 86400 ? t('dashboard.ranking.perDay') : rk?.step && rk.step >= 21600 ? t('dashboard.ranking.per6h') : t('dashboard.ranking.perHour'));
</script>

<div class="wrap" data-testid="dashboard-ranking" data-block-form={block.form}>
  {#if rows.length === 0 || !known}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.ranking.empty')}</p>
  {:else}
    <div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.ranking.desc')}>
          <defs>
            {#each curves.filter((c) => c.kind === 'moved') as c}
              <linearGradient id={c.g} gradientUnits="userSpaceOnUse" x1={X0} y1="0" x2={X1} y2="0">
                <stop offset="0" style="stop-color: {c.color}; stop-opacity: 0.5" />
                <stop offset="1" style="stop-color: {c.color}; stop-opacity: 1" />
              </linearGradient>
            {/each}
          </defs>
          {#each rankTicks as r}
            <line class="grid" x1={X0} x2={X1} y1={yOf(r)} y2={yOf(r)} />
            <text class="name" x={X0 - 6} y={yOf(r) + 4} font-size={FONT} text-anchor="end">{r}</text>
          {/each}
          {#each curves as c, k}
            {#snippet row()}
            <g data-testid="ranking-row" class={c.kind} data-name={c.name} aria-label={objectLabel(c.name)} use:reading={{ n: cols, x0: X0 - gapX / 2, x1: X1 + gapX / 2, read: (i) => readAt(i, c.name) }}>
              {#each c.runs as d}
                <path {d} fill="none" stroke={c.kind === 'moved' ? `url(#${c.g})` : c.color} stroke-width={c.kind === 'moved' ? 3 : c.kind === 'pushed' ? 2 : 1.2} stroke-opacity={c.kind === 'moved' ? 1 : c.kind === 'pushed' ? 0.85 : 0.4} stroke-linejoin="round" stroke-linecap="round" data-curve={c.name} />
                <path class="hit" role="presentation" {d} fill="none" stroke="transparent" stroke-width="14" />
              {/each}
              {#each c.dots as p}
                <circle cx={p.x} cy={p.y} r="2.5" style="fill: {c.color}" />
              {/each}
              {#if c.last >= 0}
                <circle cx={c.lx} cy={c.ly} r={c.kind === 'moved' ? 4.5 : 3} style="fill: {c.color}; stroke: var(--panel)" stroke-width="1.5" />
                {#if !small}
                  {@const was = c.was == null ? '' : wasText(c.was)}
                  {@const now = valued ? said(c.values[cols - 1]) : ''}
                  {@const free = w - c.lx - 12 - (was ? textWidth(was, small12) + 8 : 0) - (now ? textWidth(now, small12) + 8 : 0)}
                  <text class="label" x={c.lx + 10} y={labelY(k)}>{fitMiddle(objectLabel(c.name), Math.max(20, free), c.kind === 'moved' ? bold : font)}{#if now}<tspan class="was" dx="8">{now}</tspan>{/if}{#if was}<tspan class="was" dx="8">{was}</tspan>{/if}<title>{[objectLabel(c.name), said(c.values[cols - 1]), was].filter(Boolean).join(' · ')}</title></text>
                {/if}
              {/if}
            </g>
            {/snippet}
            {#if cluster}
              <a href={objectPath(cluster, block.object, c.name)} aria-label={objectLabel(c.name)} data-testid="ranking-link">{@render row()}</a>
            {:else}
              {@render row()}
            {/if}
          {/each}
          <line class="axis" x1={X0} x2={X1} y1={h - AXIS_H} y2={h - AXIS_H} />
          {#each ticks as tk}
            <text class="name" x={tk.x} y={h - 3} font-size={FONT} text-anchor={tk.anchor}>{tk.text}</text>
          {/each}
        </svg>
      {/if}
    </div>
    {#if !small}<p class="note" data-testid="ranking-legend">{per} · {movers > 0 ? t('dashboard.ranking.moved') : t('dashboard.ranking.still', { span: say(span) })}</p>{/if}
  {/if}
</div>

<style>
  .wrap {
    display: flex;
    flex-direction: column;
    width: 100%;
    height: 100%;
    min-height: 0;
  }
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    display: block;
  }
  .name {
    fill: var(--muted);
    font-family: var(--font);
  }
  .label {
    fill: var(--muted);
    font-size: var(--t2);
  }
  .moved .label,
  .pushed .label {
    fill: var(--text);
  }
  .moved .label {
    font-weight: 600;
  }
  .label .was {
    fill: var(--muted);
    font-size: var(--t1);
    font-weight: 400;
  }
  .grid,
  .axis {
    stroke: var(--muted);
    stroke-opacity: 0.25;
  }
  .hit {
    cursor: pointer;
    pointer-events: stroke;
  }
  .note {
    margin: 0;
    padding-top: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
</style>
