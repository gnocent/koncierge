<script lang="ts">
  // The "Réservoir" lane of the thread of a topic: the size of one copy of the topic on the shared axis of time, as an area, face to
  // its size limit when it has one (a line, the scale then runs from 0 to the limit) or on the observed range when it has none.
  // On the right, the size of the moment and how old the oldest message is. Generic: the cells and the limits are given.
  import { onDestroy } from 'svelte';
  import { useFil, type FilReading } from './context';
  import Lane from './Lane.svelte';
  import type { Cells } from '../../lib/fil';

  interface Props {
    /** The size of a copy by column of the window (bytes), null where unknown. */
    cells: Cells;
    /** retention.bytes (per partition) turned into a limit of the topic, bytes; null for none (and at a past date). */
    limitBytes: number | null;
    title: string;
    /** True only when it is known that the topic has no size limit (the note of the legend then says so). */
    noLimit?: boolean;
    /** Under the title: the retention in time and the truncated axis when there is no size limit. */
    subtitle?: string;
    noData: string;
    /** Said in place of the plot when the series could not be read. */
    error?: string;
    onretry?: () => void;
    retryLabel?: string;
    /** The words of the limit line and of the right column (the fill, the age of the oldest message against the retention in time), already written. */
    limitLabel?: string;
    noLimitLabel?: string;
    fillLabel?: string;
    ageLabel?: string;
    /** The word of the reading at the cursor. */
    sizeLabel?: string;
    fmt: (v: number) => string;
    /** A formatter that keeps the figures of one scale apart (« 12,4 GiB », « 11,9 GiB »): the ticks of the plot. Default: `fmt`. */
    fit?: (values: number[]) => (v: number) => string;
    /** A warning line apart from the limit (dashed, labelled), e.g. the alert threshold of a disk. */
    threshold?: { bytes: number; label: string; tone?: 'warn' | 'bad' };
    /** Right of « now », outside the window of time: the level of the moment goes on along a line of slope `perDayBytes` to the limit or the edge. */
    projection?: { perDayBytes: number; daysLeft: number | null; label: string; note?: string } | null;
    /** Lines under the figure of the moment (e.g. the fill of each log directory); `title` is the whole text for the bubble. */
    lines?: { text: string; title?: string }[];
    order?: number;
    testid?: string;
  }
  let { cells, limitBytes, noLimit = false, title, subtitle, noData, error, onretry, retryLabel = 'Retry', limitLabel = '', noLimitLabel = '', fillLabel = '', ageLabel = '', sizeLabel = 'Size', fmt, fit, threshold, projection = null, lines = [], order = 3, testid }: Props = $props();

  const fil = useFil();
  const uid = `res${Math.random().toString(36).slice(2, 8)}`;
  const H = 48, PAD = 3;
  const known = $derived(cells.filter((v): v is number => v != null));
  const empty = $derived(known.length === 0);
  const vmax = $derived(known.length ? Math.max(...known) : 0);
  const vmin = $derived(known.length ? Math.min(...known) : 0);
  const limit = $derived(limitBytes !== null && limitBytes > 0 ? limitBytes : null);
  // With a limit the scale is 0 to the limit (or to the size when it is over); without, the observed range, a little below its lowest.
  const hi = $derived(limit !== null ? Math.max(limit, vmax) : vmax);
  const lo = $derived(limit !== null ? 0 : vmax > vmin ? vmin - (vmax - vmin) * 0.15 : 0);
  const yOf = (v: number) => (hi > lo ? PAD + (1 - (v - lo) / (hi - lo)) * (H - 2 * PAD) : H / 2);
  const cw = $derived(fil.win.cols > 0 ? fil.width / fil.win.cols : 0);
  const bottom = $derived(limit !== null ? 0 : vmin);
  const tick = $derived(fit ? fit([hi, bottom]) : fmt);

  // The runs of known columns: an area down to the axis and its crest. A lone column is drawn one column wide.
  const runs = $derived.by(() => {
    const out: { from: number; area: string; crest: string }[] = [];
    let cur: { c: number; v: number }[] = [];
    const flush = () => {
      if (cur.length) {
        const f = (n: number) => Math.round(n * 100) / 100;
        const pts = cur.length === 1 ? [{ x: fil.x(cur[0].c) - cw / 2, y: yOf(cur[0].v) }, { x: fil.x(cur[0].c) + cw / 2, y: yOf(cur[0].v) }] : cur.map((p) => ({ x: fil.x(p.c), y: yOf(p.v) }));
        const crest = pts.map((p, i) => `${i ? 'L' : 'M'}${f(p.x)} ${f(p.y)}`).join(' ');
        out.push({ from: cur[0].c, crest, area: `${crest} L${f(pts[pts.length - 1].x)} ${H} L${f(pts[0].x)} ${H} Z` });
      }
      cur = [];
    };
    for (let c = 0; c < fil.win.cols; c++) {
      const v = cells[c];
      if (v == null) flush();
      else cur.push({ c, v });
    }
    flush();
    return out;
  });
  const now = $derived.by(() => {
    for (let i = cells.length - 1; i >= 0; i--) if (cells[i] != null) return cells[i] as number;
    return null;
  });
  // The projection, drawn in the right column (its own width, measured): the level of the moment goes on along a line of slope
  // `perDayBytes`, to the limit (a ring) or to the edge, on the same vertical scale as the plot.
  let pw = $state(0);
  const proj = $derived.by(() => {
    if (!projection || now === null || limit === null || pw <= 0) return null;
    const hit = projection.daysLeft !== null && projection.perDayBytes > 0;
    const days = projection.daysLeft !== null && projection.daysLeft > 0 ? projection.daysLeft : 60;
    const y0 = yOf(now);
    const yEnd = yOf(Math.min(hi, Math.max(0, now + projection.perDayBytes * days)));
    const xe = pw - 4;
    return { y0, yEnd, xe, hit, path: `M0 ${y0} L${xe} ${yEnd}`, area: `M0 ${y0} L${xe} ${yEnd} L${xe} ${H} L0 ${H} Z` };
  });
  const fill = $derived(limit !== null && now !== null ? now / limit : null);

  // svelte-ignore state_referenced_locally
  const off = fil.register({
    id: `reservoir-${testid ?? 'size'}`,
    order,
    at: (col) => (cells[col] != null ? [{ label: sizeLabel, value: fmt(cells[col] as number) } satisfies FilReading] : []),
  });
  onDestroy(off);
</script>

<Lane {title} {subtitle} {testid} height={projection ? H + 72 : H}>
  {#snippet legend()}
    {#if limit !== null}
      <span class="note" data-testid={testid ? `${testid}-limit` : undefined}>{limitLabel}</span>
    {:else if noLimit && !error && !empty}
      <span class="note">{noLimitLabel}</span>
    {/if}
  {/snippet}
  {#snippet left()}
    <!-- The scale of the plot, said in figures: its top and its bottom (the limit and zero, or the observed range when there is none). -->
    {#if !error && !empty && hi > lo}
      <span class="tick" style:top="{yOf(hi) - 4}px">{tick(hi)}</span>
      <!-- A range too thin for the unit of the top: the bottom is said as its gap to the top (« −48 MiB »). -->
      {#if bottom !== hi}<span class="tick" style:top="{yOf(bottom) - 10}px">{tick(bottom) === tick(hi) ? `−${fmt(hi - bottom)}` : tick(bottom)}</span>{/if}
    {/if}
  {/snippet}
  {#if error}
    <div class="err" style:height="{H}px" data-testid={testid ? `${testid}-error` : undefined}>
      <span>{error}</span>
      <button type="button" onclick={() => onretry?.()} data-testid={testid ? `${testid}-retry` : undefined}>{retryLabel}</button>
    </div>
  {:else}
    <svg width={fil.width} height={H} role="img" aria-label={title}>
      <defs>
        <linearGradient id="{uid}-a" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="gs" stop-opacity="0.18" /><stop offset="1" class="gs" stop-opacity="0.8" /></linearGradient>
      </defs>
      <line class="axis" x1="0" x2={fil.width} y1={H - 0.5} y2={H - 0.5} />
      {#if empty}
        <text class="nodata" x={fil.width / 2} y={H / 2} text-anchor="middle">{noData}</text>
      {:else}
        {#each runs as r (r.from)}
          <path class="area" fill="url(#{uid}-a)" d={r.area} />
          <path class="crest" d={r.crest} />
        {/each}
        {#if limit !== null}
          <line class="limit" x1="0" x2={fil.width} y1={yOf(limit)} y2={yOf(limit)} />
        {/if}
        {#if threshold && hi > lo}
          {@const ty = yOf(threshold.bytes)}
          <g class="thr {threshold.tone ?? 'warn'}" data-testid={testid ? `${testid}-threshold` : undefined}>
            <line x1="0" x2={fil.width} y1={ty} y2={ty} />
            <text x="4" y={ty + 12}>{threshold.label}</text>
          </g>
        {/if}
      {/if}
    </svg>
  {/if}
  {#snippet present()}
    {#if !error && projection && !empty}
      <div class="pj" bind:clientWidth={pw} data-testid={testid ? `${testid}-projection` : undefined}>
        <svg width={pw} height={H} role="img" aria-label={projection.label}>
          <defs>
            <pattern id="{uid}-h" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="5" class="hatch" /></pattern>
          </defs>
          <line class="axis" x1="0" x2={pw} y1={H - 0.5} y2={H - 0.5} />
          {#if proj}
            <path d={proj.area} fill="url(#{uid}-h)" />
            {#if limit !== null}<line class="limit" x1="0" x2={pw} y1={yOf(limit)} y2={yOf(limit)} />{/if}
            {#if threshold && hi > lo}<line class="thr-l {threshold.tone ?? 'warn'}" x1="0" x2={pw} y1={yOf(threshold.bytes)} y2={yOf(threshold.bytes)} />{/if}
            <path class="pline" d={proj.path} />
            {#if proj.hit}<circle class="pend" cx={proj.xe} cy={proj.yEnd} r="3" />{/if}
          {/if}
          <line class="nowline" x1="0.5" x2="0.5" y1="0" y2={H} />
        </svg>
        <span class="plabel">{projection.label}</span>
        {#if projection.note}<span class="cap">{projection.note}</span>{/if}
      </div>
    {/if}
    {#if !error && now !== null}
      <div class="box" class:below={!!projection}>
        <b>{fmt(now)}</b>
        {#if fill !== null}<span class="cap">{fillLabel}</span>{/if}
        {#if ageLabel}<span class="cap">{ageLabel}</span>{/if}
      </div>
    {/if}
    {#if !error && lines.length}
      <div class="box" class:below={now !== null || !!projection}>{#each lines as l, i (i)}<span class="ln" title={l.title} data-testid={testid ? `${testid}-line` : undefined}>{l.text}</span>{/each}</div>
    {/if}
  {/snippet}
</Lane>

<style>
  svg { display: block; overflow: visible; }
  .gs { stop-color: var(--series-1); }
  .axis { stroke: var(--border-strong); stroke-width: 1; }
  .area { stroke: none; }
  .crest { fill: none; stroke: var(--series-1); stroke-width: 1.25; }
  .limit { stroke: var(--text); stroke-width: 1; stroke-dasharray: 4 3; opacity: 0.7; }
  .thr line { stroke: var(--warn); stroke-width: 1.2; stroke-dasharray: 6 3; }
  .thr text { fill: var(--warn-ink); font-size: var(--t1); paint-order: stroke; stroke: var(--surface); stroke-width: 3px; }
  .thr.bad line { stroke: var(--bad); }
  .thr.bad text { fill: var(--bad-ink); }
  .thr-l { stroke: var(--warn); stroke-width: 1.2; stroke-dasharray: 6 3; }
  .thr-l.bad { stroke: var(--bad); }
  .nowline { stroke: var(--border-strong); stroke-width: 1; }
  .hatch { stroke: var(--bad); stroke-width: 1; opacity: 0.35; }
  .pline { fill: none; stroke: var(--bad); stroke-width: 1.7; stroke-dasharray: 2.5 3; }
  .pend { fill: var(--surface); stroke: var(--bad); stroke-width: 1.6; }
  .pj { display: flex; flex-direction: column; gap: var(--s1); min-width: 0; font-size: var(--t1); }
  .plabel { color: var(--bad-ink); font-weight: 700; }
  .below { margin-top: var(--s2); }
  .nodata { fill: var(--muted); font-size: var(--t1); }
  .tick { position: absolute; right: var(--s2); line-height: 14px; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .note { color: var(--text); font-weight: 600; }
  .cap { color: var(--muted); }
  .ln { color: var(--text); font-size: var(--t1); white-space: nowrap; overflow: hidden; text-overflow: ellipsis; font-variant-numeric: tabular-nums; }
  .box { display: flex; flex-direction: column; gap: var(--s1); font-size: var(--t1); min-width: 0; }
  .err { display: flex; align-items: center; gap: var(--s3); color: var(--muted); font-size: var(--t1); }
</style>
