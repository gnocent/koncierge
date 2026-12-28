<script lang="ts">
  // The health of a cluster over the period, at the foot of its row: one run for each stretch of one level.
  import type { FleetLevels } from '../../lib/api/home';
  import { t } from '../../lib/i18n';
  import { runs } from './shape';

  let { levels, x, y, w, h = 7 }: { levels: FleetLevels | undefined; x: number; y: number; w: number; h?: number } = $props();

  const clip = $props.id();
  const parts = $derived(levels?.slots.length ? runs(levels.slots, x, w) : [{ x, w, tone: 'none' as const }]);
</script>

<g data-testid="fleet-band">
  <title>{t(levels?.span === '7d' ? 'park.band.7d' : 'park.band.24h')}</title>
  <clipPath id={clip}><rect {x} {y} width={w} height={h} rx={h / 2} /></clipPath>
  <g clip-path="url(#{clip})">
    {#each parts as p (p.x)}
      <rect class={p.tone} x={p.x} {y} width={p.w} height={h} fill={p.tone === 'none' ? 'url(#gd-missing)' : undefined} />
    {/each}
  </g>
  <rect class="edge" {x} {y} width={w} height={h} rx={h / 2} />
</g>

<style>
  .ok {
    fill: color-mix(in srgb, var(--ok) 40%, var(--surface));
  }
  .warn {
    fill: color-mix(in srgb, var(--warn) 70%, var(--surface));
  }
  .bad {
    fill: var(--bad);
  }
  .edge {
    fill: none;
    stroke: var(--muted);
    stroke-width: 0.6;
  }
</style>
