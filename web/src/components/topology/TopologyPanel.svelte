<script lang="ts">
  // The panel of what is chosen in the topology of the consumers: a machine (its groups, with the state of their lag and where their leader
  // is) or, on the brokers side, a broker. The groups are read from the list of groups, at the filters of the topology and the machine.
  import { untrack } from 'svelte';
  import { api, type BrokerRow, type ConsumerTopology, type GroupRow, type HostRow } from '../../lib/api';
  import { fullRate, num, pct, timeOfDay } from '../../lib/format';
  import { stateTip, stateWord } from '../../lib/groupStateText';
  import type { ListFilters } from '../../lib/listFilters';
  import { t, tn } from '../../lib/i18n';
  import { trendView } from '../../lib/lagtrendText';
  import { Poll } from '../../lib/poll.svelte';
  import { enc } from '../../lib/router.svelte';
  import { tip } from '../../lib/tip';
  import { brokerBars } from './brokerBars';
  import { brokerHref, groupsHref, hostReading, SHARED_HOST_MEMBERS } from '../../lib/topology';
  import { rateWords } from '../../lib/flow';
  import { hostReadingWords } from '../../lib/topologyText';
  import type { Way } from '../../lib/ways';
  import type { Bar } from './brokerBars';
  import CurveIcon from '../CurveIcon.svelte';
  import Around from '../frame/Around.svelte';
  import ObjectDetail from '../group/draw/ObjectDetail.svelte';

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
  // The machine of the answer goes with it: the lines of the machine before are not those of the one just picked.
  let answer = $state.raw<{ host: string; items: GroupRow[]; total: number; at: number }>();
  const list = $derived(answer?.host === host?.host ? answer : undefined);
  $effect(() => {
    if (!host) return;
    const query = { q: q || undefined, ...filters, host: host.host, sort: 'priority', limit: LIMIT, offset: 0, at };
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await api.groups(cluster, query, signal);
        if (!signal.aborted) answer = { host: query.host, items: r.items ?? [], total: r.total, at: r.at };
      }, at === undefined);
    });
    return () => poll.stop();
  });

  const items = $derived(list?.items ?? []);
  const leading = $derived(items.filter((g) => g.leader_here).map((g) => g.name));
  const now = $derived(list?.at ?? Date.now());
  const worst = $derived(items[0]);
  // The one consumer group of a machine that has one: what is said of it stands in the lines of the detail.
  const only = $derived(items.length === 1 ? items[0] : undefined);
  const classWord = (c: GroupRow['class']) => (c ? t(c === 'act' ? 'lagtrend.class.act' : 'lagtrend.class.easing') : '');
  const noteOf = (g: GroupRow) => {
    const tr = trendView(g.catchup, now);
    return [
      tn('topo.panel.here', g.members_here ?? 0, { of: num(g.members) }),
      g.lag !== undefined ? t('topo.panel.lag', { n: num(g.lag) }) : '',
      tr && tr.kind !== 'up_to_date' ? `${tr.arrow} ${tr.main}` : '',
      classWord(g.class),
      g.leader_here ? t('topo.panel.leaderHere') : '',
      stateWord(g.state),
    ].filter(Boolean).join(', ');
  };
  // The list that the machine leads to is filtered as its lines are.
  const carried = $derived(Object.fromEntries(Object.entries({ q, ...filters }).flatMap(([k, v]) => (v ? [[k, String(v)]] : []))));
  const hostKnown = $derived(list ? { lines: items.map((g) => ({ name: g.name, late: g.behind?.age ?? g.behind?.lo, lag: g.lag, health: g.health, note: noteOf(g) })), total: list.total, filters: carried } : {});
  // The ways of the machine that the box does not make by itself.
  const hostWays = $derived<Way[]>(
    host && worst ? [{ icon: 'flow' as const, name: t('tab.flow'), more: t('ways.byBroker'), href: keep(`${base}/flow`, { group: worst.name, view: 'physical', members: '1' }), testid: 'topo-panel-flow' }] : [],
  );
  const mean = $derived(brokers.length ? Math.round(brokers.reduce((n, b) => n + b.coordinated, 0) / brokers.length) : 0);
  type Row = { label: string; value: string; testid?: string; title?: string; tone?: 'bad'; bars?: Bar[] };
  const name = (b: BrokerRow) => t('group.roles.broker', { id: b.id });
  const coordBars = $derived(broker ? brokerBars(brokers, broker.id, (b) => b.coordinated, (b, v) => `${name(b)} : ${tn('flow.groupCount', v ?? 0)}`) : []);
  const commitBars = $derived(broker && totals?.live ? brokerBars(brokers, broker.id, (b) => b.commits_rate, (b, v) => `${name(b)} : ${v === undefined ? '–' : `${fullRate(v)}/s`}`) : []);
  const of = (n: number | string, total: number | string) => t('around.of', { n, of: total });
  const brokerRows = $derived<Row[]>(
    broker && totals
      ? [
          { label: t('topo.broker.coordinates'), value: of(tn('flow.groupCount', broker.coordinated), num(totals.groups)), testid: 'topo-panel-coordinated', bars: coordBars },
          { label: t('around.mean'), value: num(mean) },
          { label: t('topo.panel.leads'), value: of(num(broker.offsets_partitions), num(totals.offsets)) },
          {
            label: t('topo.broker.commits'),
            value: broker.commits_rate !== undefined && totals.commits !== undefined ? of(`${fullRate(broker.commits_rate)}/s`, fullRate(totals.commits)) : totals.live ? t(`topo.stream.${totals.stream ?? 'off'}` as 'topo.stream.off') : t('topo.commits.past'),
            testid: 'topo-panel-commits',
            bars: commitBars,
          },
        ]
      : [],
  );
  const hostRows = $derived.by((): Row[] => {
    if (!host) return [];
    const read = hostReading(host, at !== undefined);
    const tr = only && trendView(only.catchup, now);
    const roots = (host.client_roots ?? []).map((r) => (r.root === '(sans client.id)' ? { said: t('topo.noClientId'), whole: t('topo.noClientId') } : { said: r.root, whole: `${r.root}-*` }));
    return [
      ...(host.net ? [{ label: t('around.subnet'), value: host.net }] : []),
      { label: t('topo.card.members'), value: only?.members ? of(only.members_here ?? host.members, num(only.members)) : num(host.members) },
      ...(only ? [] : [{ label: t('around.groups'), value: num(host.groups) }]),
      ...(host.leaders ? [{ label: t('group.roles.leader'), value: only ? t('around.here') : num(host.leaders), title: leading.join(', ') || undefined, testid: 'topo-panel-leaders' }] : []),
      ...(roots.length ? [{ label: 'client.id', value: roots.map((r) => r.said).join(', '), title: roots.map((r) => r.whole).join(', '), testid: 'topo-panel-clients' }] : []),
      { label: t('around.topics'), value: num(host.topics) },
      ...(read.kind === 'known'
        ? [{ label: t('around.read'), value: rateWords(read.read) }, { label: t('around.madeFor'), value: rateWords(read.produced) }]
        : [{ label: t('around.read'), value: hostReadingWords(read) }]),
      ...(only?.lag !== undefined ? [{ label: t('around.unreadCount'), value: num(only.lag) }] : []),
      ...(tr && tr.kind !== 'up_to_date' ? [{ label: t('around.trend'), value: `${tr.arrow} ${tr.main}`, title: tr.tip }] : []),
      ...(only ? [{ label: t('around.state'), value: [stateWord(only.state), classWord(only.class)].filter(Boolean).join(', '), tone: only.class === 'act' ? ('bad' as const) : undefined }] : []),
    ];
  });
</script>

{#if broker && totals}
  <div data-testid="topo-panel" data-broker={broker.id}>
    <ObjectDetail icon="broker" title={t('group.roles.broker', { id: broker.id })} sub={[broker.rack ? t('group.roles.rack', { rack: broker.rack }) : '', broker.host].filter(Boolean).join(' · ')} rows={brokerRows} links={[]} {onclose} closeTestid="topo-panel-close">
      {#snippet below()}
    <!-- Here and not in the box of links, which already has its line of consumer groups: those that this broker coordinates are another list. -->
    <a class="co" href={groupsHref(keep, base, { coordinator: broker!.id })} data-testid="topo-panel-coordinated-link">{t('topo.panel.coordinatedLink')} ↗</a>
    {#if broker!.top_committers?.length}
      <h4>{t('topo.panel.writers')}</h4>
      <ul class="gl" data-testid="topo-panel-writers">
        {#each broker!.top_committers as c (c.group)}
          <li data-group={c.group}>
            <a href={keep(`${base}/g/${enc(c.group)}`)} title={c.group}>{c.group}</a>
            <span class="r">{t('topo.broker.commitsRate', { rate: fullRate(c.rate) })} · {pct(c.share * 100)}</span>
            {#if c.read_rate !== undefined}<small>{t('topo.panel.writerRead', { rate: fullRate(c.rate), read: fullRate(c.read_rate) })}</small>{/if}
          </li>
        {/each}
      </ul>
    {/if}
    <h4>{t('topo.panel.exposed')}</h4>
    <ul class="gl" data-testid="topo-panel-exposed">
      {#each broker!.exposed_top ?? [] as g (g.group)}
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
      {#if broker!.exposed.groups > (broker!.exposed_top?.length ?? 0)}<li class="muted" data-testid="topo-panel-cut">{t('topo.panel.cutExposed', { shown: broker!.exposed_top?.length ?? 0, total: num(broker!.exposed.groups) })}</li>{/if}
    </ul>
      {/snippet}
      {#snippet around()}
        <Around {cluster} target={{ kind: 'broker', ids: [broker!.id] }} {keep} {at} testids={{ selfTestid: 'topo-panel-broker', groupsTestid: 'topo-panel-exposed-link' }} />
      {/snippet}
    </ObjectDetail>
  </div>
{:else if host}
  <div data-testid="topo-panel" data-host={host.host}>
    <ObjectDetail icon="machine" title={host.host} rows={hostRows} links={[]} {onclose} closeTestid="topo-panel-close">
      {#snippet below()}
    {#if host!.seen?.new_since}<p class="said" data-testid="topo-panel-new">{t('topo.host.new', { at: timeOfDay(host!.seen.new_since) })}</p>{/if}
    {#if host!.members >= SHARED_HOST_MEMBERS}<p class="said" data-testid="topo-panel-shared">{t('topo.shared.tip', { members: host!.members, groups: tn('flow.groupCount', host!.groups) })}</p>{/if}
      {/snippet}
      {#snippet around()}
        <Around {cluster} target={{ kind: 'host', name: host!.host, group: worst?.name }} {keep} {at} known={hostKnown} testids={{ listTestid: 'topo-panel-table' }} extra={hostWays} />
      {/snippet}
    </ObjectDetail>
  </div>
{/if}

<style>
  .co {
    display: block;
    margin-top: var(--s2);
    font-size: var(--t2);
  }
  .said {
    margin: var(--s1) 0;
    color: var(--muted);
    font-size: var(--t2);
  }
  h4 {
    margin: var(--s3) 0 var(--s1);
    font-size: var(--t1);
    color: var(--muted);
    font-weight: 400;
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
    font-size: var(--t2);
    grid-column: 1 / -1;
    overflow-wrap: anywhere;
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
</style>
