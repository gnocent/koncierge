<script lang="ts">
  // A carpet lane of the thread: one thin line per row (a partition, or a band of quantiles), on the shared axis of time, each cell
  // tinted by its rate against ONE reference, the median of every cell of the carpet: the rhythm of the day shows as warm and cold
  // columns, a heavy row stands out as a warm line over all of them; on the right, the bar of the moment of every row. Generic: the
  // rows are given with their cells.
  import { onDestroy } from 'svelte';
  import { useFil, type FilReading } from './context';
  import Lane from './Lane.svelte';
  import { cruiseScale, median } from '../../lib/heat';

  export interface TapisRow {
    id: string;
    label: string;
    cells: (number | null)[];
    /** The last measured value of the row (the bar at the right); null when none. */
    now: number | null;
    /** The step of tint of a cell, in place of the gap to the median. */
    cls?: (v: number) => string;
    /** A thin line above the row: the frontier between two machines. */
    sep?: boolean;
    /** The colour of a cell (any CSS colour), in place of the step of the scale. */
    fill?: (v: number) => string;
    /** Given: a thin header band above the row, which says it (« 10.0.0.4 · 3 membres »). */
    group?: string;
    /** What is said after the value of the moment, when every row is named (« 14 partitions »). */
    detail?: string;
  }

  interface Props {
    rows: TapisRow[];
    /** A sentence already written, on the header line (for example « p0, p1 : 31 % du débit »); empty for none. */
    note?: string;
    /** The tone of the note: the warning ink when it says something is off. */
    noteTone?: 'warn' | '';
    title: string;
    /** The key of the bars on the header line (not drawn when `side` is given). */
    barsLabel: string;
    /** In place of the bars: a sentence in the right column (a dot of the tone, `text` in bold, `sub` under it), then the ramp with its ticks when the lane is high enough. */
    side?: { text: string; sub?: string; tone?: '' | 'ok' | 'warn' | 'bad'; ticks?: { at: number; text: string }[] };
    noData: string;
    /** The key of the tint on the header line (« écart à la médiane des partitions »). */
    tintLabel: string;
    /** A ratio to the median, as text (« ×2,1 »). */
    fmtRatio?: (r: number) => string;
    /** What the bubble under the cursor says of a cell, in place of « value · ratio to the median ». */
    fmtCell?: (v: number, row: TapisRow) => string;
    /** The CSS gradient of the legend, in place of the one of the gap to the median. */
    ramp?: string;
    fmt: (v: number) => string;
    order?: number;
    /** The height of the plot at most, in px. */
    maxHeight?: number;
    /** A fixed height of row, in px, in place of the one the plot leaves (2 to 8 px): rows few enough to be named one by one. */
    rowHeight?: number;
    /** Every row is named at its left, in place of the first and the last. */
    labelAll?: boolean;
    testid?: string;
    rowTestid?: string;
  }
  let { rows, note = '', noteTone = '', title, barsLabel, side, noData, tintLabel, fmtRatio, fmtCell, ramp: rampIn, fmt, order = 2, maxHeight = 96, rowHeight, labelAll = false, testid, rowTestid }: Props = $props();

  const fil = useFil();
  const uid = `tap${Math.random().toString(36).slice(2, 8)}`;
  const MIN_ROW = 2, MAX_ROW = 8;
  // The ramp of the right column needs this height at least (px).
  const SIDE_RAMP_MIN = 56;
  // Rows named one by one: the bar of the moment leaves room for its value written after it (in % of the right column).
  const BAR_NAMED = 20;
  const rowH = $derived(rowHeight ?? Math.max(MIN_ROW, Math.min(MAX_ROW, maxHeight / Math.max(1, rows.length))));
  // The top of every row (and of its header band when it has one), summed once for the rows, the names, the bars and the height.
  const HDR = 12;
  const ys = $derived.by(() => {
    let y = 0;
    const out = rows.map((r) => {
      const head = r.group ? y : null;
      if (r.group) y += HDR;
      const top = y;
      y += rowH;
      return { head, top };
    });
    return { out, total: y };
  });
  const height = $derived(Math.round(ys.total));
  const cw = $derived(fil.win.cols > 0 ? fil.width / fil.win.cols : 0);
  const ramp = $derived(rampIn ?? cruiseScale(1, '').gradient.replace('to top', 'to right'));
  const maxNow = $derived(Math.max(0, ...rows.map((r) => r.now ?? 0)));

  // Per row: the runs of columns of one class of the scale (the median of every cell is the usual), null for the unknown ones.
  // The median of a column stays the reference of the reading under the cursor (the heaviest row against the others at that time).
  const colMedian = $derived(Array.from({ length: fil.win.cols }, (_, c) => median(rows.map((r) => r.cells[c]))));
  const scale = $derived(cruiseScale(median(rows.flatMap((r) => r.cells)), ''));
  const runs = $derived(
    rows.map((r) => {
      const out: { from: number; to: number; cls: string | null }[] = [];
      const cellCls = (v: number) => (r.fill ? r.fill(v) : (r.cls ?? scale.cls)(v));
      for (let c = 0; c < fil.win.cols; c++) {
        const v = r.cells[c] ?? null;
        const cls = v === null ? null : cellCls(v);
        const last = out[out.length - 1];
        if (last && last.cls === cls && last.to === c - 1) last.to = c;
        else out.push({ from: c, to: c, cls });
      }
      return out;
    }),
  );

  // The identity and the rank of a lane are fixed for its life.
  // svelte-ignore state_referenced_locally
  const off = fil.register({
    id: `tapis-${testid ?? 'rows'}`,
    order,
    at: (col) => {
      let best: TapisRow | null = null;
      for (const r of rows) {
        const v = r.cells[col];
        if (v != null && (best === null || v > (best.cells[col] as number))) best = r;
      }
      if (!best) return [];
      const v = best.cells[col] as number;
      const m = colMedian[col] ?? 0;
      return [{ label: best.label, value: fmtCell ? fmtCell(v, best) : m > 0 && fmtRatio ? `${fmt(v)} · ${fmtRatio(v / m)}` : fmt(v) } satisfies FilReading];
    },
  });
  onDestroy(off);
</script>

<Lane {title} {testid} {height}>
  {#snippet legend()}
    {#if note}<span class="note" class:warn={noteTone === 'warn'} data-testid={testid ? `${testid}-note` : undefined}>{note}</span>{/if}
    <span class="key"><i class="ramp" style:background={ramp}></i>{tintLabel}</span>
    {#if !side}<span class="key"><i class="sw"></i>{barsLabel}</span>{/if}
  {/snippet}
  {#snippet left()}
    {#if labelAll}
      {#each rows as r, i (r.id)}<span class="lab" style:top="{ys.out[i].top}px" style:line-height="{rowH}px" title={r.label}>{r.label}</span>{/each}
    {:else if rows.length > 0}
      <span class="lab" style:top="0px">{rows[0].label}</span>
      {#if rows.length > 1}<span class="lab" style:bottom="0px">{rows[rows.length - 1].label}</span>{/if}
    {/if}
  {/snippet}
  <svg width={fil.width} {height} role="img" aria-label={title}>
    <defs>
      <pattern id="{uid}-h" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
        <rect width="3" height="6" class="hatch" />
      </pattern>
      <linearGradient id="{uid}-s" x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" class="lit" stop-opacity="0.28" /><stop offset="0.5" class="lit" stop-opacity="0" /><stop offset="1" class="shade" stop-opacity="0.16" />
      </linearGradient>
    </defs>
    {#each rows as r, i (r.id)}
      <g data-testid={rowTestid}>
        {#each runs[i] as run (run.from)}
          <rect
            x={fil.x(run.from) - cw / 2}
            y={ys.out[i].top}
            width={(run.to - run.from + 1) * cw + 0.4}
            height={rowH}
            fill={run.cls === null ? `url(#${uid}-h)` : undefined}
            style:fill={run.cls === null ? undefined : r.fill ? run.cls : `var(--hm-${run.cls})`}
          >{#if run.cls === null}<title>{noData}</title>{/if}</rect>
        {/each}
        <rect x="0" y={ys.out[i].top} width={fil.width} height={rowH} fill="url(#{uid}-s)" pointer-events="none" />
        {#if ys.out[i].head !== null}<text class="grp" x="4" y={(ys.out[i].head ?? 0) + 9}>{r.group}</text>{/if}
        {#if r.sep && i > 0}<line class="sep" x1="0" x2={fil.width} y1={ys.out[i].head ?? ys.out[i].top} y2={ys.out[i].head ?? ys.out[i].top} />{/if}
      </g>
    {/each}
  </svg>
  {#snippet present()}
    {#if side}
      <div class="side" data-testid={testid ? `${testid}-side` : undefined}>
        <span class="said"><i class="dot {side.tone ?? ''}"></i><b>{side.text}</b></span>
        {#if side.sub}<span class="sub">{side.sub}</span>{/if}
        {#if height >= SIDE_RAMP_MIN}
          <div class="graded"><i class="rampbar" style:background={ramp}></i>
            {#each side.ticks ?? [] as tk (tk.at)}<span class="tick" class:last={tk.at >= 1} style:left="{tk.at * 100}%">{tk.text}</span>{/each}
          </div>
        {/if}
      </div>
    {:else}
    <div class="bars" style:height="{height}px" aria-hidden={!labelAll}>
      {#each rows as r, i (r.id)}
        {#if r.now !== null && maxNow > 0}
          <i class="bar" style:top="{ys.out[i].top}px" style:height="{Math.max(2, rowH - 1)}px" style:width="{Math.max(2, (r.now / maxNow) * (labelAll ? BAR_NAMED : 100))}%" title="{r.label} · {fmt(r.now)}"></i>
          {#if labelAll}<span class="val" title="{r.label} · {fmt(r.now)}{r.detail ? ` · ${r.detail}` : ''}" style:top="{ys.out[i].top}px" style:line-height="{rowH}px" style:left="calc({Math.max(2, (r.now / maxNow) * BAR_NAMED)}% + var(--s1))">{fmt(r.now)}{#if r.detail}<small> · {r.detail}</small>{/if}</span>{/if}
        {/if}
      {/each}
    </div>
    {/if}
  {/snippet}
</Lane>

<style>
  svg { display: block; overflow: visible; }
  .lit { stop-color: var(--surface); }
  .shade { stop-color: var(--text); }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .sep { stroke: var(--border-strong); stroke-width: 1; pointer-events: none; }
  .grp { fill: var(--muted); font-size: var(--t1); pointer-events: none; }
  .note { color: var(--text); font-weight: 600; }
  .note.warn { color: var(--warn-ink); }
  .key { display: inline-flex; align-items: center; gap: var(--s1); }
  .sw { display: inline-block; width: 16px; height: 6px; background: linear-gradient(90deg, color-mix(in srgb, var(--series-1) 25%, transparent), var(--series-1)); }
  .ramp { display: inline-block; width: 28px; height: 6px; border-radius: var(--r1); }
  .lab { position: absolute; right: var(--s2); max-width: calc(var(--fil-left) - 2 * var(--s2)); overflow: hidden; text-overflow: ellipsis; line-height: 14px; white-space: nowrap; }
  .side { display: flex; flex-direction: column; gap: var(--s1); }
  .said { display: flex; align-items: baseline; gap: var(--s2); }
  .dot { flex: none; width: 9px; height: 9px; border-radius: 50%; background: var(--muted); }
  .dot.ok { background: var(--ok); }
  .dot.warn { background: var(--warn); }
  .dot.bad { background: var(--bad); }
  .sub { color: var(--muted); }
  /* Not `.legend`: the global rule of that name lays its children in a row, and the bar would have no width. */
  .graded { position: relative; max-width: 200px; margin-bottom: var(--s4); }
  .rampbar { display: block; height: 8px; border-radius: var(--r1); }
  .tick { position: absolute; top: 12px; transform: translateX(-50%); color: var(--muted); white-space: nowrap; font-variant-numeric: tabular-nums; }
  .tick:first-of-type { transform: none; }
  .tick.last { transform: translateX(-100%); }
  .bars { position: relative; }
  .val { position: absolute; right: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text); font-variant-numeric: tabular-nums; }
  .val small { color: var(--muted); font-size: inherit; }
  .bar { position: absolute; left: 0; max-width: 100%; background: linear-gradient(90deg, color-mix(in srgb, var(--series-1) 25%, transparent), var(--series-1)); border-radius: 0 var(--r1) var(--r1) 0; }
</style>
