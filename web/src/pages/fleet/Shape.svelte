<script lang="ts">
  // A cluster as it is made: its racks side by side and its brokers in them, filled as their disks are; what comes in on its left and
  // goes out on its right. Not read: hatched, dashed, never an empty box.
  import type { FleetItem, FleetTopology } from '../../lib/api/home';
  import { tint } from '../../lib/groupDraw';
  import { t } from '../../lib/i18n';
  import { fitLines } from '../../lib/fitText';
  import { ribbon, shape } from './shape';

  interface Props {
    c: FleetItem;
    topology: FleetTopology | undefined;
    /** The highest rate of the clusters read: one scale for every ribbon. */
    most: number;
    /** Where the ribbon in starts, the racks start and end, the ribbon out ends; the middle of the row. */
    xIn: number;
    xTopo: number;
    xOut: number;
    xEnd: number;
    mid: number;
    height: number;
    /** false: the racks are too narrow for their names. */
    names?: boolean;
  }

  let { c, topology, most, xIn, xTopo, xOut, xEnd, mid, height, names = true }: Props = $props();

  const named = $derived(names && height > 60);
  const lost = $derived(c.state !== 'ok');
  const racks = $derived(topology?.racks.length ? shape(topology, { x: xTopo, y: mid - height / 2, w: xOut - xTopo, h: height }, named ? 18 : 3) : []);
  const thick = $derived(Math.min(48, height * 0.6));
  const into = $derived(ribbon(c.summary.produce, most, thick));
  const out = $derived(ribbon(c.summary.read, most, thick));
  const TONE = { ok: 'kept', warn: 'warn', bad: 'bad', unknown: 'kept' } as const;
</script>

{#if c.state !== 'never'}
  {#if lost || into === null}<path class="none" d="M{xIn} {mid}H{xTopo}" />
  {:else if into > 0}<rect x={xIn} y={mid - into / 2} width={xTopo - xIn} height={into} fill={tint('produced', 'flow')} />{/if}
  {#if lost || out === null}<path class="none" d="M{xOut} {mid}H{xEnd}" />
  {:else if out > 0}<path class="out" d="M{xOut} {mid - out / 2}H{xEnd - 7}L{xEnd} {mid}L{xEnd - 7} {mid + out / 2}H{xOut}Z" />{/if}
{/if}
{#if !racks.length}
  <rect class="unknown" x={xTopo} y={mid - height / 2} width={xOut - xTopo} {height} rx="7" fill="url(#gd-missing)" />
{/if}
{#each racks as r (r.name)}
  <rect class="rack" x={r.x} y={r.y} width={r.w} height={r.h} rx="7" />
  {#if lost}<rect x={r.x} y={r.y} width={r.w} height={r.h} rx="7" fill="url(#gd-missing)" opacity="0.4" />{/if}
  {#if named && r.name}<text class="m" x={r.x + r.w / 2} y={r.y + 13} font-size="12" text-anchor="middle">{fitLines(r.name, r.w - 4, '12px sans-serif', 1)}</text>{/if}
  {#each r.brokers as b (b.broker.id)}
    {@const fill = Math.max(0.06, (b.broker.disk ?? 0) / 100)}
    {@const rx = Math.min(4, b.w / 4)}
    <g>
      <title>{t(!b.broker.online ? 'park.broker.down' : b.broker.disk === undefined ? 'park.broker.unknown' : 'park.broker.disk', { id: b.broker.id, v: Math.round(b.broker.disk ?? 0) })}</title>
      <rect class="paper" x={b.x} y={b.y} width={b.w} height={b.h} {rx} />
      {#if b.broker.online && !lost}
        {#if b.broker.disk === undefined}<rect x={b.x} y={b.y} width={b.w} height={b.h} {rx} fill="url(#gd-missing)" />
        {:else}<rect x={b.x} y={b.y + b.h * (1 - fill)} width={b.w} height={b.h * fill} rx={Math.min(rx, 3)} fill={tint(TONE[b.tone], 'bed')} />{/if}
      {/if}
      <rect class="edge {b.broker.online ? (lost ? 'lost' : b.tone) : 'down'}" x={b.x} y={b.y} width={b.w} height={b.h} {rx} />
      {#if !b.broker.online}
        {@const s = Math.min(4, b.h / 4)}
        <path class="cross" d="M{b.x + b.w / 2 - s} {b.y + b.h / 2 - s}l{2 * s} {2 * s}M{b.x + b.w / 2 + s} {b.y + b.h / 2 - s}l{-2 * s} {2 * s}" />
      {/if}
    </g>
  {/each}
{/each}

<style>
  .none {
    stroke: var(--border-strong);
    stroke-width: 1.5;
    stroke-dasharray: 4 4;
    fill: none;
  }
  .out {
    fill: var(--series-2);
    opacity: 0.42;
  }
  .unknown {
    stroke: var(--border-strong);
    stroke-dasharray: 5 4;
  }
  .rack {
    fill: var(--muted);
    opacity: 0.08;
  }
  .paper {
    fill: var(--surface);
  }
  .edge {
    fill: none;
    stroke: var(--kept);
  }
  .edge.warn {
    stroke: var(--warn);
    stroke-width: 1.5;
  }
  .edge.bad,
  .edge.down {
    stroke: var(--bad);
    stroke-width: 1.5;
  }
  .edge.down {
    stroke-width: 2;
  }
  .edge.lost,
  .edge.down {
    stroke-dasharray: 4 3;
  }
  .edge.lost {
    stroke: var(--muted);
  }
  .cross {
    stroke: var(--bad);
    stroke-width: 1.7;
    stroke-linecap: round;
  }
</style>
