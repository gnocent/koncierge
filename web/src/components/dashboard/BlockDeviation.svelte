<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `deviation`: one row per object, one cell per step. A cell above its usual range is warm, below it cold, the more so as
  // it is far from the range (gradients, never a flat fill); within the range it is hatched, neutral; no point, an empty dotted cell.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { hourWhen } from '../../lib/heat';
  import { wrapWords } from '../../lib/wrapWords';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `dv${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state('ui-monospace, monospace');
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const FONT = 12;
  const GAP = 2;
  const LEVELS = 4;
  const font = $derived(`${FONT}px ${mono}`);
  const dv = $derived(data.deviation);
  const rows = $derived(dv?.rows ?? []);
  const cols = $derived(rows.reduce((n, r) => Math.max(n, r.cells.length), 0));
  const small = $derived(h > 0 && (h < 130 || w < 240));
  const nameW = $derived(small ? 0 : Math.min(Math.round(w / 3), 140));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(dv?.unit ?? data.unit));
  const X0 = $derived(nameW > 0 ? nameW + 8 : 2);
  const X1 = $derived(Math.max(X0 + 1, w - 2));
  // The legend is written in the drawing, under the rows: its lines are measured first and their room is taken from the rows.
  const LINE = FONT + 3;
  const legendText = $derived(t('dashboard.deviation.legend') + (data.more > 0 ? ` · ${t('dashboard.deviation.more', { n: data.more })}` : ''));
  const legendLines = $derived(small || w <= 0 ? [] : wrapWords(legendText, Math.max(1, w - 4), (s) => textWidth(s, font)));
  const legendH = $derived(legendLines.length > 0 ? legendLines.length * LINE + 4 : 0);
  const bodyH = $derived(Math.max(0, h - legendH));
  const rowH = $derived(rows.length > 0 ? bodyH / rows.length : 0);
  const rh = $derived(Math.max(1, rowH - GAP));
  // A name is written only when its row is tall enough; otherwise one row in k, so that two names never touch.
  const nameEvery = $derived(rowH > 0 ? Math.max(1, Math.ceil((FONT + 2) / rowH)) : 1);
  const cw = $derived(cols > 0 ? (X1 - X0) / cols : 0);

  type Cell = NonNullable<typeof dv>['rows'][number]['cells'][number];
  // Intensity level 0..LEVELS-1 from the distance to the range, in widths of the range (or of the bound when it is a point).
  const level = (c: Cell): number => {
    if (c.v == null || c.lo == null || c.hi == null) return 0;
    const d = c.s === 'above' ? c.v - c.hi : c.lo - c.v;
    const scale = c.hi - c.lo > 0 ? c.hi - c.lo : Math.abs(c.hi) * 0.2 || 1;
    return Math.min(LEVELS - 1, Math.floor(Math.max(0, d / scale) * 2));
  };
  const fill = (c: Cell) => (c.s === 'in' ? `url(#${uid}-in)` : c.s === 'none' ? 'none' : `url(#${uid}-${c.s}${level(c)})`);

  let tip = $state<{ x: number; y: number; text: string } | null>(null);
  const hover = (e: PointerEvent, name: string, cells: Cell[]) => {
    if (cols <= 0 || cw <= 0) return;
    const r = (e.currentTarget as Element).closest('svg')!.getBoundingClientRect();
    const px = e.clientX - r.left;
    const i = Math.min(cols - 1, Math.max(0, Math.floor((px - X0) / cw)));
    const c = cells[i];
    const when = hourWhen(dv?.from ?? 0, dv?.step ?? 3600, i);
    const text =
      !c || c.v == null
        ? `${objectLabel(name)} · ${t('dashboard.noPoint')} · ${when}`
        : `${objectLabel(name)} · ${figure(c.v, unit)}${c.lo != null && c.hi != null ? ` (${t('dashboard.deviation.range', { lo: figure(c.lo, unit), hi: figure(c.hi, unit) })})` : ''} · ${when}`;
    tip = { x: px, y: e.clientY - r.top, text };
  };
</script>

<div class="wrap" data-testid="dashboard-deviation" data-block-form={block.form}>
  {#if rows.length === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.deviation.empty')}</p>
  {:else}
    <div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.deviation.legend')}>
          <defs>
            <pattern id="{uid}-in" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="5" stroke="var(--muted)" stroke-opacity="0.35" stroke-width="1" />
            </pattern>
            {#each [['above', 'var(--bad)'], ['below', 'var(--series-4)']] as [k, c]}
              {#each Array(LEVELS) as _, l}
                <linearGradient id="{uid}-{k}{l}" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0" style="stop-color: {c}; stop-opacity: {0.3 + l * 0.18}" />
                  <stop offset="1" style="stop-color: {c}; stop-opacity: {0.5 + l * 0.17}" />
                </linearGradient>
              {/each}
            {/each}
          </defs>
          {#each rows as r, i}
            {@const y = i * rowH + GAP / 2}
            {#if nameW > 0 && i % nameEvery === 0}
              {#snippet label()}
                <text class="name" x="2" y={Math.max(FONT, y + rh / 2 + FONT / 3)} font-size={FONT} font-family={mono}>{fitMiddle(objectLabel(r.name), nameW, font)}</text>
              {/snippet}
              {#if cluster}
                <a href={objectPath(cluster, block.object, r.name)} aria-label={objectLabel(r.name)} data-testid="deviation-link" data-name={r.name}>{@render label()}</a>
              {:else}
                {@render label()}
              {/if}
            {/if}
            <g data-testid="deviation-row" data-name={r.name} aria-label={objectLabel(r.name)}>
              {#each r.cells as c, j}
                <rect
                  data-testid="deviation-cell"
                  data-s={c.s}
                  class:empty={c.s === 'none'}
                  x={X0 + j * cw}
                  {y}
                  width={Math.max(1, cw - (cw > 4 ? 1 : 0))}
                  height={rh}
                  fill={fill(c)}
                />
              {/each}
              <rect class="hit" role="presentation" x={X0} y={i * rowH} width={Math.max(0, X1 - X0)} height={rowH} onpointermove={(e) => hover(e, r.name, r.cells)} onpointerleave={() => (tip = null)} />
            </g>
          {/each}
          {#if legendLines.length > 0}
            <text class="note" data-testid="deviation-legend" font-size={FONT} font-family={mono}>
              {#each legendLines as l, k}<tspan x="2" y={bodyH + 4 + (k + 1) * LINE - 4}>{l}{k < legendLines.length - 1 ? ' ' : ''}</tspan>{/each}
            </text>
          {/if}
        </svg>
        {#if tip}<span class="tip" data-testid="deviation-tip" style:left="{Math.min(tip.x + 10, Math.max(0, w - 200))}px" style:top="{Math.max(0, tip.y - 28)}px">{tip.text}</span>{/if}
      {/if}
    </div>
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
  .empty {
    stroke: var(--muted);
    stroke-opacity: 0.4;
    stroke-dasharray: 2 2;
  }
  .hit {
    fill: transparent;
    cursor: default;
  }
  .tip {
    position: absolute;
    pointer-events: none;
    max-width: 320px;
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
    fill: var(--muted);
    font-family: var(--mono);
  }
</style>
