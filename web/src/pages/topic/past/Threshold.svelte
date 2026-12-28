<script lang="ts">
  // The threshold of a rule on a band: a dashed line in the colour of its severity; off the scale, its name at the edge.
  import type { FriezeTools } from '../../../components/group/draw/frieze.types';
  import type { RuleLine } from '../../../lib/ruleLines';

  let { F, rule, y, top, value }: { F: FriezeTools; rule: RuleLine; y: number; top: number; value: string } = $props();

  const off = $derived(y < top);
  const colour = $derived(rule.severity === 'severe' ? 'var(--bad)' : 'var(--warn)');
</script>

<g data-testid="topic-past-rule">
  {#if !off}<line x1={F.a} x2={F.b} y1={y} y2={y} stroke={colour} stroke-dasharray="5 3" />{/if}
  <text class="m halo" x={F.b - 6} y={off ? top + 10 : y - 4} font-size="12" text-anchor="end">{off ? '↑ ' : ''}{rule.name} · {value}</text>
</g>

<style>
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 4;
    stroke-linejoin: round;
  }
</style>
