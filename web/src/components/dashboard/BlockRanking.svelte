<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `ranking`: one rank curve per object, rank 1 on top; smoothed, in a gradient (never a flat fill), broken where the rank
  // is unknown (never joined across a gap). The name sits at the last known rank, on the right.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { fitMiddle } from '../../lib/fitText';
  import { locale } from '../../lib/format';
  import { hourWhen } from '../../lib/heat';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `rk${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state('ui-monospace, monospace');
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const FONT = 12; // the smallest size of the charter
  const AXIS_H = 18;
  const PAD = 8;
  const SERIES = 8;
  const font = $derived(`${FONT}px ${mono}`);
  const rk = $derived(data.ranking);
  const rows = $derived(rk?.rows ?? []);
  const cols = $derived(rows.reduce((n, r) => Math.max(n, r.ranks.length), 0));
  const maxRank = $derived(rows.reduce((n, r) => r.ranks.reduce<number>((m, v) => (v == null ? m : Math.max(m, v)), n), 1));
  const known = $derived(rows.some((r) => r.ranks.some((v) => v != null)));
  // At the smallest size the curves lose their names and their legend.
  const small = $derived(h > 0 && (h < 130 || w < 240));
  const nameW = $derived(small ? 0 : Math.min(Math.round(w / 3), 170));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(rk?.unit ?? data.unit));
  const X0 = 22;
  const X1 = $derived(Math.max(X0 + 1, w - nameW - 12));
  let tip = $state<{ x: number; y: number; text: string } | null>(null);
  const hover = (e: PointerEvent, name: string, ranks: (number | null)[], values: (number | null)[]) => {
    const r = (e.currentTarget as Element).closest('svg')!.getBoundingClientRect();
    const px = e.clientX - r.left;
    const i = Math.min(cols - 1, Math.max(0, Math.round(((px - X0) / Math.max(1, X1 - X0)) * Math.max(1, cols - 1))));
    const rank = ranks[i];
    const v = values[i];
    const text = `${objectLabel(name)} · ${t('dashboard.ranking.rank', { n: rank == null ? t('dashboard.ranking.unknown') : String(rank) })} · ${v == null ? t('dashboard.ranking.unknown') : figure(v, unit)} · ${hourWhen(rk?.from ?? 0, rk?.step ?? 3600, i)}`;
    tip = { x: px, y: e.clientY - r.top, text };
  };
  const top = PAD;
  const bodyH = $derived(Math.max(1, h - AXIS_H - PAD));
  const xOf = (i: number) => (cols > 1 ? X0 + (i * (X1 - X0)) / (cols - 1) : X0);
  const yOf = (r: number) => top + (maxRank > 1 ? ((r - 1) * (bodyH - PAD)) / (maxRank - 1) : 0);
  const num = (n: number) => Math.round(n * 10) / 10;

  // One path per run of known ranks: cubic steps with horizontal tangents, so the curve is smooth and never overshoots a rank.
  const curves = $derived.by(() => {
    if (!known || cols === 0) return [];
    return rows.map((r, k) => {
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
      return { name: r.name, ranks: r.ranks, values: r.values, color: `var(--series-${(k % SERIES) + 1})`, runs, dots, last, lastRank, lx: last >= 0 ? xOf(last) : 0, ly: last >= 0 ? yOf(lastRank) : 0, g: `${uid}-${k}` };
    });
  });
  // Two names at the same last rank and the same last column would overlap: the later one drops one line.
  const labelY = (k: number) => {
    const c = curves[k];
    let n = 0;
    for (let j = 0; j < k; j++) if (curves[j].last >= 0 && curves[j].last === c.last && curves[j].lastRank === c.lastRank) n++;
    return c.ly + 4 + n * (FONT + 1);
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
    const wide = (tk: (typeof all)[number]) => tk.text.length * 7.3;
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
            {#each curves as c}
              <linearGradient id={c.g} gradientUnits="userSpaceOnUse" x1={X0} y1="0" x2={X1} y2="0">
                <stop offset="0" style="stop-color: {c.color}; stop-opacity: 0.3" />
                <stop offset="1" style="stop-color: {c.color}; stop-opacity: 1" />
              </linearGradient>
            {/each}
          </defs>
          {#each rankTicks as r}
            <line class="grid" x1={X0} x2={X1} y1={yOf(r)} y2={yOf(r)} />
            <text class="name" x={X0 - 6} y={yOf(r) + 4} font-size={FONT} font-family={mono} text-anchor="end">{r}</text>
          {/each}
          {#each curves as c, k}
            {#snippet row()}
            <g data-testid="ranking-row" data-name={c.name} aria-label={objectLabel(c.name)}>
              {#each c.runs as d}
                <path {d} fill="none" stroke="url(#{c.g})" stroke-width="3" stroke-linejoin="round" stroke-linecap="round" />
                <path class="hit" role="presentation" {d} fill="none" stroke="transparent" stroke-width="14" onpointermove={(e) => hover(e, c.name, c.ranks, c.values)} onpointerleave={() => (tip = null)} />
              {/each}
              {#each c.dots as p}
                <circle cx={p.x} cy={p.y} r="3" style="fill: {c.color}" />
              {/each}
              {#if c.last >= 0}
                <circle cx={c.lx} cy={c.ly} r="4.5" style="fill: {c.color}; stroke: var(--panel)" stroke-width="2" />
                {#if !small}<text class="label" x={c.lx + 10} y={labelY(k)} font-size={FONT} font-family={mono}>{fitMiddle(objectLabel(c.name), Math.max(20, w - c.lx - 14), font)}</text>{/if}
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
            <text class="name" x={tk.x} y={h - 3} font-size={FONT} font-family={mono} text-anchor={tk.anchor}>{tk.text}</text>
          {/each}
        </svg>
        {#if tip}<span class="tip" data-testid="ranking-tip" style:left="{Math.min(tip.x + 10, Math.max(0, w - 240))}px" style:top="{Math.max(0, tip.y - 28)}px">{tip.text}</span>{/if}
      {/if}
    </div>
    {#if !small}<p class="note" data-testid="ranking-legend">{per}</p>{/if}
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
    font-family: var(--mono);
  }
  .label {
    fill: var(--text);
    font-family: var(--mono);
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
  .tip {
    position: absolute;
    pointer-events: none;
    max-width: 300px;
    padding: var(--s1) var(--s2);
    font-family: var(--mono);
    font-size: var(--t1);
    color: var(--text);
    background: var(--surface);
    border: 1px solid color-mix(in srgb, var(--muted) 40%, transparent);
    border-radius: var(--r1);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .note {
    margin: 0;
    padding-top: var(--s1);
    font-size: var(--t1);
    line-height: 1.3;
    color: var(--muted);
  }
</style>
