<script lang="ts">
  import { session } from '../../lib/session.svelte';
  // The topology of the consumers (v31, lot B3): where the consumers run (machines, grouped by sub-network as racks on the client side) and
  // who coordinates them (brokers). It takes the filters of the table of the groups. It reads the collection, never the cluster.
  import { untrack } from 'svelte';
  import { api, type ConsumerTopology, type TopologyBy, type TopologySide, type TopologySort } from '../../lib/api';
  import { dateTime, duration, num, shortTime, timeOfDay } from '../../lib/format';
  import type { ListFilters } from '../../lib/listFilters';
  import { t, tn } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { tip } from '../../lib/tip';
  import { router } from '../../lib/router.svelte';
  import { barScale, brokerScale, idRange, netBlocks, rackBlocks, SHARED_HOST_MEMBERS } from '../../lib/topology';
  import { FILTER_PARAMS } from '../../lib/listFilters';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import CurveIcon from '../CurveIcon.svelte';
  import Info from '../Info.svelte';
  import BrokerCard from './BrokerCard.svelte';
  import MachineCard from './MachineCard.svelte';
  import TopologyPanel from './TopologyPanel.svelte';

  let {
    cluster,
    base,
    at,
    q,
    filters,
    register,
    keep,
    staleSince,
    staleOffsetsOnly = false,
    stale = '',
    onreading,
    panel = true,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    q: string;
    filters: ListFilters;
    register: (p: Poll) => void;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The reading is older than the collection allows (the date of the last one), and for how long; offsets only: the topology is current. */
    staleSince?: number;
    staleOffsetsOnly?: boolean;
    stale?: string;
    /** What the answer says of the reading and the counts of the groups at the filters: the page's blocks and notices read them. */
    onreading?: (r: ConsumerTopology) => void;
    /** The panel of the machine or broker picked stands beside the blocks (default); false: the page draws it itself (`TopologyPanel`, from the `pick` of the address and the reading it is given). */
    panel?: boolean;
  } = $props();

  const side = $derived<TopologySide>(router.query.get('side') === 'brokers' ? 'brokers' : 'machines');
  const by = $derived<TopologyBy>(router.query.get('group_by') === '16' ? '16' : router.query.get('group_by') === '0' ? '0' : '24');
  const SORTS: TopologySort[] = ['lag', 'members', 'groups', 'leaders'];
  const tsort = $derived<TopologySort>((SORTS as string[]).includes(router.query.get('tsort') ?? '') ? (router.query.get('tsort') as TopologySort) : 'lag');
  // The machine whose panel is open.
  const picked = $derived(router.query.get('pick') ?? '');

  const poll = new Poll();
  let data = $state.raw<ConsumerTopology>();
  // When the view shown was read: it stays shown, greyed, when the next reading fails.
  let okAt = $state(0);
  // The sub-networks whose folded machines were asked for.
  let opened = $state<string[]>([]);

  $effect(() => {
    const query = { q: q || undefined, ...filters, side, group_by: by, tsort, at };
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const r = await api.consumerTopology(cluster, query, signal);
        if (!signal.aborted) {
          data = r;
          okAt = Date.now();
          onreading?.(r);
        }
      }, at === undefined);
    });
    return () => poll.stop();
  });

  const set = (extra: Record<string, string | null>) => router.set({ ...extra, pick: null });
  const sides = $derived<Choice<TopologySide>[]>([
    { value: 'machines', text: t('topo.side.machines'), tag: side === 'machines' && data?.hosts_total !== undefined ? num(data.hosts_total) : undefined },
    { value: 'brokers', text: t('topo.side.brokers'), tag: side === 'brokers' && data?.brokers ? num(data.brokers.length) : undefined },
  ]);
  const bys: Choice<TopologyBy>[] = $derived([
    { value: '24', text: t('topo.by.24') },
    { value: '16', text: t('topo.by.16') },
    { value: '0', text: t('topo.by.0') },
  ]);
  const sorts = $derived<Choice<TopologySort>[]>(SORTS.map((s) => ({ value: s, text: t(`topo.sort.${s}`) })));

  const hosts = $derived(data?.hosts ?? []);
  const blocks = $derived(netBlocks(data?.nets ?? [], hosts, by === '0' ? Number.MAX_SAFE_INTEGER : undefined));
  const scale = $derived(barScale(hosts));
  const pickedHost = $derived(hosts.find((h) => h.host === picked));
  const brokers = $derived(data?.brokers ?? []);
  const racks = $derived(rackBlocks(brokers));
  const bscale = $derived(brokerScale(brokers));
  const pickedBroker = $derived(brokers.find((b) => String(b.id) === picked));
  const coordinatedTotal = $derived(brokers.reduce((n, b) => n + b.coordinated, 0));
  const idsWords = (ids: number[]) => {
    const r = idRange(ids);
    return r ? t('topo.rack.range', { from: r.from, to: r.to }) : t('topo.rack.list', { ids: ids.join(', ') });
  };
  const nets = $derived((data?.nets ?? []).filter((n) => n.net !== '').length);
  const classes = $derived(hosts.reduce((a, h) => ({ act: a.act + (h.classes.act ?? 0), easing: a.easing + (h.classes.easing ?? 0) }), { act: 0, easing: 0 }));
  const shared = $derived(hosts.filter((h) => h.members >= SHARED_HOST_MEMBERS).slice(0, 3));
  const filtered = $derived(Object.keys(filters).length > 0 || q !== '');
  const clearFilters = () => router.set({ ...Object.fromEntries(FILTER_PARAMS.map((p) => [p, null])), q: null, pick: null, offset: null });
  const toggle = (net: string) => (opened = opened.includes(net) ? opened.filter((n) => n !== net) : [...opened, net]);
</script>

<div class="topo" class:failed={poll.status === 'failed'} data-testid="topo" data-side={side}>
  <div class="ctl" data-testid="topo-controls">
    <Blocks label={t('topo.side.label')} choices={sides} value={side} onchange={(v) => set({ side: v === 'machines' ? null : v })} name="topo-side" />
    {#if side === 'machines'}
      <span class="with">
        <Blocks label={t('topo.by.label')} choices={bys} value={by} onchange={(v) => set({ group_by: v === '24' ? null : v })} name="topo-by" />
        <Info text={t('topo.by.help')} />
      </span>
      <Blocks label={t('topo.sort.label')} choices={sorts} value={tsort} onchange={(v) => set({ tsort: v === 'lag' ? null : v })} name="topo-sort" />
    {/if}
  </div>

  {#if poll.status === 'failed' && data}
    <p class="banner warn" data-testid="topo-failed">{t('topo.state.failed', { msg: poll.message, at: shortTime(okAt) })} <button type="button" class="link" onclick={() => poll.reload()} data-testid="topo-retry">{t('lagtrend.state.retry')}</button></p>
  {/if}
  <!-- The states that are in the way. The view reads the collection, never the cluster: a reading that is old says so and nothing is extrapolated. -->
  {#if staleSince !== undefined && !staleOffsetsOnly}
    <p class="banner warn" data-testid="topo-state-stale">{t('topo.state.stale', { at: shortTime(staleSince), d: stale })}</p>
  {/if}
  {#if data && !data.live}
    <p class="note" data-testid="topo-state-date">{t('topo.state.date', { at: dateTime(data.at) })}</p>
  {/if}
  {#if data && (data.undescribed ?? 0) > 0}
    <p class="banner warn" data-testid="topo-state-rights">{tn('topo.state.rights', data.undescribed ?? 0)} {#if session.info?.super}<a href="/koncierge/rights" data-testid="topo-state-rights-link">{t('group.roles.rights')} ↗</a>{/if}</p>
  {/if}
  {#if side === 'machines'}
    {#each shared as h (h.host)}
      <p class="note" data-testid="topo-state-shared" data-host={h.host}>{t('topo.shared.note', { members: h.members, groups: tn('flow.groupCount', h.groups), host: h.host })}</p>
    {/each}
  {/if}

  {#if side === 'machines' && data && data.hosts_total === 0}
    {#if filtered}
      <div class="empty" data-testid="topo-empty-filtered"><p>{t('topo.empty.filtered')}</p><button type="button" onclick={clearFilters} data-testid="topo-empty-clear">{t('filter.clear')}</button></div>
    {:else}
      <div class="empty" data-testid="topo-empty-members"><p>{t('topo.empty.members')}{#if data.no_member_groups} {tn('topo.empty.membersTable', data.no_member_groups)}{/if}</p></div>
    {/if}
  {/if}
  {#if side === 'machines' && data && data.hosts_total !== 0}
    <p class="sum" data-testid="topo-summary">
      {#if classes.act}<b class="ac">{tn('topo.summary.groups', classes.act)} {t('lagtrend.class.act')}</b>{/if}
      {#if classes.easing}<span>{classes.easing} {t('lagtrend.class.easing')}</span>{/if}
      <span class="muted">{t('topo.summary.on', { hosts: tn('topo.hostCount', data.hosts_total ?? 0) })}{#if by !== '0' && nets}{t('topo.summary.in', { nets: tn('topo.netCount', nets) })}{/if}</span>
      {#if data.no_member_groups}<span class="muted" data-testid="topo-nomember">· {tn('topo.noMemberGroups', data.no_member_groups)}</span>{/if}
    </p>
    <div class="lay" class:withpanel={panel && !!pickedHost}>
      <div class="nets" data-testid="topo-nets">
        {#each blocks as b (b.net?.net ?? '')}
          {@const key = b.net?.net ?? ''}
          {@const all = by === '0'}
          {@const open = opened.includes(key)}
          {@const shown = open ? hosts.filter((h) => (h.net ?? '') === key) : b.hosts}
          <section class="net" data-testid={`topo-net-${key || 'other'}`}>
            <header>
              <CurveIcon name="subnet" size={16} testid="topo-net-icon" />
              <b>{all ? t('topo.net.all') : key || t('topo.net.other')}</b>
              {#if b.net}<span class="muted">{tn('topo.hostCount', b.net.hosts)} · {tn('topo.memberCount', b.net.members)} · {tn('flow.groupCount', b.net.groups)}</span>{/if}
              {#if b.net?.classes?.act}<span class="pill ac">{b.net.classes.act} {t('lagtrend.class.act')}</span>{/if}
              {#if b.net?.classes?.easing}<span class="pill">{b.net.classes.easing} {t('lagtrend.class.easing')}</span>{/if}
            </header>
            <div class="mgrid">
              {#each shown as h (h.host)}
                <MachineCard host={h} {scale} picked={picked === h.host} onpick={() => router.set({ pick: picked === h.host ? null : h.host })} />
              {/each}
            </div>
            {#if b.more > 0}
              <p class="more" data-testid={`topo-more-${key || 'other'}`}>
                {#if open}
                  <button type="button" class="link" onclick={() => toggle(key)}>{t('topo.more.hide')}</button>
                {:else}
                  {tn('topo.more', b.more)}{b.moreCalm ? t('topo.more.calm') : ''} · <button type="button" class="link" onclick={() => toggle(key)}>{t('topo.more.show')}</button>
                {/if}
              </p>
            {/if}
          </section>
        {/each}
      </div>
      {#if panel && pickedHost}
        <TopologyPanel {cluster} {base} {at} {q} {filters} host={pickedHost} {keep} {register} onclose={() => router.set({ pick: null })} />
      {/if}
    </div>
  {/if}
  {#if side === 'machines' && data?.live && data.since_ms}
    <section class="follow" data-testid="topo-follow">
      {#if data.unread}
        <p class="note" data-testid="topo-follow-unread">{t('topo.follow.unread')}{#if data.read_ms} {t('topo.follow.unreadSince', { at: timeOfDay(data.read_ms) })}{/if}</p>
      {:else if data.churning}
        <p class="note" data-testid="topo-follow-churning">{t('topo.follow.churning')}{#if data.new_24h} {tn('topo.follow.new24h', data.new_24h)}{/if}</p>
      {:else}
        {#if (data.gone_hosts_total ?? 0) > 0}
          <p class="note">{t('topo.follow.gone')}</p>
          <ul class="gone" data-testid="topo-gone-hosts">
            {#each data.gone_hosts ?? [] as g (g.host)}
              <li data-testid="topo-gone-host" data-host={g.host}><CurveIcon name="machine" size={14} /> <b use:tip={g.host}>{g.host}</b> <span class="muted">{t('topo.follow.goneHost', { last: timeOfDay(g.last_ms), span: duration(g.span_ms) })}</span></li>
            {/each}
          </ul>
          {#if (data.gone_hosts_total ?? 0) > (data.gone_hosts?.length ?? 0)}<p class="muted">{tn('group.clients.more', (data.gone_hosts_total ?? 0) - (data.gone_hosts?.length ?? 0))}</p>{/if}
        {/if}
        {#if data.gone_from_ms && data.gone_from_ms > Date.now()}
          <p class="note" data-testid="topo-follow-goneFrom">{data.started_ms ? t('topo.follow.goneFrom.started', { started: timeOfDay(data.started_ms), at: timeOfDay(data.gone_from_ms) }) : t('topo.follow.goneFrom', { at: timeOfDay(data.gone_from_ms) })}</p>
        {/if}
        {#if data.ready_ms && data.ready_ms > Date.now()}
          <p class="note" data-testid="topo-follow-ready">{t('topo.follow.ready', { since: timeOfDay(data.since_ms), ready: timeOfDay(data.ready_ms) })}</p>
        {/if}
      {/if}
    </section>
  {/if}

  {#if side === 'brokers' && data?.brokers}
    <p class="sum" data-testid="topo-summary">
      <span>{tn('topo.brokerCount', brokers.length)} · {tn('topo.coordinatedCount', coordinatedTotal)}</span>
      {#if data.commits_rate_total !== undefined}<span class="muted" data-testid="topo-commits-total">· {t('topo.commits.total', { rate: num(Math.round(data.commits_rate_total)) })}</span>{/if}
      {#if data.no_coordinator}<span class="muted" data-testid="topo-nocoordinator">· {tn('topo.noCoordinator', data.no_coordinator)}</span>{/if}
    </p>
    <div class="lay" class:withpanel={panel && !!pickedBroker}>
      <div class="racks" data-testid="topo-racks">
        {#each racks as r (r.rack)}
          <section class="net" data-testid={`topo-rack-${r.rack || 'none'}`}>
            <header>
              <CurveIcon name="rack" size={16} testid="topo-rack-icon" />
              <b>{r.rack || t('topo.rack.none')}</b>
              <span class="muted">{idsWords(r.brokers.map((b) => b.id))}</span>
            </header>
            {#each r.shown as b (b.id)}
              <BrokerCard broker={b} scale={bscale} offsetsTotal={data.offsets_partitions_total ?? 0} live={data.live} stream={data.stream} picked={picked === String(b.id)} onpick={() => router.set({ pick: picked === String(b.id) ? null : String(b.id) })} />
            {/each}
            {#if r.folded.length}
              <p class="more" data-testid={`topo-fold-${r.rack || 'none'}`}>
                {t('topo.fold', { ids: r.folded.map((b) => b.id).join(', '), counts: r.folded.map((b) => num(b.coordinated)).join(', ') })}
              </p>
            {/if}
          </section>
        {/each}
      </div>
      {#if panel && pickedBroker}
        <TopologyPanel {cluster} {base} {at} {q} {filters} broker={pickedBroker} brokers={brokers} totals={{ groups: data.groups, offsets: data.offsets_partitions_total ?? 0, commits: data.commits_rate_total, live: data.live, stream: data.stream }} {keep} {register} onclose={() => router.set({ pick: null })} />
      {/if}
    </div>
  {/if}
</div>

<style>
  .follow {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s3);
  }
  .gone {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s4);
    font-size: var(--t1);
  }
  .gone b {
    font-family: var(--mono);
  }
  .topo {
    display: grid;
    gap: var(--s2);
  }
  .failed .lay,
  .failed .sum {
    opacity: 0.55;
  }
  .ctl {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s4);
  }
  .with {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .sum {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  .sum .ac {
    color: var(--bad-ink);
  }
  .muted {
    color: var(--muted);
  }
  .note,
  .banner {
    margin: 0;
    font-size: var(--t1);
  }
  .note {
    color: var(--muted);
  }
  .empty {
    border: 1px dashed var(--border-strong);
    border-radius: var(--r2);
    padding: var(--s3) var(--s4);
    font-size: var(--t1);
  }
  .empty p {
    margin: 0 0 var(--s1);
  }
  .lay {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s2);
    align-items: start;
  }
  .lay.withpanel {
    grid-template-columns: minmax(0, 1fr) minmax(16rem, 22rem);
  }
  @media (max-width: 900px) {
    .lay.withpanel {
      grid-template-columns: 1fr;
    }
  }
  .nets {
    display: grid;
    gap: var(--s2);
  }
  .racks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 17rem), 1fr));
    gap: var(--s2);
    align-items: start;
  }
  .net {
    border: 1px solid var(--border);
    border-radius: var(--r2);
    background: var(--layer);
    padding: var(--s2) var(--s2) var(--s2);
  }
  .net > header {
    display: flex;
    align-items: center;
    gap: var(--s2);
    flex-wrap: wrap;
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .net > header b {
    font-family: var(--mono);
    font-size: var(--t1);
  }
  .pill {
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--border-strong);
    color: var(--muted);
  }
  .pill.ac {
    border-color: var(--bad);
    color: var(--bad-ink);
    font-weight: 600;
  }
  .mgrid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 13.5rem), 1fr));
    gap: var(--s2);
  }
  .more {
    font-size: var(--t1);
    color: var(--muted);
    padding: var(--s1) var(--s1) 0;
    margin: 0;
  }
  .link {
    background: none;
    border: 0;
    padding: 0;
    color: var(--accent);
    cursor: pointer;
    font-family: inherit; font-size: inherit; font-weight: inherit; line-height: inherit;
  }
</style>
