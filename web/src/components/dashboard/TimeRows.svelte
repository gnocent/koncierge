<script lang="ts" module>
  import type { Reading } from '../../lib/readout';

  export type TimeRow = {
    name: string;
    /** Written at the left, cut in its middle when too long; `title` is its bubble. */
    label: string;
    title: string;
    href?: string;
    value: string;
    /** Said after the value, quieter, when there is room. */
    more?: string;
    colour?: string;
    valueTip?: string;
    attrs?: Record<string, string>;
  };

  export type RowPlace = { x0: number; x1: number; cw: number; y: number; rh: number };
</script>

<script lang="ts">
  // One piece for the forms that draw time, a row by object: the name at the left, the time in the middle (drawn by the form), the value of
  // today at the right in its column, the hours at the bottom.
  import type { Snippet } from 'svelte';
  import { fitMiddle, textWidth } from '../../lib/fitText';
  import { fitRows } from '../../lib/dashboardFit';
  import { rowColumns } from '../../lib/dashboardTimeRows';
  import { spanWords } from '../../lib/heat';
  import { reading } from '../../lib/readout';
  import { tip } from '../../lib/tip';
  import { wrapWords } from '../../lib/wrapWords';
  import { t } from '../../lib/i18n';

  let {
    rows,
    cols,
    span,
    draw,
    read,
    testid,
    label,
    rowTestid,
    linkTestid,
    valueTestid,
    moreTestid,
    head = '',
    headTip,
    headTestid,
    notes = [],
    noteTestid,
    noteFrom = 130,
    noteTip,
    aside = 0,
    cut = false,
    gap = 2,
    minPitch = 16,
    keys = false,
    marks = [],
    lost = 0,
    lostText,
    order,
    others,
    sort,
  }: {
    rows: TimeRow[];
    /** The columns of time, and the seconds they cover. */
    cols: number;
    span: number;
    draw: Snippet<[number, RowPlace]>;
    /** What a column says under the pointer; absent, the form has its own bubbles. */
    read?: (row: number, col: number) => Reading;
    testid: string;
    label: string;
    rowTestid: string;
    linkTestid?: string;
    valueTestid?: string;
    moreTestid?: string;
    /** The result in a sentence, above the rows. */
    head?: string;
    headTip?: string;
    headTestid?: string;
    notes?: string[];
    noteTestid?: string;
    /** The height under which the notes are dropped. */
    noteFrom?: number;
    noteTip?: string;
    /** Objects the server set aside. */
    aside?: number;
    /** Rows that do not fit are cut and counted in a last line; without it they all share the height. */
    cut?: boolean;
    gap?: number;
    /** With `cut`: the height under which a row is left out. */
    minPitch?: number;
    /** The rows take the focus and the arrows read them. */
    keys?: boolean;
    marks?: { i: number; label: string }[];
    /** Columns at the start with no measure on any row, and the words over them. */
    lost?: number;
    lostText?: string;
    /** When rows are cut: which come first. */
    order?: number[];
    /** When rows are cut: what the last line says of those left out. */
    others?: (left: number[]) => string;
    /** The order the rows kept are drawn in, when it is not that of the choice of those kept. */
    sort?: (a: number, b: number) => number;
  } = $props();

  const NAME = 13;
  const NOTE = 12;
  // Above the first row, so that its name is whole however thin the rows.
  const HEAD = 6;
  const LINE = 15;
  const AXIS = 18;

  let w = $state(0);
  let h = $state(0);
  let box = $state<HTMLElement>();
  let face = $state('sans-serif');
  $effect(() => {
    if (box) face = getComputedStyle(box).getPropertyValue('--font').trim() || face;
  });
  const width = (text: string, size: number, weight = 400) => (text ? textWidth(text, `${weight} ${size}px ${face}`) : 0);

  const small = $derived(h > 0 && (h < 130 || w < 240));
  const columns = $derived(
    rowColumns(
      w,
      Math.max(0, ...rows.map((r) => width(r.label, NAME))) + 4,
      Math.max(0, ...rows.map((r) => width(r.value, NAME, 600))),
      Math.max(0, ...rows.map((r) => (r.more ? width(` ${r.more}`, NOTE) + 2 : 0))),
      small,
    ),
  );
  const lines = $derived(small || h < noteFrom || w <= 0 ? [] : notes.filter(Boolean).flatMap((n) => wrapWords(n, Math.max(1, w - 4), (s) => width(s, NOTE))));
  const HEAD_LINE = 18;
  const headLines = $derived(!head || h < 110 || w <= 0 ? [] : wrapWords(head, Math.max(1, w - 4), (s) => width(s, NAME)));
  const headH = $derived(headLines.length * HEAD_LINE);
  const axisH = $derived(h >= 90 ? AXIS : 0);
  const bodyH = $derived(Math.max(0, h - headH - axisH - lines.length * LINE - (lines.length ? 2 : 0)));
  const fit = $derived(cut ? fitRows(bodyH - HEAD, rows.length, minPitch, aside) : { shown: rows.length, more: aside, pitch: rows.length ? (bodyH - HEAD) / (rows.length + (aside > 0 ? 1 : 0)) : 0 });
  const picked = $derived.by(() => {
    const all = rows.map((_, i) => i);
    const kept = fit.shown >= rows.length ? all : (order ?? all).slice(0, fit.shown);
    return sort ? [...kept].sort(sort) : kept;
  });
  const left = $derived(rows.map((_, i) => i).filter((i) => !picked.includes(i)));
  const rh = $derived(Math.max(1, fit.pitch - gap));
  // Tight rows take the smaller size, so that two lines never touch.
  const dense = $derived(fit.pitch < 18);
  const size = $derived(dense ? NOTE : NAME);
  const every = $derived(fit.pitch > 0 ? Math.max(1, Math.ceil(size / fit.pitch)) : 1);
  const cw = $derived(cols > 0 ? (columns.x1 - columns.x0) / cols : 0);
  const bottom = $derived(picked.length * fit.pitch);
  const moreSaid = $derived(fit.more > 0 ? (left.length && others ? others(left) : t('dashboard.more', { n: fit.more })) : '');
  const ago = (s: number) => t('dashboard.horizon.ago', { span: spanWords(Math.round(s / 60) * 60) });
  // The days that begin inside the window are named on the axis, between its two ends.
  const days = $derived(marks.filter((m) => m.i * cw > 90 && (cols - m.i) * cw > 120 && Math.abs(m.i - cols / 2) * cw > 70));
  const ticks = $derived(
    [
      { x: columns.x0, anchor: 'start', text: ago(span) },
      { x: (columns.x0 + columns.x1) / 2, anchor: 'middle', text: columns.x1 - columns.x0 >= 220 ? ago(span / 2) : '' },
      { x: columns.x1, anchor: 'end', text: columns.x1 - columns.x0 >= 130 ? t('dashboard.horizon.now') : '' },
    ] as const,
  );
  const options = (i: number, y: number) => ({ n: cols, x0: columns.x0, x1: columns.x0 + cols * cw, top: y, bottom: y + rh, keys, read: (col: number) => read!(i, col) });
  const heard = (node: Element, o: ReturnType<typeof options>) => (read ? reading(node, o) : undefined);
</script>

<div class="fill" bind:this={box} bind:clientWidth={w} bind:clientHeight={h}>
  {#if w > 0 && h > 0}
    <svg width={w} height={h} viewBox="0 0 {w} {h}" role="group" aria-label={label} data-testid={testid}>
      {#if headLines.length}
        <text data-testid={headTestid} use:tip={headTip}>
          {#each headLines as l, k}<tspan x="0" y={(k + 1) * HEAD_LINE - 5}>{l}{k < headLines.length - 1 ? ' ' : ''}</tspan>{/each}
        </text>
      {/if}
      <g transform="translate(0 {headH + HEAD})">
      {#each marks as m (m.i)}
        <line class="day" x1={columns.x0 + m.i * cw} x2={columns.x0 + m.i * cw} y1="0" y2={bottom} />
      {/each}
      {#each picked as i, k (rows[i].name)}
        {@const r = rows[i]}
        {@const y = k * fit.pitch + gap / 2}
        {@const base = y + rh / 2 + size / 3}
        {@const named = k % every === 0}
        {#snippet row()}
          <!-- svelte-ignore a11y_no_noninteractive_tabindex -->
          <g {...r.attrs} data-testid={rowTestid} data-name={r.name} aria-label={r.title} tabindex={keys ? 0 : undefined} use:heard={options(i, y)}>
            {#if named}
              {@const shown = fitMiddle(r.label, columns.nameW, `${size}px ${face}`)}
              <text class="name" class:dense x="0" y={base} use:tip={shown === r.title ? undefined : r.title}>{shown}</text>
            {/if}
            {@render draw(i, { x0: columns.x0, x1: columns.x1, cw, y, rh })}
            {#if named && columns.showValue}
              <text class="value" class:dense x={w - 1} y={base} text-anchor="end" style:fill={r.colour} data-testid={valueTestid} use:tip={r.valueTip}>{r.value}{#if r.more && columns.showMore}<tspan class="quiet" data-testid={moreTestid}>&nbsp;{r.more}</tspan>{/if}</text>
            {/if}
            {#if read}<rect class="hit" class:go={!!r.href} role="presentation" x={columns.x0} y={k * fit.pitch} width={Math.max(0, columns.x1 - columns.x0)} height={fit.pitch} />{/if}
          </g>
        {/snippet}
        {#if r.href && linkTestid}
          <a href={r.href} aria-label={r.title} data-testid={linkTestid} data-name={r.name}>{@render row()}</a>
        {:else}
          {@render row()}
        {/if}
      {/each}
      {#if moreSaid}<text class="quiet" x="0" y={bottom + fit.pitch / 2 + 4} data-testid="dashboard-more">{fitMiddle(moreSaid, w - 2, `${NOTE}px ${face}`)}</text>{/if}
      {#if lost >= 2 && lost < cols && lostText && width(lostText, NOTE) + 12 <= lost * cw}
        <text class="quiet halo" x={columns.x0 + (lost * cw) / 2} y={bottom / 2 + 4} text-anchor="middle" data-testid="heat-nohistory">{lostText}</text>
      {/if}
      {#if axisH}
        {@const foot = bottom + (moreSaid ? fit.pitch : 0)}
        <line class="sep" x1={columns.x0} x2={columns.x1} y1={foot + 1} y2={foot + 1} />
        {#each ticks as tk}<text class="quiet" x={tk.x} y={foot + 14} text-anchor={tk.anchor}>{tk.text}</text>{/each}
        {#each days as m (m.i)}<text class="quiet" x={columns.x0 + m.i * cw} y={foot + 14} text-anchor="middle">{m.label}</text>{/each}
      {/if}
      </g>
      {#if lines.length}
        <text class="quiet" data-testid={noteTestid} use:tip={noteTip}>
          {#each lines as l, k}<tspan x="0" y={h - (lines.length - 1 - k) * LINE - 5}>{l}{k < lines.length - 1 ? ' ' : ''}</tspan>{/each}
        </text>
      {/if}
    </svg>
  {/if}
</div>

<style>
  .fill {
    position: relative;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  svg {
    position: absolute;
    left: 0;
    top: 0;
    display: block;
    font-family: var(--font);
    font-variant-numeric: tabular-nums;
  }
  text {
    font-size: var(--t2);
    fill: var(--text);
  }
  .dense {
    font-size: var(--t1);
  }
  .value {
    font-weight: 600;
  }
  text.quiet,
  .quiet {
    font-size: var(--t1);
    font-weight: 400;
    fill: var(--muted);
  }
  .halo {
    paint-order: stroke;
    stroke: var(--panel);
    stroke-width: 4px;
  }
  .day {
    stroke: var(--muted);
    stroke-opacity: 0.6;
    stroke-dasharray: 3 3;
  }
  .sep {
    stroke: var(--muted);
    stroke-opacity: 0.22;
  }
  .hit {
    fill: transparent;
  }
  .hit.go {
    cursor: pointer;
  }
  g:focus-visible {
    outline: 2px solid var(--accent-ring);
  }
</style>
