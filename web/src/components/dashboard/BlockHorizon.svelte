<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `horizon`: one thin row per object; its curve is folded in three layers of a third of the peak of its own row (from zero to
  // its largest absolute value, written at the end of the row), superposed and ever more solid (gradients, never a flat fill), so thirty
  // curves read on the height of three. A negative value takes a cold tint, an unknown
  // column stays empty (not zero).
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { hourWhen } from '../../lib/heat';
  import { wrapWords } from '../../lib/wrapWords';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `hz${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state('ui-monospace, monospace');
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const FONT = 12; // the smallest size of the charter
  const AXIS_H = 18;
  const GAP = 2;
  const LAYERS = 3;
  const font = $derived(`${FONT}px ${mono}`);
  const hz = $derived(data.horizon);
  const rows = $derived(hz?.rows ?? []);
  const cols = $derived(rows.reduce((n, r) => Math.max(n, r.values.length), 0));
  // At the smallest size the rows lose their legend and their names are cut shorter.
  const small = $derived(h > 0 && (h < 130 || w < 240));
  const nameW = $derived(Math.min(Math.round(w / (small ? 4 : 3)), small ? 80 : 140));
  const cluster = $derived(block.clusters[0] ?? '');
  const unit = $derived(chartUnit(hz?.unit ?? data.unit));
  let tip = $state<{ x: number; y: number; text: string } | null>(null);
  const hover = (e: PointerEvent, name: string, values: (number | null)[]) => {
    if (cols <= 0 || cw <= 0) return;
    const r = (e.currentTarget as Element).closest('svg')!.getBoundingClientRect();
    const px = e.clientX - r.left;
    const i = Math.min(cols - 1, Math.max(0, Math.floor((px - X0) / cw)));
    const v = values[i];
    const text = `${objectLabel(name)} · ${v == null ? t('dashboard.horizon.unknown') : figure(v, unit)} · ${hourWhen(hz?.from ?? 0, hz?.step ?? 3600, i)}`;
    tip = { x: px, y: e.clientY - r.top, text };
  };
  // The legend is written in the drawing, under the axis: its lines are measured first and their room is taken from the rows.
  const LINE = FONT + 3;
  const legendLines = $derived(small || w <= 0 ? [] : wrapWords(t('dashboard.horizon.legend'), Math.max(1, w - 4), (s) => textWidth(s, font)));
  const legendH = $derived(legendLines.length > 0 ? legendLines.length * LINE + 4 : 0);
  const TOP = FONT; // room above the first row for its name
  const X0 = $derived(nameW + 8);
  const X1 = $derived(Math.max(X0 + 1, w - 4));
  const bodyH = $derived(Math.max(0, h - AXIS_H - legendH - TOP));
  const rowH = $derived(rows.length > 0 ? bodyH / rows.length : 0);
  const rh = $derived(Math.max(1, rowH - GAP));
  // A name is written only when its row is tall enough; otherwise one row in k, so that two names never touch.
  const nameEvery = $derived(rowH > 0 ? Math.max(1, Math.ceil((FONT + 2) / rowH)) : 1);
  const cw = $derived(cols > 0 ? (X1 - X0) / cols : 0);

  // The span of the window, said in hours (or minutes under an hour).
  const say = (sec: number) => (sec >= 3600 ? `${Math.round((sec / 3600) * 10) / 10} h` : `${Math.max(1, Math.round(sec / 60))} min`);
  const span = $derived(hz ? cols * hz.step : 0);
  const num = (n: number) => Math.round(n * 10) / 10;

  // The stepped area of one layer of one sign in one row: one closed shape per run of columns that reach the layer.
  const area = (values: (number | null)[], layer: number, sign: 1 | -1, base: number, third: number): string => {
    let d = '';
    let run = -1;
    const close = (end: number) => {
      d += `L${num(X0 + end * cw)},${num(base)}Z`;
      run = -1;
    };
    for (let i = 0; i < cols; i++) {
      const v = values[i];
      const k = v == null || v * sign <= 0 ? 0 : Math.min(Math.max((v * sign - layer * third) / third, 0), 1);
      if (k <= 0) {
        if (run >= 0) close(i);
        continue;
      }
      const y = num(base - k * rh);
      if (run < 0) {
        d += `M${num(X0 + i * cw)},${num(base)}L${num(X0 + i * cw)},${y}`;
        run = i;
      } else d += `L${num(X0 + i * cw)},${y}`;
      d += `L${num(X0 + (i + 1) * cw)},${y}`;
    }
    if (run >= 0) close(cols);
    return d;
  };
  const shapes = $derived(
    cw > 0
      ? rows.map((r, i) => {
          const peak = r.values.reduce<number>((m, v) => (v == null ? m : Math.max(m, Math.abs(v))), 0);
          const third = peak / LAYERS;
          const base = i * rowH + GAP / 2 + rh;
          const out: { sign: 'pos' | 'neg'; layer: number; d: string }[] = [];
          if (third > 0)
            for (const [sign, key] of [[1, 'pos'], [-1, 'neg']] as const)
              for (let l = 0; l < LAYERS; l++) {
                const d = area(r.values, l, sign, base, third);
                if (d) out.push({ sign: key, layer: l, d });
              }
          // the text stays inside its own row: never above its top
          return { name: r.name, y: i * rowH, base, out, peak, ty: Math.max(i * rowH + FONT - 2, base - Math.max(0, (rh - FONT) / 2) - 1) };
        })
      : [],
  );
  const known = $derived(rows.some((r) => r.values.some((v) => v != null && v !== 0)));
  const ticks = $derived(
    [
      { x: X0, anchor: 'start', text: t('dashboard.horizon.ago', { span: say(span) }) },
      { x: (X0 + X1) / 2, anchor: 'middle', text: t('dashboard.horizon.ago', { span: say(span / 2) }) },
      { x: X1, anchor: 'end', text: t('dashboard.horizon.now') },
    ] as const,
  );
</script>

<div class="wrap" data-testid="dashboard-horizon" data-block-form={block.form}>
  {#if rows.length === 0 || !known}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.horizon.empty')}</p>
  {:else}
    <div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.horizon.legend')}>
          <defs>
            {#each [['pos', 'var(--series-1)'], ['neg', 'var(--series-4)']] as [k, c]}
              {#each [0, 1, 2] as l}
                <linearGradient id="{uid}-{k}{l}" x1="0" y1="0" x2="0" y2="1">
                  <stop offset="0" style="stop-color: {c}; stop-opacity: {0.28 + l * 0.22}" />
                  <stop offset="1" style="stop-color: {c}; stop-opacity: {0.55 + l * 0.22}" />
                </linearGradient>
              {/each}
            {/each}
          </defs>
          <g transform="translate(0 {TOP})">
          {#each shapes as r, i}
            {#if i > 0}<line class="sep" x1="0" x2={w} y1={r.y} y2={r.y} />{/if}
            {#if i % nameEvery === 0}<text class="name" x="2" y={r.ty} font-size={FONT} font-family={mono}>{fitMiddle(objectLabel(r.name), nameW, font)}</text>{/if}
            {#snippet row()}
              <g data-testid="horizon-row" data-name={r.name} aria-label={objectLabel(r.name)}>
                {#each r.out as s}
                  <path d={s.d} fill="url(#{uid}-{s.sign}{s.layer})" data-layer={s.layer} data-sign={s.sign} />
                {/each}
                <rect class="hit" role="presentation" x={X0} y={r.y} width={Math.max(0, X1 - X0)} height={rowH} onpointermove={(e) => hover(e, r.name, rows[i].values)} onpointerleave={() => (tip = null)} />
              </g>
            {/snippet}
            {#if cluster}
              <a href={objectPath(cluster, block.object, r.name)} aria-label={objectLabel(r.name)} data-testid="horizon-link">{@render row()}</a>
            {:else}
              {@render row()}
            {/if}
          {/each}
          <!-- the peaks are written after every band, so that no band covers them -->
          {#each shapes as r, i}
            {#if i % nameEvery === 0 && r.peak > 0}<text class="peak" x={X1 - 2} y={r.ty} font-size={FONT} font-family={mono} text-anchor="end" data-testid="horizon-peak">{figure(r.peak, unit)}</text>{/if}
          {/each}
          <line class="axis" x1={X0} x2={X1} y1={bodyH} y2={bodyH} />
          </g>
          {#each ticks as tk}
            <text class="name" x={tk.x} y={TOP + bodyH + FONT} font-size={FONT} font-family={mono} text-anchor={tk.anchor}>{tk.text}</text>
          {/each}
          {#if legendLines.length > 0}
            <text class="note" data-testid="horizon-legend" font-size={FONT} font-family={mono}>
              {#each legendLines as l, k}<tspan x="2" y={TOP + bodyH + AXIS_H + 2 + (k + 1) * LINE - 4}>{l}{k < legendLines.length - 1 ? ' ' : ''}</tspan>{/each}
            </text>
          {/if}
        </svg>
        {#if tip}<span class="tip" data-testid="horizon-tip" style:left="{Math.min(tip.x + 10, Math.max(0, w - 200))}px" style:top="{Math.max(0, tip.y - 28)}px">{tip.text}</span>{/if}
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
  .peak {
    fill: var(--text);
    font-family: var(--mono);
    stroke: var(--panel);
    stroke-width: 3px;
    paint-order: stroke;
    pointer-events: none;
  }
  .sep,
  .axis {
    stroke: var(--muted);
    stroke-opacity: 0.3;
  }
  .hit {
    fill: transparent;
    cursor: pointer;
  }
  .tip {
    position: absolute;
    pointer-events: none;
    max-width: 260px;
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
