<script lang="ts">
  // The panel of what is chosen in the topology of the consumers: a machine (its groups, with the state of their lag and where their leader
  // is) or, on the brokers side, a broker. The groups are read from the list of groups, at the filters of the topology and the machine.
  import { untrack } from 'svelte';
  import { api, type BrokerRow, type ConsumerTopology, type GroupRow, type HostRow } from '../../lib/api';
  import { num, pct } from '../../lib/format';
  import { rateWords } from '../../lib/flow';
  import { stateTip, stateWord } from '../../lib/groupStateText';
  import type { ListFilters } from '../../lib/listFilters';
  import { t, tn } from '../../lib/i18n';
  import { trendView } from '../../lib/lagtrendText';
  import { Poll } from '../../lib/poll.svelte';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { brokerHref, groupsHref } from '../../lib/topology';
  import CurveIcon from '../CurveIcon.svelte';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  let {
    cluster,
    base,
    at,
    q,
    filters,
    host,
    broker,
    brokers = [],
    totals,
    keep,
    register,
    onclose,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    q: string;
    filters: ListFilters;
    host?: HostRow;
    /** The brokers side: the broker chosen, all of them (for the mean), and what the answer says of the cluster. */
    broker?: BrokerRow;
    brokers?: BrokerRow[];
    totals?: { groups: number; offsets: number; commits?: number; live: boolean; stream: ConsumerTopology['stream'] };
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    onclose: () => void;
  } = $props();

  /** The groups a panel lists at most. */
  const LIMIT = 50;

  const poll = new Poll();
  let list = $state.raw<{ items: GroupRow[]; total: number; at: number }>();
  $effect(() => {
    if (!host) return;
    const query = { q: q || undefined, ...filters, host: host.host, sort: 'priority', limit: LIMIT, offset: 0, at };
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await api.groups(cluster, query, signal);
        if (!signal.aborted) list = { items: r.items ?? [], total: r.total, at: r.at };
      }, at === undefined);
    });
    return () => poll.stop();
  });

  const items = $derived(list?.items ?? []);
  const leading = $derived(items.filter((g) => g.leader_here).map((g) => g.name));
  const now = $derived(list?.at ?? Date.now());
  const worst = $derived(items[0]);
  // « In this screen »: the table of the groups (`/org?tab=groups`) is the same screen, only its view or its filter changes. « Open »: the page of the
  // broker and the flow of a group leave it. The pictogram of a way out keeps its identifier (the guard of the identifiers reads `testid:`).
  const pictoOf = { testid: 'topo-link-icon' };
  const brokerIci = $derived<Entree[]>(
    broker
      ? [
          { key: 'coordinated', picto: 'people', label: t('topo.panel.coordinatedLink'), href: groupsHref(keep, base, { coordinator: broker.id }), testid: 'topo-panel-coordinated-link', pictoTestid: pictoOf.testid },
          { key: 'exposed', picto: 'people', label: t('topo.panel.exposedLink'), href: groupsHref(keep, base, { broker: [broker.id] }), testid: 'topo-panel-exposed-link', pictoTestid: pictoOf.testid },
        ]
      : [],
  );
  const brokerOuvrir = $derived<Entree[]>(
    broker ? [{ key: 'broker', picto: 'broker', label: t('topo.panel.brokerPage', { id: broker.id }), href: brokerHref(keep, base, broker.id), testid: 'topo-panel-broker', pictoTestid: pictoOf.testid }] : [],
  );
  const hostIci = $derived<Entree[]>(
    host ? [{ key: 'table', picto: 'people', label: t('topo.panel.table'), href: groupsHref(keep, base, { host: host.host }), testid: 'topo-panel-table', pictoTestid: pictoOf.testid }] : [],
  );
  const hostOuvrir = $derived<Entree[]>(
    host && worst ? [{ key: 'flow', picto: 'flow', label: t('topo.panel.flow', { group: worst.name }), href: keep(`${base}/flow`, { group: worst.name, view: 'physical', members: '1' }), testid: 'topo-panel-flow', pictoTestid: pictoOf.testid }] : [],
  );
  const mean = $derived(brokers.length ? Math.round(brokers.reduce((n, b) => n + b.coordinated, 0) / brokers.length) : 0);
</script>

{#if broker && totals}
  <aside class="sidep" data-testid="topo-panel" data-broker={broker.id}>
    <h3>
      <CurveIcon name="broker" size={18} testid="topo-panel-icon" />
      <b>{t('group.roles.broker', { id: broker.id })}</b>
      <span class="muted">{[broker.rack ? t('group.roles.rack', { rack: broker.rack }) : '', broker.host].filter(Boolean).join(' · ')}</span>
      <span class="spacer"></span>
      <button type="button" class="x" onclick={onclose} aria-label={t('topo.panel.close')} data-testid="topo-panel-close">×</button>
    </h3>
    <div class="facts">
      <span>{t('topo.broker.coordinates')}</span>
      <span data-testid="topo-panel-coordinated">{t('topo.panel.coordinated', { groups: tn('flow.groupCount', broker.coordinated), total: num(totals.groups), mean: num(mean) })}</span>
      <span>{t('topo.panel.leads')}</span>
      <span>{t('topo.panel.leadsOffsets', { n: broker.offsets_partitions, total: totals.offsets })}</span>
      <span>{t('topo.broker.commits')}</span>
      <span data-testid="topo-panel-commits">
        {#if broker.commits_rate !== undefined && totals.commits !== undefined}{t('topo.panel.commitsOf', { rate: num(Math.round(broker.commits_rate)), total: num(Math.round(totals.commits)) })}{:else}{totals.live ? t(`topo.stream.${totals.stream ?? 'off'}` as 'topo.stream.off') : t('topo.commits.past')}{/if}
      </span>
    </div>
    {#if broker.top_committers?.length}
      <h4>{t('topo.panel.writers')}</h4>
      <ul class="gl" data-testid="topo-panel-writers">
        {#each broker.top_committers as c (c.group)}
          <li data-group={c.group}>
            <a href={keep(`${base}/g/${enc(c.group)}`)} title={c.group}>{c.group}</a>
            <span class="r">{t('topo.broker.commitsRate', { rate: num(Math.round(c.rate)) })} · {pct(c.share * 100)}</span>
            {#if c.read_rate !== undefined}<small>{t('topo.panel.writerRead', { rate: num(Math.round(c.rate)), read: num(Math.round(c.read_rate)) })}</small>{/if}
          </li>
        {/each}
      </ul>
    {/if}
    <h4>{t('topo.panel.exposed')}</h4>
    <ul class="gl" data-testid="topo-panel-exposed">
      {#each broker.exposed_top ?? [] as g (g.group)}
        <li class:ga={g.class === 'act'} class:ge={g.class === 'easing'} data-group={g.group}>
          <a href={keep(`${base}/g/${enc(g.group)}`)} title={g.group}>{g.group}</a>
          <span class="r">{g.lag_known ? num(g.lag) : '—'}</span>
          <small>
            {g.of ? t('topo.panel.ledHereOf', { n: g.partitions, of: g.of }) : tn('topo.panel.ledHere', g.partitions)}
            {#if g.class} · {t(g.class === 'act' ? 'lagtrend.class.act' : 'lagtrend.class.easing')}{/if}
            {#if g.state} · <span use:tip={stateTip(g.state)}>{stateWord(g.state)}</span>{/if}
          </small>
        </li>
      {/each}
      {#if broker.exposed.groups > (broker.exposed_top?.length ?? 0)}<li class="muted" data-testid="topo-panel-cut">{t('topo.panel.cutExposed', { shown: broker.exposed_top?.length ?? 0, total: num(broker.exposed.groups) })}</li>{/if}
    </ul>
    <div class="links"><ObjectMenu ici={brokerIci} ouvrir={brokerOuvrir} cle={`b:${broker.id}`} titre={t('group.roles.broker', { id: broker.id })} testid="topo-panel-menu" /></div>
  </aside>
{:else if host}
  <aside class="sidep" data-testid="topo-panel" data-host={host.host}>
    <h3>
      <CurveIcon name="machine" size={18} testid="topo-panel-icon" />
      <b use:tip={host.host}>{host.host}</b>
      {#if host.net}<span class="muted">{t('topo.panel.net', { net: host.net })}</span>{/if}
      <span class="spacer"></span>
      <button type="button" class="x" onclick={onclose} aria-label={t('topo.panel.close')} data-testid="topo-panel-close">×</button>
    </h3>
    <div class="facts">
      <span>{t('topo.card.members')}</span>
      <span>{tn('topo.memberCount', host.members)} {t('topo.panel.in', { groups: tn('flow.groupCount', host.groups) })}</span>
      {#if host.leaders}
        <span>{t('group.roles.leader')}</span>
        <span data-testid="topo-panel-leaders">{t('topo.panel.leaderOf', { groups: leading.join(', ') || tn('flow.groupCount', host.leaders) })}</span>
      {/if}
      <span>{t('topo.panel.reads')}</span>
      <span>{tn('topo.panel.topics', host.topics)}{host.rate_known ? `, ${rateWords(host.read_rate)}` : ''}</span>
    </div>
    <ul class="gl" data-testid="topo-panel-groups">
      {#each items as g (g.name)}
        {@const tr = trendView(g.catchup, now)}
        <li class:ga={g.class === 'act'} class:ge={g.class === 'easing'} data-testid="topo-panel-group" data-group={g.name}>
          <a href={keep(`${base}/g/${enc(g.name)}`)} title={g.name}>{g.name}</a>
          <span class="r">{#if tr && tr.kind !== 'up_to_date'}<span use:tip={tr.tip}>{tr.arrow} {tr.main}</span>{:else if tr}{tr.main}{/if}</span>
          <small>
            {tn('topo.panel.here', g.members_here ?? 0, { of: num(g.members) })}
            {#if g.lag !== undefined} · {t('topo.panel.lag', { n: num(g.lag) })}{/if}
            {#if g.class} · {t(g.class === 'act' ? 'lagtrend.class.act' : 'lagtrend.class.easing')}{/if}
            {#if g.leader_here} · <span class="lead" use:tip={t('group.roles.leader.tip')}><CurveIcon name="crown" size={12} testid="topo-panel-crown" /> {t('topo.panel.leaderHere')}</span>{/if}
            · <span use:tip={stateTip(g.state)}>{stateWord(g.state)}</span>
          </small>
        </li>
      {/each}
      {#if list && list.total > items.length}<li class="muted" data-testid="topo-panel-cut">{t('topo.panel.cut', { shown: items.length, total: num(list.total) })}</li>{/if}
    </ul>
    <div class="links"><ObjectMenu ici={hostIci} ouvrir={hostOuvrir} cle={`host:${host.host}`} titre={host.host} testid="topo-panel-menu" /></div>
  </aside>
{/if}

<style>
  .sidep {
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--panel);
    box-shadow: var(--shadow);
    padding: var(--s2) var(--s2);
    font-size: var(--t1);
    display: grid;
    gap: var(--s1);
    min-width: 0;
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
    display: flex;
    align-items: center;
    gap: var(--s1);
    flex-wrap: wrap;
  }
  h3 b {
    font-family: var(--mono);
  }
  .spacer {
    flex: 1;
  }
  .x {
    background: none;
    border: 0;
    font-size: var(--t3);
    cursor: pointer;
    color: var(--muted);
  }
  .muted {
    color: var(--muted);
  }
  h4 {
    margin: var(--s1) 0 0;
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 600;
  }
  .facts {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .facts span:nth-child(odd) {
    color: var(--muted);
  }
  .gl {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .gl li {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    gap: var(--s1) var(--s1);
    padding: var(--s1) var(--s1);
    border-top: 1px solid var(--border);
    align-items: baseline;
  }
  .gl li a {
    font-family: var(--mono);
    font-size: var(--t1);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .gl li small {
    grid-column: 1 / -1;
    color: var(--muted);
    font-size: var(--t1);
  }
  .gl li .r {
    font-size: var(--t1);
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .gl li.ga {
    box-shadow: inset 3px 0 0 var(--bad);
  }
  .gl li.ge {
    box-shadow: inset 3px 0 0 var(--muted);
  }
  .lead {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    color: var(--warn-ink);
    font-weight: 600;
  }
  .links {
    display: flex;
    border-top: 1px dashed var(--border-strong);
    padding-top: var(--s1);
  }
</style>
