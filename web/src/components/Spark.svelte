<script lang="ts">
  // A micro-curve of a series of cells (v28), the shape of the `grid` route: `cells[i]` is the value at `from + (i + ½) × step`
  // (seconds), null where nothing was measured. A dotted line stands for the time before the first measure, a gap for a null in
  // the middle; the tooltip says the range and the maximum. `max` is a scale shared by the rows of a list, the series' own when
  // it is absent. `na` hatches the box and gives the reason in the tooltip. The current figure stays outside the component.
  import { num, timeOfDay } from '../lib/format';
  import { t } from '../lib/i18n';
  import { showTip, tip } from '../lib/tip';

  let {
    cells,
    from,
    step,
    max,
    w = 64,
    h = 14,
    na,
    fade = false,
    rich = false,
    fmt = num,
    testid = 'spark',
    read,
  }: { cells: (number | null)[]; from: number; step: number; max?: number; w?: number; h?: number; na?: string; fade?: boolean; rich?: boolean; fmt?: (n: number) => string; testid?: string; read?: (v: number) => string } = $props();

  // `rich` (an indicator of the board): the area fades, the crest is underlined by a thicker line, the last point is marked and a dashed
  // reference stands at the height of the first one; room is kept at the edges so the mark stays inside the box.
  // `fade`: the area under the curve fades from the colour of the curve to transparent (a gradient of its own per instance).
  const uid = $props.id();
  const gid = $derived(`spark-fade-${uid}`);
  const PAD = $derived(rich ? 3 : 1);
  const RX = $derived(rich ? 3.5 : 0);
  const n = $derived(cells.length);
  const first = $derived(cells.findIndex((v) => v !== null));
  const points = $derived(cells.filter((v) => v !== null).length);
  const top = $derived(max ?? Math.max(0, ...cells.map((v) => v ?? 0)));
  const x = (i: number) => ((i + 0.5) / n) * (w - RX);
  const y = (v: number) => h - PAD - (top > 0 ? Math.min(Math.max(v, 0), top) / top : 0) * (h - 2 * PAD);
  const f = (v: number) => Math.round(v * 100) / 100;

  const lastI = $derived(cells.reduce<number>((k, v, i) => (v !== null ? i : k), -1));
  const refY = $derived(first >= 0 ? f(y(cells[first]!)) : 0);

  /** The runs of consecutive measures: a run of one is a dot, a longer one a line and the area under it. */
  const runs = $derived.by(() => {
    const out: { line: string; area: string; dot?: [number, number] }[] = [];
    let run: number[] = [];
    const close = () => {
      if (run.length === 1) out.push({ line: '', area: '', dot: [f(x(run[0])), f(y(cells[run[0]]!))] });
      else if (run.length > 1) {
        const pts = run.map((i) => `${f(x(i))} ${f(y(cells[i]!))}`);
        out.push({ line: `M${pts.join('L')}`, area: `M${f(x(run[0]))} ${h}L${pts.join('L')}L${f(x(run[run.length - 1]))} ${h}Z` });
      }
      run = [];
    };
    cells.forEach((v, i) => (v === null ? close() : run.push(i)));
    close();
    return out;
  });

  const said = $derived(
    na ?? (points === 0 ? t('spark.none', { from: timeOfDay(from * 1000), to: timeOfDay((from + n * step) * 1000) }) : t('spark.tip', { from: timeOfDay(from * 1000), to: timeOfDay((from + n * step) * 1000), max: fmt(Math.max(...cells.filter((v) => v !== null))) })),
  );

  // With `read`, the pointer reads the cell under it: the bubble says its time and its value, and a mark sits on the curve.
  let root = $state<HTMLElement>();
  let at = $state<number | null>(null);
  const cellAt = (e: PointerEvent): number | null => {
    if (!root || n === 0) return null;
    const r = root.getBoundingClientRect();
    const i = Math.min(n - 1, Math.max(0, Math.floor(((e.clientX - r.left) / (r.width || 1)) * n)));
    if (cells[i] !== null) return i;
    let best: number | null = null;
    cells.forEach((v, k) => {
      if (v !== null && (best === null || Math.abs(k - i) < Math.abs(best - i))) best = k;
    });
    return best;
  };
  const onmove = (e: PointerEvent) => {
    if (!read || !root || na !== undefined) return;
    at = cellAt(e);
    if (at === null) return;
    showTip(root, `${timeOfDay((from + (at + 0.5) * step) * 1000)} · ${read(cells[at]!)}`);
  };
  // The bubble closes by itself on leaving (the `tip` action); only the mark is taken off.
  const onleave = () => (at = null);
</script>

<span class="spark" class:na={na !== undefined} role="img" aria-label={said} data-testid={testid} data-points={points} data-na={na !== undefined ? '' : undefined} style:width={`${w}px`} style:height={`${h}px`} use:tip={said} bind:this={root} onpointermove={read ? onmove : undefined} onpointerleave={read ? onleave : undefined}>
  <svg viewBox={`0 0 ${w} ${h}`} width={w} height={h} aria-hidden="true">
    {#if na === undefined}
      {#if fade || rich}<defs><linearGradient id={gid} x1="0" y1="0" x2="0" y2="1"><stop offset="0" class="g0" /><stop offset="1" class="g1" /></linearGradient></defs>{/if}
      <!-- Before the first measure (or all along when there is none): a dotted line at the foot. -->
      {#if first !== 0}
        <line class="pre" x1="0" x2={first < 0 ? w : f(x(first))} y1={h - PAD} y2={h - PAD} />
      {/if}
      {#if rich && first >= 0 && lastI > first}
        <line class="ref" x1="0" x2={w} y1={refY} y2={refY} />
      {/if}
      {#each runs as r}
        {#if r.dot}
          <circle class="dot" cx={r.dot[0]} cy={r.dot[1]} r="1.3" />
        {:else}
          <path class="ar" d={r.area} style:fill={fade || rich ? `url(#${gid})` : undefined} />
          <path class="ln" class:rich d={r.line} />
        {/if}
      {/each}
      {#if read && at !== null && cells[at] !== null}
        <circle class="mark" cx={f(x(at))} cy={f(y(cells[at]!))} r="2.2" />
      {/if}
      {#if rich && lastI >= 0}
        <circle class="last" cx={f(x(lastI))} cy={f(y(cells[lastI]!))} r="2.2" />
      {/if}
    {/if}
  </svg>
</span>

<style>
  .spark {
    display: inline-block;
    vertical-align: middle;
    flex: none;
    cursor: help;
  }
  .na {
    background: repeating-linear-gradient(135deg, transparent 0 3px, color-mix(in srgb, var(--muted) 35%, transparent) 3px 4px);
    border-radius: 2px;
  }
  svg {
    display: block;
    overflow: visible;
  }
  .ar {
    fill: color-mix(in srgb, var(--series-1) 16%, transparent);
  }
  .g0 {
    stop-color: var(--series-1);
    stop-opacity: 0.38;
  }
  .g1 {
    stop-color: var(--series-1);
    stop-opacity: 0;
  }
  .ln {
    fill: none;
    stroke: var(--series-1);
    stroke-width: 1.3;
    stroke-linejoin: round;
    stroke-linecap: round;
  }
  .ln.rich {
    stroke-width: 2;
  }
  .last {
    fill: var(--surface);
    stroke: var(--series-1);
    stroke-width: 1.5;
  }
  .mark {
    fill: var(--series-1);
    pointer-events: none;
  }
  .ref {
    stroke: var(--muted);
    stroke-width: 0.75;
    stroke-dasharray: 3 2;
    opacity: 0.7;
  }
  .dot {
    fill: var(--series-1);
  }
  .pre {
    stroke: var(--muted);
    stroke-width: 1;
    stroke-dasharray: 1 2;
  }
</style>
