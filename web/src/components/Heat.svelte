<script lang="ts" module>
  import type { UsualFigure } from '../lib/api';
  import type { Scale } from '../lib/heat';

  /** One row of the grid: a partition, a broker, or the fold of the partitions not drawn. */
  export interface HeatRow {
    key: string;
    /** On the left: «p7», «b3». */
    label: string;
    /** Under the label: «ce broker». */
    sub?: string;
    /** What the row is, at the head of its tip. */
    title: string;
    /** What the row is, for the readers of the screen; the title when absent. */
    aria?: string;
    /** One value a column, null where the hour has no measure; null for a row that has no measure at all. */
    cells: (number | null)[] | null;
    /** The value of the moment, for the bar of the row: null when there is none; absent, the last cell that has a measure. */
    now?: number | null;
    /** At the right of the row, value and unit: «80 Kio/s». */
    value?: string;
    /** The exact figure of a value written in the unit of the whole column (bytes): its bubble, in place of the native title. */
    valueTip?: string;
    /** The word over a row with no measure at all: «aucune donnée», «sans agent». */
    na?: string;
    /** The row that folds the others: drawn apart. */
    fold?: boolean;
    /** The row of the page: framed. */
    frame?: boolean;
    /** The health of what the row is (a group): a coloured point before its name. */
    state?: 'ok' | 'warn' | 'bad';
    /** The scale of this row alone, when it is not the scale of the grid (its legend stays that of the grid). */
    scale?: Scale;
    /** Where the label leads: the label becomes a link. */
    href?: string;
    /** The gap of the value to its usual, in a column of its own after the value (never cut by it); `unit` says what the figure counts.
     * The pill of Deviation is drawn there as a small coloured text of one line, so it fits the 10 px rows: no minimum `rowPx`. */
    usual?: { figure: UsualFigure | undefined; unit: 'rate' | 'lag' };
  }

  /** Rows under a heading (a rack). */
  export interface HeatBlock {
    key: string;
    title?: string;
    rows: HeatRow[];
  }

  /** What a cell says, at hover and focus. */
  export interface Said {
    title: string;
    when: string;
    value: string;
    /** A word in red under the value: above the threshold. */
    alert?: string;
  }
</script>

<script lang="ts">
  // A grid of rows by hours: a cell is a value in an hour, its colour a step of a scale (A, an excess is a problem; B, the
  // cruising rate) that the legend writes in numbers, so that nothing is read by the colour alone. The tiles are apart,
  // with no grid lines, and the value of each row is at its right. The pointer or the arrows (the grid takes the focus)
  // pick a cell, which says what it is in a tip and in a line under the grid; a cell with no measure is hatched, never
  // coloured as a zero. The dotted lines are the local midnights. The grid keeps the width of its page: its columns shrink.
  import { hourWhen, dayMarks, noHistory, spanWords, lastValue } from '../lib/heat';
  import { t } from '../lib/i18n';
  import type { Band } from '../lib/period';
  import { tip } from '../lib/tip';
  import Deviation from './Deviation.svelte';
  import '../lib/heat-palette.css';

  let {
    blocks,
    scale,
    from,
    step,
    hours,
    legend,
    label,
    describe,
    noHistoryText,
    testid = 'heat',
    labelRem = 2.6,
    valueRem = 5.6,
    valueSaid,
    rowPx = 10,
    bands,
    legendBelow = false,
    bare = false,
    legendTip = false,
  }: {
    /** In a block of the dashboard: no readout line under the grid (the cell has its bubble), the legend is one line of pastilles under the grid. */
    bare?: boolean;
    /** The scale is said in the bubble of the time axis instead of being drawn (a grid of few columns). */
    legendTip?: boolean;
    /** The legend runs horizontally under the grid instead of standing at its right (a grid of few rows). */
    legendBelow?: boolean;
    /** Spans of the time axis that the screen marks: tinted over every row, hatched up to now when open, with a badge that leads to `href`. */
    bands?: Band[];
    /** The gesture of the value at the right (produced, read), said to readers and screen readers, not drawn. */
    valueSaid?: string;
    blocks: HeatBlock[];
    scale: Scale;
    /** Unix second, the start of the first column; step the seconds of a column. */
    from: number;
    step: number;
    hours: number;
    /** Names the legend. */
    legend: string;
    /** Names the grid. */
    label: string;
    describe: (row: HeatRow, i: number, v: number) => Said;
    /** The word over the columns before the first measure of the grid. */
    noHistoryText: (n: number) => string;
    testid?: string;
    labelRem?: number;
    /** The width of the column of values, when a row has one. */
    valueRem?: number;
    rowPx?: number;
  } = $props();

  let sel = $state<{ key: string; i: number } | null>(null);
  let focused = $state(false);

  const flat = $derived(blocks.flatMap((b) => b.rows));
  const marks = $derived(dayMarks(from, step, hours));
  const span = $derived(spanWords(hours * step));
  const lost = $derived(noHistory(flat.map((r) => r.cells)));
  const said = $derived.by(() => {
    const row = sel ? flat.find((r) => r.key === sel?.key) : undefined;
    const v = row?.cells?.[sel?.i ?? -1];
    return row && sel && v !== null && v !== undefined ? { row, i: sel.i, v, s: describe(row, sel.i, v) } : null;
  });

  // The bands inside the grid, in percent of its width: an open one runs up to now, the right edge.
  const shown = $derived.by(() => {
    const [a0, z0] = [from, from + hours * step];
    return (bands ?? []).flatMap((b) => {
      const [a, z] = [Math.max(b.from, a0), b.open || b.to === undefined ? z0 : Math.min(b.to, z0)];
      return z > a ? [{ b, left: ((a - a0) / (z0 - a0)) * 100, width: ((z - a) / (z0 - a0)) * 100 }] : [];
    });
  });

  // Bare: the legend is one line of six pastilles (the classes of the palette, from the lowest to the highest) under the grid, with a
  // sentence; each row has its own usual range. When the block lacks the height for it (`legendTip`), the sentence is in the bubble of the axis.
  const PASTILLES = ['bd20', 'bd8', 'bn', 'bu6', 'bu14', 'bu22'];
  const bareLegend = $derived(t('dashboard.heat.legend'));
  const hasValue = $derived(flat.some((r) => r.value));
  // Bare: the right of a row is the last value, then a bar that compares the rows (its length: the value on the greatest). When the grid
  // lacks width the bar goes first, then the value: they are not drawn (never cut), the bubble of the cell still says the figure.
  const sheen = $props.id();
  let hmW = $state(0);
  const BAR_REM = 3.4;
  const CELL_PX = 5;
  const room = $derived(hmW - labelRem * 16 - hours * CELL_PX);
  const valueShown = $derived(hasValue && (!bare || room >= valueRem * 16));
  const barShown = $derived(bare && hasValue && valueShown && room >= (valueRem + BAR_REM) * 16);
  const vwRem = $derived((valueShown ? valueRem : 0) + (barShown ? BAR_REM : 0));
  const present = (r: HeatRow) => (r.now === undefined ? lastValue(r.cells) : (r.now ?? undefined));
  const greatest = $derived(Math.max(0, ...flat.map((r) => present(r) ?? 0)));
  const barPct = (r: HeatRow) => {
    const v = present(r);
    return v === undefined || !(greatest > 0) ? 0 : Math.max(0, Math.min(100, (v / greatest) * 100));
  };
  const hasUsual = $derived(flat.some((r) => r.usual));
  // The column of the gaps to the usual, in rem.
  const USUAL_REM = 3.4;
  // A tile is a column less a gap on each side, in the units of the column.
  const GAP = 0.09;
  // The holes of a row (an hour with no measure, or a row with no measure at all): a tint and a slash in each.
  const holes = (cells: (number | null)[] | null): number[] => Array.from({ length: hours }, (_, i) => i).filter((i) => !cells || cells[i] === null || cells[i] === undefined);
  const holeTint = (cells: (number | null)[] | null) => holes(cells).map((i) => `M${i + GAP} 0h${1 - 2 * GAP}v1h${2 * GAP - 1}z`).join('');
  const holeSlash = (cells: (number | null)[] | null) => holes(cells).map((i) => `M${i + GAP} 1L${i + 1 - GAP} 0`).join('');

  const at = (frac: number) => `calc(var(--lw) + (100% - var(--lw) - var(--rw)) * ${frac.toFixed(4)})`;

  function point(row: HeatRow, e: PointerEvent) {
    const box = (e.currentTarget as SVGElement).getBoundingClientRect();
    const i = Math.min(hours - 1, Math.max(0, Math.floor(((e.clientX - box.left) / box.width) * hours)));
    if (!sel || sel.key !== row.key || sel.i !== i) sel = { key: row.key, i };
  }

  function key(e: KeyboardEvent) {
    const own = flat.filter((r) => r.cells);
    if (!own.length) return;
    const cur = sel ? own.findIndex((r) => r.key === sel?.key) : -1;
    let r = Math.max(cur, 0);
    let i = sel?.i ?? hours - 1;
    switch (e.key) {
      case 'ArrowLeft': i = Math.max(0, i - 1); break;
      case 'ArrowRight': i = Math.min(hours - 1, i + 1); break;
      case 'ArrowUp': r = Math.max(0, r - 1); break;
      case 'ArrowDown': r = Math.min(own.length - 1, r + 1); break;
      case 'Home': i = 0; break;
      case 'End': i = hours - 1; break;
      case 'Escape': if (sel) e.preventDefault(); sel = null; return;
      default: return;
    }
    e.preventDefault();
    sel = { key: own[r].key, i };
  }

  function focus() {
    focused = true;
    if (!sel) {
      const first = flat.find((r) => r.cells);
      if (first) sel = { key: first.key, i: hours - 1 };
    }
  }
</script>

{#if bare}
  <svg class="gdefs" width="0" height="0" aria-hidden="true" focusable="false"><defs><linearGradient id="{sheen}-sheen" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="var(--panel)" stop-opacity="0.38" /><stop offset="0.55" stop-color="var(--panel)" stop-opacity="0" /><stop offset="1" stop-color="var(--text)" stop-opacity="0.14" /></linearGradient></defs></svg>
{/if}
<div class="hmf" class:below={legendBelow} class:alone={legendTip || bare}>
<div class="main">
<div
  class="hm"
  class:bare
  bind:clientWidth={hmW}
  style:--lw="{labelRem}rem"
  style:--vw="{bare ? vwRem : hasValue ? valueRem : 0}rem"
  style:--dw="{hasUsual ? USUAL_REM : 0}rem"
  style:--rh="{rowPx}px"
  role="grid"
  tabindex="0"
  aria-label={label}
  aria-describedby="{testid}-readout"
  data-testid={testid}
  data-scale={scale.kind}
  onkeydown={key}
  onfocus={focus}
  onblur={() => ((focused = false), (sel = null))}>
  <div class="axis" aria-hidden="true" use:tip={legendTip ? (bare ? bareLegend : `${legend} : ${scale.ticks.map((k) => k.text).join(' · ')}`) : undefined}>
    <span class="s">{t('heat.axis.start', { d: span })}</span>
    {#each marks as m (m.i)}<span style:left="{(m.i / hours) * 100}%">{m.label}</span>{/each}
    <span class="e">{t('heat.now')}</span>
  </div>
  {#if shown.length}
    <div class="bandbar" data-testid="heat-bands">
      {#each shown as { b, left, width }, i (i)}
        {@const say = b.open ? `${b.title} · ${t('heat.band.open')}` : b.title}
        {#if b.href}
          <a class="pill" href={b.href} style:left="{left + width / 2}%" aria-label={say} use:tip={say} data-testid="band-pill"></a>
        {:else}
          <span class="pill" role="img" style:left="{left + width / 2}%" aria-label={say} use:tip={say} data-testid="band-pill"></span>
        {/if}
      {/each}
    </div>
  {/if}
  <div class="rows">
    {#each blocks as b (b.key)}
      {#if b.title}<div class="rk" data-testid="heat-block"><b></b><span>{b.title}</span></div>{/if}
      {#each b.rows as row (row.key)}
        <div class="r" class:fold={row.fold} class:frame={row.frame} class:noagent={!row.cells} role="row" data-testid="heat-row" data-key={row.key} data-empty={!row.cells}>
          <b role="rowheader" use:tip={row.title}>{#if row.state}<i class="st {row.state}" data-testid="heat-state" data-state={row.state}></i>{/if}{#if row.href}<a href={row.href} data-testid="heat-link">{row.label}</a>{:else}{row.label}{/if}{#if row.sub}<em>{row.sub}</em>{/if}</b>
          <div class="c" role="gridcell">
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <svg viewBox="0 0 {hours} 1" preserveAspectRatio="none" role="img" aria-label={row.aria ?? row.title} onpointermove={(e) => row.cells && point(row, e)} onpointerleave={() => !focused && (sel = null)}>
            <path class="nd" d={holeTint(row.cells)} />
            <path class="slash" d={holeSlash(row.cells)} />
            {#if row.cells}
              {#each row.cells as v, i (i)}
                {#if v !== null}
                  {@const c = (row.scale ?? scale).cls(v)}
                  <rect class={c} style:fill="var(--hm-{c})" x={i + GAP} width={1 - 2 * GAP} height="1" rx={bare ? 0.12 : undefined} ry={bare ? 0.12 : undefined} data-testid="heat-cell" data-i={i} data-v={v} data-level={c} />
                  {#if bare}<rect class="sheen" fill="url(#{sheen}-sheen)" x={i + GAP} width={1 - 2 * GAP} height="1" rx="0.12" ry="0.12" />{/if}
                {/if}
              {/each}
              {#if sel?.key === row.key}<rect class="sel" x={sel.i + GAP} width={1 - 2 * GAP} height="1" />{/if}
            {/if}
          </svg>
          </div>
          {#if valueShown}<span class="v rate" style:width={bare ? `${valueRem}rem` : undefined} title={row.valueTip ? undefined : row.value} use:tip={row.valueTip} data-testid="heat-value">{row.value ?? ''}{#if row.value && valueSaid}<i class="said"> {valueSaid}</i>{/if}</span>{/if}
          {#if barShown}<span class="bar" aria-hidden="true" data-testid="heat-bar"><i style:width="{barPct(row)}%"></i></span>{/if}
          {#if hasUsual}<span class="d">{#if row.usual}<Deviation figure={row.usual.figure} unit={row.usual.unit} />{/if}</span>{/if}
          {#if row.na}<span class="na" data-testid="heat-na">{row.na}</span>{/if}
          {#if said && said.row.key === row.key}
            {@const frac = (said.i + 0.5) / hours}
            <div class="tip" class:right={frac > 0.75} class:left={frac < 0.25} style:left={at(frac)} data-testid="heat-tip">
              <b>{said.s.title}</b><br />{said.s.when}<br />{said.s.value}
              {#if said.s.alert}<br /><span class="bad-ink">{said.s.alert}</span>{/if}
            </div>
          {/if}
        </div>
      {/each}
    {/each}
    {#if shown.length}
      <div class="bands" aria-hidden="true">
        {#each shown as { b, left, width }, i (i)}<i class:open={b.open} style:left="{left}%" style:width="{width}%" data-testid="band" data-open={!!b.open}></i>{/each}
      </div>
    {/if}
    <div class="mids" aria-hidden="true">{#each marks as m (m.i)}<i style:left="{(m.i / hours) * 100}%"></i>{/each}</div>
    {#if lost >= 2 && lost < hours}
      <div class="noh" style:--w={lost / hours} data-testid="heat-nohistory"><span>{noHistoryText(lost)}</span></div>
    {/if}
  </div>
</div>
{#if !bare}<p class="readout" id="{testid}-readout" aria-live="polite" data-testid="heat-readout">
  {#if said}<b>{said.s.title}</b> · {said.s.when} · {said.s.value}{#if said.s.alert} · <span class="bad-ink">{said.s.alert}</span>{/if}{:else}<span class="muted">{t('heat.hint')}</span>{/if}
</p>{:else}<p class="sr" id="{testid}-readout" aria-live="polite">{#if said}{said.s.title} · {said.s.when} · {said.s.value}{#if said.s.alert} · {said.s.alert}{/if}{:else}{t('heat.hint')}{/if}</p>{/if}
{#if bare && !legendTip}<p class="lgline" data-testid="heat-legend" use:tip={bareLegend}><span class="pas" aria-hidden="true">{#each PASTILLES as c (c)}<i style:background="linear-gradient(to bottom, color-mix(in srgb, var(--panel) 38%, transparent), transparent 55%), var(--hm-{c})"></i>{/each}</span><span class="lgt">{bareLegend}</span></p>{/if}
</div>
{#if !bare && !legendTip}<figure class="legend" class:below={legendBelow} style:--lh={scale.ticks.length > 1 ? '150px' : '0.9rem'}>
  <figcaption>{legend}</figcaption>
  <div class="scale" role="group" aria-label={legend} data-testid="heat-legend">
    <div class="lb">
      <i class="gb" style:background={legendBelow ? scale.gradient.replace('to top', 'to right') : scale.gradient}></i>
      <ul class="lk">
        {#each scale.ticks as k (k.at)}<li class:warn={k.tone === 'warn'} class:bad={k.tone === 'bad'} style:bottom={legendBelow ? undefined : `${(k.at * 100).toFixed(1)}%`} style:left={legendBelow ? `${(k.at * 100).toFixed(1)}%` : undefined} >{k.text}</li>{/each}
      </ul>
    </div>
    <ul class="ln"><li data-level="none"><i class="nd"></i>{t('heat.noData')}</li></ul>
  </div>
</figure>{/if}
</div>

<style>
  .hmf {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 11rem;
    gap: 0 1.1rem;
    align-items: start;
  }
  .main {
    min-width: 0;
  }
  @media (max-width: 760px) {
    .hmf {
      grid-template-columns: minmax(0, 1fr);
    }
  }
  .hm {
    --rw: calc(var(--vw) + var(--dw));
    position: relative;
    min-width: 0;
    border-radius: 3px;
  }
  @media (max-width: 560px) {
    .hm {
      --rw: 0px;
    }
    .v,
    .d {
      display: none;
    }
  }
  .hm:focus-visible {
    outline: 2px solid var(--accent-ring);
    outline-offset: 2px;
  }
  .axis {
    position: relative;
    height: 1.05rem;
    margin-left: var(--lw);
    margin-right: var(--rw);
    font-size: 0.66rem;
    color: var(--muted);
    font-variant-numeric: tabular-nums;
  }
  .axis span {
    position: absolute;
    top: 0;
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .axis .s {
    left: 0;
    transform: none;
  }
  .axis .e {
    right: calc(0px - var(--rw));
    transform: none;
    padding-right: 0;
  }
  .rows {
    position: relative;
    display: flex;
    flex-direction: column;
  }
  .r {
    position: relative;
    display: flex;
    align-items: center;
    height: var(--rh);
    margin-bottom: 1px;
  }
  .r > b {
    flex: none;
    width: var(--lw);
    font: 500 9px/1 var(--mono);
    color: var(--muted);
    text-align: right;
    padding-right: 0.35rem;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .r > b a {
    color: inherit;
    text-decoration: none;
  }
  .r > b a:hover {
    color: var(--accent);
    text-decoration: underline;
  }
  .d {
    flex: none;
    width: var(--dw);
    padding-left: 0.3rem;
    box-sizing: border-box;
    line-height: 1;
    white-space: nowrap;
  }
  /* The pill of Deviation, reduced to a small text so that it fits a row of 10 px. */
  .d :global(.dev) {
    padding: 0;
    border: 0;
    background: none;
    font-size: 9px;
    line-height: 1;
  }
  .r:hover > b {
    color: var(--text);
  }
  .c {
    flex: 1;
    min-width: 0;
  }
  .c > svg {
    width: 100%;
    height: var(--rh);
    display: block;
  }
  .v {
    flex: none;
    width: var(--vw);
    padding-left: 0.5rem;
    box-sizing: border-box;
    font-size: 0.72rem;
    line-height: 1;
    color: var(--muted);
    text-align: right;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
    font-variant-numeric: tabular-nums;
  }
  /* In a dashboard block the figure keeps the room of its glyphs even in a row of 10 px (it is centred on the row, never cut by its own box). */
  .hm.bare .v {
    align-self: center;
    height: 1.25em;
    line-height: 1.25em;
  }
  .said {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .r:hover > .v {
    color: var(--text);
  }
  rect {
    shape-rendering: crispEdges;
  }
  /* Bare (a block of the dashboard): rounded tiles, a light vertical sheen over the colour of their class, never a flat fill. */
  .hm.bare rect {
    shape-rendering: geometricPrecision;
  }
  rect.sheen {
    pointer-events: none;
  }
  .bar {
    flex: none;
    width: 3.4rem;
    padding-left: var(--s2);
    box-sizing: border-box;
  }
  .bar i {
    display: block;
    height: 5px;
    border-radius: 999px;
    background: linear-gradient(to right, color-mix(in srgb, var(--accent) 22%, transparent), var(--accent));
  }
  rect.sel {
    fill: none;
    stroke: var(--text);
    stroke-width: 2px;
    vector-effect: non-scaling-stroke;
  }
  /* No data: a faint tint and a slash across each tile. */
  path.nd {
    fill: color-mix(in srgb, var(--muted) 10%, transparent);
  }
  path.slash {
    fill: none;
    stroke: color-mix(in srgb, var(--muted) 40%, transparent);
    stroke-width: 1px;
    vector-effect: non-scaling-stroke;
  }
  .mids {
    position: absolute;
    left: var(--lw);
    right: var(--rw);
    top: 0;
    bottom: 0;
    pointer-events: none;
  }
  .mids i {
    position: absolute;
    top: 0;
    bottom: 0;
    border-left: 1px dashed color-mix(in srgb, var(--text) 45%, transparent);
  }
  /* The bands: a tint over every row, hatched while the span is not over. */
  .bands {
    position: absolute;
    left: var(--lw);
    right: var(--rw);
    top: 0;
    bottom: 0;
    pointer-events: none;
  }
  .bands i {
    position: absolute;
    top: 0;
    bottom: 0;
    background: color-mix(in srgb, var(--accent) 14%, transparent);
    border-left: 1px solid color-mix(in srgb, var(--accent) 60%, transparent);
  }
  .bands i.open {
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--accent) 45%, transparent) 0 1px, color-mix(in srgb, var(--accent) 12%, transparent) 1px 4px);
  }
  .bandbar {
    position: relative;
    height: 0.9rem;
    margin-left: var(--lw);
    margin-right: var(--rw);
  }
  .pill {
    position: absolute;
    top: 0.1rem;
    width: 0.7rem;
    height: 0.7rem;
    transform: translateX(-50%);
    border-radius: 50%;
    background: var(--accent);
    border: 2px solid var(--panel);
    box-sizing: border-box;
    cursor: help;
  }
  a.pill {
    cursor: pointer;
  }
  .noh {
    position: absolute;
    left: var(--lw);
    width: calc((100% - var(--lw) - var(--rw)) * var(--w, 1));
    top: 0;
    bottom: 0;
    pointer-events: none;
    display: flex;
    align-items: center;
    justify-content: center;
  }
  /* The words over the hatched start of the grid: one line, on a light pill so that the hatching does not cross them. */
  .noh span {
    padding: 0.05rem 0.45rem;
    border-radius: 999px;
    background: var(--panel);
    color: var(--muted);
    font-size: 0.72rem;
    white-space: nowrap;
  }
  .st {
    display: inline-block;
    width: 0.5rem;
    height: 0.5rem;
    margin-right: 0.3rem;
    border-radius: 50%;
    background: var(--muted);
  }
  .st.ok {
    background: var(--ok);
  }
  .st.warn {
    background: var(--warn);
  }
  .st.bad {
    background: var(--bad);
  }
  .na {
    background: var(--panel);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    padding: 0.05rem 0.6rem;
    font-size: 0.7rem;
    line-height: 1.1;
    color: var(--muted);
    white-space: nowrap;
  }
  .na {
    position: absolute;
    left: calc(var(--lw) + (100% - var(--lw) - var(--rw)) / 2);
    transform: translateX(-50%);
    padding: 0 0.45rem;
    font-size: 0.66rem;
    pointer-events: none;
  }
  .r.fold {
    margin-top: 3px;
    border-top: 1px solid var(--border-strong);
    padding-top: 3px;
    height: calc(var(--rh) + 6px);
  }
  .r.fold > b {
    color: var(--text);
    font-weight: 600;
  }
  .rk {
    display: flex;
    align-items: center;
    height: 1.1rem;
    margin-top: 0.15rem;
    font-size: 0.66rem;
    color: var(--muted);
    font-weight: 600;
  }
  .rk b {
    width: var(--lw);
    flex: none;
  }
  .r.frame {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
    border-radius: 2px;
    z-index: 1;
  }
  .r.frame > b {
    color: var(--accent);
    font-weight: 700;
  }
  .r > b em {
    display: block;
    font: normal 500 8px/1 var(--font);
    color: var(--accent);
    margin-top: 1px;
  }
  .tip {
    position: absolute;
    top: calc(var(--rh) + 3px);
    transform: translateX(-50%);
    z-index: 5;
    width: max-content;
    max-width: min(15rem, 78vw);
    padding: 0.3rem 0.5rem;
    border-radius: var(--radius);
    background: var(--surface);
    border: 1px solid var(--border-strong);
    box-shadow: var(--shadow-3);
    font-size: 0.74rem;
    line-height: 1.35;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }
  .tip.right {
    transform: translateX(-100%);
  }
  .tip.left {
    transform: none;
  }
  .bad-ink {
    color: var(--bad-ink);
    font-weight: 600;
  }
  .readout {
    margin: 0.5rem 0 0;
    font-size: 0.78rem;
    padding: 0.3rem 0.55rem;
    border-radius: var(--radius);
    background: var(--well);
    border: 1px solid var(--tile-border);
    font-variant-numeric: tabular-nums;
    min-height: 1.9rem;
  }
  .readout b {
    font-weight: 600;
  }
  .hmf.alone {
    grid-template-columns: minmax(0, 1fr);
  }
  /* In a dashboard block: the legend is one line under the grid, six pastilles then the sentence; a sentence that does not fit is cut, whole in its bubble. */
  .lgline {
    display: flex;
    align-items: center;
    gap: var(--s2);
    height: 16px;
    margin: var(--s1) 0 0;
    padding-left: var(--lw);
    font-size: var(--t1);
    line-height: 16px;
    color: var(--muted);
  }
  .pas {
    flex: none;
    display: flex;
    gap: 2px;
  }
  .pas i {
    display: block;
    width: 14px;
    height: 8px;
    border-radius: var(--r1);
  }
  .gdefs {
    position: absolute;
  }
  .lgt {
    min-width: 0;
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  /* The legend: the bar of the scale, from the least (bottom) to the most, with its labels; then what has no data. */
  .legend {
    margin: 1.05rem 0 0;
    font-size: 0.72rem;
    color: var(--muted);
  }
  @media (max-width: 760px) {
    .legend {
      margin-top: 0.6rem;
    }
  }
  .legend figcaption {
    color: var(--text);
    font-weight: 600;
    font-size: 0.74rem;
    line-height: 1.25;
  }
  .lb {
    position: relative;
    display: flex;
    height: var(--lh);
    margin: 0.6rem 0 0.9rem;
  }
  .gb {
    flex: none;
    width: 12px;
    height: 100%;
    border-radius: 2px;
  }
  .lk {
    position: relative;
    flex: 1;
    margin: 0 0 0 0.5rem;
    padding: 0;
    list-style: none;
  }
  .lk li {
    position: absolute;
    left: 0;
    right: 0;
    transform: translateY(50%);
    line-height: 1.1;
    font-variant-numeric: tabular-nums;
  }
  .lk li.warn {
    color: var(--warn-ink);
  }
  .lk li.bad {
    color: var(--bad-ink);
  }
  .ln {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .ln li {
    display: flex;
    align-items: center;
    gap: 0.4rem;
  }
  .ln i {
    display: inline-block;
    flex: none;
    width: 20px;
    height: 10px;
    background: repeating-linear-gradient(135deg, color-mix(in srgb, var(--muted) 40%, transparent) 0 1px, transparent 1px 3px), color-mix(in srgb, var(--muted) 8%, transparent);
  }
  /* Legend under the grid: the bar runs left to right, its labels under it, what has no data at its right. */
  .hmf.below {
    grid-template-columns: minmax(0, 1fr);
  }
  .legend.below {
    display: flex;
    align-items: flex-start;
    gap: 1.2rem;
    margin-top: 0.5rem;
  }
  .legend.below figcaption {
    flex: none;
    max-width: 13rem;
  }
  .legend.below .scale {
    display: flex;
    /* On a phone what has no data goes under the bar, not out of the page. */
    flex-wrap: wrap;
    flex: 1;
    align-items: flex-start;
    gap: 1.2rem;
    min-width: 0;
  }
  .legend.below .lb {
    display: block;
    flex: 1;
    height: 12px;
    margin: 0.3rem 2.5rem 1.2rem;
  }
  .legend.below .gb {
    display: block;
    width: 100%;
    height: 12px;
  }
  .legend.below .lk {
    position: absolute;
    top: 16px;
    left: 0;
    right: 0;
    margin: 0;
  }
  .legend.below .lk li {
    left: auto;
    right: auto;
    transform: translateX(-50%);
    white-space: nowrap;
  }
  .legend.below .ln {
    flex: none;
    margin-top: 0.15rem;
    white-space: nowrap;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
