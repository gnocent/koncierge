<script lang="ts">
  // The ribbons, from the calmest to the chosen one: grey from the topics, then the colour of the rack that serves; full when it changes
  // rack, pale when it stays, dashed when the partition is awaited, cut by a red stroke when no one reads it.
  import type { GroupModel } from '../../../lib/groupModel';
  import { paint, rackKey } from './paint';
  import type { DescriptionPlan } from './plan';

  let { p, model }: { p: DescriptionPlan; model: GroupModel } = $props();
</script>

<defs>
  <linearGradient id="gp-on" gradientUnits="userSpaceOnUse" x1={p.x.l1 - 14} x2={p.x.g0} y1="0" y2="0"><stop offset="0" class="accent" stop-opacity="0" /><stop offset="0.5" class="accent" /></linearGradient>
</defs>

{#each p.feeds as f, i (i)}
  <path d={f.d} fill="url(#gd-plain)" opacity="0.9" />
{/each}
{#each p.ribbons as r, i (i)}
  <g data-testid="group-desc-ribbon" data-kind={r.kind} data-on={r.on}>
    <path d={r.d} fill={r.kind === 'past' ? 'url(#gd-missing)' : `url(#gt-rack${rackKey(r.rack, model.racks)}-flow)`} opacity={r.kind === 'stays' ? 0.4 : r.kind === 'crosses' ? 0.9 : 0.85} />
    {#if r.dash}<path class="dash" d={r.dash} style:stroke={paint(r.rack, model.racks)} />{/if}
    {#if r.stop}<path class="stop" d={`M${r.stop.x} ${r.stop.y - 9}V${r.stop.y + 9}`} />{/if}
    {#if r.on && r.kind !== 'waits'}<path class="edge" d={r.sides} stroke="url(#gp-on)" />{/if}
  </g>
{/each}

<style>
  .accent {
    stop-color: var(--accent);
  }
  .dash {
    fill: none;
    stroke-width: 3.5;
    stroke-dasharray: 4 4;
  }
  .stop {
    stroke: var(--bad);
    stroke-width: 3;
    stroke-linecap: round;
  }
  .edge {
    fill: none;
    stroke-width: 1.6;
  }
</style>
