<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `waterfall`: a cascade from the total at the start of the window to the total at its end, one step per child
  // (warm when it rises, cold when it falls), each step starting where the previous one stopped. Gradients, never a flat fill.
  // The axis is cut under the smallest level when the steps would otherwise be thin, and the cut is said.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { insideAnchor } from '../../lib/dashboardLabels';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `wf${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let mono = $state('ui-monospace, monospace');
  $effect(() => {
    if (box) mono = getComputedStyle(box).getPropertyValue('--mono').trim() || mono;
  });
  const FONT = 12; // the smallest size of the charter
  const TOP = 18;
  const NAMES_H = 20;
  const AXIS_W = 56;
  const font = $derived(`${FONT}px ${mono}`);
  const wf = $derived(data.waterfall);
  const unit = $derived(chartUnit(wf?.unit ?? data.unit));
  const empty = $derived(!wf || wf.start == null || wf.end == null);

  type Bar = { kind: 'total' | 'up' | 'down'; name: string; text: string; from: number; to: number; obj?: string; share?: number };
  const bars = $derived.by((): Bar[] => {
    if (!wf || wf.start == null || wf.end == null) return [];
    const signed = (d: number) => `${d > 0 ? '+' : d < 0 ? '−' : ''}${figure(Math.abs(d), unit)}`;
    const out: Bar[] = [{ kind: 'total', name: t('dashboard.waterfall.ago', { span: t(`dashboard.window.${block.window}`) }), text: figure(wf.start, unit), from: 0, to: wf.start }];
    let level = wf.start;
    const sum = wf.steps.reduce((n, s) => n + Math.abs(s.delta), 0) + (wf.others > 0 ? Math.abs(wf.others_delta) : 0);
    const step = (name: string, d: number, obj?: string) => {
      out.push({ kind: d >= 0 ? 'up' : 'down', name, text: signed(d), from: level, to: level + d, obj, share: sum > 0 ? Math.round((Math.abs(d) / sum) * 100) : undefined });
      level += d;
    };
    for (const s of wf.steps) step(objectLabel(s.name), s.delta, s.name);
    if (wf.others > 0) step(t('dashboard.waterfall.others', { n: wf.others }), wf.others_delta);
    out.push({ kind: 'total', name: t('dashboard.waterfall.now'), text: figure(wf.end, unit), from: 0, to: wf.end });
    return out;
  });

  // The span of the axis: cut under the smallest level when every level is far above zero.
  const span = $derived.by(() => {
    const levels = bars.flatMap((b) => (b.kind === 'total' ? [b.to] : [b.from, b.to]));
    if (levels.length === 0) return { lo: 0, hi: 1, cut: false };
    const hi = Math.max(...levels);
    const low = Math.min(...levels);
    const cut = low > 0 && low > hi * 0.25;
    const lo = cut ? Math.max(0, low - Math.max(hi - low, hi * 0.05) * 0.5) : Math.min(0, low);
    return { lo, hi: hi > lo ? hi : lo + 1, cut };
  });

  const plotH = $derived(Math.max(0, h - TOP - NAMES_H));
  // The axis widens when it is cut, so that its note, in the monospaced face, holds whole beside it.
  const cutNote = $derived(t('dashboard.waterfall.cut'));
  const X0 = $derived(span.cut ? Math.max(AXIS_W, Math.ceil(cutNote.length * FONT * 0.62) + 10) : AXIS_W);
  const cw = $derived(bars.length > 0 ? Math.max(1, (w - X0 - 4) / bars.length) : 0);
  const bw = $derived(Math.max(4, cw * 0.62));
  const y = (v: number) => TOP + plotH - ((v - span.lo) / (span.hi - span.lo)) * plotH;
  const num = (n: number) => Math.round(n * 10) / 10;
  const ticks = $derived([span.lo, (span.lo + span.hi) / 2, span.hi]);
  // At the smallest size the delta labels give way when a column is too narrow for them.
  const small = $derived(h > 0 && (h < 130 || w < 240));
  const room = $derived(cw >= 44 && !small);
  const cluster = $derived(block.clusters[0] ?? '');
  let tip = $state<{ x: number; y: number; text: string } | null>(null);
  const hover = (e: PointerEvent, b: Bar) => {
    const r = (e.currentTarget as Element).closest('svg')!.getBoundingClientRect();
    const part = b.share != null ? ` · ${b.share} %` : '';
    tip = { x: e.clientX - r.left, y: e.clientY - r.top, text: `${b.name} · ${b.text}${part}` };
  };

  const total = $derived.by(() => {
    if (!wf || wf.start == null || wf.end == null) return '';
    const diff = wf.end - wf.start;
    const pct = wf.start !== 0 ? `${diff > 0 ? '+' : diff < 0 ? '−' : ''}${Math.round(Math.abs(diff / wf.start) * 100)} %` : `${diff >= 0 ? '+' : '−'}${figure(Math.abs(diff), unit)}`;
    let text = t('dashboard.waterfall.total', { pct, span: t(`dashboard.window.${block.window}`) });
    const big = wf.steps.reduce<{ name: string; delta: number } | null>((m, s) => (m === null || Math.abs(s.delta) > Math.abs(m.delta) ? s : m), null);
    const moved = wf.steps.reduce((n, s) => n + Math.abs(s.delta), 0) + (wf.others > 0 ? Math.abs(wf.others_delta) : 0);
    // The same share as the hover of a step: of all that moved, up or down, so it stays within 100 %.
    if (big && moved > 0) text += t('dashboard.waterfall.share', { share: Math.round((Math.abs(big.delta) / moved) * 100), name: objectLabel(big.name) });
    return text;
  });
</script>

<div class="wrap" data-testid="dashboard-waterfall" data-block-form={block.form}>
  {#if empty}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.waterfall.empty')}</p>
  {:else}
    <p class="total" data-testid="waterfall-total">{total}</p>
    <div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
      {#if w > 0 && h > 0}
        <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.waterfall.desc')}>
          <defs>
            {#each [['total', 'var(--series-1)'], ['up', 'var(--bad)'], ['down', 'var(--series-4)']] as [k, c]}
              <linearGradient id="{uid}-{k}" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style="stop-color: {c}; stop-opacity: 0.95" />
                <stop offset="1" style="stop-color: {c}; stop-opacity: 0.45" />
              </linearGradient>
            {/each}
          </defs>
          {#each ticks as v}
            <line class="grid" x1={X0} x2={w - 4} y1={y(v)} y2={y(v)} />
            <text class="name" x={X0 - 6} y={y(v) + 4} font-size={FONT} font-family={mono} text-anchor="end">{figure(v, unit)}</text>
          {/each}
          {#if span.cut}
            <text class="name" x={X0 - 6} y={y(span.lo) + 4 + FONT} font-size={FONT} font-family={mono} text-anchor="end" data-testid="waterfall-cut">{cutNote}</text>
          {/if}
          {#each bars as b, i}
            {@const x = X0 + i * cw + (cw - bw) / 2}
            {@const top = y(Math.max(b.from, b.to))}
            {@const bot = y(Math.max(span.lo, Math.min(b.from, b.to)))}
            {#if i > 0}
              {@const prev = bars[i - 1]}
              <line class="link" x1={X0 + (i - 1) * cw + (cw + bw) / 2} x2={x} y1={y(prev.to)} y2={y(prev.to)} />
            {/if}
            {#snippet bar()}
            <g data-testid="waterfall-bar" data-kind={b.kind} data-name={b.name} role="presentation" onpointermove={(e) => hover(e, b)} onpointerleave={() => (tip = null)}>
              <rect {x} y={num(top)} width={num(bw)} height={num(Math.max(2, bot - top))} rx="3" fill="url(#{uid}-{b.kind})" />
              <line class="edge" x1={x} x2={x + bw} y1={num(y(b.to))} y2={num(y(b.to))} />
              {#if b.kind === 'total' && span.cut}
                <path class="cutmark" d="M{num(x)},{num(bot - 10)}l{num(bw / 3)},-4l{num(bw / 3)},8l{num(bw / 3)},-4" />
              {/if}
              {#if room || b.kind === 'total'}
                {@const v = insideAnchor(x + bw / 2, textWidth(b.text, font), w)}
                <text class="val" x={num(v.x)} y={num(Math.max(FONT, y(Math.max(b.from, b.to)) - 5))} font-size={FONT} font-family={mono} text-anchor={v.anchor}>{b.text}</text>
              {/if}
              <text class="name" x={X0 + i * cw + cw / 2} y={h - 5} font-size={FONT} font-family={mono} text-anchor="middle">{fitMiddle(b.name, cw - 4, font)}</text>
              <rect class="hit" role="presentation" x={X0 + i * cw} y={TOP} width={cw} height={plotH + NAMES_H} />
            </g>
            {/snippet}
            {#if cluster && b.obj && wf}
              <a href={objectPath(cluster, wf.child, b.obj)} data-testid="waterfall-link" data-name={b.obj}>{@render bar()}</a>
            {:else}
              {@render bar()}
            {/if}
          {/each}
        </svg>
        {#if tip}<span class="tip" data-testid="waterfall-tip" style:left="{Math.min(tip.x + 10, Math.max(0, w - 200))}px" style:top="{Math.max(0, tip.y - 28)}px">{tip.text}</span>{/if}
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
  .total {
    margin: 0;
    padding-bottom: var(--s1);
    font-family: var(--mono);
    font-size: var(--t1);
    color: var(--text);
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
  .val {
    fill: var(--text);
    font-family: var(--mono);
  }
  .grid,
  .link {
    stroke: var(--muted);
    stroke-opacity: 0.3;
  }
  .edge {
    stroke: var(--text);
    stroke-opacity: 0.35;
  }
  .hit {
    fill: transparent;
  }
  a .hit {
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
  .cutmark {
    fill: none;
    stroke: var(--surface);
    stroke-width: 2;
  }
</style>
