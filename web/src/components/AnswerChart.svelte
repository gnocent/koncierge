<script lang="ts">
  // A chart of an answer of the assistant, a card in the text: a curve with its area, or a ranking in
  // horizontal bars. The values are those the server read (lib/chart.ts); nothing is asked of the API
  // from here, and the window is the one the model read. Drawn with the variables of the theme.
  import { internal } from '../lib/assistant.svelte';
  import { describe, gapText, itemName, itemTip, itemValue, legendName, levelOf, missingWhy, openLabel, seriesLinks, seriesName, niceTop, short, stamp, subtitle, timeTicks, title, unitText, unitWord, value, type Chart } from '../lib/chart';
  import { cut, labelWidth, spreadLabels } from '../lib/lineLabels';
  import { shortDate, shortTime, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';
  import { bandSegments, bandTop, outSegments, usualLegend } from '../lib/dashboardUsual';
  import { inBytes } from '../lib/volume';
  import { edge, hideReading, reading, showReading, span, type Options, type ReadLine } from '../lib/readout';
  import { offsetAt } from '../lib/localDate';
  import { clusters } from '../lib/clusters.svelte';
  import AnswerFlow from './AnswerFlow.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import PinButton from './dashboard/PinButton.svelte';
  import { onHide } from './dashboard/onHide';

  // `bare`: only the drawing, without figure, title or frame, and as high as its parent makes it (a block of the dashboard).
  let { chart, bare = false, paint, wall = false }: {
    /** Dashboard block: the colours of its measure. */
    paint?: { style: string; item: (name: string, v: number) => string };
    wall?: boolean; chart: Chart; bare?: boolean } = $props();
  const uid = $props.id();

  // The links of a card go through the same check as those of the text: a screen of Koncierge only.
  const href = (link?: string) => (link ? internal(link) : null);
  const heading = $derived(title(chart));
  const sub = $derived(subtitle(chart));
  const desc = $derived(describe(chart));

  // --- curve ------------------------------------------------------------------------------
  // The drawing, in its own units; it stretches to the card, and the text of the card stays outside of it.
  // Bare: the drawing takes the size of its box, 1 unit per pixel; otherwise the fixed 340 x 140.
  let boxW = $state(0);
  let boxH = $state(0);
  const W = $derived(bare && boxW > 0 ? boxW : 340);
  const H = $derived(bare && boxH > 0 ? boxH : 140);
  // Bare: the names of the curves are written at their end, in a column reserved on the right (13 px text, 15 px apart).
  const LABEL_FONT = $derived(bare ? 13 : 11);
  const LABEL_GAP = $derived(bare ? 15 : 12);
  // The name of a series at the end of its curve: the reduction of a block (sum, max) is worded, the rest is the label.
  const endName = (label: string | undefined, fallback: string) =>
    label === 'sum' || label === 'max' ? t(`dashboard.reduce.${label}.short`) : label || fallback;
  const crest = 8;
  const ends = $derived.by(() => {
    if (!bare || chart.type !== 'line') return [];
    return multi
      ? series.map((s) => ({ text: endName(s.label, legendName(s)), last: (s.points ?? [])[(s.points?.length ?? 1) - 1] }))
      : [{ text: endName(undefined, seriesName(chart)), last: pts[pts.length - 1] }];
  });
  const room = $derived(bare ? Math.min(Math.max(...ends.map((e) => e.text.length), 0), Math.max(Math.floor((W * 0.3) / (LABEL_FONT * 0.58)), 4), 24) : 0);
  // The last value, abbreviated, after the name: only when name and value together take 40 % of the width at most
  // (else the value goes first, the name keeps the rule above); it is never cut.
  const endVals = $derived(ends.map((e) => (e.last ? short(e.last.v, chart.unit) : '')));
  const valsOn = $derived(bare && room > 0 && labelWidth(room + 1 + Math.max(0, ...endVals.map((v) => v.length)), LABEL_FONT) <= W * 0.4);
  const right = $derived(bare && room > 0 ? 12 + labelWidth(valsOn ? room + 1 + Math.max(0, ...endVals.map((v) => v.length)) : room, LABEL_FONT) : 8);
  const base = $derived(H - 32);

  // A compared curve has two to four series on one axis; a curve of one measure has its points.
  const series = $derived(chart.series ?? []);
  const multi = $derived(series.length > 0);
  const pts = $derived(chart.points ?? []);
  const every = $derived(multi ? series.flatMap((s) => s.points ?? []) : pts);
  const top = $derived(niceTop(Math.max(0, ...every.map((p) => p.v), bandTop(chart.band)), chart.unit));
  // The axis spans the window that was read, widened to the points if the server gave fewer.
  const lo = $derived(Math.min(chart.from || Infinity, ...every.map((p) => p.t)));
  const hi = $derived(Math.max(chart.to || 0, ...every.map((p) => p.t)));
  const x = (at: number) => left + ((at - lo) / Math.max(hi - lo, 1)) * (W - left - right);
  const y = (v: number) => base - (v / top) * (base - crest);
  // The labels at the end of the curves: the column on the right of the plot, 12 px apart.
  const labels = $derived.by(() => {
    const shown = ends.map((e, i) => ({ ...e, i })).filter((e) => e.last);
    const ys = spreadLabels(shown.map((e) => y(e.last!.v) + 4), LABEL_GAP, crest + 4, base);
    return shown.map((e, k) => ({ i: e.i, text: cut(e.text, room), val: endVals[e.i], y: ys[k] }));
  });
  const path = $derived(pts.map((p) => `${x(p.t).toFixed(1)},${y(p.v).toFixed(1)}`).join(' '));
  const area = $derived(pts.length ? `M${x(pts[0].t).toFixed(1)},${base} L${path.replaceAll(' ', ' L')} L${x(pts[pts.length - 1].t).toFixed(1)},${base}Z` : '');
  // Bare: the area of a series under its crest, from the line to the baseline.
  const areaOf = (ps: { t: number; v: number }[]) => (ps.length ? `M${x(ps[0].t).toFixed(1)},${base} L${poly(ps).replaceAll(' ', ' L')} L${x(ps[ps.length - 1].t).toFixed(1)},${base}Z` : '');
  // Bare: the highest point of the first series, marked; its value and time are written (11 px) when there is room above
  // it, or beside it, inside the plot (between the axis and the column of the end labels); else they stay in the bubble.
  const peak = $derived.by(() => {
    const ps = multi ? (series[0]?.points ?? []) : pts;
    if (!bare || chart.type !== 'line' || ps.length < 2) return null;
    const p = ps.reduce((b, q) => (q.v > b.v ? q : b), ps[0]);
    const text = `${value(p.v, chart.unit)}${unitText(chart.unit)} · ${when(p.t)}`;
    const px = x(p.t);
    const py = y(p.v);
    const w = labelWidth(text.length, LABEL_FONT) + 4;
    const edge = W - right;
    let at: { x: number; y: number; anchor: string } | null = null;
    if (edge - left >= w) {
      if (py - 7 - LABEL_FONT >= 0) at = { x: Math.min(Math.max(px - w / 2, left), edge - w), y: py - 7, anchor: 'start' };
      else if (px - 7 - w >= left) at = { x: px - 7, y: py + 4, anchor: 'end' };
      else if (px + 7 + w <= edge) at = { x: px + 7, y: py + 4, anchor: 'start' };
    }
    return { px, py, text, at };
  });
  // The usual range (dashboard option `usual`), behind the first series: the stretches of the band, those of the curve outside
  // it, and the phrase under the plot. Aligned on the points of the first series; nothing without `chart.band`.
  const bandPts = $derived(multi ? (series[0]?.points ?? []) : []);
  const bandPaths = $derived(
    chart.band && bandPts.length > 1
      ? bandSegments(bandPts, chart.band).map((seg) => {
          const up = seg.map((p) => `${x(p.t).toFixed(1)},${y(p.hi).toFixed(1)}`);
          const down = seg.map((p) => `${x(p.t).toFixed(1)},${y(p.lo).toFixed(1)}`).reverse();
          return seg.length > 1 ? `M${up.join(' L')} L${down.join(' L')}Z` : '';
        }).filter(Boolean)
      : [],
  );
  const outPaths = $derived(chart.band && bandPts.length > 1 ? outSegments(bandPts, chart.band.out ?? []).map((seg) => poly(seg)) : []);
  const bandNote = $derived(chart.band ? usualLegend(chart.band, { t: (k, v) => t(k as never, v) }, (v) => `${value(v, chart.unit)}${unitText(chart.unit)}`, offsetAt(chart.band.worst?.t ?? 0)) : null);
  const gridlines = $derived([0, top / 2, top]);
  // Bare: the margin follows the longest label of the axis (11 px text, 6 px from the axis); otherwise 46.
  const left = $derived(bare ? Math.max(30, labelWidth(Math.max(0, ...gridlines.map((g) => short(g, chart.unit).length)), 12) + 10) : 46);
  const ticks = $derived(timeTicks(lo, hi));
  // Bare: the date is written once a day, under the time of the first graduation of that day.
  const dayOf = (at: number) => Math.floor((at + offsetAt(at)) / 86_400_000);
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

  let plot = $state<SVGSVGElement>();
  // Where the pointer stands, to set the bubble at its height; null under the arrow keys.
  let pointerY: number | null = null;

  function move(e: PointerEvent) {
    pointerY = e.clientY;
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const at = lo + (((e.clientX - box.left) / box.width) * W - left) / (W - left - right) * (hi - lo);
    picked = stops.reduce((best, s, i) => (Math.abs(s - at) < Math.abs(stops[best] - at) ? i : best), 0);
  }
  const leave = (e: PointerEvent) => e.pointerType === 'mouse' && (picked = null);
  function arrows(e: KeyboardEvent) {
    pointerY = null;
    const last = stops.length - 1;
    const to = { ArrowLeft: index - 1, ArrowDown: index - 1, ArrowRight: index + 1, ArrowUp: index + 1, Home: 0, End: last }[e.key];
    if (e.key === 'Escape' && picked !== null) picked = null;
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
  // Under the pointer or the arrow keys, the white bubble (`lib/readout`) says the instant and every series at it, with a ring on each.
  $effect(() => {
    const svg = plot;
    if (!svg) return;
    const m = picked === null ? null : svg.getScreenCTM();
    if (!m) return hideReading(svg);
    const style = getComputedStyle(svg);
    const read = multi ? readings : [shown];
    const px = m.a * x(instant) + m.e;
    const ys = read.map((p) => (p ? m.d * y(p.v) + m.f : null));
    const box = svg.getBoundingClientRect();
    const py = pointerY ?? box.top + box.height / 2;
    const gaps = ys.map((at) => (at === null ? Infinity : Math.abs(at - py)));
    const near = gaps.indexOf(Math.min(...gaps));
    const colour = (i: number) => (multi ? style.getPropertyValue(`--c${(i % 4) + 1}`) : 'var(--accent)');
    const lines: ReadLine[] = read.map((p, i) => ({
      colour: colour(i),
      name: multi ? (bare ? endName(series[i].label, legendName(series[i])) : legendName(series[i])) : seriesName(chart),
      value: p ? `${value(p.v, chart.unit)}${unitText(chart.unit)}` : null,
      also: inBytes(p?.v, series[multi ? i : 0]?.mean),
      on: multi && i === near,
    }));
    const dots = ys.flatMap((at, i) => (at === null ? [] : [{ x: px, y: at, colour: colour(i) }]));
    showReading(svg, { x: px, y: py, right: edge(m.a * (W - right) + m.e, m.a * (W - left - right)), dots }, { when: span(instant, 0), lines });
  });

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

  // Bare bars: the rows share the height of the box (pitch = height / rows, 20 px at least, no maximum). What does not fit
  // at 20 px is cut from the end, one row less, and a last row says "+ N more" (N: those cut and those the server set aside).
  let bareW = $state(0);
  let bareH = $state(0);
  // On the board a row is a line of 13 px over its bar; on the wall it grows with the pitch.
  const PITCH_MIN = $derived(wall ? 20 : 27);
  const rows = $derived.by(() => {
    const n = items.length;
    const aside = Math.max(0, (chart.total ?? n) - n);
    if (!(bareH > 0) || n === 0) return { shown: items, more: aside, pitch: PITCH_MIN };
    const need = n + (aside > 0 ? 1 : 0);
    if (bareH / need >= PITCH_MIN) return { shown: items, more: aside, pitch: bareH / need };
    const fit = Math.floor(bareH / PITCH_MIN);
    const shown = Math.min(n, Math.max(fit - 1, 1));
    return { shown: items.slice(0, shown), more: aside + n - shown, pitch: Math.max(PITCH_MIN, bareH / (shown + 1)) };
  });
  // The text grows with the pitch, 11 px at 20 px of pitch up to 18 px at 60; one line under 40 px, the text above the bar from there.
  const rowFont = $derived(wall ? Math.round(Math.min(18, Math.max(11, 11 + (rows.pitch - PITCH_MIN) * 0.175))) : 13);
  const oneLine = $derived(wall && rows.pitch < 40);
  // The short series under a bar (bare only): from a pitch of 28 px, a third of the pitch high, inside the row (it never changes the pitch).
  const SPARK_MIN = 28;
  const sparkOn = $derived(bare && (wall ? rows.pitch >= SPARK_MIN : bareW >= 320));
  const sparkPath = (ps: { t: number; v: number }[] | undefined) => {
    if (!ps || ps.length < 2) return null;
    const t0 = ps[0].t;
    const dt = ps[ps.length - 1].t - t0 || 1;
    const lo = Math.min(...ps.map((p) => p.v));
    const hi = Math.max(...ps.map((p) => p.v));
    const span = hi - lo || 1;
    const pts = ps.map((p) => `${(((p.t - t0) / dt) * 100).toFixed(1)},${(hi === lo ? 15 : 28 - ((p.v - lo) / span) * 26).toFixed(1)}`);
    return { line: `M${pts.join('L')}`, area: `M0,30L${pts.join('L')}L100,30Z` };
  };
  // Under the pointer, the date and the value of a column of the short series; an instant without a point was not measured.
  const sparkRead = (ps: { t: number; v: number }[], name: string, mean?: number): Options => {
    const t0 = ps[0].t;
    const step = Math.min(...ps.slice(1).map((p, i) => p.t - ps[i].t).filter((d) => d > 0));
    const n = Number.isFinite(step) ? Math.round((ps[ps.length - 1].t - t0) / step) + 1 : 0;
    const half = n > 1 ? 50 / (n - 1) : 0;
    return {
      n,
      x0: -half,
      x1: 100 + half,
      top: 0,
      bottom: 30,
      read: (col) => {
        const at = t0 + col * step;
        const p = ps.find((q) => Math.abs(q.t - at) < step / 2);
        return { when: span(at, 0), lines: [{ key: 'v', colour: 'var(--accent)', name, value: p ? `${chart.estimated ? '≈ ' : ''}${value(p.v, chart.unit)}${unitText(chart.unit)}` : null, also: inBytes(p?.v, mean) }] };
      },
    };
  };
  const shareText = (v: number | undefined) => (v === undefined ? '' : v > 0 && v < 0.01 ? '< 1 %' : `${Math.round(v * 100)} %`);
  // The part of the total is drawn only when the row has room for the name, the value and the part (about 0.6 em a character).
  const shareOn = $derived.by(() => {
    if (!bare || bareW <= 0 || rows.more > 0 || rows.shown.every((i) => i.share === undefined)) return false;
    const em = rowFont * 0.6;
    const nums = Math.max(...rows.shown.map((i) => (itemValue(chart, i.value).length + shareText(i.share).length + 1) * em));
    const names = Math.max(...rows.shown.map((i) => itemName(chart, i).length * em));
    return oneLine ? bareW * 0.62 - 20 - 40 >= nums : bareW - 12 >= names + nums;
  });
</script>

{#snippet peakMark(cls: string)}
  {#if peak}
    <circle class="pk {cls}" cx={peak.px} cy={peak.py} r="3.5" data-testid="chart-peak" />
    {#if peak.at}<text class="pkt" x={peak.at.x} y={peak.at.y} text-anchor={peak.at.anchor} font-size={LABEL_FONT}>{peak.text}</text>{/if}
  {/if}
{/snippet}

{#snippet areaGrad(cls: string)}
  <defs>
    <linearGradient id="{uid}-area" x1="0" y1="0" x2="0" y2="1">
      <stop offset="0" class="a0 {cls}" />
      <stop offset="1" class="a1 {cls}" />
    </linearGradient>
  </defs>
{/snippet}

{#snippet axes()}
  {#each gridlines as g (g)}
    <line class="grid" x1={left} x2={W - right} y1={y(g)} y2={y(g)} />
    <text class="ax" x={left - 6} y={y(g) + 3.5} text-anchor="end">{short(g, chart.unit)}</text>
  {/each}
  {#each ticks as k, i (k.at)}
    {@const day = k.step < 24 * 3_600_000}
    <line class="tick" x1={x(k.at)} x2={x(k.at)} y1={base} y2={base + 3} />
    <text class="ax" x={x(k.at)} y={base + 14} text-anchor="middle">{day ? shortTime(k.at) : shortDate(k.at)}</text>
    {#if day && (bare ? i === 0 || dayOf(k.at) !== dayOf(ticks[i - 1].at) : i === 0 || (k.at + offsetAt(k.at)) % 86_400_000 < 60_000)}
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

{#snippet body()}
  {#if chart.type === 'flow'}
    <AnswerFlow {chart} />
  {:else if multi}
    {#if !bare}
    <div class="reads" data-testid="chart-reads">
      <div class="read">
        {#if picked === null}<span class="muted">{t('chart.last')}</span>{/if}
        <b>{when(instant)}</b>
        {#if picked === null && stops.length > 1}<span class="hint">{t('chart.hint')}</span>{/if}
      </div>
      {#if unitWord(chart.unit)}<div class="mm muted">{unitWord(chart.unit)}</div>{/if}
    </div>
    {/if}
    {#if chart.state === 'zero'}<p class="cnote">{t('chart.zero.note')}</p>{/if}
    <!-- Like the curve of one measure: the pointer and the arrow keys pick an instant, the legend below reads every series at it. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <svg
      class="plot"
      bind:clientWidth={boxW}
      bind:clientHeight={boxH}
      viewBox="0 0 {W} {H}"
      role="img"
      tabindex="0"
      aria-label="{heading}, {sub} : {desc}"
      bind:this={plot}
      onpointermove={move}
      onpointerdown={move}
      onpointerleave={leave}
      onblur={() => (picked = null)}
      onkeydown={arrows}
      data-testid="chart-plot"
      use:onHide={() => (picked = null)}
    >
      {#if bare}{@render areaGrad('g1')}{/if}
      {#if bandPaths.length}<defs><linearGradient id="{uid}-band" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="b0" /><stop offset="1" class="b1" /></linearGradient></defs>{/if}
      {@render axes()}
      {#each bandPaths as d, k (k)}<path class="usual-band" d={d} fill="url(#{uid}-band)" data-testid="chart-usual-band" />{/each}
      {#if bare && (series[0]?.points?.length ?? 0) > 1}<path class="area-g" d={areaOf(series[0].points ?? [])} fill="url(#{uid}-area)" />{/if}
      {#each series as s, i (i)}
        {@const ps = s.points ?? []}
        {#if ps.length > 1}<polyline class="ser s{(i % 4) + 1}" class:ref={i === 0} points={poly(ps)} data-testid="chart-line" />{#if s.gone}<line class="ser s{(i % 4) + 1} gone" x1={x(ps[ps.length - 1].t)} x2={x(hi)} y1={y(ps[ps.length - 1].v)} y2={y(ps[ps.length - 1].v)} data-testid="chart-gone" />{/if}{/if}
      {/each}
      {#each outPaths as pp, k (k)}<polyline class="ser ref usual-out" points={pp} data-testid="chart-usual-out" />{/each}
      {#if picked !== null}<line class="rule" x1={x(instant)} x2={x(instant)} y1={crest} y2={base} />{/if}
      {#each series as s, i (i)}
        {@const p = readings[i]}
        {#if p}{@render marker(i, x(p.t), y(p.v), (s.points?.length ?? 0) === 1 ? 5.4 : 3.6)}{/if}
      {/each}
      {@render peakMark('p1')}
      {#each labels as l (l.i)}<text class="endname e{(l.i % 4) + 1}" x={W - right + 5} y={l.y} font-size={LABEL_FONT}>{l.text}{#if valsOn}<tspan class="endval" dx="4">{l.val}</tspan>{/if}</text>{/each}
    </svg>
    {#if bandNote}<p class="usual-note" class:out={bandNote.kind === 'outside'} data-testid="chart-usual-note" data-kind={bandNote.kind}>{bandNote.text}</p>{/if}
    {#if !bare}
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
    {/if}
  {:else if chart.type === 'line' && pts.length === 1}
    <div class="reads">
      <div class="read"><span class="muted">{t('chart.single')}</span> <b class="val">{value(pts[0].v, chart.unit)}</b><span class="muted">{unitText(chart.unit)}</span></div>
    </div>
    <div class="onepoint"><span class="spot" aria-hidden="true"></span><span class="muted">{t('chart.single.note')}</span></div>
  {:else if chart.type === 'line' && shown}
    {#if !bare}
    <div class="reads" data-testid="chart-reads">
      <div class="read">
        {#if picked === null}<span class="muted">{t('chart.last')}</span>{/if}
        <b>{when(shown.t)}</b> · <b class="val">{value(shown.v, chart.unit)}</b><span class="muted">{unitText(chart.unit)}</span>
        {#if picked === null && pts.length > 1}<span class="hint">{t('chart.hint')}</span>{/if}
      </div>
      <div class="mm"><span class="muted">{t('chart.min')}</span> {value(minV, chart.unit)} <span class="muted">· {t('chart.max')}</span> {value(maxV, chart.unit)}</div>
    </div>
    {/if}
    <!-- The pointer and the arrow keys pick a point of the curve; the text above reads it. The drawing is an image
         for a reader who does not see it (its label gives the figures, as in the mock-up), and it takes the focus
         only for the arrow keys. -->
    <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
    <svg
      class="plot"
      bind:clientWidth={boxW}
      bind:clientHeight={boxH}
      viewBox="0 0 {W} {H}"
      role="img"
      tabindex="0"
      aria-label="{heading}, {sub} : {desc}"
      bind:this={plot}
      onpointermove={move}
      onpointerdown={move}
      onpointerleave={leave}
      onblur={() => (picked = null)}
      onkeydown={arrows}
      data-testid="chart-plot"
      use:onHide={() => (picked = null)}
    >
      {#if bare}{@render areaGrad('g0')}{/if}
      {@render axes()}
      {#if bare}<path class="area-g" d={area} fill="url(#{uid}-area)" />{:else}<path class="area" d={area} />{/if}
      <polyline class="ln" points={path} />
      {#if picked !== null}<line class="rule" x1={x(shown.t)} x2={x(shown.t)} y1={crest} y2={base} />{/if}
      <circle class="dot" cx={x(shown.t)} cy={y(shown.v)} r="4" />
      {@render peakMark('p0')}
      {#each labels as l (l.i)}<text class="endname e0" x={W - right + 5} y={l.y} font-size={LABEL_FONT}>{l.text}{#if valsOn}<tspan class="endval" dx="4">{l.val}</tspan>{/if}</text>{/each}
    </svg>
    {#if !bare}
    <ul class="legend" aria-label={t('chart.legend')}>
      <li><i class="sw"></i>{seriesName(chart)}</li>
    </ul>
    {/if}
  {:else if chart.type === 'bars'}
    {#if chart.state === 'zero'}<p class="cnote">{t('chart.zero.note')}</p>{/if}
    {#if sparkOn}
      <svg class="gdefs" width="0" height="0" aria-hidden="true" focusable="false">
        <defs>
          <linearGradient id="{uid}-net-g" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0" class="s0" />
            <stop offset="1" class="s1" />
          </linearGradient>
        </defs>
      </svg>
    {/if}
    <ul class="bars" class:fit={bare} class:one={bare && oneLine} class:board={bare && !wall} data-testid="chart-bars" style={bare ? `--pitch:${rows.pitch}px;--fs:${rowFont}px` : undefined}>
      {#each bare ? rows.shown : items as it, i (i)}
        {@const name = itemName(chart, it)}
        {@const tip = itemTip(chart, it)}
        {@const go = href(it.link)}
        {@const lv = levelOf(chart, it.value)}
        {@const sp = sparkOn ? sparkPath(it.points) : null}
        <li style:--accent={paint?.item(it.full ?? it.label, it.value)} data-testid="chart-bar" class:spark={sp !== null} data-unnamed={it.unnamed ? 'true' : undefined}>
          {#if go}<a class="bl" href={go} title={tip}>{name}</a>{:else}<span class="bl" class:unnamed={it.unnamed} title={tip}>{name}</span>{/if}
          <span class="bv" class:est={chart.estimated}>
            {#if lv !== 'ok'}<b class="flag" aria-hidden="true">▲</b><span class="sr">{t('chart.past')}</span>{/if}
            {#if it.partial}<span title={t('dashboard.partial.measured', { n: it.partial.measured, of: it.partial.of })}>≥ </span>{/if}{itemValue(chart, it.value)}{#if bare && shareOn && it.share !== undefined}<span class="part" data-testid="chart-bar-share">{shareText(it.share)}</span>{/if}
          </span>
          <span class="track">
            <span class="fill {lv}" class:nil={it.value <= 0} class:unnamed={it.unnamed} style="width:{share(it.value)}%"></span>
            {#if limit !== null}<i class="mark" style="left:{limit}%"></i>{/if}
          </span>
          {#if sp}
            <svg class="net" viewBox="0 0 100 30" preserveAspectRatio="none" aria-hidden="true" data-testid="chart-bar-spark" use:reading={sparkRead(it.points!, name, it.mean)}>
              <path d={sp.area} fill="url(#{uid}-net-g)" />
              <path d={sp.line} class="nl" vector-effect="non-scaling-stroke" data-curve="v" />
            </svg>
          {/if}
        </li>
      {/each}
    {#if bare && rows.more > 0}<li class="rest" data-testid="dashboard-more">{t('dashboard.more', { n: rows.more })}</li>{/if}
    </ul>
    {#if limit !== null}
      <ul class="legend" aria-label={t('chart.legend')}>
        <li><i class="sw warn"></i>{t('chart.legend.warn', { value: `${limit} %` })}</li>
      </ul>
    {/if}
    {#if chart.estimated}<p class="cnote" data-testid="chart-estimated">{t('chart.estimated.note')}</p>{/if}
  {/if}
{/snippet}

{#if bare}
  <div class="bare" data-testid="answer-chart-bare" data-kind={chart.type} style={paint?.style} bind:clientWidth={bareW} bind:clientHeight={bareH}>{@render body()}</div>
{:else}
<figure class="chart" data-testid="answer-chart" data-kind={chart.type} aria-labelledby="{uid}-t" aria-describedby="{uid}-d">
  <h4 id="{uid}-t">
    <CurveIcon name={chart.type === 'line' ? 'chart-line' : chart.type === 'flow' ? 'flow' : 'chart-bars'} size={18} testid="chart-icon" />
    <span class="t" title={heading}>{heading}</span>
  </h4>
  <p class="sub">{sub}</p>
  <p class="sr" id="{uid}-d">{desc}</p>

  {@render body()}

  <div class="cfoot">
    <span class="stamp">{stamp(chart.at)}</span>
    {#if chart.pin}<PinButton block={chart.pin} />{/if}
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
{/if}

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
     is the thickest and drawn first: the others pass over it, so that two strokes that coincide stay visible by their dashes.
     The bare mode of a dashboard block has no figure: it carries the colours itself. */
  .chart,
  .bare {
    --c1: var(--series-1);
    --c2: var(--series-3);
    --c3: var(--series-4);
    --c4: color-mix(in srgb, var(--series-2) var(--c4-keep, 62%), #1a0d2e);
  }
  :global(:root[data-theme='dark']) .chart,
  :global(:root[data-theme='dark']) .bare {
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
  /* An object that left: the end of its curve is hatched, from its last point to the edge. */
  .usual-band {
    stroke: none;
  }
  .b0 { stop-color: var(--c1); stop-opacity: 0.28; }
  .b1 { stop-color: var(--c1); stop-opacity: 0.08; }
  .ser.usual-out {
    stroke: var(--bad);
    stroke-dasharray: none;
  }
  .usual-note {
    flex: none;
    margin: 0.1rem 0 0;
    font-size: 12px;
    line-height: 1.25;
    color: var(--muted);
  }
  .usual-note.out {
    color: var(--bad);
  }
  .ser.gone {
    stroke-dasharray: 2 3;
    opacity: 0.6;
  }
  .bare {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    min-width: 0;
  }
  /* The bars of a block: rows of the height the box gives (--pitch), the bar half of it, the text grown with it (--fs). */
  .bars.fit {
    flex: 1;
    min-height: 0;
    margin: 0;
    gap: 0;
    overflow: hidden;
  }
  .bars.fit li {
    height: var(--pitch);
    align-content: safe center;
    gap: calc(var(--pitch) * 0.04) 0.6rem;
  }
  .bars.fit .bl {
    font-size: var(--fs);
  }
  .bars.fit .bv {
    font-size: var(--fs);
  }
  .bars.fit .track {
    height: max(6px, calc(var(--pitch) * 0.5));
  }
  .bars.fit.one li {
    grid-template-columns: minmax(0, 38%) minmax(0, 1fr) auto;
    align-items: center;
  }
  .bars.fit.one .track {
    grid-column: auto;
    grid-row: 1;
    grid-area: auto;
    order: 0;
    height: calc(var(--pitch) * 0.5);
  }
  .bars.fit.one .bl { grid-column: 1; grid-row: 1; }
  .bars.fit.one .track { grid-column: 2; }
  .bars.fit.one .bv { grid-column: 3; grid-row: 1; }
  .bars.fit li.rest {
    display: block;
    height: var(--pitch);
    line-height: var(--pitch);
    font-size: var(--fs);
    color: var(--muted);
  }
  .bars.fit .fill {
    min-width: 3px;
    background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 35%, transparent), var(--accent));
    box-shadow: inset -2px 0 0 color-mix(in srgb, var(--accent) 70%, var(--text));
  }
  .bars.fit .fill.nil {
    min-width: 0;
    box-shadow: none;
  }
  .bars.fit .fill.warn {
    box-shadow: inset -2px 0 0 color-mix(in srgb, var(--warn) 70%, var(--text));
  }
  .bars.fit .fill.bad {
    box-shadow: inset -2px 0 0 color-mix(in srgb, var(--bad) 70%, var(--text));
  }
  .part {
    margin-left: var(--s1);
    color: var(--muted);
    white-space: nowrap;
  }
  /* The series of the object under its bar: a third of the pitch, taken from the row (the row keeps its height). */
  .bars.fit li.spark {
    position: relative;
    box-sizing: border-box;
    padding-bottom: calc(var(--pitch) * 0.33);
  }
  .bars.fit li.spark .track {
    height: max(5px, calc(var(--pitch) * 0.25));
  }
  .bars.fit.one li.spark .track {
    height: max(5px, calc(var(--pitch) * 0.3));
  }
  .net {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    width: 100%;
    height: calc(var(--pitch) * 0.33);
  }
  .gdefs {
    position: absolute;
  }
  .gdefs .s0 {
    stop-color: var(--accent);
    stop-opacity: 0.35;
  }
  .gdefs .s1 {
    stop-color: var(--accent);
    stop-opacity: 0;
  }
  .net .nl {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.2;
    stroke-linejoin: round;
  }
  .bars.fit .fill.warn {
    background: linear-gradient(90deg, color-mix(in srgb, var(--warn) 35%, transparent), var(--warn));
  }
  .bars.fit .fill.bad {
    background: linear-gradient(90deg, color-mix(in srgb, var(--bad) 35%, transparent), var(--bad));
  }
  .bars.board li {
    row-gap: 3px;
  }
  .bars.board .bl,
  .bars.board .bv {
    line-height: 16px;
  }
  .bars.board .track,
  .bars.fit.board li.spark .track {
    height: 8px;
  }
  /* The short series at the right of the row, never under its bar. */
  .bars.fit.board li.spark {
    grid-template-columns: minmax(0, 1fr) auto 56px;
    padding-bottom: 0;
  }
  .bars.board li.spark .track {
    grid-column: 1 / 3;
  }
  .bars.board .net {
    position: static;
    grid-column: 3;
    grid-row: 1 / span 2;
    width: 56px;
    height: 22px;
    align-self: center;
  }
  .bare .bl {
    font-family: var(--font);
    font-size: var(--t2);
  }
  .bare .plot .ax,
  .bare .plot .ax.day {
    font-size: var(--t1);
  }
  .bare .plot {
    flex: 1;
    min-height: 0;
    height: 100%;
    margin-top: 0;
  }
  .endname {
    stroke: none;
    paint-order: stroke;
    font-weight: 600;
  }
  .endname .endval { font-weight: 400; }
  .bare .plot .grid {
    opacity: 0.5;
  }
  .bare .plot .ln {
    stroke-width: 2.6;
  }
  .bare .plot .area-g {
    stroke: none;
  }
  .a0.g0 { stop-color: var(--accent); stop-opacity: 0.45; }
  .a1.g0 { stop-color: var(--accent); stop-opacity: 0; }
  .a0.g1 { stop-color: var(--c1); stop-opacity: 0.45; }
  .a1.g1 { stop-color: var(--c1); stop-opacity: 0; }
  .plot .pk {
    fill: var(--surface);
    stroke-width: 2;
  }
  .plot .pk.p0 { stroke: var(--accent); }
  .plot .pk.p1 { stroke: var(--c1); }
  .plot .pkt {
    fill: var(--text);
    stroke: none;
  }
  .endname.e0 { fill: var(--accent); }
  .endname.e1 { fill: var(--c1); }
  .endname.e2 { fill: var(--c2); }
  .endname.e3 { fill: var(--c3); }
  .endname.e4 { fill: var(--c4); }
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
