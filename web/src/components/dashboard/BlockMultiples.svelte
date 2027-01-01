<script lang="ts">
  // The body of a block of the form `multiples`: one small curve per object, in a flat grid or in one frame per rack, drawn in an svg at the
  // measured size of the body. The grid comes from `layout`, the scales from `scaleOf`. A tile is a link to the page of its object.
  import type { DashboardBlock, DashboardBlockData, DashboardObject } from '../../lib/api';
  import { atLeast } from '../../lib/dashboardPartial';
  import { value as figure } from '../../lib/chart';
  import { chartUnit } from '../../lib/dashboardChart';
  import { commonPrefix, shortName } from '../../lib/dashboardNames';
  import { FRAME_PAD, FRAME_TITLE_H, LEGEND_H, TILE_GAP, FRAME_GAP, layout, scaleOf, type TileGrid } from '../../lib/dashboardMultiples';
  import { isPairs, objectLabel, objectPath } from '../../lib/dashboardPage';
  import { measureWord, nearest } from '../../lib/dashboardRead';
  import { timeOfDay } from '../../lib/format';
  import { hideTip, showTip } from '../../lib/tip';
  import { reading, span, type Options, type Reading } from '../../lib/readout';
  import { onHide } from './onHide';
  import { fitMiddle } from '../../lib/fitText';
  import { t } from '../../lib/i18n';
  import { rackPaint } from '../../lib/groupDraw';

  let { block, data }: { block: DashboardBlock; data: DashboardBlockData } = $props();
  const pair = $derived(isPairs(block));

  const uid = $props.id();
  const FS = 12; // the smallest size of the charter
  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let family = $state('');
  let face = $state('');
  $effect(() => {
    if (!box) return;
    const cs = getComputedStyle(box);
    family = cs.fontFamily;
    face = cs.getPropertyValue('--font').trim() || 'sans-serif';
  });

  const objects = $derived(data.objects);
  const unit = $derived(chartUnit(data.unit));
  const cluster = $derived(block.clusters[0] ?? '');
  const sc = $derived(scaleOf(objects, block.scale));
  // The groups of the answer, in its order (a rack each for the brokers, one group for the others).
  const groups = $derived.by(() => {
    const out: { name: string; start: number; n: number }[] = [];
    objects.forEach((o, i) => {
      const g = o.group ?? '';
      const last = out[out.length - 1];
      if (last && last.name === g) last.n++;
      else out.push({ name: g, start: i, n: 1 });
    });
    return out;
  });
  // One pixel aside: the measured width is rounded, and the edge of the last frame fell outside.
  const lay = $derived(layout(w - 1, h, groups.map((g) => g.n), block.w, data.more));
  const prefix = $derived(block.object === 'broker' ? '' : commonPrefix(objects.map((o) => objectLabel(o.name, pair)), block.title ?? ''));
  const win = $derived(t(`dashboard.window.${block.window === 'now' ? '1h' : block.window}` as never));
  const legend = $derived(
    sc.shared ? `${t('dashboard.multiples.shared')} · 0 – ${figure(sc.max, unit)} · ${win}` : `${t('dashboard.multiples.own')} · ${win}`,
  );
  const f = (v: number) => Math.round(v * 10) / 10;

  type Tile = { o: DashboardObject; i: number; x: number; y: number; w: number; h: number; value: boolean };
  type More = { x: number; y: number; w: number; h: number; n: number };
  type Frame = { x: number; y: number; w: number; h: number; name: string; tiles: Tile[]; more?: More };

  /** The tiles of one grid whose origin is (x0, y0): the objects from `start`, `grid.shown` of them, and the cell of « + N autres ». */
  function place(grid: TileGrid, start: number, x0: number, y0: number): { tiles: Tile[]; more?: More } {
    const cell = (k: number) => ({ x: f(x0 + (k % grid.cols) * (grid.tile.w + TILE_GAP)), y: f(y0 + Math.floor(k / grid.cols) * (grid.tile.h + TILE_GAP)), w: f(grid.tile.w), h: f(grid.tile.h) });
    const tiles = Array.from({ length: grid.shown }, (_, k): Tile => ({ o: objects[start + k], i: start + k, ...cell(k), value: grid.value }));
    return { tiles, more: grid.hidden > 0 ? { ...cell(grid.shown), n: grid.hidden } : undefined };
  }
  const top = LEGEND_H + TILE_GAP;
  const frames = $derived.by((): Frame[] => {
    if (lay.mode !== 'frames') return [];
    return lay.frames.map((fr) => {
      const g = groups[fr.group];
      const x = fr.group * (fr.w + FRAME_GAP);
      return { x, y: top, w: fr.w, h: lay.frameH, name: g.name || t('dashboard.topology.noRack'), ...place(fr, g.start, x + FRAME_PAD, top + FRAME_TITLE_H) };
    });
  });
  const flat = $derived(lay.mode === 'flat' ? place(lay, 0, 0, top) : { tiles: [] as Tile[], more: undefined as More | undefined });

  /** The curve of a tile: the line and the area under it, in the room (x, y, cw, ch), against the maximum `max`; `at` gives the place of a point on it. */
  function curve(o: DashboardObject, x: number, y: number, cw: number, ch: number, max: number) {
    const pts = o.points ?? [];
    if (pts.length < 2) return { line: '', area: '', at: undefined, dot: pts.length === 1 ? ([f(x + cw / 2), f(y + ch - (max > 0 ? Math.min(pts[0].v / max, 1) : 0) * ch)] as [number, number]) : undefined };
    const t0 = pts[0].t;
    const span = pts[pts.length - 1].t - t0 || 1;
    const xs = (p: { t: number }) => f(x + ((p.t - t0) / span) * cw);
    const ys = (v: number) => f(y + ch - (max > 0 ? Math.min(Math.max(v, 0) / max, 1) : 0) * ch);
    const path = pts.map((p) => `${xs(p)} ${ys(p.v)}`).join('L');
    return { line: `M${path}`, area: `M${xs(pts[0])} ${f(y + ch)}L${path}L${xs(pts[pts.length - 1])} ${f(y + ch)}Z`, at: (p: { t: number; v: number }): [number, number] => [xs(p), ys(p.v)], dot: undefined };
  }
  // The room of the curve in a tile (shared by the drawing and the reading of the pointer).
  const room = (tl: Tile) => ({ x: tl.x + 4, y: tl.y + 20, w: tl.w - 8, h: Math.max(4, tl.h - 20 - 4) });
  const label = (o: DashboardObject) => (block.object === 'broker' ? o.name : shortName(objectLabel(o.name, pair), prefix));
  // Who a bubble speaks of: a bare number gets its kind ("broker 2"), as under the figure of an indicator.
  const who = (o: DashboardObject) => (/^\d+$/.test(o.name) ? `${block.object} ${o.name}` : objectLabel(o.name, pair));
  const word = $derived(measureWord(t(`dashboard.measure.${block.measure}` as never)));
  // What a tile says: its name, then the measure and its value; with a point read on the curve, the value of that point and its time.
  const exact = (o: DashboardObject, pt?: { t: number; v: number }) =>
    o.gone
      ? `${who(o)} · ${t('dashboard.multiples.gone')}`
      : o.value === undefined
        ? `${who(o)} · ${t('dashboard.multiples.noMeasure')}`
        : pt
          ? `${who(o)} · ${t('dashboard.read.value', { word, value: figure(pt.v, unit) })} · ${timeOfDay(pt.t * 1000)}`
          : `${who(o)} · ${t('dashboard.read.value', { word, value: atLeast(o, figure(o.value, unit)) })}${o.value_partial ? ` · ${t('dashboard.partial.measured', { n: o.value_partial.measured, of: o.value_partial.of })}` : ''}`;
  // The point read under the pointer: the tile and the index of the point, one at a time.
  let read = $state<{ i: number; k: number } | undefined>();
  // A tile with a curve says the point under the pointer in the white bubble; the others keep the sentence of the tile.
  const curved = (o: DashboardObject) => !o.gone && (o.points?.length ?? 0) > 1;
  function move(e: Event, tl: Tile) {
    if (curved(tl.o)) hideTip(e.currentTarget as Element);
    else showTip(e.currentTarget as Element, exact(tl.o));
  }
  function readAt(ratio: number, tl: Tile): Reading | null {
    const pt = nearest(tl.o.points ?? [], ratio);
    read = pt ? { i: tl.i, k: pt.i } : undefined;
    const part = tl.o.value_partial;
    // What the figure of the tile covers (its « ≥ ») stays readable under the point.
    const more = part && t('dashboard.partial.measured', { n: part.measured, of: part.of });
    return pt ? { when: span(pt.t * 1000, 0), lines: [{ colour: 'var(--series-1)', name: `${who(tl.o)} · ${word}`, value: figure(pt.v, unit) }], more } : null;
  }
  const readingOf = (tl: Tile): Options => {
    const r = room(tl);
    const n = curved(tl.o) ? Math.round(r.w) : 0;
    return { n, x0: r.x, x1: r.x + r.w, read: (i) => readAt((i + 0.5) / n, tl) };
  };
  const unread = (tl: Tile) => () => void (read?.i === tl.i && (read = undefined));
  const leave = (e: Event) => hideTip(e.currentTarget as Element);
  const valueText = (o: DashboardObject) => (o.gone ? t('dashboard.multiples.gone') : o.value === undefined ? '' : atLeast(o, figure(o.value, unit)));
  // The colour of a rack is its rank among the racks, as in the physical view.
  const rackNames = $derived([...new Set(data.objects.map((o) => o.group ?? '').filter(Boolean))].sort());
  // The width of a text in a font, by the canvas (the same measure as fitMiddle).
  let ctx: CanvasRenderingContext2D | null | undefined;
  function textW(text: string, font: string): number {
    ctx ??= typeof document === 'undefined' ? null : document.createElement('canvas').getContext('2d');
    if (!ctx) return text.length * 7;
    ctx.font = font;
    return Math.ceil(ctx.measureText(text).width);
  }
  const valueW = (s: string) => textW(s, `${FS}px ${family}`);
  const NAME_MIN_W = 28; // the value shows only when the name keeps this much, or its whole width when it is shorter
  const showValue = (tl: Tile, vt: string) =>
    tl.value && !!vt && tl.w - 12 - valueW(vt) - 6 >= Math.min(NAME_MIN_W, textW(label(tl.o), `600 13px ${family}`));
  // Without frames (a small block), a broker says its rack in small where its value would be, when it fits beside its id.
  function rackOf(tl: Tile): string {
    if (lay.mode !== 'flat' || block.object !== 'broker' || !tl.o.group) return '';
    const room = tl.w - 12 - textW(label(tl.o), `600 13px ${family}`) - 6;
    return textW(tl.o.group, `${FS}px ${family}`) <= room ? tl.o.group : '';
  }
  const nameAvail = (tl: Tile, vt: string) => tl.w - 12 - (showValue(tl, vt) ? valueW(vt) + 6 : 0);
</script>

{#snippet tileBody(tl: Tile)}
  {@const o = tl.o}
  {@const none = !o.points || o.points.length === 0}
  {@const vt = valueText(o)}
  {@const rm = room(tl)}
  {@const cy = rm.y}
  {@const ch = rm.h}
  {@const c = curve(o, rm.x, cy, rm.w, ch, sc.of[tl.i] ?? 0)}
  {@const rp = read?.i === tl.i && c.at ? o.points?.[read.k] : undefined}
  {@const rxy = rp && c.at ? c.at(rp) : undefined}
  <!-- One group as the root: the snippet is then built in the SVG namespace (a <title> first would make it HTML, and nothing would show). -->
  <g>
  <rect class="tile" x={tl.x} y={tl.y} width={tl.w} height={tl.h} rx="4" fill={`url(#mt-bg-${uid})`} />
  {#if nameAvail(tl, vt) > 0}<text class="name" x={tl.x + 6} y={tl.y + 14} font-size={FS}>{fitMiddle(label(o), nameAvail(tl, vt), `600 13px ${family}`)}</text>{/if}
  {#if showValue(tl, vt)}
    <text class="val" class:gone={o.gone} x={tl.x + tl.w - 6} y={tl.y + 14} font-size={FS} text-anchor="end">{vt}</text>
  {:else if rackOf(tl)}
    <text class="rk" x={tl.x + tl.w - 6} y={tl.y + 14} font-size={FS} text-anchor="end">{rackOf(tl)}</text>
  {/if}
  {#if none}
    <rect class="hatch" x={tl.x + 4} y={cy} width={tl.w - 8} height={ch} fill={`url(#mt-hatch-${uid})`} />
    {#if tl.w - 8 >= 84 && ch >= 14}<text class="nomeasure" x={tl.x + tl.w / 2} y={cy + ch / 2 + 3} font-size={FS} text-anchor="middle">{o.gone ? t('dashboard.multiples.gone') : t('dashboard.multiples.noMeasure')}</text>{/if}
  {:else if c.dot}
    <circle class="dot" class:gone={o.gone} cx={c.dot[0]} cy={c.dot[1]} r="1.6" />
  {:else}
    <path class="ar" class:gone={o.gone} d={c.area} fill={`url(#${o.gone ? 'mt-gone' : 'mt-ar'}-${uid})`} />
    <path class="ln" class:gone={o.gone} d={c.line} />
    {#if rxy}
      <line class="rl" x1={rxy[0]} x2={rxy[0]} y1={cy} y2={cy + ch} />
      <circle class="rd" class:gone={o.gone} cx={rxy[0]} cy={rxy[1]} r="2.5" />
    {/if}
  {/if}
  </g>
{/snippet}

{#snippet tileView(tl: Tile)}
  {@const o = tl.o}
  <!-- Inside a group, so that the link is built in the SVG namespace (alone at the root of a snippet, <a> is HTML). -->
  <g>
  {#if o.name}
    <a href={objectPath(cluster, block.object, o.name, pair)} data-testid="multiples-tile" data-object={o.name} data-gone={o.gone ? '' : undefined} aria-label={exact(o)} onpointerenter={(e) => move(e, tl)} onpointerleave={leave} onfocus={(e) => showTip(e.currentTarget, exact(o))} onblur={leave} use:reading={readingOf(tl)} use:onHide={unread(tl)}>{@render tileBody(tl)}</a>
  {:else}
    <g role="group" data-testid="multiples-tile" data-object={o.name} data-gone={o.gone ? '' : undefined} aria-label={exact(o)} onpointerenter={(e) => move(e, tl)} onpointerleave={leave} use:reading={readingOf(tl)} use:onHide={unread(tl)}>{@render tileBody(tl)}</g>
  {/if}
  </g>
{/snippet}

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h} data-testid="dashboard-multiples" data-block-form={block.form}>
  {#if objects.length === 0}
    <p class="muted" data-testid="dashboard-empty-series">{t('dashboard.multiples.empty')}</p>
  {:else if w > 0 && h > 0}
    <svg width={w} height={h} viewBox={`0 0 ${w} ${h}`} role="group" aria-label={legend}>
      <defs>
        <linearGradient id={`mt-ar-${uid}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="a0" /><stop offset="1" class="a1" /></linearGradient>
        <linearGradient id={`mt-gone-${uid}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="g0" /><stop offset="1" class="g1" /></linearGradient>
        <linearGradient id={`mt-bg-${uid}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="b0" /><stop offset="1" class="b1" /></linearGradient>
        <linearGradient id={`mt-fr-${uid}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="f0" /><stop offset="1" class="f1" /></linearGradient>
        <pattern id={`mt-hatch-${uid}`} width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="5" class="hl" /></pattern>
      </defs>
      <text class="legend" data-testid="multiples-legend" x={w - 1} y={11} font-size={FS} text-anchor="end">{fitMiddle(legend, w, `${FS}px ${family}`)}</text>
      {#if lay.mode === 'frames'}
        {#each frames as fr}
          <g data-testid="multiples-frame" data-rack={fr.name}>
            <rect class="frame" x={fr.x} y={fr.y} width={fr.w} height={fr.h} rx="6" style="fill: color-mix(in srgb, {rackPaint(fr.name, rackNames)} 7%, var(--surface)); stroke: color-mix(in srgb, {rackPaint(fr.name, rackNames)} 35%, var(--surface))" />
            <text class="rack" x={fr.x + 8} y={fr.y + 16} font-size={FS} style="fill: color-mix(in srgb, {rackPaint(fr.name, rackNames)} 75%, var(--text))">{fitMiddle(fr.name, fr.w - 16, `${FS}px ${face}`)}</text>
            {#each fr.tiles as tl (tl.i)}{@render tileView(tl)}{/each}
            {#if fr.more}{@render moreView(fr.more)}{/if}
          </g>
        {/each}
      {:else}
        {#each flat.tiles as tl (tl.i)}{@render tileView(tl)}{/each}
        {#if flat.more}{@render moreView(flat.more)}{/if}
      {/if}
    </svg>
  {/if}
</div>

{#snippet moreView(m: More)}
  {@const s = t('dashboard.multiples.more', { n: m.n })}
  <g data-testid="multiples-more">
    <title>{s}</title>
    <rect class="tile dashed" x={m.x} y={m.y} width={m.w} height={m.h} rx="4" fill="none" />
    <text class="more" x={m.x + m.w / 2} y={m.y + m.h / 2 + 4} font-size={FS} text-anchor="middle">{fitMiddle(s, m.w - 8, `${FS}px ${family}`)}</text>
  </g>
{/snippet}

<style>
  .fill {
    flex: 1;
    min-height: 0;
    min-width: 0;
    overflow: hidden;
  }
  svg {
    display: block;
    overflow: hidden;
  }
  a {
    cursor: pointer;
    outline: none;
  }
  a:focus-visible .tile {
    stroke: var(--accent, var(--series-1));
    stroke-width: 2;
  }
  .tile {
    stroke: var(--border);
    stroke-width: 1;
  }
  .tile.dashed {
    stroke-dasharray: 3 3;
  }
  .frame {
    stroke: var(--border);
    stroke-width: 1;
  }
  .b0 {
    stop-color: var(--surface);
  }
  .b1 {
    stop-color: color-mix(in srgb, var(--series-1) 5%, var(--surface));
  }
  .f0 {
    stop-color: color-mix(in srgb, var(--series-1) 7%, var(--surface));
  }
  .f1 {
    stop-color: var(--surface);
  }
  .a0 {
    stop-color: var(--series-1);
    stop-opacity: 0.38;
  }
  .a1 {
    stop-color: var(--series-1);
    stop-opacity: 0;
  }
  .g0 {
    stop-color: var(--muted);
    stop-opacity: 0.35;
  }
  .g1 {
    stop-color: var(--muted);
    stop-opacity: 0;
  }
  .ln {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.4;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .ln.gone {
    stroke: var(--muted);
  }
  .dot {
    fill: var(--series-1);
  }
  .dot.gone {
    fill: var(--muted);
  }
  .rl {
    stroke: var(--muted);
    stroke-opacity: 0.5;
    pointer-events: none;
  }
  .rd {
    fill: var(--series-1);
    stroke: var(--surface);
    stroke-width: 1;
    pointer-events: none;
  }
  .rd.gone {
    fill: var(--muted);
  }
  .hl {
    stroke: color-mix(in srgb, var(--muted) 40%, transparent);
    stroke-width: 1;
  }
  .name {
    fill: var(--fg, currentColor);
    font-weight: 600;
  }
  .val {
    fill: var(--fg, currentColor);
  }
  .val.gone,
  .legend,
  .rack,
  .rk,
  .more,
  .nomeasure {
    fill: var(--muted);
  }
  .name,
  .val {
    font-size: var(--t2);
  }
</style>
