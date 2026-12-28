<script lang="ts">
  // One side of the drawing: a zone per rack, a box per broker with how many replicas go through it.
  import type { ReplicaPeer } from '../../../lib/api/home';
  import { fitMiddle } from '../../../lib/fitText';
  import { rackTint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { tip } from '../../../lib/tip';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import type { flank, Shared } from './frame';

  let { side, x, w, left, peers, racks, shared, lost, font }: { side: ReturnType<typeof flank>; x: number; w: number; left: boolean; peers: ReplicaPeer[]; racks: string[]; shared: Map<number, Shared[]>; lost: boolean; font: string } = $props();

  // A broker gone stays in the assignment: it is drawn gone, with what it should receive.
  const gone = $derived(new Set(peers.filter((p) => p.lost).map((p) => p.id)));
  const machine = $derived(new Map(peers.map((p) => [p.id, p.machine])));
  // A zone too narrow for « rack <name> » keeps the name alone.
  const titled = (name: string) => {
    const fit = (text: string) => fitMiddle(text, w - 38, `600 13px ${font}`);
    const full = t('brep.draw.rack', { name });
    return fit(full) === full ? full : fit(name);
  };
  // One broker with two figures without any exchange narrows the word of all.
  const nothing = $derived(w < 126 && side.boxes.some((b) => b.id > 9 && !b.count) ? '0' : t('brep.draw.nothing'));
  const bubble = (id: number, n: number) => {
    if (gone.has(id)) return `${t('brep.draw.broker', { id })}, ${machine.get(id)} : ${t('brep.draw.gone')}${n ? `, ${tn('brep.draw.expected', n, { n })}` : ''}`;
    const what = !n ? t('brep.draw.exchange.none') : tn(left ? 'brep.draw.exchange.from' : lost ? 'brep.draw.exchange.taken' : 'brep.draw.exchange.to', n, { n });
    return `${t('brep.draw.broker', { id })}, ${machine.get(id)} : ${what}`;
  };
</script>

{#each side.zones as z (z.rack)}
  <Zone {x} y={z.y} {w} h={z.h} tint={rackTint(z.rack, racks)} icon="rack" edge={left ? 'left' : 'right'} title={titled(z.rack)} />
  {#if z.more}<text class="m" x={x + 12} y={z.y + z.h - 9} font-size="12">{tn('brep.draw.noExchange', z.more, { n: z.more })}</text>{/if}
{/each}
{#each side.boxes as b (b.id)}
  {@const late = left ? (shared.get(b.id) ?? []).filter((s) => s.r.role === 'out_of_isr').length : 0}
  {@const lostPeer = gone.has(b.id)}
  {@const tall = side.cols === 1 && b.h >= 38 && (late > 0 || lostPeer)}
  {@const edge = side.cols === 1 ? 10 : b.w < 58 ? 5 : 7}
  {@const size = side.cols > 1 && b.w < 58 ? 12 : 13}
  {@const y = b.cy + (tall ? -3 : 4.5)}
  <g use:tip={bubble(b.id, b.count)}>
    <rect class:late={late > 0 && !lostPeer} class:none={!b.count && !lostPeer} class:gone={lostPeer} x={b.x} y={b.cy - b.h / 2} width={b.w} height={b.h} rx={b.h < 26 ? 6 : 8} />
    {#if side.cols > 2}
      <!-- A box this narrow holds the number of the broker alone; the bubble says the rest. -->
      <text class={late ? 'b bad' : b.count ? 'b' : 'm'} x={b.x + b.w / 2} {y} font-size="12" text-anchor="middle">{b.id}</text>
    {:else}
      <text class={b.count ? 'b' : 'm'} x={b.x + edge} {y} font-size={size}>{side.cols > 1 ? b.id : t(b.w > 96 ? 'brep.draw.broker' : 'brep.draw.brokerShort', { id: b.id })}</text>
      <text class={late ? 'b bad' : 'm'} x={b.x + b.w - edge} {y} font-size={size} text-anchor="end">{b.count || (side.cols > 1 ? '' : nothing)}</text>
    {/if}
    {#if tall}<text class="b bad" x={b.x + 10} y={b.cy + 14} font-size="12">{lostPeer ? t('brep.draw.gone') : `${late} ${t('brep.draw.late')}`}</text>{/if}
  </g>
{/each}

<style>
  rect {
    fill: var(--surface);
    stroke: var(--border-strong);
    stroke-width: 1;
  }
  .none {
    fill-opacity: 0.5;
    stroke: var(--mute);
    stroke-dasharray: 3 3;
  }
  .gone {
    fill: url(#gd-stripe-bad);
    stroke: var(--bad);
    stroke-dasharray: 3.5 2.5;
  }
  .late {
    fill: color-mix(in srgb, var(--bad) 7%, var(--surface));
    stroke: var(--bad);
    stroke-width: 2;
  }
</style>
