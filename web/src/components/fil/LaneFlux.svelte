<script lang="ts">
  // The "Flux" lane of the thread of a topic: what is produced above the axis, what is read mirrored below, the lens of the lag between.
  import { onDestroy, type Snippet } from 'svelte';
  import { useFil, type FilReading } from './context';
  import { band as bandPath, lens, niceScale, peak, ribbon, type Cells } from '../../lib/fil';
  import { lagSeconds } from '../../lib/lagtime';
  import { THRESHOLD } from '../../lib/usual';
  import Lane from './Lane.svelte';
  import { prefs } from '../../lib/prefs.svelte';
  import type { Scale } from '../../lib/heat';

  interface Props {
    produced: Cells;
    /** The produced ribbon in layers, from the bottom (against the axis) to the top; their sum is `produced`, which keeps the scale. At least two: stacked bands. */
    layers?: { id: string; label: string; values: Cells }[];
    /** Prefix of the test ids of the lane. */
    testid?: string;
    read: Cells;
    lag: Cells;
    usual?: Cells | null;
    scale: Scale;
    unit: string;
    /** The rate the lag is turned into time at (the mean read rate, as for the tint of the lens); null or zero: no duration. */
    refRate?: number | null;
    /** Live: the usual band exists only now. */
    live?: boolean;
    /** No consumer group reads the topic. */
    noReader?: boolean;
    fmtRate: (n: number) => string;
    fmtLag: (n: number) => string;
    /** Short forms for the note of the maximum: compact lag with its unit, the hour of the start of the column. */
    fmtLagShort: (n: number) => string;
    fmtWhenShort: (col: number) => string;
    fmtSpan: (seconds: number) => string;
    labels: { produced: string; read: string; usual: string; lag: string; lagMax: string; noData: string; title: string; usualLive: string; zoneLocal: string; zoneUtc: string; noReader: string };
    height?: number;
    present?: Snippet;
    /** A thin line of reference (the mean of the brokers): above the axis, mirrored below when `below` is given; its key in the legend, its value in the bubble. `id` suffixes the test id of the line (`-reference` by default). */
    reference?: { above: Cells; below?: Cells; label: string; id?: string };
    /** Marks on the axis at the columns where the value is above 0, read by the cursor (`tone` tints them). */
    axisRow?: { cells: (number | null)[]; label: string; tone?: 'warn' | 'bad'; fmt: (v: number) => string };
    /** No lens of lag: neither its key nor its drawing. */
    noLag?: boolean;
    /** The read ribbon is not measured: the lower half is hatched and says this text (not a zero). */
    readUnmeasured?: string;
    /** The read ribbon has its own scale and unit (the fallback of a broker without bytes read: messages per second): ticks and bubble use `fmt`/`unit`; the produced ribbon keeps the shared one. */
    readOwn?: { fmt: (n: number) => string; unit: string };
    /** Suffix of the test id of the produced ribbon (`produced` by default). */
    producedId?: string;
    /** The rule of the graduations (`niceScale` by default; `niceScaleBytes` for bytes): it gives the bound and the graduations of the produced side. */
    ticksOf?: (max: number) => { max: number; ticks: number[] };
    /** A layer drawn hatched above the produced ribbon, on top of it (the replication received): it counts in the scale; absent or without a value, nothing is drawn. */
    extra?: { values: Cells; label: string };
    /** The broker is stopped: from this column (fractional, 0 = the whole window) to the right edge the lane is hatched and says `text`. Absent: nothing is drawn. */
    stopped?: { col: number; text: string };
  }
  let { produced, layers = [], testid = 'fil-flux', read, lag, usual = null, scale, unit, refRate = null, live = true, noReader = false, fmtRate, fmtLag, fmtLagShort, fmtWhenShort, fmtSpan, labels, height = 140, present, reference, axisRow, noLag = false, readUnmeasured, readOwn, producedId = 'produced', ticksOf = niceScale, extra, stopped }: Props = $props();

  const fil = useFil();
  const uid = `flux${Math.random().toString(36).slice(2, 8)}`;
  // The gutter around the axis (half-height GUT) holds the lens of the lag (half-height LENS at most); the ribbons stand off it.
  const LENS = 10, GUT = 13, TOP = 5;
  const hasRead = $derived(read.some((v) => v != null));
  const axisY = $derived(height / 2);
  const half = $derived(axisY - TOP - GUT);
  // The usual band: ±THRESHOLD % around the usual of the hour; its upper edge counts in the scale.
  const lo = $derived(live && usual ? usual.map((v) => (v == null ? null : (v * (100 - THRESHOLD)) / 100)) : []);
  const hi = $derived(live && usual ? usual.map((v) => (v == null ? null : (v * (100 + THRESHOLD)) / 100)) : []);
  const extraOn = $derived(!!extra && extra.values.some((v) => v != null && v > 0));
  const top = $derived(extraOn && extra ? produced.map((v, c) => (v == null ? null : v + (extra.values[c] ?? 0))) : produced);
  const max = $derived(ticksOf(Math.max(0, ...top.map((v) => v ?? 0), ...(readOwn ? [] : read).map((v) => v ?? 0), ...hi.map((v) => v ?? 0), ...(reference?.above ?? []).map((v) => v ?? 0), ...(reference?.below ?? []).map((v) => v ?? 0))));
  const readMax = $derived(readOwn ? niceScale(Math.max(0, ...read.map((v) => v ?? 0))) : max);
  const stacked = $derived(layers.length >= 2);
  // The layers' tints: the series in order, without the second one (it is the tint of what is read, below the axis); the remainder
  // (id "__rest") in the muted tone and out of the count.
  const TINTS = [1, 3, 4, 5, 6, 7, 8];
  const tints = $derived.by(() => { let k = 0; return layers.map((l) => (l.id === '__rest' ? 'var(--muted)' : `var(--series-${TINTS[k++ % TINTS.length]})`)); });
  // The stack: the cumulative sum up to each layer (a hole of the produced ribbon is a hole of the stack), the band between two sums.
  const stack = $derived.by(() => {
    if (!stacked) return [];
    let cum: Cells = produced.map((v) => (v == null ? null : 0));
    return layers.map((l, i) => {
      const lower = cum;
      cum = cum.map((c, col) => (c == null || produced[col] == null ? null : c + (l.values[col] ?? 0)));
      return { id: l.id, tint: tints[i], paths: bandPath(lower, cum, 1, fil.win, fil.width, axisY - GUT, half, max.max) };
    });
  });
  const extraPaths = $derived(extraOn ? bandPath(produced, top, 1, fil.win, fil.width, axisY - GUT, half, max.max) : []);
  // A graduation whose label would sit less than 12 px under the one above is not written (the highest is kept, then every other one); its grid line stays.
  const MIN_GAP = 12;
  const written = (ticks: number[], dir: 1 | -1) => {
    const out = new Set<number>();
    let last = Infinity;
    for (const t of [...ticks].reverse()) { const y = yOf(t, dir); if (Math.abs(y - last) >= MIN_GAP) { out.add(t); last = y; } }
    return out;
  };
  const shownAbove = $derived(written(max.ticks, 1));
  const shownBelow = $derived(written(readMax.ticks, -1));
  const rp = $derived(ribbon(produced, 1, fil.win, fil.width, axisY - GUT, half, max.max));
  const rr = $derived(hasRead ? ribbon(read, -1, fil.win, fil.width, axisY + GUT, half, readMax.max) : { segments: [], gaps: [] });
  // Per run of columns that have a usual: the two edges of the band (lines through the centres of the columns) and the veil between them.
  const band = $derived.by(() => {
    const out: { up: string; down: string; veil: string }[] = [];
    let from = -1;
    const close = (to: number) => {
      const cols = Array.from({ length: to - from + 1 }, (_, i) => from + i);
      const pt = (c: number, v: number | null) => `${Math.round(fil.x(c) * 100) / 100} ${Math.round(yOf(v as number, 1) * 100) / 100}`;
      const up = cols.map((c) => pt(c, hi[c] ?? null)), down = cols.map((c) => pt(c, lo[c] ?? null));
      out.push({ up: `M${up.join('L')}`, down: `M${down.join('L')}`, veil: `M${up.join('L')}L${[...down].reverse().join('L')}Z` });
      from = -1;
    };
    hi.forEach((v, c) => { if (v != null) { if (from < 0) from = c; } else if (from >= 0) close(c - 1); });
    if (from >= 0) close(hi.length - 1);
    return out;
  });
  const bandTop = $derived(Math.min(...hi.map((v) => (v == null ? Infinity : yOf(v, 1))), axisY));
  const bandBottom = $derived(Math.max(...lo.map((v) => (v == null ? -Infinity : yOf(v, 1))), 0));
  // The line of reference: runs of columns that have a value, as one path per side.
  const line = (cells: Cells, dir: 1 | -1) => {
    let d = '', pen = false;
    cells.forEach((v, c) => {
      if (v == null) { pen = false; return; }
      d += `${pen ? 'L' : 'M'}${Math.round(fil.x(c) * 100) / 100} ${Math.round(yOf(v, dir) * 100) / 100}`;
      pen = true;
    });
    return d;
  };
  const refAbove = $derived(reference ? line(reference.above, 1) : '');
  const refBelow = $derived(reference?.below && hasRead ? line(reference.below, -1) : '');
  const marks = $derived((axisRow?.cells ?? []).flatMap((v, c) => (v != null && v > 0 ? [c] : [])));
  const lagMax = $derived(noLag ? null : peak(lag));
  const hot = $derived(lagMax && lagMax.value > 0 ? lagMax : null);
  const lensD = $derived(hot ? lens(lag, fil.win, fil.width, axisY, LENS, hot.value) : '');
  // The tint of the lens follows the step of each column: stops of a horizontal gradient at the centre of the columns that have a lag.
  const lensStops = $derived(lag.flatMap((v, c) => (v != null && v > 0 ? [{ at: fil.x(c) / fil.width, cls: scale.cls(v) }] : [])));
    // The crest of a ribbon: its closed path without the two sides and the base, so that the outline does not run along the axis.
  const crest = (d: string) => `M${d.slice(1, -1).split('L').slice(1, -1).join('L')}`;
  const note = $derived.by(() => {
    if (!hot) return null;
    const s = lagSeconds(hot.value, refRate);
    const text = [`${labels.lagMax} ${fmtLagShort(hot.value)}`, s == null ? null : fmtSpan(s), fmtWhenShort(hot.col)].filter(Boolean).join(' · ');
    const w = text.length * 6.4;
    let a = hot.col, b = hot.col;
    while (a > 0 && (lag[a - 1] ?? 0) > 0) a--;
    while (b < lag.length - 1 && (lag[b + 1] ?? 0) > 0) b++;
    const xr = fil.x(b) + 8, xl = fil.x(a) - 8;
    // To the right of the lens when it fits, else to the left; else the lens covers the place of the text: it goes out of the lens, above it, in the gutter.
    if (xr + w <= fil.width) return { text, x: xr, y: axisY + 4, anchor: 'start' };
    if (xl - w >= 0) return { text, x: xl, y: axisY + 4, anchor: 'end' };
    return { text, x: Math.min(Math.max(fil.x(hot.col), w / 2), fil.width - w / 2), y: axisY - LENS - 4, anchor: 'middle' };
  });
  // The ink of the note: a readable ink of the charter by step of the lens, never the fill tint (green on green is unreadable).
  const yOf = (v: number, dir: 1 | -1) => axisY - dir * (GUT + Math.min(v / (dir === -1 ? readMax : max).max, 1) * half);
  const dots = $derived.by(() => {
    const c = fil.cursor;
    if (c == null) return [];
    const out: { id: string; cx: number; cy: number }[] = [];
    if (produced[c] != null) out.push({ id: 'produced', cx: fil.x(c), cy: yOf(produced[c] as number, 1) });
    if (hasRead && read[c] != null) out.push({ id: 'read', cx: fil.x(c), cy: yOf(read[c] as number, -1) });
    return out;
  });

  const tone = (cls: string): FilReading['tone'] => { const n = Number(cls.slice(1)); return n >= 39 ? 'bad' : n >= 20 ? 'warn' : ''; };
  const noteInk = $derived.by(() => { const k = hot ? tone(scale.cls(hot.value)) : ''; return k === 'bad' ? 'var(--bad-ink)' : k === 'warn' ? 'var(--warn-ink)' : 'var(--ok-ink)'; });
  const off = fil.register({
    id: 'flux',
    at: (col) => {
      const out: FilReading[] = [];
      if (produced[col] != null) out.push({ label: labels.produced, value: `${fmtRate(produced[col] as number)} ${unit}` });
      if (extraOn && extra && produced[col] != null && extra.values[col] != null) out.push({ label: `+ ${extra.label}`, value: `${fmtRate(extra.values[col] as number)} ${unit}` });
      if (stacked && produced[col] != null) for (const l of layers) if (l.values[col] != null) out.push({ label: `· ${l.label}`, value: `${fmtRate(l.values[col] as number)} ${unit}` });
      if (hasRead && read[col] != null) out.push({ label: labels.read, value: readOwn ? `${readOwn.fmt(read[col] as number)} ${readOwn.unit}` : `${fmtRate(read[col] as number)} ${unit}` });
      if (reference && reference.above[col] != null) {
        const b = hasRead ? reference.below?.[col] : null;
        out.push({ label: reference.label, value: b != null ? `${fmtRate(reference.above[col] as number)} · ${fmtRate(b)} ${unit}` : `${fmtRate(reference.above[col] as number)} ${unit}` });
      }
      const ax = axisRow?.cells[col];
      if (axisRow && ax != null && ax > 0) out.push({ label: axisRow.label, value: axisRow.fmt(ax), tone: axisRow.tone ?? '' });
      const l = lag[col];
      if (l != null) out.push({ label: labels.lag, value: fmtLag(l), tone: l > 0 ? tone(scale.cls(l)) : '' });
      return out;
    },
  });
  onDestroy(off);
</script>

<Lane title={labels.title} {testid} {height} {present}>
  {#snippet legend()}
    {#if extraOn && extra}<span class="key" data-testid="{testid}-extra-key"><i class="sw sx"></i>{extra.label}</span>{/if}
    {#if stacked}
      {#each layers as l, i (l.id)}<span class="key" data-testid="{testid}-key"><i class="sw" style:background="linear-gradient(180deg, color-mix(in srgb, {tints[i]} 45%, transparent), {tints[i]})"></i>{l.label}</span>{/each}
    {:else}
      <span class="key"><i class="sw sp"></i>{labels.produced}</span>
    {/if}
    <span class="key"><i class="sw sr"></i>{labels.read}</span>
    {#if band.length || !live}<span class="key"><i class="sw su"></i>{live ? labels.usual : labels.usualLive}</span>{/if}
    {#if reference}<span class="key"><i class="sw sm"></i>{reference.label}</span>{/if}
    {#if !noLag}<span class="key"><i class="sw sl"></i>{labels.lag}</span>{/if}
    <span class="zone">{prefs.zone === 'utc' ? labels.zoneUtc : labels.zoneLocal}</span>
  {/snippet}
  {#snippet left()}
    {#each max.ticks as t (t)}
      {#if shownAbove.has(t)}<span class="tick" data-testid="{testid}-tick" style:top="{yOf(t, 1) - 6}px">{fmtRate(t)}</span>{/if}
    {/each}
    {#if hasRead}{#each readMax.ticks as t (t)}{#if shownBelow.has(t)}<span class="tick" data-testid="{testid}-tick" style:top="{yOf(t, -1) - 6}px">{readOwn ? readOwn.fmt(t) : fmtRate(t)}</span>{/if}{/each}{/if}
  {/snippet}
    <svg width={fil.width} {height} role="img" aria-label="{labels.produced} / {labels.read}">
      <defs>
        <pattern id="{uid}-h" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="3" height="6" class="hatch" />
        </pattern>
        <pattern id="{uid}-x" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
          <rect width="2" height="5" class="hx" />
        </pattern>
        {#if stopped}
          <pattern id="{uid}-st" width="7" height="7" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="2" height="7" class="hs" /></pattern>
        {/if}
        <linearGradient id="{uid}-p" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="gp" stop-opacity="0.25" /><stop offset="1" class="gp" stop-opacity="0.8" /></linearGradient>
        <linearGradient id="{uid}-r" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="gr" stop-opacity="0.8" /><stop offset="1" class="gr" stop-opacity="0.25" /></linearGradient>
        {#each stack as b, i (b.id)}
          <linearGradient id="{uid}-s{i}" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color={b.tint} stop-opacity="0.45" /><stop offset="1" stop-color={b.tint} stop-opacity="0.9" /></linearGradient>
        {/each}
        {#if hot}
          <linearGradient id="{uid}-l" gradientUnits="userSpaceOnUse" x1="0" x2={fil.width} y1="0" y2="0">
            {#each lensStops as st, i (i)}<stop offset={st.at} style:stop-color="var(--hm-{st.cls})" />{/each}
          </linearGradient>
          <linearGradient id="{uid}-lv" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1={axisY - LENS} y2={axisY + LENS}>
            <stop offset="0" stop-color="#fff" stop-opacity="0.35" /><stop offset="0.5" stop-color="#fff" stop-opacity="1" /><stop offset="1" stop-color="#fff" stop-opacity="0.35" />
          </linearGradient>
          <mask id="{uid}-lm" maskUnits="userSpaceOnUse" x="0" y={axisY - LENS - 1} width={fil.width} height={2 * LENS + 2}><rect x="0" y={axisY - LENS - 1} width={fil.width} height={2 * LENS + 2} fill="url(#{uid}-lv)" /></mask>
        {/if}
        {#if band.length}
          <linearGradient id="{uid}-b" gradientUnits="userSpaceOnUse" x1="0" x2="0" y1={bandTop} y2={bandBottom}>
            <stop offset="0" class="gb" stop-opacity="0.04" /><stop offset="0.5" class="gb" stop-opacity="0.16" /><stop offset="1" class="gb" stop-opacity="0.04" />
          </linearGradient>
        {/if}
      </defs>
      {#each max.ticks as t (t)}
        <line class="grid" x1="0" x2={fil.width} y1={yOf(t, 1)} y2={yOf(t, 1)} />
      {/each}
      {#if hasRead}{#each readMax.ticks as t (t)}<line class="grid" x1="0" x2={fil.width} y1={yOf(t, -1)} y2={yOf(t, -1)} />{/each}{/if}
      {#if stacked}
        <g data-testid="{testid}-produced">
          {#each stack as b, i (b.id)}{#each b.paths as d}<path class="layer" fill="url(#{uid}-s{i})" {d} data-testid="{testid}-layer" data-layer={b.id} />{/each}{/each}
        </g>
        {#each rp.segments as s (s.from)}<path class="produced top" style:stroke={stack[stack.length - 1].tint} d={crest(s.d)} />{/each}
      {:else}
        {#each rp.segments as s (s.from)}<path class="fillp" fill="url(#{uid}-p)" d={s.d} data-testid="{testid}-{producedId}" /><path class="produced" d={crest(s.d)} />{/each}
      {/if}
      {#if extraOn}
        <g data-testid="{testid}-extra">{#each extraPaths as d}<path class="extra" fill="url(#{uid}-x)" {d} />{/each}</g>
      {/if}
      {#each rr.segments as s (s.from)}<path class="fillr" fill="url(#{uid}-r)" d={s.d} data-testid="{testid}-read" /><path class="read" d={crest(s.d)} />{/each}
      {#each [...rp.gaps, ...rr.gaps] as g}
        <rect class="gap" x={fil.x(g.from) - fil.width / fil.win.cols / 2} y="0" width={((g.to - g.from + 1) * fil.width) / fil.win.cols} {height} fill="url(#{uid}-h)" data-testid="{testid}-gap"><title>{labels.noData}</title></rect>
      {/each}
      {#each band as b, i (i)}
        <path class="veil" fill="url(#{uid}-b)" d={b.veil} />
        <path class="edge" d={b.up}><title>{labels.usual}</title></path>
        <path class="edge" d={b.down}><title>{labels.usual}</title></path>
      {/each}
      {#if refAbove}<path class="ref" d={refAbove} data-testid="{testid}-{reference?.id ?? 'reference'}" />{/if}
      {#if refBelow}<path class="ref" d={refBelow} />{/if}
      {#if readUnmeasured && !hasRead}
        <rect x="0" y={axisY + GUT} width={fil.width} height={half} fill="url(#{uid}-h)" data-testid="{testid}-unmeasured" />
        <text class="none" x={fil.width / 2} y={axisY + GUT + half / 2 + 4} text-anchor="middle">{readUnmeasured}</text>
      {/if}
      {#if hot && lensD}
        <g mask="url(#{uid}-lm)"><path class="lens" fill="url(#{uid}-l)" stroke="url(#{uid}-l)" d={lensD} data-testid="{testid}-lens" /></g>
      {/if}
      {#if noReader}
        <text class="none" x={fil.width / 2} y={axisY + GUT + half / 2 + 4} text-anchor="middle">{labels.noReader}</text>
      {/if}
      <line class="axis" x1="0" x2={fil.width} y1={axisY} y2={axisY} />
      {#if axisRow}
        <g data-testid="{testid}-axisrow">{#each marks as c (c)}<circle class="amark {axisRow.tone ?? ''}" cx={fil.x(c)} cy={axisY} r="2.5" />{/each}</g>
      {/if}
      {#if stopped}
        {@const sx = fil.x(0) - fil.width / fil.win.cols / 2 + (stopped.col * fil.width) / fil.win.cols}
        <g data-testid="{testid}-stopped">
          <rect x={sx} y="0" width={Math.max(0, fil.width - sx)} {height} fill="url(#{uid}-st)" />
          <line class="stopline" x1={sx} x2={sx} y1="0" y2={height} />
          <text class="stoptext" x={fil.width - 8} y={axisY - GUT - 4} text-anchor="end">{stopped.text}</text>
        </g>
      {/if}
      {#if hot && lensD && note}
        <g data-testid="{testid}-peak">
          <circle class="pk" style:fill="var(--hm-{scale.cls(hot.value)})" cx={fil.x(hot.col)} cy={axisY} r="3" />
          <text class="note" style:fill={noteInk} x={note.x} y={note.y} text-anchor={note.anchor}>{note.text}</text>
        </g>
      {/if}
      {#each dots as d (d.id)}<circle class="dot {d.id}" cx={d.cx} cy={d.cy} r="3.5" />{/each}
    </svg>
</Lane>

<style>
  .key { display: inline-flex; align-items: center; gap: var(--s1); }
  .zone { margin-left: auto; }
  .sw { display: inline-block; width: 10px; height: 10px; }
  .sp { background: linear-gradient(180deg, color-mix(in srgb, var(--series-1) 25%, transparent), var(--series-1)); }
  .sx { background: repeating-linear-gradient(135deg, var(--series-1) 0 2px, transparent 2px 4px); }
  .sr { background: linear-gradient(0deg, color-mix(in srgb, var(--series-2) 25%, transparent), var(--series-2)); }
  .su { background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 5%, transparent), color-mix(in srgb, var(--accent) 25%, transparent), color-mix(in srgb, var(--accent) 5%, transparent)); border-top: 1px dashed var(--accent); border-bottom: 1px dashed var(--accent); border-radius: 0; box-sizing: border-box; }
  .sm { height: 0; border-top: 1.5px solid var(--text); background: none; align-self: center; }
  .sl { background: linear-gradient(90deg, var(--ok), var(--warn), var(--bad)); }
  .tick { position: absolute; right: var(--s2); line-height: 12px; font-variant-numeric: tabular-nums; }
  svg { display: block; overflow: visible; }
  .grid { stroke: var(--border); stroke-width: 1; }
  .axis { stroke: var(--border-strong); stroke-width: 1; }
  .hx { fill: color-mix(in srgb, var(--series-1) 70%, transparent); }
  .extra { stroke: var(--series-1); stroke-width: 0.6; stroke-opacity: 0.6; }
  .gp { stop-color: var(--series-1); }
  .gr { stop-color: var(--series-2); }
  .fillp, .fillr { stroke: none; }
  .produced { fill: none; stroke: var(--series-1); stroke-width: 1.25; }
  .layer { stroke: var(--surface); stroke-width: 0.6; }
  .read { fill: none; stroke: var(--series-2); stroke-width: 1.25; }
  .gb { stop-color: var(--accent); }
  .veil { stroke: none; pointer-events: none; }
  .edge { fill: none; stroke: var(--accent); stroke-opacity: 0.75; stroke-width: 1; stroke-dasharray: 3 3; }
  .none { font-size: var(--t1); fill: var(--muted); }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .hs { fill: color-mix(in srgb, var(--bad) 45%, transparent); }
  .stopline { stroke: var(--bad-ink); stroke-width: 1; }
  .stoptext { font-size: var(--t1); font-weight: 600; fill: var(--bad-ink); paint-order: stroke; stroke: var(--surface); stroke-width: 3px; stroke-linejoin: round; }
  .gap { pointer-events: all; }
  .lens { stroke-width: 1; }
  .pk { stroke: var(--surface); stroke-width: 1.5; }
  /* A halo: when the lens fills the window the note is written over it and must stay readable. */
  .note { font-size: var(--t1); font-weight: 600; paint-order: stroke; stroke: var(--surface); stroke-width: 3px; stroke-linejoin: round; }
  .ref { fill: none; stroke: var(--text); stroke-opacity: 0.7; stroke-width: 1; pointer-events: none; }
  .amark { fill: var(--muted); stroke: var(--surface); stroke-width: 1; }
  .amark.warn { fill: var(--warn-ink); }
  .amark.bad { fill: var(--bad-ink); }
  .dot { stroke: var(--surface); stroke-width: 1.5; }
  .dot.produced { fill: var(--series-1); }
  .dot.read { fill: var(--series-2); }
</style>
