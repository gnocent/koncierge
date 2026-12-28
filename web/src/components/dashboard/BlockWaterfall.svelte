<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `waterfall`: one line per cause, from the total at the start of the window to the total at its end, each bar starting where the
  // previous one stopped. The totals are pale, what is added is the same tint in full, what leaves is slate: a change is no fault.
  // The axis is cut under the smallest level when the steps would otherwise be thin, and the cut is said.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { t, tn } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `wf${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const FONT = 12; // the smallest size of the charter
  const NAME = 13;
  const AXIS_H = 20;
  const ROW_MIN = 14;
  const ROW_MAX = 30;
  const font = $derived(`${NAME}px ${face}`);
  const small = $derived(`${FONT}px ${face}`);
  const wf = $derived(data.waterfall);
  const unit = $derived(chartUnit(wf?.unit ?? data.unit));
  const empty = $derived(!wf || wf.start == null || wf.end == null);
  const line = $derived(paintOf(inkOf(block.measure)).line);
  /** All that moved, up or down: what a share is a part of. */
  const moves = (w: NonNullable<typeof wf>) => w.steps.reduce((n, s) => n + Math.abs(s.delta), 0) + (w.others > 0 ? Math.abs(w.others_delta) : 0) + Math.abs(w.rest ?? 0);
  type Bar = { kind: 'total' | 'up' | 'down'; name: string; text: string; from: number; to: number; obj?: string; share?: number };
  const bars = $derived.by((): Bar[] => {
    if (!wf || wf.start == null || wf.end == null) return [];
    const signed = (d: number) => `${d > 0 ? '+' : d < 0 ? '−' : ''}${figure(Math.abs(d), unit)}`;
    const out: Bar[] = [{ kind: 'total', name: t('dashboard.waterfall.ago', { span: t(`dashboard.window.${block.window}`) }), text: figure(wf.start, unit), from: 0, to: wf.start }];
    let level = wf.start;
    const sum = moves(wf);
    const step = (name: string, d: number, obj?: string) => {
      out.push({ kind: d >= 0 ? 'up' : 'down', name, text: signed(d), from: level, to: level + d, obj, share: sum > 0 ? Math.round((Math.abs(d) / sum) * 100) : undefined });
      level += d;
    };
    const room = h > 0 ? Math.floor((h - AXIS_H) / ROW_MIN) - 2 - (wf.rest ? 1 : 0) : wf.steps.length + 1;
    const fits = wf.steps.length + (wf.others > 0 ? 1 : 0) <= room;
    const kept = new Set(fits ? wf.steps : [...wf.steps].sort((a, z) => Math.abs(z.delta) - Math.abs(a.delta)).slice(0, Math.max(0, room - 1)));
    let others = wf.others;
    let othersDelta = wf.others_delta;
    for (const s of wf.steps) {
      if (kept.has(s)) step(objectLabel(s.name), s.delta, s.name);
      else {
        others++;
        othersDelta += s.delta;
      }
    }
    if (others > 0) step(tn('dashboard.waterfall.others', others), othersDelta);
    if (wf.rest && Math.abs(wf.rest) >= 1) step(t('dashboard.waterfall.rest'), wf.rest);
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

  const cutNote = $derived(t('dashboard.waterfall.cut'));
  const rowH = $derived(bars.length > 0 ? Math.min(ROW_MAX, (h - AXIS_H) / bars.length) : 0);
  const barH = $derived(Math.max(6, Math.min(16, rowH * 0.66)));
  const valW = $derived(Math.max(0, ...bars.map((b) => textWidth(b.text, font))) + 10);
  // The names are written whole while they leave a third of the width to the bars.
  const nameW = $derived(Math.min(Math.max(span.cut ? textWidth(cutNote, small) : 0, ...bars.map((b) => textWidth(b.name, font))) + 12, Math.max(60, w * 0.46)));
  const X0 = $derived(nameW);
  const X1 = $derived(Math.max(X0 + 10, w - valW));
  const x = (v: number) => X0 + ((Math.max(v, span.lo) - span.lo) / (span.hi - span.lo)) * (X1 - X0);
  const num = (n: number) => Math.round(n * 10) / 10;
  const bottom = $derived(rowH * bars.length);
  // Two figures that round to the same words are written once.
  const ticks = $derived.by(() => {
    const out: { v: number; text: string; anchor: 'start' | 'middle' | 'end' }[] = [];
    for (const [v, anchor] of [[span.lo, 'start'], [(span.lo + span.hi) / 2, 'middle'], [span.hi, 'end']] as const) {
      const text = figure(v, unit);
      if (!out.some((o) => o.text === text) && (anchor !== 'middle' || X1 - X0 > 240)) out.push({ v, text, anchor });
    }
    return out;
  });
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
    // Under one per cent the share says nothing (« +0 % » of what did grow): the amount does.
    const share = wf.start !== 0 ? Math.abs(diff / wf.start) * 100 : 0;
    const pct = diff === 0 ? '0 %' : `${diff > 0 ? '+' : '−'}${share >= 1 ? `${Math.round(share)} %` : figure(Math.abs(diff), unit)}`;
    let text = t('dashboard.waterfall.total', { pct, span: t(`dashboard.window.${block.window}`) });
    const big = wf.steps.reduce<{ name: string; delta: number } | null>((m, s) => (m === null || Math.abs(s.delta) > Math.abs(m.delta) ? s : m), null);
    const moved = moves(wf);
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
            {#each [['total', line, 0.22, 0.5], ['up', line, 0.7, 1], ['down', 'var(--rack-n)', 0.35, 0.65]] as [k, c, from, to]}
              <linearGradient id="{uid}-{k}" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" style="stop-color: {c}; stop-opacity: {from}" />
                <stop offset="1" style="stop-color: {c}; stop-opacity: {to}" />
              </linearGradient>
            {/each}
          </defs>
          {#each ticks as tk}
            <line class="grid" x1={x(tk.v)} x2={x(tk.v)} y1="0" y2={bottom} />
            <text class="scale" x={x(tk.v)} y={bottom + 14} text-anchor={tk.anchor}>{tk.text}</text>
          {/each}
          {#if span.cut}<text class="scale" x="2" y={bottom + 14} data-testid="waterfall-cut">{cutNote}</text>{/if}
          {#each bars as b, i}
            {@const mid = rowH * (i + 0.5)}
            {@const left = x(Math.min(b.from, b.to))}
            {@const right = x(Math.max(b.from, b.to))}
            {#if i > 0}
              <line class="link" x1={num(x(bars[i - 1].to))} x2={num(x(bars[i - 1].to))} y1={num(mid - rowH + barH / 2)} y2={num(mid - barH / 2)} />
            {/if}
            {#snippet bar()}
              <g data-testid="waterfall-bar" data-kind={b.kind} data-name={b.name} role="presentation" onpointermove={(e) => hover(e, b)} onpointerleave={() => (tip = null)}>
                <rect x={num(b.kind === 'down' ? Math.min(left, right - 2) : left)} y={num(mid - barH / 2)} width={num(Math.max(2, right - left))} height={num(barH)} rx="3" fill="url(#{uid}-{b.kind})" />
                {#if b.kind === 'total'}
                  <line x1={num(right)} x2={num(right)} y1={num(mid - barH / 2)} y2={num(mid + barH / 2)} style="stroke: {line}" stroke-width="2" />
                  {#if span.cut}<path class="cutmark" d="M{num(X0 + 12)},{num(mid - barH / 2 - 1)}l-4,{num(barH / 3 + 1)}l8,{num(barH / 3)}l-4,{num(barH / 3 + 1)}" />{/if}
                {/if}
                <text class="name" class:strong={b.kind === 'total'} x="2" y={num(mid + 4.5)}>{fitMiddle(b.name, nameW - 8, font)}</text>
                <text class="val" class:strong={b.kind === 'total'} x={w - 2} y={num(mid + 4.5)} text-anchor="end">{b.text}</text>
                <rect class="hit" role="presentation" x="0" y={num(mid - rowH / 2)} width={w} height={num(rowH)} />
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
    font-family: var(--font);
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
  .scale {
    fill: var(--muted);
    font-size: var(--t1);
  }
  .name,
  .val {
    fill: var(--text);
    font-size: var(--t2);
  }
  .strong {
    font-weight: 600;
  }
  .grid {
    stroke: var(--muted);
    stroke-opacity: 0.18;
  }
  .link {
    stroke: var(--muted);
    stroke-opacity: 0.5;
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
    font-family: var(--font);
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
