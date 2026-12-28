<script lang="ts">
  // Band 2, who was there: a ribbon per member, cut where it was away; its colour is the worst age of its partitions and, late, its thickness
  // what it reads of what comes to it.
  import DrawPick from '../../../components/group/draw/DrawPick.svelte';
  import type { GroupMember } from '../../../lib/api/groups';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import type { Chosen } from '../../../lib/groupChoice';
  import { hour, list } from '../../../lib/groupSay';
  import { t, tn } from '../../../lib/i18n';
  import { pictos } from '../../../lib/pictos';
  import { tip } from '../../../lib/tip';
    import { FOLD, type HistoryFrame, type Lane } from './frame';
  import Ribbon from './Ribbon.svelte';
  import Strip from '../../../components/group/draw/Strip.svelte';

  /** `members`: those of the detail, for what one must give up or waits for. */
  let { frame: f, chosen, members = [], onpick }: { frame: HistoryFrame; chosen: Chosen | null; members?: GroupMember[]; onpick: (c: Chosen) => void } = $props();

  const band = $derived(f.bands.who!);
  const c = $derived(band.y + band.h / 2);
  const gone = $derived(f.gone);
  /** A manual group that is read: Kafka knows no member to draw. */
  const unnamed = $derived(f.model.manual && !f.none);
  const box = $derived(gone?.ribbons.length ? band.h : 22);

  const sub = $derived(
    gone?.ribbons.length
      ? t('ghistoryTab.who.until', { n: gone.ribbons.length, time: hour(gone.at) })
      : unnamed ? t('ghistoryTab.who.unknown') : f.none ? t('ghistoryTab.who.none') : tn('ghistoryTab.who.present', f.model.members.length),
  );

  const parts = (o: Record<string, number[]> | undefined) => list(Object.values(o ?? {}).flat().map((v) => `p${v}`));
  /** The partitions beside the machine; too many to stand there, their number. */
  const room = (lane: Lane) => f.cols.e - f.cols.v - textWidth(fitMiddle(lane.member.host, 108, '600 13px sans-serif'), '600 13px sans-serif') - 8;
  function held(lane: Lane): { text: string; all: string; bad: boolean } {
    const raw = members.find((m) => m.id === lane.id);
    const each = lane.held.map((p) => `p${p}`).join(' ');
    if (!lane.held.length) {
      const waits = Object.values(raw?.target ?? {}).flat().length > 0;
      return { text: waits ? t('ghistoryTab.who.waits', { parts: parts(raw?.target) }) : t('ghistoryTab.who.nothing'), all: '', bad: true };
    }
    // What the host leaves of the two columns.
    const long = each.length * 7 > room(lane);
    const said = tn('ghistoryTab.who.partitions', lane.held.length);
    const text = !long ? each : textWidth(said, '13px sans-serif') <= room(lane) ? said : t('ghistoryTab.who.partitionsShort', { n: lane.held.length });
    const gives = Object.values(raw?.to_give_up ?? {}).flat().length ? `, ${t('ghistoryTab.who.giveUp', { parts: parts(raw?.to_give_up) })}` : '';
    return { text: text + gives, all: long ? each : '', bad: false };
  }

  /** The room of a name: what was not collected is folded between the names and the time. */
  const names = $derived(f.cols.a - (f.model.cut ? FOLD : 0) - f.cols.n - 6);
  const rowH = $derived(f.lanes.length ? band.h / f.lanes.length : 0);
</script>

<g use:tip={t(f.shares ? 'ghistoryTab.who.tipLate' : 'ghistoryTab.who.tip')}>
  <svg class="picto" data-testid="curve-icon" data-icon="people" x={f.cols.t} y={c - 12} width="24" height="24" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.people}</svg>
  <text class="b" x={f.cols.t + 34} y={c - 2} font-size="15">{t('ghistoryTab.who.title')}</text>
  <text class="m" x={f.cols.t + 34} y={c + 15}>{sub}</text>
</g>

{#if gone}
  {#each gone.ribbons as ribbon, i (i)}
    <g use:tip={ribbon.name}>
      <Strip cut={gone.colours} x0={gone.colours[0]?.x ?? 0} x1={gone.x} y={ribbon.y} h={ribbon.h} r={Math.min(4, ribbon.h / 3)} />
    </g>
  {/each}
  {@const left = gone.ribbons.length ? gone.x + 4 : f.cols.a}
  <rect class="nobody" x={left} y={c - box / 2} width={Math.max(0, f.cols.b - left)} height={box} rx="5" />
  <text class="b bad" x={f.cols.v} y={c - 1} font-size="18">0</text>
  <text class="m" x={f.cols.v} y={c + 17}>{gone.ribbons.length ? t('ghistoryTab.who.leftAt', { time: hour(gone.at) }) : t('ghistoryTab.who.nobody')}</text>
{/if}

{#if unnamed}
  {@const mid = (f.cols.a + f.cols.b) / 2}
  <rect class="unnamed" x={f.cols.a} y={c - 20} width={f.cols.b - f.cols.a} height="40" rx="8" />
  <svg class="picto" x={mid - textWidth(t('gd.undeclared'), '600 15px sans-serif') / 2 - 28} y={c - 11} width="22" height="22" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.people}</svg>
  <text class="b" x={mid} y={c + 5} font-size="15" text-anchor="middle" data-testid="group-history-unnamed">{t('gd.undeclared')}</text>
  <text class="b" x={f.cols.v} y={c - 1} font-size="18">{tn('ghistoryTab.moves.partitions', f.model.total.partitions)}</text>
  <text class="m" x={f.cols.v} y={c + 17}>{t('ghistoryTab.who.ownChoice')}</text>
{/if}

{#each unnamed ? [] : f.lanes as lane, i (lane.id)}
  {@const on = (chosen?.kind === 'member' && chosen.key === lane.id) || (chosen?.kind === 'host' && chosen.key === lane.member.host)}
  {@const top = lane.y - lane.t / 2}
  {@const said = held(lane)}
  {#if on}<rect class="ring" x={f.cols.n - 24} y={lane.y - rowH / 2} width={f.cols.e - f.cols.n + 28} height={rowH} rx="4" />{/if}
  <DrawPick label={t('ghistoryTab.who.pick', { name: lane.member.client })} pressed={chosen?.kind === 'member' && chosen.key === lane.id} onpick={() => onpick({ kind: 'member', key: lane.id })}>
    <Ribbon frame={f} {lane} {i} {rowH} />
    <g use:tip={lane.member.client}>
      <text class:b={lane.departures > 0 || lane.member.late > 0} x={f.cols.n} y={lane.y + 4.5}>{fitMiddle(lane.member.label, names, lane.departures > 0 || lane.member.late > 0 ? '600 13px sans-serif' : '13px sans-serif')}</text>
    </g>
  </DrawPick>
  {#if lane.member.leads}
    <g use:tip={t('ghistoryTab.who.leader')}>
      <svg class="picto" x={f.cols.n - 20} y={lane.y - 7} width="14" height="14" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos.crown}</svg>
    </g>
  {/if}
  <DrawPick label={t('ghistoryTab.who.pickHost', { name: lane.member.host })} pressed={chosen?.kind === 'host' && chosen.key === lane.member.host} onpick={() => onpick({ kind: 'host', key: lane.member.host })}>
    <g use:tip={lane.member.host}>
      {#if lane.departures > 0}
        <text class="b bad" x={f.cols.v} y={lane.y + 4.5}>{tn('ghistoryTab.who.times', lane.departures)}</text>
      {:else}
        <text class={lane.culprit ? 'b bad' : 'm'} x={f.cols.v} y={lane.y + 4.5}>{fitMiddle(lane.member.host, 108, lane.culprit ? '600 13px sans-serif' : '13px sans-serif')}</text>
      {/if}
    </g>
  </DrawPick>
  <g use:tip={said.all}>
    <text class:bad={said.bad} x={f.cols.e} y={lane.y + 4.5} text-anchor="end">{fitMiddle(said.text, room(lane), '13px sans-serif')}</text>
  </g>
{/each}

<style>
  .nobody {
    fill: none;
    stroke: var(--bad);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
  }
  .unnamed {
    fill: none;
    stroke: var(--muted);
    stroke-width: 1.5;
    stroke-dasharray: 6 5;
  }
  .ring {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
  }
  .picto :global(.k) {
    stroke: var(--pic-line);
  }
  .picto :global(.w) {
    fill: var(--pic-paper);
  }
  .picto :global(.i) {
    fill: var(--pic-line);
  }
  .picto :global(.a) {
    stroke: var(--pic-paper);
    stroke-width: 1.8;
  }
</style>
