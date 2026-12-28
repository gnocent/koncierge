<script module lang="ts">
  export type TipSpark = { label: string; cells: (number | null)[]; from: number; step: number; max?: number; na?: string; fmt?: (n: number) => string; msgBytes?: number; bytesFloor?: boolean; mark?: string };
  export type TipRow = { label?: string; value: string };
</script>

<script lang="ts">
  // The card of a node of a flow (v34 A7): the node draws its name, its key figure and its state; the rest stands here, at a hover or a
  // focus, with no click: the full name, the facts, the curves, the slope. Generic: the three flows (Flux, brokers, small flows) hand it
  // what they have. Positioned in the box of the drawing by `x` and `y`; it never takes the pointer.
  import { t } from '../lib/i18n';
  import Spark from './Spark.svelte';

  let {
    name,
    key,
    rows = [],
    sparks = [],
    trend,
    state,
    size,
    x,
    y,
    side = 'right',
    id = '',
    elId,
    sparkId = 'flow-node-tip-spark',
    clickable = true,
  }: {
    name: string;
    /** The key figure: the rate of a topic or a broker, the lag of a consumer group. */
    key?: string;
    rows?: TipRow[];
    sparks?: TipSpark[];
    trend?: string;
    state?: string;
    /** The dimension of the node (its partitions), on a row of its own after the slope. */
    size?: string;
    x: number;
    y: number;
    /** Which side of the node the card stands: its left edge is `x` on the right, its right edge on the left. */
    side?: 'left' | 'right';
    id?: string;
    /** The id of the card in the page, for the `aria-describedby` of the node that has the focus. */
    elId?: string;
    /** The testid of the curves of the card. */
    sparkId?: string;
    /** False for a node that opens nothing: the card does not say « Click ». */
    clickable?: boolean;
  } = $props();
</script>

<div class="flow-node-tip" class:left={side === 'left'} style:left={`${x}px`} style:top={`${y}px`} role="tooltip" id={elId} data-testid="flow-node-tip" data-node={id}>
  <b class="nm" data-testid="flow-node-tip-name">{name}</b>
  {#if key}<span class="key" data-testid="flow-node-tip-key">{key}</span>{/if}
  {#each sparks as s (s.label)}
    <div class="curve" data-testid="flow-node-tip-curve">
      <span class="lbl">{s.label}{#if s.mark}<span class="part" data-testid="flow-node-tip-partial">{' · '}{s.mark}</span>{/if}</span>
      <Spark cells={s.cells} from={s.from} step={s.step} max={s.max} na={s.na} fmt={s.fmt} msgBytes={s.msgBytes} bytesFloor={s.bytesFloor} w={200} h={40} testid={sparkId} />
    </div>
  {/each}
  {#if rows.length || trend || state || size}
    <dl>
      {#each rows as r}
        {#if r.label}<dt>{r.label}</dt><dd>{r.value}</dd>{:else}<dd class="wide">{r.value}</dd>{/if}
      {/each}
      {#if state}<dt>{t('flow.card.state')}</dt><dd data-testid="flow-node-tip-state">{state}</dd>{/if}
      {#if trend}<dt>{t('flow.card.trend')}</dt><dd data-testid="flow-node-tip-trend">{trend}</dd>{/if}
      {#if size}<dt>{t('flow.card.size')}</dt><dd data-testid="flow-node-tip-size">{size}</dd>{/if}
    </dl>
  {/if}
  {#if clickable}<span class="open muted">{t('flow.card.open')}</span>{/if}
</div>

<style>
  .flow-node-tip {
    position: absolute;
    z-index: 30;
    width: 15rem;
    box-sizing: border-box;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) var(--s3);
    border-radius: var(--r1);
    background: rgb(22 28 44 / 88%);
    backdrop-filter: blur(8px) saturate(1.5);
    color: #eef1f7;
    border: 1px solid rgb(255 255 255 / 12%);
    font-family: var(--font);
    font-size: var(--t2);
    line-height: 1.4;
    box-shadow: var(--shadow-3);
    pointer-events: none;
  }
  .flow-node-tip.left {
    transform: translateX(-100%);
  }
  .nm {
    overflow-wrap: anywhere;
    font-weight: 600;
  }
  .key {
    font-variant-numeric: tabular-nums;
  }
  .curve {
    display: flex;
    flex-direction: column;
    gap: 0;
  }
  .lbl,
  dt,
  .open {
    opacity: 0.7;
    font-size: var(--t1);
  }
  dl {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: 0 var(--s2);
    margin: 0;
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  dd.wide {
    grid-column: 1 / -1;
    white-space: pre-line;
  }
</style>
