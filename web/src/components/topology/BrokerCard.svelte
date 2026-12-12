<script lang="ts">
  // One broker of the topology of the consumers, seen as a coordinator: the groups it coordinates (it holds their metadata and receives their
  // commits), the validations per second that reach it, and the groups exposed to it (they read a partition it leads).
  import type { BrokerRow, ConsumerTopology } from '../../lib/api';
  import { num, pct, rate } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { tip } from '../../lib/tip';
  import { barPct, classesOf, rebalancingOf } from '../../lib/topology';
  import CurveIcon from '../CurveIcon.svelte';

  let {
    broker,
    scale,
    offsetsTotal,
    live,
    stream,
    picked = false,
    onpick,
  }: {
    broker: BrokerRow;
    scale: { coordinated: number; exposed: number };
    offsetsTotal: number;
    live: boolean;
    stream: ConsumerTopology['stream'];
    picked?: boolean;
    onpick: () => void;
  } = $props();

  const exposed = $derived(classesOf(broker.exposed.classes));
  const rebalancing = $derived(rebalancingOf(broker.coordinated_states));
  /** Why a figure of validations is missing, in a few words. */
  const commitsWhy = $derived(!live ? t('topo.commits.past') : t(`topo.stream.${stream ?? 'off'}` as 'topo.stream.off'));
</script>

<button type="button" class="bk" class:sel={picked} class:down={broker.unreachable} onclick={onpick} aria-pressed={picked} data-testid={`topo-broker-${broker.id}`} data-broker={broker.id} data-menu-node={`b:${broker.id}`}>
  <span class="h">
    <CurveIcon name="broker" size={14} testid="topo-broker-icon" />
    <b>{t('group.roles.broker', { id: broker.id })}</b>
    <span class="host" use:tip={broker.host}>{broker.host}</span>
    <span class="spacer"></span>
    {#if broker.unreachable}<span class="down" data-testid="topo-broker-unreachable" use:tip={t('topo.broker.unreachable.tip', { id: broker.id })}>{t('topo.broker.unreachable')}</span>{/if}
  </span>
  <span class="part" data-testid="topo-broker-offsets" use:tip={t('topo.broker.offsets.tip')}>{t('topo.broker.offsets', { n: broker.offsets_partitions, total: offsetsTotal })}</span>
  <span class="brow"><span class="l">{t('topo.broker.coordinates')}</span><span class="tr"><i style:width={`${barPct(broker.coordinated, scale.coordinated)}%`}></i></span><span class="v">{tn('flow.groupCount', broker.coordinated)}</span></span>
  <span class="brow">
    <span class="l">{t('topo.broker.commits')}</span>
    {#if broker.commits_rate !== undefined}
      <span class="tr"><i class="c2" style:width={`${barPct((broker.commits_share ?? 0) * 100, 100)}%`}></i></span>
      <span class="v">{t('topo.broker.commitsRate', { rate: rate(broker.commits_rate) })}{#if broker.commits_share !== undefined} · {pct((broker.commits_share ?? 0) * 100)}{/if}</span>
    {:else}
      <span class="v wide muted" data-testid="topo-broker-commits-na" use:tip={commitsWhy}>—</span>
    {/if}
  </span>
  <span class="brow"><span class="l">{t('topo.broker.exposed')}</span><span class="tr"><i class="c4" style:width={`${barPct(broker.exposed.groups, scale.exposed)}%`}></i></span><span class="v">{tn('flow.groupCount', broker.exposed.groups)}</span></span>
  <span class="stc">
    {#if exposed.act}<span class="ac">{exposed.act} {t('lagtrend.class.act')}</span>{/if}
    {#if exposed.easing}<span class="ease">{exposed.easing} {t('lagtrend.class.easing')}</span>{/if}
    {#if rebalancing}<span class="reb">{num(rebalancing)} {t('topo.broker.rebalancing')}</span>{/if}
  </span>
</button>

<style>
  .bk {
    border: 1px solid var(--tile-border);
    border-radius: var(--r1);
    background: var(--panel);
    padding: var(--s1) var(--s2);
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    margin-top: var(--s1);
    cursor: pointer;
    text-align: left;
    color: inherit;
    min-width: 0;
  }
  .bk.sel {
    outline: 2px solid var(--accent);
    outline-offset: 1px;
  }
  .bk.down {
    border-color: var(--bad);
  }
  .h {
    display: flex;
    align-items: center;
    gap: var(--s1);
    flex-wrap: wrap;
  }
  .h b {
    font-family: var(--mono);
  }
  .host {
    color: var(--muted);
    font-family: var(--mono); font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    min-width: 0;
  }
  .spacer {
    flex: 1;
  }
  span.down {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--bad);
    color: var(--bad-ink);
    font-weight: 600;
  }
  .part {
    font-size: var(--t1);
    color: var(--muted);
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
  .muted {
    color: var(--muted);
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
</style>
