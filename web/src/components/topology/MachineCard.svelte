<script lang="ts">
  // One machine of the topology of the consumers: an address that members connect from (Kafka gives no other name), with what runs on it.
  // The bars are to the scale of the cluster. Leaders: the groups whose leader it holds.
  import type { HostRow } from '../../lib/api';
  import { duration, num, timeOfDay } from '../../lib/format';
  import { stateTip, stateWord } from '../../lib/groupStateText';
  import { isRebalancing } from '../../lib/groupState';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { hostNewSince } from '../../lib/groupClients';
  import { barPct, classesOf, SHARED_HOST_MEMBERS } from '../../lib/topology';
  import CurveIcon from '../CurveIcon.svelte';

  let { host, scale, picked = false, onpick }: { host: HostRow; scale: { members: number; groups: number; topics: number }; picked?: boolean; onpick: () => void } = $props();

  const cls = $derived(classesOf(host.classes));
  // The states worth a word on a card: a rebalance in progress, or a state Kafka does not name; a Stable or an Empty group is the common case.
  const states = $derived(Object.entries(host.states).filter(([s]) => isRebalancing(s) || s === 'Unknown'));
  const roots = $derived(host.client_roots.map((r) => (r.root === '(sans client.id)' ? t('topo.noClientId') : `${r.root}-*`)));
  const newSince = $derived(hostNewSince(host));
  const delay = $derived(!host.delay_known ? '—' : (host.delay_hi_ms ?? 0) < 1000 ? t('topo.card.underSecond') : duration(host.delay_hi_ms ?? 0));
</script>

<button type="button" class="mc" class:sel={picked} onclick={onpick} aria-pressed={picked} data-testid={`topo-host-${host.host}`} data-host={host.host} data-menu-node={`host:${host.host}`}>
  <span class="h">
    <CurveIcon name="machine" size={14} testid="topo-host-icon" />
    <b use:tip={host.host}>{host.host}</b>
    <span class="spacer"></span>
    {#if host.leaders > 0}<span class="lead" data-testid="topo-host-leaders" use:tip={tn('topo.card.leaders', host.leaders)}><CurveIcon name="crown" size={14} testid="topo-leader-icon" />{num(host.leaders)}</span>{/if}
  </span>
  {#if roots.length}<span class="cid" use:tip={roots.join('\n')}>{roots.join(', ')}</span>{/if}
  <span class="brow"><span class="l">{t('topo.card.members')}</span><span class="tr"><i style:width={`${barPct(host.members, scale.members)}%`}></i></span><span class="v">{num(host.members)}</span></span>
  <span class="brow"><span class="l">{t('topo.card.groups')}</span><span class="tr"><i class="c2" style:width={`${barPct(host.groups, scale.groups)}%`}></i></span><span class="v">{num(host.groups)}</span></span>
  <span class="brow"><span class="l">{t('topo.card.topics')}</span><span class="tr"><i class="c4" style:width={`${barPct(host.topics, scale.topics)}%`}></i></span><span class="v">{num(host.topics)}</span></span>
  <span class="brow"><span class="l">{t('topo.card.delay')}</span><span class="v wide" use:tip={t('topo.card.delayTip')}>{delay}</span></span>
  <span class="stc">
    {#if newSince}<span class="fresh" data-testid="topo-host-new">{t('topo.host.new', { at: timeOfDay(newSince) })}</span>{/if}
    {#if cls.act}<span class="ac" data-testid="topo-host-act">{cls.act} {t('lagtrend.class.act')}</span>{/if}
    {#if cls.easing}<span class="ease" data-testid="topo-host-easing">{cls.easing} {t('lagtrend.class.easing')}</span>{/if}
    {#each states as [s, n] (s)}<span class="reb" use:tip={s === 'Unknown' ? undefined : stateTip(s)}>{n} {stateWord(s)}</span>{/each}
    {#if host.members >= SHARED_HOST_MEMBERS}<span class="shared" data-testid="topo-host-shared" use:tip={t('topo.shared.tip', { members: host.members, groups: tn('flow.groupCount', host.groups) })}>{t('topo.shared')}</span>{/if}
    {#if host.idle_members}<span class="idle" data-testid="topo-host-idle">{tn('group.balance.idleCell', host.idle_members)}</span>{/if}
  </span>
</button>

<style>
  .mc {
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--panel);
    padding: var(--s1) var(--s2);
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    min-width: 0;
    cursor: pointer;
    text-align: left;
    color: inherit;
  }
  .mc.sel {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .h {
    display: flex;
    align-items: center;
    gap: var(--s1);
    min-width: 0;
  }
  .h b {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .spacer {
    flex: 1;
  }
  .fresh {
    border: 1px solid var(--accent);
    color: var(--accent);
    border-radius: 999px;
    padding: 0 var(--s1);
    font-size: var(--t1);
  }
  .cid {
    font-family: var(--mono); font-size: var(--t1);
    color: var(--muted);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .brow {
    display: grid;
    grid-template-columns: 4.6rem 1fr auto;
    gap: var(--s1);
    align-items: center;
  }
  .brow .l {
    color: var(--muted);
    font-size: var(--t1);
  }
  .tr {
    height: 7px;
    border-radius: var(--r1);
    background: var(--well);
    overflow: hidden;
  }
  .tr i {
    display: block;
    height: 100%;
    border-radius: var(--r1);
    background: var(--series-1);
  }
  .tr i.c2 {
    background: var(--series-2);
  }
  .tr i.c4 {
    background: var(--series-4);
  }
  .v {
    font-variant-numeric: tabular-nums;
    font-size: var(--t1);
    white-space: nowrap;
  }
  .v.wide {
    grid-column: 2 / -1;
  }
  .stc {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .stc span {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border-strong);
    white-space: nowrap;
  }
  .stc .ac {
    border-color: var(--bad);
    color: var(--bad-ink);
    font-weight: 600;
  }
  .stc .ease {
    color: var(--muted);
  }
  .stc .reb {
    border-color: var(--warn);
    color: var(--warn-ink);
  }
  .stc .shared {
    color: var(--muted);
    font-style: italic;
  }
  .lead {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    font-size: var(--t1);
    font-weight: 600;
    color: var(--warn-ink);
  }
</style>
