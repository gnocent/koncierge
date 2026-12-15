<script lang="ts">
  // A chart of an answer of the assistant, a card in the text: a curve with its area, or a ranking in
  // horizontal bars. The values are those the server read (lib/chart.ts); nothing is asked of the API
  // from here, and the window is the one the model read. Drawn with the variables of the theme.
  import { internal } from '../lib/assistant.svelte';
  import { describe, gapText, itemName, itemTip, itemValue, legendName, levelOf, missingWhy, openLabel, seriesLinks, seriesName, niceTop, short, stamp, subtitle, timeTicks, title, unitText, unitWord, value, type Chart } from '../lib/chart';
  import { shortDate, shortTime, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';
  import { offsetAt } from '../lib/localDate';
  import { clusters } from '../lib/clusters.svelte';
  import AnswerFlow from './AnswerFlow.svelte';
  import CurveIcon from './CurveIcon.svelte';

  let { chart }: { chart: Chart } = $props();
  const uid = $props.id();

  // The links of a card go through the same check as those of the text: a screen of Koncierge only.
  const href = (link?: string) => (link ? internal(link) : null);
  const heading = $derived(title(chart));
  const sub = $derived(subtitle(chart));
  const desc = $derived(describe(chart));

  // --- curve ------------------------------------------------------------------------------
  // The drawing, in its own units; it stretches to the card, and the text of the card stays outside of it.
  const W = 340;
  const H = 140;
  const left = 46;
  const right = 8;
  const crest = 8;
  const base = 108;

  // A compared curve has two to four series on one axis; a curve of one measure has its points.
  const series = $derived(chart.series ?? []);
  const multi = $derived(series.length > 0);
  const pts = $derived(chart.points ?? []);
  const every = $derived(multi ? series.flatMap((s) => s.points ?? []) : pts);
  const top = $derived(niceTop(Math.max(0, ...every.map((p) => p.v)), chart.unit));
  // The axis spans the window that was read, widened to the points if the server gave fewer.
  const lo = $derived(Math.min(chart.from || Infinity, ...every.map((p) => p.t)));
  const hi = $derived(Math.max(chart.to || 0, ...every.map((p) => p.t)));
  const x = (at: number) => left + ((at - lo) / Math.max(hi - lo, 1)) * (W - left - right);
  const y = (v: number) => base - (v / top) * (base - crest);
  const path = $derived(pts.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(' '));
  const area = $derived(pts.length ? `M${x(pts[0].t).toFixed(1)},${base} L${path.replaceAll(' ', ' L')} L${x(pts[pts.length - 1].t).toFixed(1)},${base}Z` : '');
  const gridlines = $derived([0, top / 2, top]);
  const ticks = $derived(timeTicks(lo, hi));
  const minV = $derived(Math.min(...pts.map((p) => p.v)));
  const maxV = $derived(Math.max(...pts.map((p) => p.v)));

  // The instants that the pointer and the arrow keys stop on: the points of the curve; for a compared curve, those of all its series.
  const stops = $derived(multi ? [...new Set(every.map((p) => p.t))].sort((a, b) => a - b) : pts.map((p) => p.t));
  // The point read: the one under the pointer or the arrow keys, the last one otherwise.
  let picked = $state<number | null>(null);
  const index = $derived(picked ?? stops.length - 1);
  const shown = $derived(pts[index]);
  const instant = $derived(stops[index]);
  // The time of day, the date first when it is not today.
  const when = (at: number) => timeOfDay(at);

  function move(e: PointerEvent) {
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const at = lo + (((e.clientX - box.left) / box.width) * W - left) / (W - left - right) * (hi - lo);
    picked = stops.reduce((best, s, i) => (Math.abs(s - at) < Math.abs(stops[best] - at) ? i : best), 0);
  }
  function arrows(e: KeyboardEvent) {
    const last = stops.length - 1;
    const to = { ArrowLeft: index - 1, ArrowDown: index - 1, ArrowRight: index + 1, ArrowUp: index + 1, Home: 0, End: last }[e.key];
    if (e.key === 'Escape') picked = null;
    else if (to === undefined) return;
    else picked = Math.min(Math.max(to, 0), last);
    e.preventDefault();
  }

  // What each series reads: at the instant picked, the point of the series nearest to it (within the spacing of the
  // points, none beyond: the series has no reading then), its own last point when nothing is picked.
  const reach = $derived(Math.max(150_000, (hi - lo) / 100));
  const readings = $derived(
    series.map((s) => {
      const ps = s.points ?? [];
      if (picked === null) return ps[ps.length - 1];
      const near = ps.reduce<(typeof ps)[number] | undefined>((best, p) => (!best || Math.abs(p.t - instant) < Math.abs(best.t - instant) ? p : best), undefined);
      return near && Math.abs(near.t - instant) <= reach ? near : undefined;
    }),
  );
  const poly = (ps: { t: number; v: number }[]) => ps.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(' ');
  const SHAPES = ['circle', 'square', 'diamond', 'triangle'] as const;

  const goes = $derived(href(chart.link));
  const links = $derived(seriesLinks(chart));

  // --- bars -------------------------------------------------------------------------------
  // A linear scale from 0: a percentage on its 100, so that its threshold sits where it is read.
  const items = $derived(chart.items ?? []);
  const scale = $derived(chart.unit === 'percent' ? 100 : Math.max(0, ...items.map((i) => i.value)));
  const share = (v: number) => (scale > 0 ? Math.min(Math.max((v / scale) * 100, 0), 100) : 0);
  // The one measure whose threshold the application knows (lib/limits.ts): the disk of a broker.
  const limit = $derived(chart.measure === 'brokers_disk' ? clusters.diskTarget() * 100 : null);
</script>

{#snippet axes()}
  {#each gridlines as g (g)}
    <line class="grid" x1={left} x2={W - right} y1={y(g)} y2={y(g)} />
    <text class="ax" x={left - 6} y={y(g) + 3.5} text-anchor="end">{short(g, chart.unit)}</text>
  {/each}
  {#each ticks as k, i (k.at)}
    {@const day = k.step < 24 * 3_600_000}
    <line class="tick" x1={x(k.at)} x2={x(k.at)} y1={base} y2={base + 3} />
    <text class="ax" x={x(k.at)} y={base + 14} text-anchor="middle">{day ? shortTime(k.at) : shortDate(k.at)}</text>
    {#if day && (i === 0 || (k.at + offsetAt(k.at)) % 86_400_000 < 60_000)}
      <text class="ax day" x={x(k.at)} y={base + 25} text-anchor="middle">{shortDate(k.at)}</text>
    {/if}
  {/each}
{/snippet}

<!-- The marker of a series: a circle, a square, a diamond or a triangle, so that the colour is never what tells them apart. -->
{#snippet marker(i: number, cx: number, cy: number, r: number, hollow = false)}
  {@const shape = SHAPES[i % 4]}
  {#if shape === 'circle'}
    <circle class="mk m{i + 1}" class:empty={hollow} {cx} {cy} {r} data-testid="chart-marker" data-shape={shape} />
  {:else if shape === 'square'}
    <rect class="mk m{i + 1}" class:empty={hollow} x={cx - r * 0.9} y={cy - r * 0.9} width={r * 1.8} height={r * 1.8} data-testid="chart-marker" data-shape={shape} />
  {:else if shape === 'diamond'}
    <polygon class="mk m{i + 1}" class:empty={hollow} points="{cx},{cy - r * 1.25} {cx + r * 1.25},{cy} {cx},{cy + r * 1.25} {cx - r * 1.25},{cy}" data-testid="chart-marker" data-shape={shape} />
  {:else}
    <polygon class="mk m{i + 1}" class:empty={hollow} points="{cx},{cy - r * 1.2} {cx + r * 1.2},{cy + r * 0.95} {cx - r * 1.2},{cy + r * 0.95}" data-testid="chart-marker" data-shape={shape} />
  {/if}
{/snippet}

<figure class="chart" data-testid="answer-chart" data-kind={chart.type} aria-labelledby="{uid}-t" aria-describedby="{uid}-d">
  <h4 id="{uid}-t">
    <CurveIcon name={chart.type === 'line' ? 'chart-line' : chart.type === 'flow' ? 'flow' : 'chart-bars'} size={18} testid="chart-icon" />
    <span class="t" title={heading}>{heading}</span>
  </h4>
  <p class="sub">{sub}</p>
  <p class="sr" id="{uid}-d">{desc}</p>

  {#if chart.type === 'flow'}
    <AnswerFlow {chart} />
  {:else if multi}
    <div class="reads" data-testid="chart-reads">
      <div class="read">
        {#if picked === null}<span class="muted">{t('chart.last')}</span>{/if}
        <b>{when(instant)}</b>
        {#if picked === null && stops.length > 1}<span class="hint">{t('chart.hint')}</span>{/if}
      </div>
      {#if unitWord(chart.unit)}<div class="mm muted">{unitWord(chart.unit)}</div>{/if}
    </div>
    {#if chart.state === 'zero'}<p class="cnote">{t('chart.zero.note')}</p>{/if}
    <!-- Like the curve of one measure: the pointer and the arrow keys pick an instant, the legend below reads every series at it. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <svg
      class="plot"
      viewBox="0 0 {W} {H}"
      role="img"
      tabindex="0"
      aria-label="{heading}, {sub} : {desc}"
      onpointermove={move}
      onpointerleave={() => (picked = null)}
      onblur={() => (picked = null)}
      onkeydown={arrows}
      data-testid="chart-plot"
    >
      {@render axes()}
      {#each series as s, i (i)}
        {@const ps = s.points ?? []}
        {#if ps.length > 1}<polyline class="ser s{i + 1}" class:ref={i === 0} points={poly(ps)} data-testid="chart-line" />{/if}
      {/each}
      {#if picked !== null}<line class="rule" x1={x(instant)} x2={x(instant)} y1={crest} y2={base} />{/if}
      {#each series as s, i (i)}
        {@const p = readings[i]}
        {#if p}{@render marker(i, x(p.t), y(p.v), (s.points?.length ?? 0) === 1 ? 5.4 : 3.6)}{/if}
      {/each}
    </svg>
    <ul class="legend multi" aria-label={t('chart.legend')} data-testid="chart-legend">
      {#each series as s, i (i)}
        {@const p = readings[i]}
        {@const gap = gapText(s)}
        {@const missing = s.state === 'missing'}
        <li class:is-empty={missing} data-testid="chart-series" data-state={s.state ?? ''}>
          <svg class="key" width="34" height="12" viewBox="0 0 34 12" aria-hidden="true">
            <line class="ser s{i + 1}" class:ref={i === 0} class:empty={missing} x1="1" x2="25" y1="6" y2="6" />
            {@render marker(i, 29.5, 6, 3.4, missing)}
          </svg>
          <span class="nm" title={legendName(s)}>{legendName(s)}</span>
          {#if missing}
            <span class="vv none">{t('chart.missing')}</span>
          {:else}
            <span class="vv">{p ? value(p.v, chart.unit) : '—'}</span>
          {/if}
          {#if missing}
            <span class="sub2">{missingWhy(s)}</span>
          {:else if s.state === 'single'}
            <span class="sub2">{t('chart.single.short')}</span>
          {:else if gap}
            <span class="sub2">{legendName(series[0])} <b class="gap">{#if gap.arrow}<span aria-hidden="true">{`${gap.arrow} `}</span>{/if}{gap.text}</b></span>
          {/if}
        </li>
      {/each}
    </ul>
  {:else if chart.type === 'line' && pts.length === 1}
    <div class="reads">
      <div class="read"><span class="muted">{t('chart.single')}</span> <b class="val">{value(pts[0].v, chart.unit)}</b><span class="muted">{unitText(chart.unit)}</span></div>
    </div>
    <div class="onepoint"><span class="spot" aria-hidden="true"></span><span class="muted">{t('chart.single.note')}</span></div>
  {:else if chart.type === 'line' && shown}
    <div class="reads" data-testid="chart-reads">
      <div class="read">
        {#if picked === null}<span class="muted">{t('chart.last')}</span>{/if}
        <b>{when(shown.t)}</b> · <b class="val">{value(shown.v, chart.unit)}</b><span class="muted">{unitText(chart.unit)}</span>
        {#if picked === null && pts.length > 1}<span class="hint">{t('chart.hint')}</span>{/if}
      </div>
      <div class="mm"><span class="muted">{t('chart.min')}</span> {value(minV, chart.unit)} <span class="muted">· {t('chart.max')}</span> {value(maxV, chart.unit)}</div>
    </div>
    <!-- The pointer and the arrow keys pick a point of the curve; the text above reads it. The drawing is an image
         for a reader who does not see it (its label gives the figures, as in the mock-up), and it takes the focus
         only for the arrow keys. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <svg
      class="plot"
      viewBox="0 0 {W} {H}"
      role="img"
      tabindex="0"
      aria-label="{heading}, {sub} : {desc}"
      onpointermove={move}
      onpointerleave={() => (picked = null)}
      onblur={() => (picked = null)}
      onkeydown={arrows}
      data-testid="chart-plot"
    >
      {@render axes()}
      <path class="area" d={area} />
      <polyline class="ln" points={path} />
      {#if picked !== null}<line class="rule" x1={x(shown.t)} x2={x(shown.t)} y1={crest} y2={base} />{/if}
      <circle class="dot" cx={x(shown.t)} cy={y(shown.v)} r="4" />
    </svg>
    <ul class="legend" aria-label={t('chart.legend')}>
      <li><i class="sw"></i>{seriesName(chart)}</li>
    </ul>
  {:else if chart.type === 'bars'}
    {#if chart.state === 'zero'}<p class="cnote">{t('chart.zero.note')}</p>{/if}
    <ul class="bars" data-testid="chart-bars">
      {#each items as it, i (i)}
        {@const name = itemName(chart, it)}
        {@const tip = itemTip(chart, it)}
        {@const go = href(it.link)}
        {@const lv = levelOf(chart, it.value)}
        <li data-testid="chart-bar" data-unnamed={it.unnamed ? 'true' : undefined}>
          {#if go}<a class="bl" href={go} title={tip}>{name}</a>{:else}<span class="bl" class:unnamed={it.unnamed} title={tip}>{name}</span>{/if}
          <span class="bv" class:est={chart.estimated}>
            {#if lv !== 'ok'}<b class="flag" aria-hidden="true">▲</b><span class="sr">{t('chart.past')}</span>{/if}
            {itemValue(chart, it.value)}
          </span>
          <span class="track">
            <span class="fill {lv}" class:nil={it.value <= 0} class:unnamed={it.unnamed} style="width:{share(it.value)}%"></span>
            {#if limit !== null}<i class="mark" style="left:{limit}%"></i>{/if}
          </span>
        </li>
      {/each}
    </ul>
    {#if limit !== null}
      <ul class="legend" aria-label={t('chart.legend')}>
        <li><i class="sw warn"></i>{t('chart.legend.warn', { value: `${limit} %` })}</li>
      </ul>
    {/if}
    {#if chart.estimated}<p class="cnote" data-testid="chart-estimated">{t('chart.estimated.note')}</p>{/if}
  {/if}

  <div class="cfoot">
    <span class="stamp">{stamp(chart.at)}</span>
    {#if multi}
      <span class="links">
        {#each links as l (l.href)}
          {@const go = href(l.href)}
          {#if go}<a class="go" href={go} data-testid="chart-link">{l.label}</a>{/if}
        {/each}
      </span>
    {:else if goes}<a class="go" href={goes} data-testid="chart-link">{openLabel(chart)}</a>{/if}
  </div>
</figure>

<style>
  .chart {
    margin: 0.5rem 0;
    padding: 0.5rem 0.6rem 0.45rem;
    border: 1px solid var(--border);
    border-radius: var(--radius);
    background: var(--panel);
    min-width: 0;
  }
  h4 {
    display: flex;
    align-items: center;
    gap: 0.35rem;
    margin: 0;
    font-size: 0.88rem;
    min-width: 0;
  }
  .t {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .sub {
    font-size: 0.72rem;
    color: var(--muted);
    margin: 0.05rem 0 0.3rem;
  }
  /* The description for a reader who does not see the card. */
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .muted {
    color: var(--muted);
  }
  .reads {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    align-items: baseline;
    gap: 0.1rem 0.6rem;
    font-size: 0.8rem;
  }
  .val {
    font-size: 1.05rem;
    font-variant-numeric: tabular-nums;
  }
  .hint {
    font-size: 0.68rem;
    color: var(--muted);
    margin-left: 0.2rem;
  }
  .mm {
    font-size: 0.74rem;
    font-variant-numeric: tabular-nums;
  }
  .plot {
    display: block;
    width: 100%;
    height: auto;
    margin-top: 0.15rem;
    border-radius: 4px;
  }
  .plot:focus-visible {
    outline: 2px solid var(--accent);
    outline-offset: 2px;
  }
  .plot .grid {
    stroke: var(--border);
    stroke-width: 1;
    stroke-dasharray: 3 4;
    vector-effect: non-scaling-stroke;
  }
  .plot .tick {
    stroke: var(--muted);
    stroke-width: 1;
  }
  .plot .ax {
    font: 11px var(--font);
    fill: var(--muted);
  }
  .plot .ax.day {
    font-size: 10px;
    opacity: 0.85;
  }
  .plot .area {
    fill: color-mix(in srgb, var(--accent) 20%, transparent);
  }
  .plot .ln {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.7;
    stroke-linejoin: round;
    vector-effect: non-scaling-stroke;
  }
  .plot .rule {
    stroke: var(--text);
    stroke-width: 1;
    stroke-dasharray: 2 3;
    opacity: 0.7;
    vector-effect: non-scaling-stroke;
  }
  .plot .dot {
    fill: var(--accent);
    stroke: var(--panel);
    stroke-width: 2;
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: 0.1rem 0.9rem;
    list-style: none;
    margin: 0.2rem 0 0;
    padding: 0;
    font-size: 0.72rem;
    color: var(--muted);
  }
  .sw {
    display: inline-block;
    width: 1.1rem;
    height: 0;
    border-top: 2px solid var(--accent);
    vertical-align: middle;
    margin-right: 0.3rem;
  }
  .cnote {
    font-size: 0.72rem;
    color: var(--muted);
    margin: 0.2rem 0;
  }
  /* The bars of a ranking: the name (cut, whole in its tip), the value at the right, the bar under. */
  .bars {
    list-style: none;
    margin: 0.2rem 0 0;
    padding: 0;
    display: grid;
    gap: 0.5rem;
  }
  .bars li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: 0.12rem 0.6rem;
    align-items: baseline;
  }
  .bl {
    font: 0.76rem var(--mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
    color: var(--text);
    text-decoration: none;
  }
  a.bl:hover,
  a.bl:focus-visible {
    color: var(--accent);
    text-decoration: underline;
  }
  .bv {
    font-size: 0.8rem;
    font-variant-numeric: tabular-nums;
    text-align: right;
  }
  .flag {
    font-size: 0.65rem;
    margin-right: 0.2rem;
    color: var(--warn);
  }
  .track {
    position: relative;
    grid-column: 1 / -1;
    height: 0.55rem;
    border-radius: 3px;
    background: color-mix(in srgb, var(--accent) 8%, transparent);
    overflow: hidden;
  }
  .fill {
    display: block;
    height: 100%;
    min-width: 2px;
    background: var(--accent);
    opacity: 0.9;
    border-radius: 0 3px 3px 0;
  }
  .fill.nil {
    min-width: 0;
  }
  /* The brokers with no rack: hatched and in italics, so that they are not taken for a rack. */
  .fill.unnamed {
    background: repeating-linear-gradient(135deg, var(--accent) 0 3px, transparent 3px 6px);
  }
  .bl.unnamed,
  li[data-unnamed] .bl {
    font-style: italic;
  }
  .fill.warn {
    background: var(--warn);
  }
  .fill.bad {
    background: var(--bad);
  }
  /* The threshold of a measure, on every bar: dashed, so that the colour is not all it says. */
  .mark {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 2px dashed var(--warn);
  }
  .sw.warn {
    border-top-style: dashed;
    border-color: var(--warn);
  }
  .onepoint {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    font-size: 0.78rem;
    margin: 0.3rem 0;
  }
  .spot {
    width: 0.7rem;
    height: 0.7rem;
    border-radius: 50%;
    background: var(--accent);
    box-shadow: 0 0 0 3px var(--accent-ring);
    flex: none;
    margin: 0 0.15rem;
  }
  .cfoot {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 0.25rem 0.6rem;
    margin-top: 0.35rem;
    font-size: 0.72rem;
  }
  .stamp {
    color: var(--muted);
  }
  /* A link of a card is a button to a screen, like those of the text of the answer. */
  .go {
    display: inline-block;
    padding: 0 0.45rem;
    border: 1px solid color-mix(in srgb, var(--accent) 45%, transparent);
    border-radius: 999px;
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 500;
    font-size: 0.78rem;
    line-height: 1.5;
    text-decoration: none;
  }
  .go::after {
    content: ' →';
  }
  .go:hover,
  .go:focus-visible {
    background: var(--accent);
    color: var(--surface);
  }
  /* A compared curve: a stroke and a marker per series, the colour only added to them. The first series, the reference,
     is the thickest and drawn first: the others pass over it, so that two strokes that coincide stay visible by their dashes. */
  .chart {
    --c1: var(--series-1);
    --c2: var(--series-3);
    --c3: var(--series-4);
    --c4: color-mix(in srgb, var(--series-2) var(--c4-keep, 62%), #1a0d2e);
  }
  :global(:root[data-theme='dark']) .chart {
    --c4-keep: 100%;
  }
  .ser {
    fill: none;
    stroke-linejoin: round;
    stroke-width: 1.7;
    vector-effect: non-scaling-stroke;
  }
  .ser.ref {
    stroke-width: 2.6;
  }
  .s1 {
    stroke: var(--c1);
  }
  .s2 {
    stroke: var(--c2);
    stroke-dasharray: 7 4;
  }
  .s3 {
    stroke: var(--c3);
    stroke-dasharray: 0.1 4.4;
    stroke-linecap: round;
    stroke-width: 2.6;
  }
  .s4 {
    stroke: var(--c4);
    stroke-dasharray: 9 3 1.5 3;
  }
  .ser.empty {
    stroke: var(--muted);
    opacity: 0.75;
  }
  .mk {
    stroke: var(--panel);
    stroke-width: 1.6;
    stroke-linejoin: round;
  }
  .m1 {
    fill: var(--c1);
  }
  .m2 {
    fill: var(--c2);
  }
  .m3 {
    fill: var(--c3);
  }
  .m4 {
    fill: var(--c4);
  }
  .mk.empty {
    fill: var(--panel);
    stroke: var(--muted);
    stroke-width: 1.4;
  }
  .key {
    flex: none;
    display: block;
  }
  .legend.multi {
    display: grid;
    gap: 0.3rem;
    margin: 0.4rem 0 0;
  }
  .legend.multi li {
    display: grid;
    grid-template-columns: 34px minmax(0, 1fr) auto;
    gap: 0 0.5rem;
    align-items: center;
    color: var(--text);
    font-size: 0.78rem;
    min-width: 0;
  }
  .nm {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .vv {
    font-variant-numeric: tabular-nums;
    text-align: right;
    font-size: 0.82rem;
    white-space: nowrap;
  }
  .vv.none {
    font-size: 0.74rem;
    color: var(--warn-ink);
    font-weight: 500;
  }
  .sub2 {
    grid-column: 2 / -1;
    font-size: 0.7rem;
    color: var(--muted);
  }
  .gap {
    color: var(--text);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .is-empty .nm {
    color: var(--muted);
    font-style: italic;
  }
  .links {
    display: flex;
    flex-wrap: wrap;
    gap: 0.25rem 0.4rem;
  }
</style>
