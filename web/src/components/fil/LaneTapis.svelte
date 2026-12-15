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
  }

  interface Props {
    rows: TapisRow[];
    /** A sentence already written, on the header line (for example « p0, p1 : 31 % du débit »); empty for none. */
    note?: string;
    title: string;
    /** The key of the bars on the header line. */
    barsLabel: string;
    noData: string;
    /** The key of the tint on the header line (« écart à la médiane des partitions »). */
    tintLabel: string;
    /** A ratio to the median, as text (« ×2,1 »). */
    fmtRatio: (r: number) => string;
    fmt: (v: number) => string;
    order?: number;
    /** The height of the plot at most, in px. */
    maxHeight?: number;
    testid?: string;
    rowTestid?: string;
  }
  let { rows, note = '', title, barsLabel, noData, tintLabel, fmtRatio, fmt, order = 2, maxHeight = 96, testid, rowTestid }: Props = $props();

  const fil = useFil();
  const uid = `tap${Math.random().toString(36).slice(2, 8)}`;
  const MIN_ROW = 2, MAX_ROW = 8;
  const rowH = $derived(Math.max(MIN_ROW, Math.min(MAX_ROW, maxHeight / Math.max(1, rows.length))));
  const height = $derived(Math.round(rows.length * rowH));
  const cw = $derived(fil.win.cols > 0 ? fil.width / fil.win.cols : 0);
  const ramp = cruiseScale(1, '').gradient.replace('to top', 'to right');
  const maxNow = $derived(Math.max(0, ...rows.map((r) => r.now ?? 0)));

  // Per row: the runs of columns of one class of the scale (the median of every cell is the usual), null for the unknown ones.
  // The median of a column stays the reference of the reading under the cursor (the heaviest row against the others at that time).
  const colMedian = $derived(Array.from({ length: fil.win.cols }, (_, c) => median(rows.map((r) => r.cells[c]))));
  const scale = $derived(cruiseScale(median(rows.flatMap((r) => r.cells)), ''));
  const runs = $derived(
    rows.map((r) => {
      const out: { from: number; to: number; cls: string | null }[] = [];
      for (let c = 0; c < fil.win.cols; c++) {
        const v = r.cells[c] ?? null;
        const cls = v === null ? null : scale.cls(v);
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
      return [{ label: best.label, value: m > 0 ? `${fmt(v)} · ${fmtRatio(v / m)}` : fmt(v) } satisfies FilReading];
    },
  });
  onDestroy(off);
</script>

<Lane {title} {testid} {height}>
  {#snippet legend()}
    {#if note}<span class="note" data-testid={testid ? `${testid}-note` : undefined}>{note}</span>{/if}
    <span class="key"><i class="ramp" style:background={ramp}></i>{tintLabel}</span>
    <span class="key"><i class="sw"></i>{barsLabel}</span>
  {/snippet}
  {#snippet left()}
    {#if rows.length > 0}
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
            y={i * rowH}
            width={(run.to - run.from + 1) * cw + 0.4}
            height={rowH}
            fill={run.cls === null ? `url(#${uid}-h)` : undefined}
            style:fill={run.cls === null ? undefined : `var(--hm-${run.cls})`}
          >{#if run.cls === null}<title>{noData}</title>{/if}</rect>
        {/each}
        <rect x="0" y={i * rowH} width={fil.width} height={rowH} fill="url(#{uid}-s)" pointer-events="none" />
      </g>
    {/each}
  </svg>
  {#snippet present()}
    <div class="bars" style:height="{height}px" aria-hidden="true">
      {#each rows as r, i (r.id)}
        {#if r.now !== null && maxNow > 0}
          <i class="bar" style:top="{i * rowH}px" style:height="{Math.max(2, rowH - 1)}px" style:width="{Math.max(2, (r.now / maxNow) * 100)}%" title="{r.label} · {fmt(r.now)}"></i>
        {/if}
      {/each}
    </div>
  {/snippet}
</Lane>

<style>
  svg { display: block; overflow: visible; }
  .lit { stop-color: var(--surface); }
  .shade { stop-color: var(--text); }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .note { color: var(--text); font-weight: 600; }
  .key { display: inline-flex; align-items: center; gap: var(--s1); }
  .sw { display: inline-block; width: 16px; height: 6px; background: linear-gradient(90deg, color-mix(in srgb, var(--series-1) 25%, transparent), var(--series-1)); }
  .ramp { display: inline-block; width: 28px; height: 6px; border-radius: var(--r1); }
  .lab { position: absolute; right: var(--s2); line-height: 14px; white-space: nowrap; }
  .bars { position: relative; }
  .bar { position: absolute; left: 0; max-width: 100%; background: linear-gradient(90deg, color-mix(in srgb, var(--series-1) 25%, transparent), var(--series-1)); border-radius: 0 var(--r1) var(--r1) 0; }
</style>
