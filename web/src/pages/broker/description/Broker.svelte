<script lang="ts">
  // The body of the drawing: the broker, what sets it apart, where it is (rack, machine, neighbours) and its disks.
  import DrawPicto from '../../../components/group/draw/DrawPicto.svelte';
  import type { BrokerFlow } from '../../../lib/api/brokerFlow';
  import type { BrokerDetail, ClusterMap } from '../../../lib/api';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { bytes, num, pct } from '../../../lib/format';
  import { rackPaint, rackTint, tint } from '../../../lib/groupDraw';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { enc } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import type { Lu } from './address';
  import { quorumRead } from './floor';
  import { pickable } from './pickable';
  import type { DescriptionPlan } from './plan';
  import type { Apart } from './top';
  import { fullDay } from '../../../lib/fullDay';

  let { p, flow, broker, id, cluster, map, apart, chosen, onpick }: { p: DescriptionPlan; flow: BrokerFlow; broker: BrokerDetail; id: number; cluster: string; map: ClusterMap | null; apart: Apart | null; chosen: Lu | null; onpick: (lu: Lu) => void } = $props();
  const fullOn = (ms: number | undefined) => fullDay(ms, broker.at);

  const font = (weight = 400, size = 13) => `${weight} ${size}px ${getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif'}`;
  const b = $derived(p.body);
  const base = $derived(`/c/${enc(cluster)}`);
  const hatched = $derived(broker.lost || broker.stale_since !== undefined);

  // ── where it is
  const rack = $derived(map?.racks.find((r) => r.machines.some((m) => m.brokers.some((x) => x.id === id))));
  const machine = $derived(rack?.machines.find((m) => m.brokers.some((x) => x.id === id)));
  const more = $derived((rack?.machines.length ?? 1) - 1);
  const rackName = $derived(broker.rack ? t('bdesc.draw.rack', { rack: broker.rack }) : t('bdesc.draw.noRack'));
  const paint = $derived(rackPaint(broker.rack || null, flow.racks));
  const cy = $derived((p.band.y0 + p.band.y1) / 2);
  /** From the left of the band: the rack, then the machine with its brokers. */
  const at = $derived.by(() => {
    const rackX = p.band.x0 + 12;
    const host = rackX + 21 + textWidth(rackName, font(600)) + 18;
    const chips = host + 21 + textWidth(broker.machine, font()) + 12;
    return { rackX, host, chips, end: chips + (machine?.brokers.length ?? 0) * 27 + 4 };
  });
  // Nothing is said of the quorum when no broker of the map votes.
  const quorum = $derived(quorumRead(map));
  const role = $derived(!quorum ? '' : t(broker.quorum_leader ? 'bdesc.draw.controller' : broker.voter ? 'bdesc.draw.voter' : 'bdesc.draw.noController'));
  const roleX = $derived(p.band.x1 - 12);
  const roleFrom = $derived(roleX - textWidth(role, font()) - (broker.voter ? 24 : 0));
  /** The short words when the long ones would be cut. */
  const address = $derived.by(() => {
    const of = (words: string) => [`${broker.host}:${broker.port}`, words].filter(Boolean).join(', ');
    const long = of(flow.coordinates ? tn('bdesc.draw.coordinates', flow.coordinates) : '');
    return textWidth(long, font()) <= b.x1 - b.x0 - 240 || !flow.coordinates ? long : of(t('bdesc.draw.coordinatesShort', { n: num(flow.coordinates) }));
  });
  const listeners = $derived((broker.identity?.listeners ?? []).map((l) => [`${l.name} : ${l.host}:${l.port}`, l.protocol].filter(Boolean).join(', ')).join('\n'));

  // ── its disks
  const d = $derived(p.disk);
  const gauge = $derived(d.lines.length === 1 ? d.lines[0] : null);
  const limits = $derived([
    { at: flow.disk_limits.warn, colour: 'var(--warn)' },
    { at: flow.disk_limits.bad, colour: 'var(--bad)' },
  ]);
  const head = $derived(p.first?.row.size ?? 0);
  const right = $derived(d.box.x1 - 12);
</script>

<g data-testid="broker-description-body">
  <rect x={b.x0} y={b.y0} width={b.x1 - b.x0} height={b.y1 - b.y0} rx="14" fill="url(#gd-body)" style:stroke="var(--border-strong)" />
  {#if hatched}<rect x={b.x0} y={b.y0} width={b.x1 - b.x0} height={b.y1 - b.y0} rx="14" fill="url(#gd-missing)" opacity="0.3" />{/if}

  <g data-testid="broker-identity" use:tip={listeners || undefined}>
    <DrawPicto name="broker" x={b.x0 + 14} y={b.y0 + 12} size={32} />
    <text class="b" x={b.x0 + 56} y={b.y0 + 26} font-size="18">{t('bdesc.draw.broker', { id })}</text>
    <text class="m" x={b.x0 + 56} y={b.y0 + 46}>{fitMiddle(address, b.x1 - b.x0 - 240, font())}</text>
  </g>
  {#if apart}
    <text class={['b', apart.niveau]} x={b.x1 - 16} y={b.y0 + 29} font-size="24" text-anchor="end">{apart.value}</text>
    <text x={b.x1 - 16} y={b.y0 + 47} text-anchor="end">{apart.text}</text>
  {/if}

  <rect x={p.band.x0} y={p.band.y0} width={p.band.x1 - p.band.x0} height={p.band.y1 - p.band.y0} rx="9" fill={tint(rackTint(broker.rack || null, flow.racks), 'chip')} opacity="0.55" />
  <rect x={p.band.x0} y={p.band.y0} width="4" height={p.band.y1 - p.band.y0} rx="2" style:fill={paint} />
  <DrawPicto name="rack" x={at.rackX} y={cy - 8} />
  {#if broker.rack}
    <a data-go href={keep(`${base}/rack/${enc(broker.rack)}`)}><text class="b" x={at.rackX + 21} y={cy + 4.5}>{rackName}</text></a>
  {:else}
    <text class="m" x={at.rackX + 21} y={cy + 4.5}>{rackName}</text>
  {/if}
  <rect x={at.host - 8} y={p.band.y0 + 5} width={at.end - at.host + 8} height={p.band.y1 - p.band.y0 - 10} rx="7" style:fill="var(--surface)" style:stroke="var(--border-strong)" />
  <DrawPicto name="host" x={at.host} y={cy - 8} />
  <a data-go href={keep(`${base}/m/${enc(broker.machine)}`)}><text x={at.host + 21} y={cy + 4.5}>{broker.machine}</text></a>
  {#each machine?.brokers ?? [] as n, i (n.id)}
    {@const x = at.chips + i * 27}
    <a data-go href={keep(`${base}/b/${n.id}`)} use:tip={[t('bdesc.draw.neighbour', { id: n.id, machine: broker.machine }), n.quorum_leader ? t('bdesc.draw.controller') : '', tn('bdesc.top.partitions', n.replicas)].filter(Boolean).join(', ')}>
      <rect {x} y={cy - 10} width="24" height="20" rx="5" fill={n.id === id ? tint(rackTint(broker.rack || null, flow.racks), 'chip') : 'var(--surface)'} style:stroke={n.id === id ? 'var(--accent)' : paint} stroke-width={n.id === id ? 2 : 1} />
      <text class={n.id === id ? 'b' : 'm'} x={x + 12} y={cy + 4.5} text-anchor="middle">{n.id}</text>
    </a>
  {/each}
  {#if more > 0 && at.end + 12 + textWidth(tn('bdesc.draw.machines', more), font()) + 12 < roleFrom}<text class="m" x={at.end + 14} y={cy + 4.5}>{tn('bdesc.draw.machines', more)}</text>{/if}
  {#if role && roleFrom > at.end + 6}
    {#if broker.voter}<DrawPicto name="brain" x={roleFrom} y={cy - 8.5} size={17} />{/if}
    <text class={broker.quorum_leader ? undefined : 'm'} x={roleX} y={cy + 4.5} text-anchor="end">{role}</text>
  {/if}

  <g data-testid="broker-disks" data-anchor="disque">
    <rect x={d.box.x0} y={d.box.y0} width={d.box.x1 - d.box.x0} height={d.box.y1 - d.box.y0} rx="9" style:fill="var(--surface)" style:stroke="var(--border-strong)" />
    <DrawPicto name="disk" x={d.box.x0 + 11} y={(d.box.y0 + d.box.y1) / 2 - 11} size={22} />
    {#if !d.lines.length}
      <text class="m" x={d.box.x0 + 41} y={(d.box.y0 + d.box.y1) / 2 + 4.5}>{t('bdesc.draw.disk')}&nbsp;: {t('bdesc.draw.unread')}</text>
    {/if}
    {#if gauge}<text class="b" x={d.box.x0 + 41} y={gauge.y + 4.5} use:tip={gauge.disk.dir}>{t('bdesc.draw.disk')}</text>{/if}
    {#each d.lines as l (l.disk.dir)}
      {@const h = gauge ? 18 : 14}
      {@const u = l.ratio ?? 0}
      {@const on = chosen?.kind === 'disk' && chosen.name === l.disk.dir}
      <g data-testid="disk-dir" {...pickable(l.disk.dir, on, () => onpick({ kind: 'disk', name: l.disk.dir }))} use:tip={[l.disk.dir, l.disk.total === undefined || l.disk.used === undefined ? '' : t('bdesc.draw.used', { used: bytes(l.disk.used), total: bytes(l.disk.total) })].filter(Boolean).join(', ')}>
        <rect x={d.box.x0 + 3} y={l.y - (gauge ? 22 : 11)} width={d.box.x1 - d.box.x0 - 6} height={gauge ? 44 : 22} rx="7" fill="transparent" style:stroke={on ? 'var(--accent)' : 'none'} stroke-width="2" />
        {#if !gauge}<text class={l.disk.level ? 'b' : undefined} x={d.box.x0 + 41} y={l.y + 4.5}>{fitMiddle(l.disk.dir, l.x0 - d.box.x0 - 49, font())}</text>{/if}
        <rect x={l.x0} y={l.y - h / 2} width={l.w} height={h} rx="4" fill={l.disk.offline ? 'url(#gd-stripe-bad)' : l.ratio === null ? 'url(#gd-missing)' : 'url(#gd-off)'} style:stroke="var(--border-strong)" />
        {#if l.ratio !== null && !l.disk.offline}
          <rect x={l.x0} y={l.y - h / 2} width={Math.max(1.5, l.w * u)} height={h} rx="4" fill={tint(l.disk.level ?? 'kept', 'bed')} style:stroke={`var(--${l.disk.level ?? 'kept'})`} />
          {#if gauge && head && l.disk.total}<path d="M{l.x0 + (l.w * head) / l.disk.total} {l.y - h / 2}v{h}" style:stroke="var(--kept)" stroke-width="1.6"><title>{t('bdesc.draw.first', { name: p.first!.row.name, size: bytes(head) })}</title></path>{/if}
        {/if}
        {#each limits as k (k.at)}<path d="M{l.x0 + (l.w * k.at) / 100} {l.y - h / 2 - (gauge ? 5 : 3)}v{h + (gauge ? 10 : 6)}" style:stroke={k.colour} stroke-width="2"><title>{pct(k.at)}</title></path>{/each}
        {#if l.disk.offline}
          <text class="b bad" x={right} y={l.y + 4.5} text-anchor="end">{t('bdesc.draw.offline')}</text>
        {:else if l.disk.total === undefined || l.disk.used === undefined}
          <text class="m" x={right} y={l.y + 4.5} text-anchor="end">{t('bdesc.draw.unread')}</text>
        {:else if gauge}
          <text class="b" x={right} y={l.y - 3} text-anchor="end">{t('bdesc.draw.used', { used: bytes(l.disk.used), total: bytes(l.disk.total) })}</text>
          <text class={fullOn(l.disk.full_at) === undefined ? 'm' : 'b warn'} x={right} y={l.y + 15} text-anchor="end">{fullOn(l.disk.full_at) === undefined ? t('bdesc.draw.free', { free: bytes(l.disk.total - l.disk.used) }) : t('bdesc.draw.fullOn', { day: fullOn(l.disk.full_at)! })}</text>
        {:else}
          <text class={l.disk.level ? `b ${l.disk.level}` : fullOn(l.disk.full_at) === undefined ? 'm' : 'b warn'} x={right} y={l.y + 4.5} text-anchor="end">{pct(u * 100)}, {fullOn(l.disk.full_at) === undefined ? t('bdesc.draw.free', { free: bytes(l.disk.total - l.disk.used) }) : t('bdesc.draw.fullOn', { day: fullOn(l.disk.full_at)! })}</text>
        {/if}
      </g>
    {/each}
    {#if d.more}<text class="m" x={d.box.x0 + 41} y={d.box.y1 - 15}>{tn('bdesc.draw.moreDisks', d.more)}</text>{/if}
  </g>
</g>
