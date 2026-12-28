<script lang="ts">
  // The body of a block of the form cumulative: what a group had to read and what it read, the gap between the two curves, and the
  // same gap unfolded in a strip underneath. The worst moment carries its two arrows, the gestures on the group are marks on the
  // curves, and a line follows the pointer. The layout is dashboardCumulative.ts.
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { short, value } from '../../lib/chart';
  import { hitCumulative, layoutCumulative, type CumulativeAcross, type CumulativeMarkShape } from '../../lib/dashboardCumulative';
  import { objectPath } from '../../lib/dashboardPage';
  import { textWidth } from '../../lib/fitText';
  import { duration, locale, num, shortCount, shortTime, tz } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { hideTip, showTip } from '../../lib/tip';
  import { reading, span, type Reading } from '../../lib/readout';
  import { onHide } from './onHide';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `cu${Math.random().toString(36).slice(2, 8)}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let family = $state('sans-serif');
  $effect(() => {
    if (box) family = getComputedStyle(box).fontFamily || family;
  });

  const flow = $derived(data.cumulative);
  // Reads may be negative (a position moved back): the sign is written apart.
  const signed = (v: number, say: (v: number) => string) => (v < 0 ? `−${say(-v)}` : say(v));
  const compact = (v: number) => signed(Math.round(v), (n) => (n >= 1e6 ? shortCount(n) : short(n, 'messages')));
  const speed = (v: number) => signed(v, (n) => (n >= 10 ? num(Math.round(n)) : value(n, 'messages/s')));
  const figureText = (lag: number) => t('dashboard.cumulative.messages', { n: compact(lag) });
  // The length of the horizontal arrow, then the worst partition when it passes it; the worst alone when the arrow is cut.
  function acrossText(a: Pick<CumulativeAcross, 'own' | 'behind' | 'upTo'>): string {
    if (a.own === null) return a.behind === null ? '' : t('dashboard.cumulative.upTo', { d: duration(a.behind * 1000) });
    const own = duration(a.own * 1000);
    const worst = a.upTo ? duration(a.behind! * 1000) : own;
    // Two lengths written alike are one.
    return worst === own ? own : `${own}, ${t('dashboard.cumulative.upTo', { d: worst })}`;
  }

  const bold = (s: string) => Math.ceil(textWidth(s, `700 12px ${family}`)) + 4;
  const widths = {
    figure: (lag: number) => bold(figureText(lag)),
    across: (a: Pick<CumulativeAcross, 'own' | 'behind' | 'upTo'>) => bold(acrossText(a)),
    mark: (kind: 'stopped' | 'back' | 'recreated') => bold(t(`dashboard.cumulative.mark.${kind}`)),
  };

  // The zone of the ticks: UTC when the person chose it, otherwise that of the browser (by name, so that a change of hour is followed).
  const zone = $derived(tz().timeZone === 'UTC' ? 'UTC' : Intl.DateTimeFormat().resolvedOptions().timeZone || 0);
  const layout = $derived(layoutCumulative(flow, { w, h, cols: block.w, rows: block.h }, { zone, widths }));

  function tickText(at: number, kind: 'hour' | 'day'): string {
    const date = new Date(at * 1000);
    if (kind === 'day') return date.toLocaleDateString(locale(), { weekday: 'short', day: 'numeric', ...tz() });
    const hour = date.toLocaleTimeString('en-GB', { hour: '2-digit', hourCycle: 'h23', ...tz() });
    return t('dashboard.cumulative.hour', { h: Number(hour) });
  }

  // The last column that has a point: the value the screen ends on.
  const last = $derived(layout.columns.filter((c) => c.written !== null).at(-1));
  const status = $derived(flow?.state ?? 'empty');
  const worst = $derived(flow?.worst);
  const bottom = $derived(layout.plot.y + layout.plot.h);
  const stripText = $derived.by(() => {
    if (!layout.flat || !worst) return '';
    const long = t('dashboard.cumulative.upToDateMax', { n: num(Math.max(0, worst.lag)) });
    // In the small size, or a narrow one, the short word: a figure is never cut.
    return layout.strip && bold(long) <= layout.plot.w ? long : t('dashboard.cumulative.upToDate');
  });
  const rates = $derived(
    layout.mode === 'maxi' && !layout.flat && flow?.rates
      ? t('dashboard.cumulative.rates', { written: speed(flow.rates.written), read: speed(flow.rates.read) })
      : '',
  );
  const topics = $derived(layout.mode === 'maxi' && (flow?.topics.length ?? 0) > 1 ? t('dashboard.cumulative.topics', { n: flow!.topics.length }) : '');

  const cluster = $derived(block.clusters[0] ?? '');
  const name = $derived(block.selection.names?.[0] ?? cluster);
  const href = $derived(objectPath(cluster, block.object, name));
  const summary = $derived(
    !worst
      ? t('dashboard.cumulative.saidEmpty', { name })
      : layout.flat
        ? t('dashboard.cumulative.saidFlat', { name, lag: figureText(Math.max(0, worst.lag)) })
        : t('dashboard.cumulative.said', { name, lag: figureText(worst.lag), at: when(worst.t) }),
  );

  // « 14 h 05 », with its day when the window holds more than one.
  function when(at: number): string {
    const time = shortTime(at * 1000);
    const hour = locale() === 'fr-FR' ? time.replace(':', ' h ') : time;
    const long = (layout.columns.at(-1)?.t ?? 0) - (layout.columns[0]?.t ?? 0) > 86400;
    return long ? `${tickText(at, 'day')}, ${hour}` : hour;
  }

  // The reading that follows the pointer: the column under it.
  let at = $state<number | null>(null);
  const read = $derived(at === null ? undefined : layout.columns[at]);

  function readAt(x: number): Reading | null {
    let hit = hitCumulative(layout, x);
    // The columns are a pixel or two apart: close to the worst one, it is the one read.
    const top = layout.columns.findIndex((c) => c.t === worst?.t);
    if (hit !== null && top >= 0 && Math.abs(layout.columns[top].x - x) <= 3) hit = top;
    const c = hit === null ? undefined : layout.columns[hit];
    if (!c || c.written === null || c.read === null) return (at = null);
    at = hit;
    const behind = worst && c.t === worst.t && worst.behind !== null ? worst.behind : null;
    return {
      // The worst column is dated by its sample, not by the start of its slice.
      when: span(c.t * 1000, c.t === worst?.t ? 0 : (flow?.step ?? 0) * 1000),
      lines: [
        { colour: 'var(--series-1)', name: t('dashboard.cumulative.written'), value: figureText(c.written) },
        { colour: 'var(--series-2)', name: t('dashboard.cumulative.read'), value: figureText(c.read) },
        { colour: 'var(--warn)', name: t('dashboard.cumulative.lag'), value: figureText(c.written - c.read), on: true },
      ],
      more: behind === null ? undefined : t('dashboard.cumulative.tipWorst', { d: duration(behind * 1000) }),
    };
  }
  // What the bubble of a mark says: the gesture, its topic (a stop has none) and its time.
  const markSaid = (m: CumulativeMarkShape) =>
    [t(`dashboard.cumulative.mark.${m.kind}`), m.topic, m.kind === 'stopped' ? `${when(m.t)} – ${when(m.to)}` : when(m.to)].filter(Boolean).join(' · ');
  const overMark = (e: PointerEvent, m: CumulativeMarkShape) => showTip(e.currentTarget as Element, markSaid(m));
  const offMark = (e: PointerEvent) => hideTip(e.currentTarget as Element);
</script>

<div
  class="fill"
  data-testid="dashboard-cumulative"
  data-form={block.form}
  data-id={block.id}
  data-state={status}
  data-flat={layout.flat ? '1' : '0'}
  data-last={last ? `${last.written}|${last.read}` : undefined}
>
  {#if !layout.empty && (rates || topics)}
    <p class="head">
      {#if rates}<span data-testid="cumulative-rates" data-written={flow?.rates?.written} data-read={flow?.rates?.read}>{rates}</span>{/if}
      {#if topics}<span>{topics}</span>{/if}
    </p>
  {/if}
  <div class="draw" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
    {#if layout.empty}
      <p class="muted" data-testid="dashboard-empty-series">{t(status === 'share' ? 'dashboard.cumulative.share' : 'dashboard.cumulative.empty')}</p>
    {:else if w > 0 && h > 0}
      {@const { plot, strip, down, across, figure, names } = layout}
      <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.form.cumulative')}>
        <defs>
          <linearGradient id="{uid}-read" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: var(--series-2)" stop-opacity="0.42" />
            <stop offset="1" style="stop-color: var(--series-2)" stop-opacity="0.05" />
          </linearGradient>
          <linearGradient id="{uid}-gap" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: var(--bad)" stop-opacity="0.5" />
            <stop offset="1" style="stop-color: var(--bad)" stop-opacity="0.16" />
          </linearGradient>
          <linearGradient id="{uid}-strip" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" style="stop-color: var(--bad)" stop-opacity="0.75" />
            <stop offset="1" style="stop-color: var(--bad)" stop-opacity="0.12" />
          </linearGradient>
          <pattern id="{uid}-hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
            <line class="hatch" x1="0" y1="0" x2="0" y2="6" />
          </pattern>
          <pattern id="{uid}-stop" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(-45)">
            <line class="hatch-stop" x1="0" y1="0" x2="0" y2="7" />
          </pattern>
          <marker id="{uid}-head" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="7" markerHeight="7" markerUnits="userSpaceOnUse" orient="auto-start-reverse">
            <path class="head-mark" d="M0,0 L8,4 L0,8 Z" />
          </marker>
        </defs>

        <a {href} aria-label={summary} data-testid="cumulative-link">
          {#each layout.yTicks as tick (tick.v)}
            <line class="grid" x1={plot.x} y1={tick.y} x2={plot.x + plot.w} y2={tick.y} />
            <text class="soft" x={plot.x - 7} y={tick.y + 4} text-anchor="end">{compact(tick.v)}</text>
          {/each}
          {#each layout.xTicks as tick (tick.t)}
            <line class="grid" x1={tick.x} y1={plot.y} x2={tick.x} y2={strip?.y0 ?? bottom} />
            <text class="soft" x={tick.x} y={h - 4} text-anchor="middle">{tickText(tick.t, tick.kind)}</text>
          {/each}

          {#each layout.marks as m}
            {#if m.kind === 'stopped'}
              <rect class="stopped" x={m.x1} y={plot.y} width={Math.max(2, m.x2 - m.x1)} height={plot.h} fill="url(#{uid}-stop)" />
            {/if}
          {/each}
          <path class="plot" d={layout.area} fill="url(#{uid}-read)" />
          <g data-testid="cumulative-gap">
            <path class="plot" d={layout.gap} fill="url(#{uid}-gap)" />
            <path d={layout.gap} fill="url(#{uid}-hatch)" />
          </g>
          <path class="curve written plot" class:flat={layout.flat} d={layout.written} data-testid="cumulative-written" />
          <path class="curve read plot" d={layout.read} data-testid="cumulative-read" />
          {#each layout.dots as dot (`${dot.curve}${dot.x}`)}
            <circle class="dot {dot.curve}" cx={dot.x} cy={dot.y} r="2.5" />
          {/each}
          {#if names}
            <text class="name written" x={names.x} y={names.written + 4}>{t('dashboard.cumulative.written')}</text>
            <text class="name read" x={names.x} y={names.read + 4}>{t('dashboard.cumulative.read')}</text>
          {/if}
          {#if stripText && !strip}
            <text class="ok" x={plot.x + 6} y={plot.y + 12}>{stripText}</text>
          {/if}

          {#if strip}
            <g data-testid="cumulative-band">
              <line class="axis" x1={plot.x} y1={strip.y0} x2={plot.x + plot.w} y2={strip.y0} />
              <text class="soft" x={plot.x - 7} y={strip.y0 - strip.h / 2 + 4} text-anchor="end">{t('dashboard.cumulative.lag')}</text>
              {#if layout.flat}
                <line class="calm plot" x1={plot.x} y1={strip.y0 - 2} x2={plot.x + plot.w} y2={strip.y0 - 2} />
                <text class="ok" x={plot.x + plot.w / 2} y={strip.y0 - 10} text-anchor="middle">{stripText}</text>
              {:else}
                <path class="plot" d={strip.area} fill="url(#{uid}-strip)" />
                <path class="strip plot" d={strip.line} />
                {#if strip.worst}
                  <circle class="top" cx={strip.worst.x} cy={strip.worst.y} r="3" />
                  <text class="bad" x={plot.x + plot.w + 6} y={strip.y0 - strip.h + 14}>{compact(strip.worst.lag)}</text>
                  <text class="soft" x={plot.x + plot.w + 6} y={strip.y0 - strip.h + 28}>{t('dashboard.cumulative.atWorst')}</text>
                {/if}
              {/if}
            </g>
          {/if}

          {#if down && worst}
            <line class="arrow" x1={down.x} y1={down.y1 - 1} x2={down.x} y2={down.y2 + 1} marker-start="url(#{uid}-head)" marker-end="url(#{uid}-head)" data-testid="cumulative-worst" data-t={worst.t} data-lag={worst.lag} />
          {/if}
          {#if across}
            <g data-testid="cumulative-delay" data-behind={across.behind ?? undefined} data-own={across.own ?? undefined}>
              {#if across.line}
                <line class="arrow dashed" x1={across.cut ? across.x1 : across.x1 + 1} y1={across.y} x2={across.x2 - 1} y2={across.y} marker-start={across.cut ? undefined : `url(#${uid}-head)`} />
              {/if}
              <text class="strong" x={across.text.x} y={across.text.y} text-anchor={across.text.anchor}>{acrossText(across)}</text>
            </g>
          {/if}
          {#if figure}
            <text class="strong" x={figure.x} y={figure.y} text-anchor={figure.anchor} data-testid="cumulative-figure">{figureText(figure.lag)}</text>
          {/if}

          {#if read && read.yWritten !== null && read.yRead !== null}
            <line class="cursor" x1={read.x} y1={plot.y} x2={read.x} y2={bottom} data-testid="cumulative-cursor" data-t={read.t} data-written={read.written} data-read={read.read} />
            <circle class="dot written ring" cx={read.x} cy={read.yWritten} r="4" />
            <circle class="dot read ring" cx={read.x} cy={read.yRead} r="4" />
          {/if}
          <!-- The whole drawing answers the pointer and the click, under the marks. -->
          <rect class="catch" role="presentation" x={plot.x - 4} y={plot.y} width={plot.w + 8} height={(strip?.y0 ?? bottom) - plot.y} use:reading={{ n: Math.round(plot.w + 8), x0: plot.x - 4, x1: plot.x + plot.w + 4, read: (i) => readAt(plot.x - 3.5 + i) }} use:onHide={() => (at = null)} />

          <!-- A mark answers on its sign and its text; under a stop the reading stays. -->
          {#each layout.marks as m}
            <g data-testid="cumulative-mark" data-kind={m.kind} data-topic={m.topic} data-t={m.t}>
              {#if m.kind !== 'stopped'}
                <line class="mark" x1={m.x2} y1={plot.y} x2={m.x2} y2={bottom} />
                <path class="sign" d="M{m.x2 - 4},{plot.y - 6}h8l-4,6z" />
                <rect class="catch" role="presentation" x={m.x2 - 5} y={plot.y - 6} width="10" height={plot.h / 3} onpointerenter={(e) => overMark(e, m)} onpointerleave={offMark} />
              {:else}
                <rect class="catch" role="presentation" x={m.x1} y={plot.y - 6} width={Math.max(8, m.x2 - m.x1)} height="12" onpointerenter={(e) => overMark(e, m)} onpointerleave={offMark} />
              {/if}
              {#if m.text}
                <text class="said" class:stop={m.kind === 'stopped'} x={m.text.x} y={m.text.y} text-anchor="middle" role="presentation" onpointerenter={(e) => overMark(e, m)} onpointerleave={offMark}>{t(`dashboard.cumulative.mark.${m.kind}`)}</text>
              {/if}
            </g>
          {/each}
        </a>
      </svg>
    {/if}
  </div>
</div>

<style>
  .fill {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s3);
    margin: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .draw {
    position: relative;
    flex: 1;
    min-height: 0;
  }
  svg {
    position: absolute;
    inset: 0;
    display: block;
  }
  text {
    font-size: var(--t1);
  }
  .soft {
    fill: var(--muted);
  }
  /* A text written on the drawing keeps a rim of the background. */
  .strong,
  .ok,
  .bad,
  .name {
    font-weight: 700;
    fill: var(--text);
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .name.written {
    fill: var(--series-1);
  }
  .name.read {
    fill: var(--series-2);
  }
  .ok {
    fill: var(--ok);
  }
  .bad {
    fill: var(--bad);
  }
  .grid {
    stroke: var(--border);
    stroke-dasharray: 3 4;
  }
  .axis {
    stroke: var(--border);
  }
  .hatch {
    stroke: var(--bad);
    stroke-width: 2;
    opacity: 0.28;
  }
  .curve,
  .strip {
    fill: none;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .curve {
    stroke-width: 2.4;
  }
  .curve.written {
    stroke: var(--series-1);
  }
  .curve.read {
    stroke: var(--series-2);
  }
  /* Caught up, the two curves lie on each other: the writes stay seen around the reads. */
  .curve.flat {
    stroke-width: 7;
    opacity: 0.55;
  }
  .dot.written {
    fill: var(--series-1);
  }
  .dot.read {
    fill: var(--series-2);
  }
  .strip {
    stroke: var(--bad);
    stroke-width: 1.8;
  }
  .calm {
    stroke: var(--ok);
    stroke-width: 3;
    stroke-linecap: round;
  }
  .top {
    fill: var(--bad);
  }
  .arrow {
    stroke: var(--text);
    stroke-width: 1.4;
  }
  .dashed {
    stroke-dasharray: 4 3;
  }
  .head-mark {
    fill: var(--text);
  }
  .hatch-stop {
    stroke: var(--muted);
    stroke-width: 2;
    opacity: 0.3;
  }
  .mark {
    stroke: var(--muted);
    stroke-width: 1.2;
    stroke-dasharray: 2 3;
  }
  .sign {
    fill: var(--muted);
  }
  .said {
    fill: var(--muted);
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  .said.stop {
    fill: var(--text);
    font-weight: 700;
  }
  .cursor {
    stroke: var(--text);
    stroke-width: 1;
  }
  .ring {
    stroke: var(--surface);
    stroke-width: 1.5;
  }
  /* What is only read does not take the pointer from the reading underneath. */
  .cursor,
  .ring,
  .mark,
  .sign {
    pointer-events: none;
  }
  .catch {
    fill: transparent;
  }
  a {
    cursor: pointer;
    outline: none;
  }
  /* The link is the whole drawing: its texts are not underlined under the pointer. */
  a:hover {
    text-decoration: none;
  }
  a:focus-visible .catch {
    stroke: var(--accent);
    stroke-width: 1.5;
  }
</style>
