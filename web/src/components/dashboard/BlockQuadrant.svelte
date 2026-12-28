<script lang="ts" module>
  let seq = 0;
</script>

<script lang="ts">
  // The form `quadrant`: one point per object placed by two measures, the medians in dashes cutting four named quadrants, the area of a
  // point following a third measure, a point in trouble in red. A log axis says so; the zero of a linear axis sits on its edge.
  import { inkOf, paintOf } from '../../lib/dashboardInk';
  import type { DashboardBlock, DashboardBlockData } from '../../lib/api';
  import { niceTop, short, value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { agreement, lowerFirst } from '../../lib/dashboardDescribe';
  import { objectLabel, objectPath } from '../../lib/dashboardPage';
  import { boxesOverlap, insideAnchor, thinLabels } from '../../lib/dashboardLabels';
  import { fitLines, fitMiddle, textWidth } from '../../lib/fitText';
  import { t } from '../../lib/i18n';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();

  const uid = `qd${++seq}`;
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const PX = 12; // the smallest size of the charter
  const LINE = 15;
  const RMIN = 5;
  const RMAX = 18;
  const MARK = 3; // the most extreme points that carry their name, besides the hot ones
  const font = $derived(`${PX}px ${face}`);

  const q = $derived(data.quadrant);
  const cluster = $derived(block.clusters[0] ?? '');
  const ux = $derived(chartUnit(q?.x_unit ?? ''));
  const uy = $derived(chartUnit(q?.y_unit ?? ''));
  // The noun of a measure: its name without the unit in parentheses, in lower case.
  const noun = (m: string) => t(`dashboard.measure.${m}` as never).replace(/\s*\(.*\)$/, '');

  const pts = $derived((q?.points ?? []).filter((p): p is typeof p & { x: number; y: number } => p.x != null && p.y != null));
  // The left margin holds the widest tick of the vertical axis, measured with the font it is written in.
  const left = $derived.by(() => {
    const c = typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d');
    if (!c) return 44;
    c.font = font;
    return Math.ceil(Math.max(0, ...ay.ticks.map((k) => c.measureText(short(k.v, uy)).width))) + 10;
  });
  const plot = $derived({ l: left, r: Math.max(left + 40, w - 10), t: LINE + 9, b: Math.max(60, h - 52) });

  /** An axis: where a value falls from 0 to 1, and its ticks. */
  function axis(values: number[], log: boolean, unit: string) {
    const max = Math.max(...values, 0);
    if (log) {
      const pos = values.filter((v) => v > 0);
      const lo = Math.floor(Math.log10(pos.length > 0 ? Math.min(...pos) : 1));
      const hi = Math.max(lo + 1, Math.ceil(Math.log10(Math.max(...pos, 1))));
      const span = hi - lo;
      const pass = Math.max(1, Math.ceil(span / 5));
      const ticks: { v: number; f: number }[] = [];
      for (let e = lo; e <= hi; e += pass) ticks.push({ v: 10 ** e, f: (e - lo) / span });
      return { at: (v: number) => (v > 0 ? Math.min(1, Math.max(0, (Math.log10(v) - lo) / span)) : 0), ticks };
    }
    const top = niceTop(max, unit) || 1;
    return { at: (v: number) => Math.min(1, Math.max(0, v / top)), ticks: [0, 1, 2, 3, 4].map((i) => ({ v: (top * i) / 4, f: i / 4 })) };
  }
  const ax = $derived(axis(pts.map((p) => p.x), q?.log_x ?? false, ux));
  const ay = $derived(axis(pts.map((p) => p.y), q?.log_y ?? false, uy));
  const px = (v: number) => plot.l + ax.at(v) * (plot.r - plot.l);
  const py = (v: number) => plot.b - ay.at(v) * (plot.b - plot.t);
  const mx = $derived(q?.median_x != null && (!q.log_x || q.median_x > 0) ? px(q.median_x) : null);
  const my = $derived(q?.median_y != null && (!q.log_y || q.median_y > 0) ? py(q.median_y) : null);

  const sizeMax = $derived(Math.max(0, ...pts.map((p) => p.size ?? 0)));
  const radius = (s: number | null) => (!q?.size ? 7 : sizeMax > 0 && s ? Math.max(RMIN, RMIN + (RMAX - RMIN) * Math.sqrt(s / sizeMax)) : RMIN);

  // The names written: the hot points, then the most extreme ones on each axis and in size.
  const named = $derived.by(() => {
    const set = new Set<string>(pts.filter((p) => p.hot).map((p) => p.name));
    const top = (by: (p: (typeof pts)[number]) => number) => [...pts].sort((a, b) => by(b) - by(a)).slice(0, 1).forEach((p) => set.size < MARK + pts.filter((o) => o.hot).length && set.add(p.name));
    top((p) => p.x);
    top((p) => p.y);
    if (q?.size) top((p) => p.size ?? 0);
    return set;
  });

  // The two halves of the name of a quarter (the part of X, the part of Y), cut in the template and not in the text, for a measure can hold a comma.
  const quadParts = (hx: boolean, hy: boolean) => {
    const grade = (m: string, hi: boolean) => t(`dashboard.quadrant.${hi ? 'hi' : 'lo'}${agreement(noun(m))}` as never);
    const vals = [lowerFirst(noun(q?.x ?? '')), grade(q?.x ?? '', hx), lowerFirst(noun(q?.y ?? '')), grade(q?.y ?? '', hy)];
    const tpl = t('dashboard.quadrant.quad', { x: '\u0001', xv: '\u0002', y: '\u0003', yv: '\u0004' });
    return tpl.split(', ').map((half) => half.replace(/[\u0001-\u0004]/g, (c) => vals[c.charCodeAt(0) - 1]));
  };
  const xmid = $derived(mx ?? (plot.l + plot.r) / 2);
  const ymid = $derived(my ?? (plot.t + plot.b) / 2);
  /** A text on two lines when it does not hold on one, cut at its end when it does not hold on two. */
  const wrapped = (text: string, avail: number): string[] => {
    const words = text.split(' ');
    const holds = (n: number) => textWidth(words.slice(0, n).join(' '), font) <= avail && textWidth(words.slice(n).join(' '), font) <= avail;
    if (holds(words.length)) return [text];
    const n = words.map((_, i) => words.length - 1 - i).find((k) => k > 0 && holds(k));
    return n ? [words.slice(0, n).join(' '), words.slice(n).join(' ')] : [fitLines(text, avail, font, 1)];
  };
  // In the corner of the quarter, or `near` the median.
  const cell = (halves: string[], hx: boolean, hy: boolean, near: boolean) => {
    const name = halves.join(', ');
    const x0 = hx ? xmid : plot.l;
    const x1 = hx ? plot.r : xmid;
    // On one line when it fits the quarter, else the part of X then the part of Y.
    const avail = Math.max(20, x1 - x0 - 12);
    const parts = textWidth(name, font) <= avail ? [name] : halves;
    const lines = parts.flatMap((l) => wrapped(l, avail));
    const more = (lines.length - 1) * LINE;
    const y = near ? (hy ? ymid - 6 - more : ymid + PX + 4) : hy ? plot.t + PX + 2 : plot.b - 6 - more;
    return { lines, full: name, x: hx ? plot.r - 6 : plot.l + 6, y, anchor: hx ? 'end' : 'start' };
  };
  // The points and their names have priority: the text of a quarter goes near the median when its corner is taken, and is left out when both are.
  const cells = $derived.by(() => {
    const free = (c: ReturnType<typeof cell>) => {
      const wd = Math.max(...c.lines.map((l) => textWidth(l, font)));
      const box = { x0: c.anchor === 'end' ? c.x - wd : c.x, x1: c.anchor === 'end' ? c.x : c.x + wd, y0: c.y - PX, y1: c.y + (c.lines.length - 1) * LINE + 3 };
      if (box.y0 < plot.t || box.y1 > plot.b) return false;
      if (pts.some((p) => boxesOverlap(box, { x0: px(p.x) - radius(p.size), x1: px(p.x) + radius(p.size), y0: py(p.y) - radius(p.size), y1: py(p.y) + radius(p.size) }))) return false;
      return !labels.some((l) => {
        const lw = textWidth(l.text, font);
        return boxesOverlap(box, { x0: l.right ? l.x : l.x - lw, x1: l.right ? l.x + lw : l.x, y0: l.y - PX, y1: l.y + 3 });
      });
    };
    return [[true, true], [false, true], [true, false], [false, false]].flatMap(([hx, hy]) => [false, true].map((near) => cell(quadParts(hx, hy), hx, hy, near)).find(free) ?? []);
  });
  // thinned on the baselines they are drawn at (the bottom one sits on the axis, the others 4 px lower than their tick)
  const yShown = $derived(thinLabels(ay.ticks.map((k) => plot.b - k.f * (plot.b - plot.t) + (k.f === 0 ? 0 : 4)), PX + 2));

  const tip = (p: { name: string; x: number; y: number; size: number | null }) =>
    [objectLabel(p.name), figure(p.x, ux), figure(p.y, uy), ...(q?.size && p.size != null ? [figure(p.size, chartUnit(q.size_unit))] : [])].join(' · ');
  // The smallest size: points and medians only, no names.
  const tiny = $derived(w < 260 || h < 150);
  // The names written, none over another: the first of two that touch stays, the other is dropped.
  const labels = $derived.by(() => {
    if (tiny) return [];
    const out: { name: string; x: number; y: number; right: boolean; text: string; x0: number; x1: number }[] = [];
    for (const p of pts) {
      if (!named.has(p.name)) continue;
      const cx = px(p.x);
      const cy = py(p.y);
      const r = radius(p.size);
      const right = cx < (plot.l + plot.r) / 2;
      const text = fitMiddle(objectLabel(p.name), Math.max(20, right ? plot.r - cx - r - 4 : cx - r - 4 - plot.l), font);
      const x = right ? cx + r + 4 : cx - r - 4;
      const y = Math.max(plot.t + PX, cy + 4);
      const len = text.length * PX * 0.62;
      const x0 = right ? x : x - len;
      const x1 = right ? x + len : x;
      if (out.some((o) => x0 < o.x1 && o.x0 < x1 && Math.abs(o.y - y) < PX)) continue;
      out.push({ name: p.name, x, y, right, text, x0, x1 });
    }
    return out;
  });
  const anyHot = $derived(pts.some((p) => p.hot));
  const foot = $derived.by(() => {
    const parts: string[] = [];
    if (q?.size) parts.push(t('dashboard.quadrant.sizeFoot', { size: lowerFirst(noun(q.size)) }));
    if (anyHot) parts.push(t('dashboard.quadrant.hot'));
    return parts.join(' · ');
  });
  const xTitle = $derived(`${noun(q?.x ?? '')}${q?.log_x ? ` ${t('dashboard.quadrant.log')}` : ''} →`);
  const yTitle = $derived(`↑ ${noun(q?.y ?? '')}${q?.log_y ? ` ${t('dashboard.quadrant.log')}` : ''}`);
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-quadrant" data-block-form={block.form}>
  {#if !q || pts.length === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.noPoint')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={t('dashboard.quadrant.desc')}>
      <defs>
        {#each [['ok', paintOf(inkOf(block.measure ?? '')).line], ['bad', 'var(--bad)']] as [k, c]}
          <radialGradient id="{uid}-{k}" cx=".35" cy=".3" r=".75">
            <stop offset="0" style:stop-color="color-mix(in srgb, {c} 45%, #fff)" />
            <stop offset="1" style:stop-color={c} />
          </radialGradient>
        {/each}
        <linearGradient id="{uid}-halo" x1="1" y1="0" x2="0" y2="1">
          <stop offset="0" style:stop-color="var(--accent)" stop-opacity=".2" />
          <stop offset="1" style:stop-color="var(--accent)" stop-opacity=".02" />
        </linearGradient>
      </defs>
      <rect x={xmid} y={plot.t} width={Math.max(0, plot.r - xmid)} height={Math.max(0, ymid - plot.t)} fill="url(#{uid}-halo)" />
      <line class="axis" x1={plot.l} y1={plot.b} x2={plot.r} y2={plot.b} />
      <line class="axis" x1={plot.l} y1={plot.t} x2={plot.l} y2={plot.b} />
      {#each ax.ticks as k}
        {@const tk = insideAnchor(plot.l + k.f * (plot.r - plot.l), textWidth(short(k.v, ux), font), w)}
        <text class="mu" x={k.f === 0 ? plot.l : tk.x} y={plot.b + 14} text-anchor={k.f === 0 ? 'start' : tk.anchor} font-size={PX}>{short(k.v, ux)}</text>
      {/each}
      {#each ay.ticks as k, i}
        {#if yShown[i]}<text class="mu" x={plot.l - 5} y={plot.b - k.f * (plot.b - plot.t) + (k.f === 0 ? 0 : 4)} text-anchor="end" font-size={PX}>{short(k.v, uy)}</text>{/if}
      {/each}
      {#if mx != null}<line class="med" data-testid="quadrant-median-x" x1={mx} y1={plot.t} x2={mx} y2={plot.b} />{/if}
      {#if my != null}<line class="med" data-testid="quadrant-median-y" x1={plot.l} y1={my} x2={plot.r} y2={my} />{/if}
      {#each tiny ? [] : cells as c}
        <text class="mu quad" data-testid="quadrant-name" x={c.x} y={c.y} text-anchor={c.anchor} font-size={PX}>{#each c.lines as line, i}<tspan x={c.x} dy={i === 0 ? 0 : LINE}>{line}</tspan>{/each}<title>{c.full}</title></text>
      {/each}
      {#each pts as p (p.name)}
        {#snippet dot()}
          <circle cx={px(p.x)} cy={py(p.y)} r={radius(p.size)} fill="url(#{uid}-{p.hot ? 'bad' : 'ok'})" class="dot" />
          <title>{tip(p)}</title>
        {/snippet}
        <g data-testid="quadrant-point" data-name={p.name} data-hot={p.hot ? 'true' : 'false'}>
          {#if cluster}
            <a href={objectPath(cluster, block.object, p.name)} data-testid="quadrant-link" aria-label={tip(p)}>{@render dot()}</a>
          {:else}
            {@render dot()}
          {/if}
        </g>
      {/each}
      {#each labels as l (l.name)}
        <text class="name" data-testid="quadrant-label" x={l.x} y={l.y} text-anchor={l.right ? 'start' : 'end'} font-size={PX} pointer-events="none">{l.text}</text>
      {/each}
      <text class="mu" x={plot.r} y={h - 22} text-anchor="end" font-size={PX}>{fitMiddle(xTitle, Math.max(20, plot.r - plot.l), font)}</text>
      <text class="mu" x={2} y={PX + 1} font-size={PX} data-testid="quadrant-ytitle">{fitMiddle(yTitle, Math.max(20, w - 4), font)}</text>
      {#if foot}<text class="mu" x={plot.l} y={h - 5} font-size={PX} data-testid="quadrant-foot">{fitMiddle(foot, Math.max(20, w - plot.l), font)}<title>{foot}</title></text>{/if}
    </svg>
  {/if}
</div>

<style>
  .fill {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  svg {
    display: block;
  }
  .axis {
    stroke: var(--border);
  }
  .med {
    stroke: var(--muted);
    stroke-dasharray: 4 4;
    opacity: 0.7;
  }
  .mu {
    fill: var(--muted);
  }
  .quad {
    font-style: italic;
  }
  .name {
    fill: var(--text);
  }
  /* The names of points and of quarters may cross: a rim of the colour of the background keeps both readable. */
  .name,
  .quad {
    paint-order: stroke;
    stroke: var(--panel);
    stroke-width: 3px;
    stroke-linejoin: round;
  }
  a {
    cursor: pointer;
  }
  .dot {
    stroke: var(--panel);
    stroke-width: 1.5;
  }
</style>
