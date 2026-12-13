<script module lang="ts">
  // The band of six blocks under the bar of a view: a pictogram, a dimmed label, a value (the figure in bold,
  // a complement in small) and one line of detail cut by "…". Each block builds its own text (see the
  // overviewSummary, orgSummary and groupsSummary modules); this one only draws them. A block without data
  // writes "—" and says why in its bubble; a cut detail carries its full text in a bubble.
  import type { Picto } from '../lib/pictos';

  export interface SummaryBlock {
    key: string;
    picto: Picto;
    label: string;
    /** Absent: the block has no data, it shows "—". */
    value?: string;
    /** After the value, smaller and dimmed. */
    sub?: string;
    detail?: string;
    /** The bubble of the value: how it is worked out, or why it is "—". */
    tip?: string;
  }
</script>

<script lang="ts">
  import CurveIcon from './CurveIcon.svelte';
  import DataOrigin from './DataOrigin.svelte';
  import { tip } from '../lib/tip';

  let { blocks, widths }: { blocks: SummaryBlock[]; widths?: string } = $props();

  // The bubble of the value: the whole value first (it may be cut by "…"), then how it is worked out or why it is "—".
  const valueTip = (b: SummaryBlock) => [b.value && b.sub ? `${b.value} ${b.sub}` : b.value, b.tip].filter(Boolean).join('\n');
</script>

<div class="band" data-testid="summary-band" style:grid-template-columns={widths ?? `repeat(${blocks.length}, minmax(0, 1fr))`}>
  {#each blocks as b (b.key)}
    <!-- `rate`: the container of the gesture of its figure for the rule of rates.spec.ts (its label says produced or read). -->
    <div class="block rate" data-testid={`summary-${b.key}`}>
      <CurveIcon name={b.picto} testid={`summary-${b.key}-icon`} />
      <div class="body">
        <span class="label">{b.label}</span>
        <span class="value" use:tip={valueTip(b)}>
          <b>{b.value || '—'}</b>
          {#if b.sub}<small>{b.sub}</small>{/if}
        </span>
        <span class="detail" data-testid={`summary-${b.key}-detail`} use:tip={b.detail}>{b.detail ?? ''}</span>
      </div>
    </div>
  {/each}
  <!-- Only in the exceptional: the icon is absent while every source of the cluster is in time, and then it is no child of the band at all. -->
  <DataOrigin floating />
</div>

<style>
  .band {
    position: relative;
    display: grid;
    gap: 8px;
    margin: 0 0 0.6rem;
  }

  .block {
    display: flex;
    align-items: flex-start;
    gap: 0.55rem;
    min-width: 0;
    padding: 0.5rem 0.7rem;
    background: var(--chrome);
    border: 1px solid var(--border);
    border-radius: var(--radius-lg);
    box-shadow: var(--shadow);
  }
  .block > :global(.picto) {
    margin-top: 0.15rem;
  }
  .body {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-width: 0;
    line-height: 1.3;
  }
  .label,
  .detail,
  small {
    color: var(--muted);
  }
  .label,
  .detail {
    font-size: 0.72rem;
  }
  .value {
    display: flex;
    align-items: baseline;
    gap: 0.35rem;
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  b,
  small {
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  b {
    font-size: 1.15rem;
    font-weight: 600;
  }
  small {
    font-size: 0.76rem;
  }
  .detail {
    min-height: 1.3em;
    overflow: hidden;
    white-space: nowrap;
    text-overflow: ellipsis;
  }
</style>
