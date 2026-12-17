<script lang="ts">
  // The "Réservoir" lane of the thread of a consumer group: what is left to read (messages) on the shared axis of time, as an area
  // on a scale from 0 to the largest value observed. On the right, the figures of the moment: what is left to read and the margin
  // before loss. Generic: the cells and every text are given, already written and translated.
  import { onDestroy } from 'svelte';
  import { useFil, type FilReading } from './context';
  import Lane from './Lane.svelte';
  import { niceScale, type Cells } from '../../lib/fil';

  interface Props {
    /** What is left to read by column of the window (messages), null where unknown. */
    cells: Cells;
    title: string;
    subtitle?: string;
    noData: string;
    /** Said in place of the plot when no column is known. */
    empty?: string;
    fmt: (v: number) => string;
    /** A formatter that keeps the figures of one scale apart: the tick of the plot. Default: `fmt`. */
    fit?: (values: number[]) => (v: number) => string;
    /** The right column: what is left to read now, the margin before loss now (absent at a past date), a small muted note. */
    nowLabel?: string;
    note?: string;
    /** The margin before loss as a gauge (the part of the retention left, 0 to 1) with its label under it; a null ratio says the label alone. */
    margin?: { ratio: number | null; label: string; tone?: 'ok' | 'warn' | 'bad'; note?: string };
    /** The word of the reading at the cursor. */
    readLabel?: string;
    order?: number;
    testid?: string;
  }
  let { cells, title, subtitle, noData, empty, fmt, fit, nowLabel, note, margin, readLabel = 'Backlog', order = 4, testid = 'fil-backlog' }: Props = $props();

  const fil = useFil();
  const uid = `bkl${Math.random().toString(36).slice(2, 8)}`;
  const H = 48, PAD = 3;
  const known = $derived(cells.filter((v): v is number => v != null));
  const none = $derived(known.length === 0);
  const vmax = $derived(known.length ? Math.max(...known) : 0);
  const hi = $derived(niceScale(vmax).max);
  const yOf = (v: number) => PAD + (1 - v / hi) * (H - 2 * PAD);
  const cw = $derived(fil.win.cols > 0 ? fil.width / fil.win.cols : 0);
  const tick = $derived(fit ? fit([hi]) : fmt);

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

  // svelte-ignore state_referenced_locally
  const off = fil.register({
    id: `backlog-${testid}`,
    order,
    at: (col) => (cells[col] != null ? [{ label: readLabel, value: fmt(cells[col] as number) } satisfies FilReading] : []),
  });
  onDestroy(off);
</script>

<Lane {title} {subtitle} {testid} height={H}>
  {#snippet left()}
    {#if !none && hi > 0}
      <span class="tick" style:top="{yOf(hi) - 4}px">{tick(hi)}</span>
    {/if}
  {/snippet}
  <svg width={fil.width} height={H} role="img" aria-label={title}>
    <defs>
      <linearGradient id="{uid}-a" x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="gs" stop-opacity="0.18" /><stop offset="1" class="gs" stop-opacity="0.8" /></linearGradient>
    </defs>
    <line class="axis" x1="0" x2={fil.width} y1={H - 0.5} y2={H - 0.5} />
    {#if none}
      <text class="nodata" x={fil.width / 2} y={H / 2 + 4} text-anchor="middle" data-testid={`${testid}-empty`}>{empty ?? noData}</text>
    {:else}
      {#each runs as r (r.from)}
        <path class="area" fill="url(#{uid}-a)" d={r.area} data-testid={`${testid}-area`} />
        <path class="crest" d={r.crest} />
      {/each}
    {/if}
  </svg>
  {#snippet present()}
    {#if !none || nowLabel || margin}
      <div class="box">
        {#if nowLabel}<b data-testid={`${testid}-now`}>{nowLabel}</b>{/if}
        {#if margin}
          {#if margin.ratio !== null}
            <svg class="gauge" viewBox="0 0 100 8" preserveAspectRatio="none" height="8" aria-hidden="true" data-testid={`${testid}-margin-gauge`}>
              <defs>
                <linearGradient id="{uid}-g" x1="0" y1="0" x2="1" y2="0"><stop offset="0" class="gm {margin.tone ?? ''}" stop-opacity="0.35" /><stop offset="1" class="gm {margin.tone ?? ''}" stop-opacity="0.95" /></linearGradient>
                <pattern id="{uid}-h" width="4" height="4" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="4" class="hatch" /></pattern>
              </defs>
              <rect x="0" y="0" width="100" height="8" rx="4" fill="url(#{uid}-h)" class="track" />
              <rect x="0" y="0" width={Math.max(3, 100 * Math.min(1, Math.max(0, margin.ratio)))} height="8" rx="4" fill="url(#{uid}-g)" />
            </svg>
          {/if}
          <span class="margin {margin.tone ?? ''}" title={margin.note} data-testid={`${testid}-margin`}>{margin.label}</span>
        {/if}
        {#if note}<span class="cap">{note}</span>{/if}
      </div>
    {/if}
  {/snippet}
</Lane>

<style>
  svg { display: block; overflow: visible; }
  .gs { stop-color: var(--series-1); }
  .axis { stroke: var(--border-strong); stroke-width: 1; }
  .area { stroke: none; }
  .crest { fill: none; stroke: var(--series-1); stroke-width: 1.25; }
  .nodata { fill: var(--muted); font-size: var(--t1); }
  .tick { position: absolute; right: var(--s2); line-height: 14px; font-variant-numeric: tabular-nums; white-space: nowrap; }
  .box { display: flex; flex-direction: column; gap: var(--s1); font-size: var(--t1); min-width: 0; }
  .cap { color: var(--muted); }
  .margin { font-weight: 600; color: var(--text); }
  .margin.ok { color: var(--ok-ink); }
  .margin.warn { color: var(--warn-ink); }
  .margin.bad { color: var(--bad-ink); }
  .gauge { display: block; width: 100%; min-width: 64px; }
  .gm { stop-color: var(--series-1); }
  .gm.ok { stop-color: var(--ok-ink); }
  .gm.warn { stop-color: var(--warn-ink); }
  .gm.bad { stop-color: var(--bad-ink); }
  .hatch { stroke: var(--border-strong); stroke-width: 1; }
  .track { stroke: var(--border-strong); stroke-width: 0.5; vector-effect: non-scaling-stroke; }
</style>
