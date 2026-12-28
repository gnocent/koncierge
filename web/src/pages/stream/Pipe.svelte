<script lang="ts">
  // A repartition topic between two steps, lying like a pipe: what waits in it, a red bar at its head when nothing is purged, an amber
  // edge when another group reads it too. Needs `StreamDefs`.
  import DrawPick from '../../components/group/draw/DrawPick.svelte';
  import { fitMiddle } from '../../lib/fitText';
  import { lateLevel } from '../../lib/groupFacts';
  import { kilo } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { bare } from '../../lib/streamsDraw';
  import type { Pipe } from './topology';

  let { pipe, app, small = false, selected, onpick }: { pipe: Pipe; app: string; small?: boolean; selected: boolean; onpick: () => void } = $props();

  const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const w = $derived(Math.min(74, pipe.x1 - pipe.x0 - 22));
  const px = $derived((pipe.x0 + pipe.x1 - w) / 2);
  const late = $derived(lateLevel(pipe.behind_ms));
  const short = $derived(bare(pipe.topic, app, t).replace(/^repartition /, '…'));
  const said = $derived(
    [
      `${pipe.topic}, ${tn('unit.partitions', pipe.partitions)}`,
      t(pipe.certain ? 'sapp.topo.certain' : 'sapp.topo.supposed'),
      t('sapp.topo.between', { from: pipe.from, to: pipe.to }),
      ...(pipe.stuck ? [t('sapp.topo.stuck')] : []),
      ...pipe.foreign.map((g) => t('sapp.topo.foreign', { group: g })),
    ].join(' · '),
  );
</script>

<DrawPick label={said} pressed={selected} {onpick} data-testid="stream-repartition" data-topic={pipe.topic}>
  <g>
    <path class="line" class:sup={!pipe.certain} d="M{pipe.x0 + 2} {pipe.c}H{px - 2}M{px + w + 2} {pipe.c}H{pipe.x1 - 8}" />
    <title>{said}</title>
    <path class="head" d="M{pipe.x1 - 9} {pipe.c - 5}l7 5l-7 5z" />
    <rect class="tube" class:warn={pipe.stuck || pipe.foreign.length > 0} class:chosen={selected} x={px} y={pipe.c - 13} width={w} height="26" rx="9" fill="url(#s-rep)" />
    <ellipse class="mouth" cx={px + w - 7} cy={pipe.c} rx="5" ry="10" />
    {#if pipe.stuck}<rect class="bar" x={px - 5} y={pipe.c - 17} width="4" height="34" rx="2" />{/if}
    <text class="b {late === 'bad' || late === 'warn' ? late : ''}" font-size="13" x={px + w / 2} y={pipe.c - 21} text-anchor="middle">{pipe.lag === null ? '—' : kilo(pipe.lag)}</text>
    {#if !small}<text class="m" font-size="12" x={px + w / 2} y={pipe.c + 30} text-anchor="middle">{fitMiddle(short, pipe.x1 - pipe.x0 - 4, `400 12px ${family}`)}</text>{/if}
  </g>
</DrawPick>

<style>
  .line {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.8;
  }
  .sup {
    stroke-dasharray: 4 3;
  }
  .head {
    fill: var(--muted);
  }
  .tube {
    fill-opacity: 0.6;
    stroke: var(--accent-2);
  }
  .warn {
    stroke: var(--warn);
    stroke-width: 2;
  }
  .chosen {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .mouth {
    fill: var(--surface);
    stroke: var(--accent-2);
  }
  .bar {
    fill: var(--bad);
  }
</style>
