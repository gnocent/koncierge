<script lang="ts" module>
  export type Tone = '' | 'ok' | 'warn' | 'bad';
  export interface Row {
    id: string;
    label: string;
    /** One value per column of the window; null where nothing was measured (hatched). Empty: a row with no history, only its figures. */
    cells: (number | null)[];
    href: string;
    selected: boolean;
    /** The figures of the moment, on the right, already formatted. */
    now: string;
    tone?: Tone;
    /** The step of a value for this row (its own scale); the lane's `cls` when absent. */
    cls?: (v: number) => string;
  }
</script>

<script lang="ts">
  // A lane of rows on the shared axis of time: one thin row per counterpart (a consumer group of a topic, later a topic of a group), each cell
  // tinted by the step of a scale, the name on the left, the figures of the moment on the right. A row is a link; the one that is chosen
  // stands out. Beyond a few rows the others fold into one band that unfolds on a click. Generic: it knows nothing of what the rows are.
  import { onDestroy } from 'svelte';
  import { useFil, type FilReading } from './context';
  import Lane from './Lane.svelte';

  interface Props {
    title: string;
    rows: Row[];
    /** The step (class `a0`, `a1`…) of a value: the cell takes the colour `--hm-<step>`; `a0` is the quiet one. */
    cls: (v: number) => string;
    /** The rows left out: said in one band that calls `onunfold`. */
    folded?: { label: string; tone?: Tone } | null;
    onunfold?: () => void;
    /** What the bubble says for the chosen row at a column. */
    at?: (col: number) => FilReading[];
    order?: number;
    noData: string;
    /** Said in place of the rows when there are none. */
    empty?: string;
    testid?: string;
    /** The test ids of the rows: their box, the prefix of a row (followed by `-<id>`), the band of the folded ones. */
    rowsTestid?: string;
    rowTestid?: string;
    moreTestid?: string;
  }
  let { title, rows, cls, folded = null, onunfold, at, order = 1, noData, empty = '', testid, rowsTestid = 'fil-readers-rows', rowTestid = 'fil-reader', moreTestid = 'fil-readers-more' }: Props = $props();

  const fil = useFil();
  const uid = `rows${Math.random().toString(36).slice(2, 8)}`;
  const ROW = 24, BAND = 26, PAD = 3;
  const height = $derived(Math.max(rows.length, 1) * ROW + (folded ? BAND : 0));
  const colW = $derived(fil.width / Math.max(fil.win.cols, 1));
  // Runs of columns of the same step (and runs of unknown ones) make one rect each.
  const runsOf = (cells: (number | null)[], cls: (v: number) => string) => {
    const out: { from: number; to: number; c: string | null }[] = [];
    cells.forEach((v, i) => {
      const c = v == null ? null : cls(v);
      const last = out[out.length - 1];
      if (last && last.c === c && last.to === i - 1) last.to = i;
      else out.push({ from: i, to: i, c });
    });
    return out;
  };
  const chosen = $derived(rows.find((r) => r.selected) ?? null);
  const selIndex = $derived(rows.findIndex((r) => r.selected));
  const cursorCell = $derived(chosen && fil.cursor !== null ? (chosen.cells[fil.cursor] ?? null) : null);

  const off = fil.register({ id: 'rows', get order() { return order; }, at: (col) => (chosen && at ? at(col) : []) });
  onDestroy(off);
</script>

<Lane {title} {testid} {height}>
  <div class="rows" style:width="{fil.width}px" style:height="{height}px" data-testid={rowsTestid}>
    <svg class="defs" width="0" height="0" aria-hidden="true">
      <defs>
        <pattern id="{uid}-h" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="3" height="6" class="hatch" /></pattern>
        <linearGradient id="{uid}-g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#fff" stop-opacity="0.35" /><stop offset="0.55" stop-color="#fff" stop-opacity="0" /><stop offset="1" stop-color="#000" stop-opacity="0.12" /></linearGradient>
        <linearGradient id="{uid}-q" x1="0" y1="0" x2="0" y2="1"><stop offset="0" style="stop-color: var(--hm-a0)" stop-opacity="0.12" /><stop offset="1" style="stop-color: var(--hm-a0)" stop-opacity="0.42" /></linearGradient>
      </defs>
    </svg>
    {#each rows as r, i (r.id)}
      <a class="row" class:selected={r.selected} href={r.href} style:top="{i * ROW}px" style:height="{ROW}px" aria-current={r.selected ? 'true' : undefined} data-testid="{rowTestid}-{r.id}">
        <span class="name" title={r.label}>{r.label}</span>
        <svg width={fil.width} height={ROW} aria-hidden="true">
          {#each runsOf(r.cells, r.cls ?? cls) as run (run.from)}
            {#if run.c === null}
              <rect x={run.from * colW} y={PAD} width={(run.to - run.from + 1) * colW} height={ROW - 2 * PAD} fill="url(#{uid}-h)" />
            {:else}
              {#if run.c === 'a0'}
                <rect x={run.from * colW} y={PAD} width={(run.to - run.from + 1) * colW} height={ROW - 2 * PAD} fill="url(#{uid}-q)" />
              {:else}
                <rect class="cell" x={run.from * colW} y={PAD} width={(run.to - run.from + 1) * colW} height={ROW - 2 * PAD} style:fill="var(--hm-{run.c})" /><rect x={run.from * colW} y={PAD} width={(run.to - run.from + 1) * colW} height={ROW - 2 * PAD} fill="url(#{uid}-g)" />
              {/if}
            {/if}
          {/each}
          {#if r.selected && fil.cursor !== null && cursorCell !== null}<circle class="dot" cx={fil.x(fil.cursor)} cy={ROW / 2} r="3" />{/if}
        </svg>
        <span class="now {r.tone ?? ''}" title={r.now}>{r.now}</span>
      </a>
    {/each}
    {#if !rows.length && empty}<span class="empty">{empty}</span>{/if}
    {#if folded}
      <button class="more {folded.tone ?? ''}" type="button" style:top="{rows.length * ROW}px" style:height="{BAND}px" onclick={onunfold} data-testid={moreTestid}>
        <span class="chev" aria-hidden="true">▾</span>{folded.label}
      </button>
    {/if}
  </div>
</Lane>

<style>
  .rows { position: relative; }
  .defs { position: absolute; }
  /* The row spans the three columns of the grid: its name in the left one, its figures in the right one. */
  .row, .more {
    position: absolute;
    left: calc(-1 * var(--fil-left));
    width: calc(var(--fil-left) + 100% + var(--fil-right));
    display: grid;
    grid-template-columns: var(--fil-left) 1fr var(--fil-right);
    align-items: center;
    gap: 0;
    color: var(--text);
    text-decoration: none;
    font-size: var(--t1);
    box-sizing: border-box;
  }
  .row:hover { background: linear-gradient(90deg, transparent, color-mix(in srgb, var(--accent) 7%, transparent) 20%, transparent); }
  .row:focus-visible, .more:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
  .row.selected { background: linear-gradient(90deg, color-mix(in srgb, var(--accent) 12%, transparent), transparent 70%); }
  .name {
    min-width: 0;
    padding: 0 var(--s2) 0 var(--s2);
    text-align: right;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--muted);
    border-left: 3px solid transparent;
  }
  .selected .name { font-weight: 700; color: var(--text); border-left-color: var(--accent); }
  svg { display: block; overflow: visible; }
  .hatch { fill: color-mix(in srgb, var(--muted) 35%, transparent); }
  .dot { fill: var(--surface); stroke: var(--text); stroke-width: 1.5; }
  .now { min-width: 0; padding-left: var(--s2); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-variant-numeric: tabular-nums; color: var(--muted); }
  .selected .now { color: var(--text); }
  .now.warn, .more.warn { color: var(--warn-ink); }
  .now.bad, .more.bad { color: var(--bad-ink); }
  .more {
    grid-template-columns: 1fr;
    justify-items: start;
    gap: var(--s1);
    border: 0;
    border-radius: var(--r2);
    background: linear-gradient(90deg, color-mix(in srgb, var(--muted) 10%, transparent), transparent 80%);
    color: var(--muted);
    font-family: inherit;
    font-size: var(--t1);
    cursor: pointer;
    text-align: left;
    padding: 0 var(--s2);
  }
  .more { display: flex; align-items: center; }
  .chev { width: 1em; }
  .empty { position: absolute; left: 0; top: 4px; font-size: var(--t1); color: var(--muted); }
</style>
