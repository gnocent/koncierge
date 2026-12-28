<script lang="ts">
  // A disk inside a drawing: what is taken, what the last period added (denser), where it goes at the same pace (dotted), the two
  // thresholds and the rule of the operator. Shares of 1. `blind`: not measured, hatched and nothing else.
  let { x, y, w, h = 16, v, was, next, warn, bad, rule, blind = false }: { x: number; y: number; w: number; h?: number; v: number; was?: number; next?: number; warn: number; bad: number; rule?: number; blind?: boolean } = $props();

  const clip = $props.id();
  const at = (share: number) => x + w * Math.min(1, Math.max(0, share));
  const rx = $derived(Math.min(8, h / 2));
  const lines = $derived([[warn, 'warn'], [bad, 'bad'], ...(rule === undefined ? [] : [[rule, 'rule']])] as [number, string][]);
</script>

{#if blind}
  <rect class="edge" {x} {y} width={w} height={h} {rx} fill="url(#gd-missing)" />
{:else}
  <clipPath id={clip}><rect {x} {y} width={w} height={h} {rx} /></clipPath>
  <g clip-path="url(#{clip})">
    <rect {x} {y} width={w} height={h} fill="url(#gd-paper)" />
    <rect x={at(warn)} {y} width={Math.max(0, at(bad) - at(warn))} height={h} fill="url(#gt-warn-chip)" />
    <rect x={at(bad)} {y} width={at(1) - at(bad)} height={h} fill="url(#gt-bad-chip)" />
    <rect {x} {y} width={at(v) - x} height={h} fill="url(#gt-kept-bed)" />
    <rect {x} {y} width={at(v) - x} height={h} fill="url(#gt-kept-chip)" />
    {#if was !== undefined && v - was > 0.004}<rect x={at(was)} {y} width={at(v) - at(was)} height={h} fill="url(#gt-kept-bed)" />{/if}
  </g>
  <rect class="glass" {x} {y} width={w} height={h} {rx} />
  {#if next !== undefined && next - v > 0.004}
    <path class="next" d="M{at(v) + 1} {y + 2}H{at(next) - (next >= 1 ? 3 : 0)}V{y + h - 2}H{at(v) + 1}" />
  {/if}
  {#each lines as [share, kind] (kind)}
    <line class={kind} x1={at(share)} x2={at(share)} y1={y - 4} y2={y + h + 4} stroke-width={h < 12 ? 1.4 : 1.8} />
  {/each}
{/if}

<style>
  .edge {
    stroke: var(--border-strong);
  }
  .glass {
    fill: none;
    stroke: var(--kept);
    stroke-opacity: 0.8;
  }
  .next {
    fill: none;
    stroke: var(--kept);
    stroke-width: 1.5;
    stroke-dasharray: 3 2.5;
  }
  line {
    stroke-linecap: round;
  }
  .warn {
    stroke: var(--warn);
  }
  .bad {
    stroke: var(--bad);
  }
  .rule {
    stroke: var(--text);
  }
</style>
