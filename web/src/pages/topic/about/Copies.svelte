<script lang="ts">
  // The topic laid on its racks: a line per broker with its leaders and its copies, or, past the crowd, the machines of each rack.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import Zone from '../../../components/group/draw/Zone.svelte';
  import type { PartitionInfo } from '../../../lib/api';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes, rate, written as figure } from '../../../lib/format';
  import { rackPaint, rackTint, tint } from '../../../lib/groupDraw';
  import { list } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import type { TopicChoice } from '../../../lib/topics/address';
  import { andBytes } from '../../../lib/volume';
  import type { Load } from './facts';
  import type { Chip, Plan, Row, Zone as Placed } from './plan';
  import Racks from './Racks.svelte';

  let { p, box, name, partitions, replication, brokers, racks, loads: held, lost, over, hot, chosen, onpick, compression, mean }: {
    p: Plan;
    box: { x: number; w: number; h: number };
    name: string;
    partitions: PartitionInfo[];
    replication: number;
    /** How many brokers the cluster has, and how many of them hold a partition of the topic. */
    brokers: { all: number; on: number };
    /** The names of the racks, sorted: their colours. */
    racks: string[];
    /** What each broker holds and writes. */
    loads: Map<number, Load>;
    /** The brokers that are lost. */
    lost: Set<number>;
    /** The brokers that hold several times their share, and how many times. */
    over: Map<number, number>;
    hot: Set<number>;
    chosen: TopicChoice;
    onpick: (c: TopicChoice) => void;
    /** `compression.type`, said in the bubble of the topic. */
    compression?: string;
    /** The mean size of a message, bytes. */
    mean?: number;
  } = $props();

  const part = $derived(chosen.kind === 'partition' ? Number(chosen.key) : null);
  const broker = $derived(chosen.kind === 'broker' ? Number(chosen.key) : null);
  const full = $derived(Math.max(0, ...[...held.values()].map((l) => l.rate ?? 0)));
  const led = $derived.by(() => {
    const out = new Map<number, number[]>();
    for (const q of partitions) out.set(q.leader, [...(out.get(q.leader) ?? []), q.id]);
    return out;
  });
  const brokersOf = (z: Placed) => z.rows.map((r) => r.broker).concat(z.machines.flatMap((m) => m.gauges.map((g) => g.broker)));
  /** The broker of a zone that holds the most times its share. */
  const worst = (z: Placed) => brokersOf(z).filter((b) => over.has(b)).sort((a, b) => over.get(b)! - over.get(a)!)[0];
  function counted(z: Placed, heavy: number | undefined): string {
    const leaders = p.crowd ? brokersOf(z).reduce((a, b) => a + held.get(b)!.leads, 0) : count(z.rows, true);
    const copies = p.crowd ? brokersOf(z).reduce((a, b) => a + held.get(b)!.copies, 0) : count(z.rows, false);
    return [heavy === undefined || box.w >= 450 ? tn('tabout.draw.leaders', leaders) : '', tn('tabout.top.copies', copies)].filter(Boolean).join(', ');
  }

  // Hundreds of squares are not as many stops of the keyboard: one listener takes their clicks, the named ones are chosen by the keyboard too.
  function clicked(e: MouseEvent) {
    const id = (e.target as Element).closest('g[data-part]:not([role])')?.getAttribute('data-part');
    if (id != null) onpick({ kind: 'partition', key: id });
  }

  const parts = $derived(new Map(partitions.map((q) => [q.id, q])));
  const foot = $derived(box.h - 10);
  const long = $derived(name.length * 10 > box.w - 190);
  const num1 = (v: number) => Math.round(v * 10) / 10;
  const count = (r: Row[], leads: boolean) => r.reduce((a, row) => a + row.chips.filter((c) => c.leads === leads).length, 0);
  // Without squeezing the chips of a full line, its rate has no room.
  const written = (broker: number) => `${held.get(broker)?.approx ? '≈ ' : ''}${t('tabout.draw.msgs', { n: rate(held.get(broker)?.rate ?? undefined) })}`;
  const rateRoom = (row: Row) => row.x + row.w - 9 - Math.max(row.x + 78, ...row.chips.map((c) => c.x + c.w)) > textWidth(written(row.broker), '400 13px sans-serif') + 4;
  const home = (c: Chip, broker: number) => !c.leads && parts.get(c.part)!.replicas[0] === broker;
  const away = (c: Chip) => c.leads && parts.get(c.part)!.replicas[0] !== parts.get(c.part)!.leader;

  function said(c: Chip, broker: number): string {
    const q = parts.get(c.part)!;
    const what = lost.has(broker) || q.offline?.includes(broker)
      ? t('tabout.draw.tip.offline', { p: q.id, id: broker })
      : c.leads
      ? t(away(c) ? 'tabout.draw.tip.away' : 'tabout.draw.tip.leader', { p: q.id, id: broker, home: q.replicas[0] })
      : t(!q.isr.includes(broker) ? 'tabout.draw.tip.late' : home(c, broker) ? 'tabout.draw.tip.home' : 'tabout.draw.tip.copy', { p: q.id, id: broker });
    return [what, c.leads && q.rate !== undefined ? andBytes(t('tabout.draw.msgs', { n: rate(q.rate) }), q.rate, mean) : '', c.leads && q.size_one !== undefined ? bytes(q.size_one) : ''].filter(Boolean).join(' · ');
  }
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<g data-testid="topic-about-copies" data-anchor="pose" onclick={clicked}>
  <rect x={box.x} y="36" width={box.w} height={foot - 36} rx="14" fill="url(#gd-body)" style:stroke={chosen.kind === 'topic' ? 'var(--accent)' : 'var(--border-strong)'} stroke-width={chosen.kind === 'topic' ? 2.5 : 1} />
  <DrawPick data-testid="topic-about-topic" label={t('tabout.side.topic')} pressed={chosen.kind === 'topic'} onpick={() => onpick({ kind: 'topic' })}>
    <rect x={box.x + 8} y="44" width={box.w - 180} height="46" rx="9" fill="transparent" />
    <g><title>{name}{compression ? ` · ${t('tabout.draw.compression', { type: compression })}` : ''}</title>
    <DrawPicto name="queue" x={box.x + 14} y={50} size={32} />
    <text class="b" x={box.x + 56} y="64" font-size={long ? 15 : 18}>{fitMiddle(name, box.w - 190, `600 ${long ? 15 : 18}px sans-serif`)}</text>
    <text class="m" x={box.x + 56} y="84">{t('tabout.draw.of', { partitions: tn('tabout.top.partitions', partitions.length), copies: tn('tabout.top.copies', replication) })}</text>
    </g>
  </DrawPick>
  <text class="b" x={box.x + box.w - 16} y="67" font-size="24" text-anchor="end">{t('tabout.draw.on', { on: brokers.on, n: brokers.all })}</text>
  <text x={box.x + box.w - 16} y="85" text-anchor="end">{t('tabout.draw.carry')}</text>

  {#each p.zones as z (z.rack ?? '')}
    {@const heavy = worst(z)}
    <Zone x={z.x} y={z.y} w={z.w} h={z.h} tint={rackTint(z.rack, racks)} icon={z.rack ? 'rack' : undefined} title={z.rack ? t('tabout.draw.rack', { rack: z.rack }) : undefined}
      right={counted(z, heavy)} />
    {#if z.rack}
      <DrawPick data-testid="topic-about-rack-{z.rack}" label={t('tabout.draw.rack', { rack: z.rack })} pressed={chosen.kind === 'rack' && chosen.key === z.rack} onpick={() => onpick({ kind: 'rack', key: z.rack! })}>
        <rect x={z.x + 6} y={z.y + 4} width={t('tabout.draw.rack', { rack: z.rack }).length * 7.6 + 32} height="22" rx="6" fill="transparent" />
      </DrawPick>
      {#if chosen.kind === 'rack' && chosen.key === z.rack}<rect x={z.x} y={z.y} width={z.w} height={z.h} rx="10" fill="none" style:stroke="var(--accent)" stroke-width="2.5" pointer-events="none" />{/if}
    {/if}
    {#if p.crowd}<Racks zone={z} {racks} loads={held} {full} {lost} {over} {hot} leads={led} chosen={broker} onpick={(id) => onpick({ kind: 'broker', key: String(id) })} />{/if}
    {#if heavy !== undefined}<text class="b warn" x={z.x + 34 + (t('tabout.draw.rack', { rack: z.rack ?? '' }).length) * 7.6 + 18} y={z.y + 21}>{t('tabout.draw.share', { id: heavy, n: figure(num1(over.get(heavy)!)) })}</text>{/if}
    {#each z.rows as row (row.broker)}
      {@const mid = row.y + row.h / 2}
      {#if row.empty}
        <rect x={row.x} y={row.y} width={row.w} height={row.h} rx="7" style:fill="var(--surface)" fill-opacity="0.45" style:stroke="var(--border-strong)" stroke-dasharray="4 4" />
        <text class="m" x={row.x + 9} y={mid + 4.5}>{t('tabout.draw.broker', { id: row.broker })}</text>
        <text class="m" x={row.x + 78} y={mid + 4.5}>{t('tabout.draw.nothing')}</text>
      {:else}
        <g data-testid="topic-about-broker-{row.broker}">
          <rect x={row.x} y={row.y} width={row.w} height={row.h} rx="7" style:fill={lost.has(row.broker) ? 'url(#gd-stuck)' : 'var(--surface)'} style:stroke={broker === row.broker ? 'var(--accent)' : lost.has(row.broker) ? 'var(--bad)' : over.has(row.broker) ? 'var(--warn)' : 'var(--border-strong)'} stroke-width={broker === row.broker || over.has(row.broker) ? 1.8 : 1} />
          <DrawPick label={t('tabout.draw.broker', { id: row.broker })} pressed={broker === row.broker} onpick={() => onpick({ kind: 'broker', key: String(row.broker) })}>
            <rect x={row.x + 3} y={row.y + 1} width="70" height={row.h - 2} rx="6" fill="transparent" />
            <text class="b" x={row.x + 9} y={mid + 4.5}>{t('tabout.draw.broker', { id: row.broker })}</text>
          </DrawPick>
          {#each row.chips as c (c.part)}
            {@const q = parts.get(c.part)!}
            {@const late = !q.isr.includes(row.broker)}
            {@const warm = c.leads && (away(c) || hot.has(c.part))}
            {@const big = c.h >= 12 && c.w >= 15}
            {#snippet chip()}
              <title>{said(c, row.broker)}</title>
              <rect x={c.x} y={c.y} width={c.w} height={c.h} rx={Math.min(5, c.w / 4)}
                fill={c.leads ? (hot.has(c.part) ? tint('warn', 'chip') : tint(rackTint(z.rack, racks), 'chip')) : 'var(--surface)'}
                style:stroke={part === c.part ? 'var(--accent)' : late ? 'var(--bad)' : warm || home(c, row.broker) ? 'var(--warn)' : rackPaint(z.rack, racks)}
                stroke-width={part === c.part || late || warm || home(c, row.broker) ? 2 : 1}
                stroke-opacity={part === c.part || c.leads || late || home(c, row.broker) ? 1 : 0.6}
                stroke-dasharray={part !== c.part && home(c, row.broker) ? '3 3' : undefined} />
              {#if c.leads && big}
                {#if c.w >= 38}<DrawPicto name="crown" x={c.x + 4} y={c.y + c.h / 2 - 7} size={14} />{/if}
                <text class="b" x={c.w >= 38 ? c.x + 20 : c.x + c.w / 2} y={c.y + c.h / 2 + 4.5} text-anchor={c.w >= 38 ? 'start' : 'middle'}>{c.w >= 38 ? 'p' : ''}{c.part}</text>
              {:else if !c.leads && big}
                <text class="m" x={c.x + c.w / 2} y={c.y + c.h / 2 + 4.5} text-anchor="middle" font-size={p.density === 'chips' ? 13 : 12}>{p.density === 'chips' ? 'p' : ''}{c.part}</text>
              {/if}
            {/snippet}
            {#if c.leads && (p.density !== 'squares' || c.named || away(c))}
              <DrawPick data-part={String(c.part)} label={said(c, row.broker)} pressed={part === c.part} onpick={() => onpick({ kind: 'partition', key: String(c.part) })}>{@render chip()}</DrawPick>
            {:else}
              <g data-part={c.part} style="cursor: pointer">{@render chip()}</g>
            {/if}
          {/each}
          {#if lost.has(row.broker)}<text class="b bad" x={row.x + row.w - 9} y={mid + 4.5} text-anchor="end">{t('tabout.draw.lost')}</text>{:else if held.get(row.broker)?.rate && rateRoom(row)}<text class="m" x={row.x + row.w - 9} y={mid + 4.5} text-anchor="end">{written(row.broker)}</text>{/if}
          <title>{t('tabout.draw.broker', { id: row.broker })}{lost.has(row.broker) ? ` (${t('tabout.draw.lost')})` : ''}&nbsp;: {list([tn('tabout.draw.leaders', row.chips.filter((c) => c.leads).length), tn('tabout.top.copies', row.chips.filter((c) => !c.leads).length)])}</title>
        </g>
      {/if}
    {/each}
  {/each}
</g>
