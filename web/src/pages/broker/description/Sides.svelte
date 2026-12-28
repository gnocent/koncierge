<script lang="ts">
  // On each side of the broker: what comes in (the producers, the racks copied from) and what goes out (the consumer groups that read
  // here, the racks copied to).
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { BrokerFlow, FlowGroup, FlowRack } from '../../../lib/api/brokerFlow';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes, duration, fullRate, num } from '../../../lib/format';
  import { rackPaint, rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import type { Lu } from './address';
  import { pickable } from './pickable';
  import type { DescriptionPlan, Zone } from './plan';
  import { behindSaid, lateOf, readSaid } from './said';

  let { p, flow, chosen, onpick }: { p: DescriptionPlan; flow: BrokerFlow; chosen: Lu | null; onpick: (lu: Lu) => void } = $props();

  const font = () => `600 13px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const producers = $derived(p.producers);
  const mid = $derived((producers.x0 + producers.x1) / 2);
  const cy = $derived((producers.y0 + producers.y1) / 2);
  const rackRate = (r: FlowRack) => (r.bytes === undefined ? '—' : `${r.partial ? '≥ ' : ''}${bytes(r.bytes)}/s`);
  const sentAll = $derived(p.sent.every((z) => z.rack.bytes !== undefined) ? `${p.sent.some((z) => z.rack.partial) ? '≥ ' : ''}${bytes(p.sent.reduce((a, z) => a + z.rack.bytes!, 0))}/s` : '—');
  /** What is read, in the room of a box: the short words when the long ones would be cut. */
  function inBox(g: FlowGroup, room: number): string {
    const long = readSaid(g, flow);
    if (long !== t('bdesc.side.otherRack') || textWidth(long, font()) <= room) return long;
    return fitMiddle(t('bdesc.side.otherRackShort'), room, font());
  }
  const isChosen = (g: FlowGroup) => chosen?.kind === 'group' && chosen.name === g.name;
</script>

{#snippet zone(z: Zone, right: boolean)}
  {@const b = z.box}
  {@const c = (b.y0 + b.y1) / 2}
  <g data-anchor={right ? 'sort' : 'entre'}>
  <rect x={b.x0} y={b.y0} width={b.x1 - b.x0} height={b.y1 - b.y0} rx="9" fill={tint(rackTint(z.rack.rack || null, flow.racks), 'chip')} opacity="0.5" />
  <rect x={right ? b.x1 - 4 : b.x0} y={b.y0} width="4" height={b.y1 - b.y0} rx="2" style:fill={rackPaint(z.rack.rack || null, flow.racks)} />
  <DrawPicto name="rack" x={b.x0 + 12} y={c - 18} size={17} />
  <text class="b" x={b.x0 + 36} y={c - 4}>{z.rack.rack ? t('bdesc.draw.rack', { rack: z.rack.rack }) : t('bdesc.draw.noRack')}</text>
  <text class="m" x={b.x0 + 36} y={c + 14}>{rackRate(z.rack)}</text>
  </g>
{/snippet}

{#snippet hollow(x0: number, x1: number, title: string, why: string)}
  <rect x={x0} y={p.top} width={x1 - x0} height={p.foot - p.top} rx="12" style:fill="var(--surface)" style:stroke="var(--border-strong)" stroke-width="1.6" stroke-dasharray="6 5" />
  <text class="b" x={(x0 + x1) / 2} y={(p.top + p.foot) / 2 - 2} font-size="15" text-anchor="middle">{title}</text>
  <text class="m" x={(x0 + x1) / 2} y={(p.top + p.foot) / 2 + 19} text-anchor="middle">{why}</text>
{/snippet}

<text class="m" x={p.x.i0} y="22">{t('bdesc.head.in')}</text>
<text class="m" x={p.x.o0} y="22">{t('bdesc.head.out')}</text>

{#if !p.first}
  {@render hollow(p.x.i0, p.x.i1, t('bdesc.side.nothingIn'), t('bdesc.side.nothingInWhy'))}
  {@render hollow(p.x.o0, p.x.o1, t('bdesc.side.nothingOut'), t('bdesc.side.nothingOutWhy'))}
  <path d="M{p.x.i1 + 6} {(p.top + p.foot) / 2}H{p.x.b0 - 6}M{p.x.b1 + 6} {(p.top + p.foot) / 2}H{p.x.o0 - 6}" style:stroke="var(--border-strong)" stroke-width="2" stroke-dasharray="6 5" />
{:else}
  <g data-testid="broker-description-producers" data-anchor="entre">
    <rect x={producers.x0} y={producers.y0} width={producers.x1 - producers.x0} height={producers.y1 - producers.y0} rx="14" fill="url(#gd-paper)" style:stroke="var(--border-strong)" stroke-width="1.5" />
    <DrawPicto name="net-out" x={mid - 20} y={cy - 66} size={40} />
    <text class="b" x={mid} y={cy + 2} font-size="15" text-anchor="middle">{t('bdesc.side.producers')}</text>
    <text class="m" x={mid} y={cy + 23} text-anchor="middle">{flow.produced ? `${flow.produced.partial ? '≥ ' : ''}${bytes(flow.produced.bytes)}/s` : '—'}</text>
    {#if flow.messages !== undefined}<text class="m" x={mid} y={cy + 43} text-anchor="middle">{flow.messages_partial ? '≥ ' : ''}{t('bdesc.draw.msgs', { rate: fullRate(flow.messages) })}</text>{/if}
  </g>
  {#if p.got.length}<text class="m" x={p.x.i0} y={p.got[0].box.y0 - 8}>{t(p.narrow ? 'bdesc.side.copiedInShort' : 'bdesc.side.copiedIn')}</text>{/if}
  {#each p.got as z (z.rack.rack)}{@render zone(z, false)}{/each}
  {#if p.sent.length}<text class="m" x={p.x.o0} y={p.sent[0].box.y0 - 8}>{t('bdesc.side.copiedOut', { rate: sentAll })}</text>{/if}
  {#each p.sent as z (z.rack.rack)}{@render zone(z, true)}{/each}

  {#each p.groups as { group: g, box: b } (g.name)}
    {@const bad = lateOf(g)}
    {@const h = b.y1 - b.y0}
    {@const two = h >= 37}
    {@const c = (b.y0 + b.y1) / 2}
    {@const stopped = g.verdict === 'stopped'}
    <g data-testid="broker-description-group" data-anchor="sort" data-name={g.name} {...pickable(g.name, isChosen(g), () => onpick({ kind: 'group', name: g.name }))}>
      <title>{[g.name, readSaid(g, flow), behindSaid(g, duration)].join(', ')}</title>
      <rect x={b.x0} y={b.y0} width={b.x1 - b.x0} height={h} rx="9" style:fill={bad ? 'color-mix(in srgb, var(--bad) 7%, var(--surface))' : 'var(--surface)'} style:stroke={isChosen(g) ? 'var(--accent)' : bad ? 'var(--bad)' : 'var(--border-strong)'} stroke-width={bad || isChosen(g) ? 1.8 : 1} />
      <DrawPicto name="people" x={b.x0 + 8} y={c - (two ? 16.5 : 8.5)} size={17} />
      <text class="b" x={b.x0 + 31} y={two ? c - 3 : c + 4.5}>{fitMiddle(g.name, b.x1 - b.x0 - 31 - (two ? 10 : textWidth(behindSaid(g, duration), font()) + 22), font())}</text>
      {#if two}
        <text class="m" x={b.x0 + 31} y={c + 13}>{stopped ? t('bdesc.side.noLonger') : inBox(g, b.x1 - b.x0 - 31 - 62)}</text>
        <text class={bad ? 'b bad' : 'm'} x={b.x1 - 12} y={c + 13} text-anchor="end">{behindSaid(g, duration)}</text>
      {:else}
        <text class={bad ? 'b bad' : 'm'} x={b.x1 - 10} y={c + 4.5} text-anchor="end">{behindSaid(g, duration)}</text>
      {/if}
    </g>
  {/each}
  {#if p.more}
    {@const b = p.more.box}
    <text class="m" data-testid="broker-description-more" x={b.x0 + 8} y={(b.y0 + b.y1) / 2 + 4.5}>{[tn('bdesc.side.more', p.more.count), p.more.bytes === null ? '' : `${p.more.partial ? '≥ ' : ''}${bytes(p.more.bytes)}/s`, p.more.late ? tn('bdesc.side.moreLate', p.more.late) : ''].filter(Boolean).join(', ')}</text>
  {/if}
{/if}
