<script lang="ts">
  // Every ribbon, the calmest first and the chosen ones last: written, read, read late, copied; a stopped consumer group has its ribbon cut.
  import { bytes } from '../../../lib/format';
  import { tint, type Tint } from '../../../lib/groupDraw';
  import { t } from '../../../lib/i18n';
  import type { DescriptionPlan, Ribbon } from './plan';

  let { p, past }: { p: DescriptionPlan; past: boolean } = $props();

  const TINT: Record<Ribbon['kind'], Tint> = { written: 'produced', read: 'read', late: 'bad', copied: 'plain' };
  const EDGE: Record<Ribbon['kind'], string> = { written: 'var(--series-1)', read: 'var(--series-2)', late: 'var(--bad)', copied: 'var(--disk)' };
  const chosen = $derived(p.ribbons.some((r) => r.on));
</script>

<g data-testid="broker-description-ribbons">
  {#each p.ribbons as r, i (i)}
    <path d={r.d} data-kind={r.kind} data-anchor={r.side === 'in' ? 'entre' : 'sort'} fill={r.unknown ? 'url(#gd-missing)' : tint(TINT[r.kind], 'flow')} style:stroke={EDGE[r.kind]} stroke-width="0.8" stroke-opacity="0.6" opacity={r.on ? 1 : chosen ? 0.45 : 0.75}>
      {#if r.bytes !== null}<title>≈ {bytes(r.bytes)}/s · {t(past ? 'bdesc.ribbon.howPast' : 'bdesc.ribbon.how')}</title>{/if}
    </path>
  {/each}
  {#each p.cuts as c (c.name)}
    <path d="M{c.x0} {c.y}H{c.x1}" style:stroke="var(--bad)" stroke-width="2" stroke-dasharray="5 4" />
    <path d="M{c.x0 - 2} {c.y - 7}v14" style:stroke="var(--bad)" stroke-width="2.5" stroke-linecap="round" />
  {/each}
</g>
