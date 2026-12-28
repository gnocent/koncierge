<script lang="ts">
  // The body of a block of the form candles: one candle per step, one object. The wick goes from the lowest to the highest, the body from the
  // start to the end, a gradient from pale to dark (never a flat colour): bad or good when the measure has a bad side, two plain tones
  // otherwise. The strongest move is written beside its candle; the pointer reads one candle. The layout is dashboardCandles.ts.
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { short, unitText, value } from '../../lib/chart';
  import { layoutCandles, type Candle, type CandleSense, type CandleTick } from '../../lib/dashboardCandles';
  import { chartUnit } from '../../lib/dashboardChart';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { textWidth } from '../../lib/fitText';
  import { locale, shortTime, tz } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { offsetAt } from '../../lib/localDate';
  import { prefs } from '../../lib/prefs.svelte';
  import { reading, span, type Reading } from '../../lib/readout';
  import { onHide } from './onHide';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `cd${Math.random().toString(36).slice(2, 8)}`;
  const SENSES: CandleSense[] = ['worse', 'better', 'up', 'down', 'still'];
  let box = $state<HTMLDivElement>();
  let w = $state(0);
  let h = $state(0);
  // The words are measured with the font they are written in.
  let family = $state('sans-serif');
  $effect(() => {
    if (box) family = getComputedStyle(box).fontFamily || family;
  });

  const c = $derived(data.candles);
  const unit = $derived(chartUnit(c?.unit ?? data.unit));
  // A percentage keeps its decimal: two graduations of a narrow scale would otherwise read the same.
  const brief = (v: number) => (unit === 'percent' ? value(v, unit) : short(v, unit));

  // The key is for the largest size only.
  const keyed = $derived(block.w >= 12 && block.h >= 4);
  const riseName = $derived(c?.worse === 'up' ? t('dashboard.candles.worse') : c?.worse === 'down' ? t('dashboard.candles.better') : t('dashboard.candles.rise'));
  const fallName = $derived(c?.worse === 'up' ? t('dashboard.candles.better') : c?.worse === 'down' ? t('dashboard.candles.worse') : t('dashboard.candles.fall'));
  const riseSense = $derived<CandleSense>(c?.worse === 'up' ? 'worse' : c?.worse === 'down' ? 'better' : 'up');
  const fallSense = $derived<CandleSense>(c?.worse === 'up' ? 'better' : c?.worse === 'down' ? 'worse' : 'down');
  const keyWidth = $derived(
    Math.max(...[t('dashboard.candles.max'), t('dashboard.candles.end'), t('dashboard.candles.start'), t('dashboard.candles.min'), riseName, fallName].map((s) => textWidth(s, `700 12px ${family}`))),
  );

  const layout = $derived(
    layoutCandles(c, { w, h }, {
      offset: (s) => offsetAt(s * 1000) / 1000,
      cells: { w: block.w, h: block.h },
      labelWidth: (v) => textWidth(brief(v), `12px ${family}`),
      noteWidth: (delta) => textWidth(move(delta), `700 12px ${family}`),
      key: keyed ? keyWidth : undefined,
      cutWidth: textWidth(t('dashboard.waterfall.cut'), `12px ${family}`),
    }),
  );

  const cluster = $derived(block.clusters[0] ?? '');
  const name = $derived(block.object === 'cluster' ? cluster : (block.selection.names?.[0] ?? ''));
  const href = $derived(objectPath(cluster, block.object, name));

  const tickLabel = (k: CandleTick) =>
    k.kind === 'hour' ? t('dashboard.candles.hour', { h: k.hour }) : new Date(`${k.date}T00:00:00Z`).toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', timeZone: 'UTC' });
  /** The strongest move, signed, and the length of one candle. */
  const move = (delta: number) => t('dashboard.candles.move', { delta: `${delta > 0 ? '+' : '−'}${brief(Math.abs(delta))}`, h: (c?.step ?? 0) / 3600 });
  /** A round hour as the marks of the bottom write it. */
  function clock(s: number): string {
    const text = shortTime(s * 1000);
    return prefs.lang === 'fr' ? text.replace(/^0/, '').replace(':00', ' h') : text;
  }
  const values = (o: number, end: number, lo: number, hi: number) =>
    t('dashboard.candles.values', { o: value(o, unit), c: value(end, unit), lo: value(lo, unit), hi: value(hi, unit) });
  // The whole window in one sentence, for the keyboard.
  const summary = $derived.by(() => {
    const k = layout.candles;
    if (!k.length) return name;
    return `${objectLabel(name)} · ${values(k[0].o, k[k.length - 1].c, Math.min(...k.map((x) => x.lo)), Math.max(...k.map((x) => x.hi)))}`;
  });

  let hover = $state<number | null>(null);
  const slots = $derived(layout.plot.slot > 0 ? Math.round(layout.plot.w / layout.plot.slot) : 0);
  function readAt(i: number): Reading {
    hover = i;
    const k = layout.candles.find((x) => x.index === i);
    const when = span(((c?.from ?? 0) + i * (c?.step ?? 0)) * 1000, (c?.step ?? 0) * 1000);
    const line = (name: 'start' | 'end' | 'min' | 'max', v: number | undefined) => ({
      colour: name === 'end' ? 'var(--series-1)' : 'var(--muted)',
      name: t(`dashboard.candles.${name}`),
      value: v === undefined ? null : `${value(v, unit)}${unitText(unit)}`,
      on: name === 'end',
    });
    return { when, lines: [line('start', k?.o), line('end', k?.c), line('min', k?.lo), line('max', k?.hi)], more: c?.points ? t(`dashboard.candles.${c.points}`) : undefined };
  }
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} style:--ink={paintOf(inkOf(block.measure)).line} data-testid="dashboard-candles" data-form={block.form} data-id={block.id}>
  {#if layout.empty}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.noPoint')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.candles')}>
      <defs>
        {#each SENSES as s}
          <linearGradient id="{uid}-{s}" class={s} x1="0" y1="0" x2="1" y2="0">
            <stop offset="0" style="stop-color: color-mix(in srgb, var(--tone) 45%, white)" />
            <stop offset="0.55" style="stop-color: var(--tone)" />
            <stop offset="1" style="stop-color: color-mix(in srgb, var(--tone) 80%, black)" />
          </linearGradient>
        {/each}
      </defs>
      <a {href} aria-label={summary} data-testid="candles-link" use:reading={{ n: slots, x0: layout.plot.x, x1: layout.plot.x + slots * layout.plot.slot, read: readAt }} use:onHide={() => (hover = null)}>
        <rect class="hit" x="0" y="0" width={w} height={h} />
        {#if hover !== null}
          <rect class="band" x={layout.plot.x + hover * layout.plot.slot} y={layout.plot.y} width={layout.plot.slot} height={layout.plot.h} rx="3" />
        {/if}
        {#each layout.grid as g (g.value)}
          <line class="grid" x1={layout.plot.x} x2={layout.plot.x + layout.plot.w} y1={g.y} y2={g.y} />
          <text class="soft" x={layout.plot.x - 7} y={g.y + 4} text-anchor="end">{brief(g.value)}</text>
        {/each}
        {#if layout.cut}
          <text class="soft" x={layout.plot.x - 7} y={h - 6} text-anchor="end" data-testid="candles-cut">{t('dashboard.waterfall.cut')}</text>
        {/if}
        {#each layout.ticks as k (k.x)}
          <line class="grid" x1={k.x} x2={k.x} y1={layout.plot.y} y2={layout.plot.y + layout.plot.h} />
          <text class="soft" x={k.labelX} y={h - 6} text-anchor="middle">{tickLabel(k)}</text>
        {/each}
        {#each layout.candles as k (k.index)}
          <g class={k.sense} data-testid="candles-candle" data-i={k.index} data-kind={k.sense} data-o={k.o} data-c={k.c} data-lo={k.lo} data-hi={k.hi}>
            <line class="plot wick" x1={k.x} x2={k.x} y1={k.y1} y2={k.y2} />
            <rect class="plot" x={k.body.x} y={k.body.y} width={k.body.w} height={k.body.h} rx="2" fill="url(#{uid}-{k.sense})" />
          </g>
        {/each}
        {#if layout.note}
          {@const n = layout.note}
          <text class="move" x={n.x} y={n.y} text-anchor={n.anchor} data-testid="candles-move" data-i={n.index}>{move(n.delta)}</text>
        {/if}
        {#if layout.key}
          {@const key = layout.key}
          <g data-testid="candles-legend">
            {#each [{ s: riseSense, shape: key.rise }, { s: fallSense, shape: key.fall }] as { s, shape }}
              <g class={s}>
                <line class="wick" x1={shape.x} x2={shape.x} y1={shape.y1} y2={shape.y2} />
                <rect x={shape.body.x} y={shape.body.y} width={shape.body.w} height={shape.body.h} rx="2" fill="url(#{uid}-{s})" />
              </g>
            {/each}
            <text class="soft" x={key.max.x} y={key.max.y}>{t('dashboard.candles.max')}</text>
            <text class="soft" x={key.end.x} y={key.end.y}>{t('dashboard.candles.end')}</text>
            <text class="soft" x={key.start.x} y={key.start.y}>{t('dashboard.candles.start')}</text>
            <text class="soft" x={key.min.x} y={key.min.y}>{t('dashboard.candles.min')}</text>
            <text class="name" x={key.riseName.x} y={key.riseName.y}>{riseName}</text>
            <text class="name" x={key.fallName.x} y={key.fallName.y}>{fallName}</text>
          </g>
        {/if}
      </a>
    </svg>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  text {
    fill: var(--text);
    font-size: var(--t1);
  }
  .soft {
    fill: var(--muted);
  }
  .name,
  .move {
    font-weight: 700;
  }
  .move {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
  }
  /* The ink of the measure, a fall paler than a rise: a high value is not a fault. */
  .worse,
  .up {
    --tone: var(--ink);
  }
  .better,
  .down {
    --tone: color-mix(in srgb, var(--ink) 45%, var(--surface));
  }
  .still {
    --tone: var(--muted);
  }
  .wick {
    stroke: var(--tone);
    stroke-width: 2;
    stroke-linecap: round;
  }
  .grid {
    stroke: var(--border);
    stroke-width: 1;
    stroke-dasharray: 3 3;
  }
  .hit {
    fill: transparent;
  }
  .band {
    fill: var(--text);
    fill-opacity: 0.07;
  }
  a {
    cursor: pointer;
    outline: none;
    text-decoration: none; /* the whole drawing is a link: its words are not underlined */
  }
  a:focus-visible .hit {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
</style>
