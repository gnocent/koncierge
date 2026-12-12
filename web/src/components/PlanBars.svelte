<script lang="ts" module>
  import type { Snippet } from 'svelte';

  export type Tone = 'mute' | 'ok' | 'warn' | 'bad' | 'accent';

  /** One row of a plan: a label, the value before and the value after. With `bars` the row is drawn as two bars; without, as two pills. */
  export interface PlanRow {
    key: string;
    label: string;
    /** A discreet line under the label (where the value comes from). */
    note?: string;
    /** The `data-testid` and the `data-*` of the row, those of the line of the table it replaces. */
    testid?: string;
    data?: Record<string, string>;
    /** Where the texts of the two sides sit, when a spec reads them by identifier. */
    beforeTestid?: string;
    afterTestid?: string;
    /** `range`: one bar from `before` to `after` (a stretch, not two lengths from 0). `marker`: a tick on the tracks, a value the plan refers to (named by the plan's `markerLegend`). */
    bars?: { before: number | null; after: number | null; scale?: number; range?: boolean; marker?: number | null };
    tones?: { before?: Tone; after?: Tone };
    /** Nothing changes in the row: it is faded, never removed. */
    same?: boolean;
  }
</script>

<script lang="ts" generics="R extends PlanRow">
  import { pair } from '../lib/planBars';
  import { t } from '../lib/i18n';

  let {
    rows,
    before,
    after,
    testid,
    data,
    sides,
    markerLegend,
  }: {
    rows: R[];
    /** The text of the side, the same snippet as the cell of the table. */
    before: Snippet<[R]>;
    after: Snippet<[R]>;
    testid?: string;
    /** The `data-*` of the container, those of the table it replaces. */
    data?: Record<string, string>;
    /** The words over the two sides when they are not before and after (a range: its start and its end). */
    sides?: [string, string];
    /** What the tick of the rows (`bars.marker`) stands for. */
    markerLegend?: string;
  } = $props();
  const lead = $derived(sides?.[0] ?? t('action.before'));
  const trail = $derived(sides?.[1] ?? t('action.after'));

  const withBars = $derived(rows.some((r) => r.bars));
  // A bar is never thinner than a sliver: a value that is not zero stays visible.
  const pct = (w: number, value: number | null) => (value === null ? 0 : Math.max(w > 0 ? 2 : 0, Math.round(w * 100)));
  const withMarker = $derived(rows.some((r) => r.bars?.marker !== undefined && r.bars.marker !== null));
  /** Where a value stands on the scale of the row's bars, in percent. */
  const at = (v: number, b: NonNullable<PlanRow['bars']>) => {
    const w = pair(v, v, b.scale);
    return Math.round(w.before * 100);
  };
  /** The stretch of a range: its start and its length, in percent (a sliver at least). */
  const span = (b: NonNullable<PlanRow['bars']>) => {
    const w = pair(b.before, b.after, b.scale);
    const left = Math.round(w.before * 100);
    return { left, width: Math.max(w.after > w.before ? 2 : 0, Math.round((w.after - w.before) * 100)) };
  };
</script>

<div class="plan" data-testid={testid} {...data ?? {}}>
  {#if withBars && !rows.every((r) => r.bars?.range)}
    <div class="legend" aria-hidden="true">
      <span><i class="lg before"></i>{lead}</span>
      <span><i class="lg after"></i>{trail}</span>
      {#if withMarker && markerLegend}<span><i class="lg tick"></i>{markerLegend}</span>{/if}
    </div>
  {/if}
  {#each rows as row (row.key)}
    <div class="row" class:same={row.same} data-testid={row.testid} {...row.data ?? {}}>
      <div class="label">
        <span class="name">{row.label}</span>
        {#if row.note}<small>{row.note}</small>{/if}
      </div>
      {#if row.bars && row.bars.range}
        {@const sp = span(row.bars)}
        <div class="pair">
          <div class="bar range">
            <span class="side"></span>
            <span class="track" aria-hidden="true"><i class="fill after span" data-testid="plan-bar-range" style:left="{sp.left}%" style:width="{sp.width}%"></i></span>
            <span class="val strong"><span data-testid={row.beforeTestid}>{@render before(row)}</span> → <span data-testid={row.afterTestid}>{@render after(row)}</span></span>
          </div>
        </div>
      {:else if row.bars}
        {@const w = pair(row.bars.before, row.bars.after, row.bars.scale)}
        {@const down = row.bars.before !== null && row.bars.after !== null && row.bars.after >= 0 && (row.bars.before === -1 || row.bars.after < row.bars.before)}
        {@const up = row.bars.before !== null && row.bars.after !== null && row.bars.before >= 0 && row.bars.after > row.bars.before}
        {@const mark = row.bars.marker !== undefined && row.bars.marker !== null && row.bars.marker >= 0 ? at(row.bars.marker, row.bars) : null}
        <div class="pair">
          <div class="bar">
            <span class="side">{lead}</span>
            <span class="track" aria-hidden="true"><i class="fill before" class:inf={row.bars.before === -1} style:width="{pct(w.before, row.bars.before)}%"></i>{#if mark !== null}<i class="tick" data-testid="plan-bar-marker" style:left="{mark}%"></i>{/if}</span>
            <span class="val" data-testid={row.beforeTestid}>{#if row.bars.before === -1}<span aria-hidden="true">∞ </span>{/if}{@render before(row)}</span>
          </div>
          <div class="bar">
            <span class="side">{trail}</span>
            <span class="track" aria-hidden="true"><i class="fill after" class:inf={row.bars.after === -1} class:down class:up style:width="{pct(w.after, row.bars.after)}%"></i>{#if mark !== null}<i class="tick" data-testid="plan-bar-marker" style:left="{mark}%"></i>{/if}</span>
            <span class="val strong" data-testid={row.afterTestid}>{#if row.bars.after === -1}<span aria-hidden="true">∞ </span>{/if}{@render after(row)}</span>
          </div>
        </div>
      {:else}
        <div class="states">
          <span class="side">{lead}</span>
          <span class="pill {row.tones?.before ?? 'mute'}" data-testid={row.beforeTestid}>{@render before(row)}</span>
          <span class="arrow" aria-hidden="true">→</span>
          <span class="side">{trail}</span>
          <span class="pill strong {row.tones?.after ?? 'accent'}" data-testid={row.afterTestid}>{@render after(row)}</span>
        </div>
      {/if}
    </div>
  {/each}
</div>

<style>
  .plan {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .legend {
    display: flex;
    gap: var(--s4);
    font-size: var(--t1);
    color: var(--muted);
  }
  .lg {
    display: inline-block;
    width: 20px;
    height: 8px;
    margin-right: var(--s1);
    border-radius: 999px;
  }
  .lg.before,
  .fill.before {
    background: var(--border-strong);
  }
  .lg.after,
  .fill.after {
    background: var(--accent);
  }
  .row {
    display: grid;
    grid-template-columns: minmax(8rem, 14rem) minmax(0, 1fr);
    gap: var(--s3);
    align-items: center;
    padding: var(--s2) 0;
    border-bottom: 1px solid var(--border);
  }
  .row:last-child {
    border-bottom: 0;
  }
  .row.same {
    opacity: 0.5;
  }
  .label {
    display: flex;
    flex-direction: column;
    min-width: 0;
    gap: 0;
    font-size: var(--t1);
  }
  .name {
    font-family: var(--mono);
    overflow-wrap: anywhere;
  }
  small {
    color: var(--muted);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .pair {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    min-width: 0;
  }
  .bar {
    display: grid;
    grid-template-columns: 3rem minmax(0, 1fr) minmax(4rem, auto);
    gap: var(--s2);
    align-items: center;
    font-size: var(--t1);
  }
  .side {
    color: var(--muted);
    font-size: var(--t1);
  }
  .track {
    position: relative;
    display: block;
    height: 10px;
    border-radius: 999px;
    background: var(--surface-2);
    overflow: hidden;
  }
  .fill {
    display: block;
    height: 100%;
    border-radius: 999px;
  }
  .tick {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 2px;
    background: var(--text);
  }
  .lg.tick {
    position: static;
    display: inline-block;
    width: 2px;
    height: 10px;
    border-radius: 0;
    vertical-align: middle;
  }
  .fill.span {
    position: absolute;
    top: 0;
    bottom: 0;
    height: auto;
  }
  .fill.inf {
    background: repeating-linear-gradient(135deg, var(--accent) 0 6px, var(--accent-2) 6px 12px);
  }
  .fill.after.down {
    background: var(--warn);
  }
  .fill.after.up {
    background: var(--accent);
  }
  .val {
    font-family: var(--mono);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .strong {
    font-weight: 600;
  }
  .states {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t1);
    min-width: 0;
  }
  .arrow {
    color: var(--muted);
    font-size: var(--t3);
  }
  .pill {
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-family: var(--mono);
    font-size: var(--t1);
    overflow-wrap: anywhere;
  }
  .pill.ok {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .pill.warn {
    color: var(--warn-ink);
    border-color: var(--warn);
  }
  .pill.bad {
    color: var(--bad-ink);
    border-color: var(--bad);
  }
  .pill.accent {
    border-color: var(--accent);
  }
  .pill.mute {
    color: var(--muted);
  }
</style>
