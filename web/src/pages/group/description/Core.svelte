<script lang="ts">
  // The consumer group, where the ribbons cross, its coordinator over it, and how many partitions another rack serves.
  import { textWidth, fitMiddle } from '../../../lib/fitText';
  import type { GroupDetail } from '../../../lib/api';
  import { paced } from '../../../lib/groupBytes';
  import type { GroupModel } from '../../../lib/groupModel';
  import { count, DASH, per, when } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { session } from '../../../lib/session.svelte';
  import { tip } from '../../../lib/tip';
  import { leaderView } from '../../../lib/topology';
  import { leaderNote } from '../../../lib/topologyText';
  import Pic from '../../../components/group/draw/DrawPicto.svelte';
  import type { DescriptionPlan } from './plan';

  let { p, model, group, part, chosen, brokerLink, topology }: { p: DescriptionPlan; model: GroupModel; group: GroupDetail; part: 'back' | 'front'; chosen: boolean; brokerLink: (id: number) => string; topology: (id: number) => string } = $props();

  const c = $derived(p.core);
  const co = $derived(p.coordinator);
  const mid = $derived((c.x0 + c.x1) / 2);
  const leader = $derived(leaderView(group.roles));
  const note = $derived(leaderNote(leader, group.summary.protocol));
  const font = () => getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
  const rates = $derived({ read: per(model.total.read, model.total.produced), of: per(model.total.produced), produced: per(model.total.produced) });
  const subY = $derived(c.y0 + 42 + (c.name.length - 1) * 18);
  const wide = $derived(c.x1 - c.x0);
  const servedWords = $derived(t(textWidth(t('gdescription.core.other'), `13px ${font()}`) < wide - 8 ? 'gdescription.core.other' : 'gdescription.core.otherShort'));
  const line = (s: string, room: number) => fitMiddle(s, room, `13px ${font()}`);
  const holds = (s: string) => textWidth(s, `13px ${font()}`) <= wide - 57;
  /** The longest that holds: what it reads of what is produced, else what it reads (the rest is in the bubble); a figure is never cut. */
  const flow = $derived([t('gdescription.core.reads', rates), t('gdescription.seat.ofShort', rates), t('gdescription.reads', { v: rates.read })]);
  const lost = $derived(!!p.nobody && !!group.coord_lost);
  const reading = $derived(lost ? t('gdescription.core.unknown') : p.nobody ? t('gdescription.core.stopped') : p.idle ? t('gdescription.core.idle') : (flow.find(holds) ?? flow[2]));
  const bubble = $derived(
    [model.name, ...(p.nobody || p.idle ? [] : [flow[0], paced([{ of: model.total, ...model.total }])]), t('gdescription.core.state', { state: group.group.state, type: group.summary.type ?? group.group.type ?? DASH }), group.summary.protocol ?? '', leader.kind === 'member' ? '' : (note ?? '')].filter(Boolean).join('\n'),
  );
  /** The machine of the coordinator, and its rack where both hold: the name of the machine is never cut for it. */
  const place = $derived.by(() => {
    const b = co?.broker, whole = b?.rack ? `${b.host} · ${t('group.roles.rack', { rack: b.rack })}` : (b?.host ?? '');
    return holds(whole) ? whole : line(b?.host ?? '', wide - 57);
  });
  const coordinates = (n: number) => tn(wide > 250 ? 'gdescription.core.coordinates' : 'gdescription.core.coordinatesShort', n, { count: count(n) });
</script>

{#if part === 'back'}
  <rect class="group" x={c.x0} y={c.y0} width={wide} height={c.y1 - c.y0} rx="10" fill="url(#gd-body)" />
  {#if co}
    <path class="stem" d={`M${mid} ${co.y1}V${c.y0}`} />
    <rect class="box" class:on={chosen} class:bad={co.broker.unreachable} x={co.x0} y={co.y0} width={wide} height={co.y1 - co.y0} rx="10" />
  {/if}
{:else}
  <g data-testid="group-roles">
    {#if co}
      {@const b = co.broker}
      <g data-testid="group-role-coordinator" data-broker={b.id} data-unreachable={b.unreachable ? 'true' : 'false'} use:tip={b.unreachable ? t('group.roles.unreachable.tip', { id: b.id }) : t('group.roles.coordinator.tip')}>
        {#if b.unreachable}<title>{t('group.roles.unreachable.tip', { id: b.id })}</title>{/if}
        <Pic name="coordinator" x={co.x0 + 11} y={co.y0 + 19} size={28} />
        <a data-go href={brokerLink(b.id)} data-testid="group-coordinator-link" aria-label={t('group.roles.broker', { id: b.id })}>
          {#if b.unreachable}
            <text class="b bad" x={co.x0 + 49} y={co.y0 + 21} font-size="15" data-testid="group-coordinator-unreachable">{t('group.roles.unreachable', { id: b.id })}</text>
          {:else}
            <text class="b" x={co.x0 + 49} y={co.y0 + 21} font-size="15" data-testid="group-coordinator-name">{t('group.roles.broker', { id: b.id })}</text>
          {/if}
        </a>
        {#if !b.unreachable && wide > 49 + textWidth(`${t('group.roles.broker', { id: b.id })}${t('gdescription.core.coordinator')}`, `600 15px ${font()}`) + 24}<text class="m" x={co.x1 - 12} y={co.y0 + 21} text-anchor="end">{t('gdescription.core.coordinator')}</text>{/if}
        <text x={co.x0 + 49} y={co.y0 + 39}>{place}</text>
        {#if b.unreachable && group.coord_lost}
          <text class="bad" x={co.x0 + 49} y={co.y0 + 56}>{t('gdescription.core.since', { time: when(group.coord_lost.since / 1000, model.now) })}</text>
        {:else if !b.unreachable}
          <a data-go href={topology(b.id)} data-testid="group-coordinator-topology"><text class="m" x={co.x0 + 49} y={co.y0 + 56}>{holds(coordinates(b.coordinated)) ? coordinates(b.coordinated) : t('gdescription.core.coordinator')}</text></a>
        {/if}
      </g>
    {/if}
    <g data-testid="group-sankey-group">
      <g use:tip={bubble}>
        <Pic name="people" x={c.x0 + 11} y={c.y0 + 12} size={30} />
        {#each c.name as n, i (i)}<text class="b" x={c.x0 + 49} y={c.y0 + 24 + i * 18} font-size="15">{n}</text>{/each}
        <text class="m" x={c.x0 + 49} y={subY}>{line(reading, wide - 57)}</text>
      </g>
      {#if leader.kind === 'consumer'}
        <g data-testid="group-role-leader" data-kind="consumer">
          <title data-testid="group-leader-none">{t('group.roles.leader.noneWord')}</title>
          <title data-testid="group-leader-note">{note}</title>
        </g>
      {/if}
      {#if leader.kind === 'unknown' && p.nobody}
        <g data-testid="group-role-leader" data-kind="unknown">
          <title data-testid="group-leader-note">{note}</title>
          <title data-testid="group-leader-unknown">{t('gdescription.core.leaderUnknown')}</title>
        </g>
      {:else if leader.kind === 'unknown'}
        <g data-testid="group-role-leader" data-kind="unknown" use:tip={note ?? ''}>
          <title data-testid="group-leader-note">{note}</title>
          <text class="m halo" x={c.x0 + 49} y={subY + 17} data-testid="group-leader-unknown">{t('gdescription.core.leaderUnknown')}</text>
        </g>
        {#if leader.reason === 'no_stream' && session.info?.super}
          <a data-go href="/koncierge/rights" data-testid="group-leader-rights"><text class="link halo" x={c.x0 + 49} y={subY + 34}>{t('group.roles.rights')} ↗</text></a>
        {/if}
      {/if}
    </g>
  </g>
  <g data-testid="group-desc-served">
    {#if p.reader}
      <text class="b" x={mid} y={c.y1 - 32} font-size="18" text-anchor="middle">{t('gdescription.core.noRebalance')}</text>
      <text x={mid} y={c.y1 - 13} text-anchor="middle">{t('gdescription.core.noSpread')}</text>
    {:else}
    <text class="b" class:bad={!!p.nobody && !lost} x={mid} y={c.y1 - 32} font-size="24" text-anchor="middle">{lost ? DASH : p.nobody ? t('gdescription.core.of', { n: count(0), total: count(c.of) }) : t('gdescription.core.of', { n: c.cross === null ? DASH : count(c.cross), total: count(c.of) })}</text>
    <text x={mid} y={c.y1 - 13} text-anchor="middle">{lost ? t('gdescription.core.unknown') : p.nobody ? t('gdescription.core.read') : servedWords}</text>
    {/if}
  </g>
{/if}

<style>
  .group {
    stroke: var(--border-strong);
    stroke-width: 1.5;
  }
  .box {
    fill: var(--surface);
    stroke: var(--border-strong);
  }
  .box.on {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .box.bad {
    stroke: var(--bad);
    stroke-width: 2;
  }
  .stem {
    stroke: var(--text);
    stroke-width: 1.8;
  }
  .halo {
    paint-order: stroke;
    stroke: var(--surface);
    stroke-width: 3;
  }
  text.link {
    fill: var(--accent);
  }
</style>
