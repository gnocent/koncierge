<script lang="ts">
  // Too many brokers for a line each: in the box of a rack, its machines, and a gauge per broker, filled as it writes.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import { rate } from '../../../lib/format';
  import { rackPaint, tint } from '../../../lib/groupDraw';
  import { kilo, list } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { Load } from './facts';
  import type { Zone } from './plan';

  let { zone, racks, loads, full, lost, over, hot, leads, chosen, onpick }: {
    zone: Zone;
    racks: string[];
    loads: Map<number, Load>;
    /** The greatest rate of a broker: a full gauge. */
    full: number;
    /** The brokers that are lost. */
    lost: Set<number>;
    over: Map<number, number>;
    hot: Set<number>;
    /** The partitions each broker leads. */
    leads: Map<number, number[]>;
    /** The broker chosen. */
    chosen: number | null;
    onpick: (broker: number) => void;
  } = $props();

  const written = (v: number) => (v >= 1000 ? kilo(v) : rate(v));
  function said(id: number): string {
    const l = loads.get(id)!;
    if (lost.has(id)) return t('tabout.racks.lost', { id, n: l.leads + l.copies });
    if (!l.leads && !l.copies) return t('tabout.racks.none', { id });
    const counts = list([tn('tabout.draw.leaders', l.leads), tn('tabout.top.copies', l.copies)]);
    const behind = l.late ? `, ${tn('tabout.racks.outOfSync', l.late)}` : '';
    return `${t('tabout.draw.broker', { id })} : ${counts}, ${l.rate === null ? t('tabout.racks.unmeasured') : `${l.approx ? '≈ ' : ''}${t('tabout.draw.msgs', { n: rate(l.rate) })}`}${behind}`;
  }
  function sum(gauges: { broker: number }[]): number | null {
    return gauges.reduce<number | null>((a, g) => (a === null || loads.get(g.broker)!.rate === null ? null : a + loads.get(g.broker)!.rate!), 0);
  }
</script>

{#each zone.machines as m (m.host)}
  {@const v = sum(m.gauges)}
  <g data-testid="topic-about-machine-{m.host}">
    <rect x={m.x} y={m.y} width={m.w} height={m.h} rx="8" style:fill="var(--surface)" style:stroke="var(--border-strong)" />
    <text class="b" x={m.x + 6} y={m.y + 16} font-size="12">{m.host}</text>
    <text class="m" x={m.x + m.w - 6} y={m.y + 16} font-size="12" text-anchor="end">{v === null ? '—' : written(v)}<title>{v === null ? t('tabout.racks.unmeasured') : t('tabout.draw.msgs', { n: rate(v) })}</title></text>
  </g>
  {#each m.gauges as g (g.broker)}
    {@const l = loads.get(g.broker)!}
    {@const empty = !l.leads && !l.copies}
    {@const heavy = over.has(g.broker) || !!leads.get(g.broker)?.some((p) => hot.has(p))}
    {@const fill = l.rate === null || !full ? 0 : (g.h * l.rate) / full}
    <DrawPick data-testid="topic-about-broker-{g.broker}" label={said(g.broker)} pressed={chosen === g.broker} onpick={() => onpick(g.broker)}>
      <!-- The group says it is SVG: a `title` straight in the content would compile it as HTML, and nothing would be drawn. -->
      <g>
        <title>{said(g.broker)}</title>
        <rect x={g.x} y={g.y} width={g.w} height={g.h} rx="4" style:fill={lost.has(g.broker) ? 'url(#gd-stuck)' : l.rate === null && !empty ? 'url(#gd-unknown)' : 'var(--surface)'} />
        {#if fill > 0}<rect x={g.x} y={g.y + g.h - fill} width={g.w} height={fill} rx="4" fill={tint('produced', 'bed')} />{/if}
        <rect x={g.x} y={g.y} width={g.w} height={g.h} rx="4" fill="none"
          style:stroke={chosen === g.broker ? 'var(--accent)' : lost.has(g.broker) || l.late ? 'var(--bad)' : heavy ? 'var(--warn)' : empty ? 'var(--border-strong)' : rackPaint(zone.rack, racks)}
          stroke-width={chosen === g.broker || heavy || lost.has(g.broker) || l.late ? 2 : 1} stroke-dasharray={empty ? '3 3' : undefined} />
        {#if g.w >= 14}<text class={empty ? 'm' : 'b'} x={g.x + g.w / 2} y={g.y + g.h / 2 + 4.3} font-size="12" text-anchor="middle">{g.broker}</text>{/if}
      </g>
    </DrawPick>
  {/each}
{/each}
