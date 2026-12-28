<script lang="ts">
  // The right column of the list of consumer groups: the object chosen in the drawing or in the table. A machine and a broker are told by the
  // panel of the topology; with nothing chosen on the machines and the sub-networks, what the follow of the addresses says.
  import { untrack } from 'svelte';
  import CurveIcon from '../../components/CurveIcon.svelte';
  import Around from '../../components/frame/Around.svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import RestList from './RestList.svelte';
  import TopologyPanel from '../../components/topology/TopologyPanel.svelte';
  import { api, type Board, type BoardRow, type ConsumerTopology } from '../../lib/api';
  import { duration, timeOfDay } from '../../lib/format';
  import { endedAt, onward, when } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import type { ListFilters } from '../../lib/listFilters';
  import { Poll } from '../../lib/poll.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { session } from '../../lib/session.svelte';
  import { tip } from '../../lib/tip';
  import { detailOf, type Way } from './detail';
  import { icon, stateOf } from './row';
  import type { By } from './top';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    q,
    filters,
    board,
    by,
    values,
    chosen,
    fallback,
    folded,
    onpick,
    onclose,
  }: {
    onclose?: () => void;
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    q: string;
    filters: ListFilters;
    board: Board | null;
    by: By;
    values: NonNullable<Board['values']>;
    /** `group:<name>`, `<axis>:<value>`, `family:<name>`, `fold:late`, `fold:calm` or null. */
    chosen: string | null;
    /** What takes the column when what is chosen is gone. */
    fallback: string | null;
    folded: { late: BoardRow[]; calm: BoardRow[] };
    onpick: (lu: string) => void;
  } = $props();

  const picked = $derived(!!router.query.get('lu'));
  const kind = $derived(chosen?.slice(0, chosen.indexOf(':')));
  const value = $derived(chosen?.slice(chosen.indexOf(':') + 1) ?? '');
  const addresses = $derived(!chosen && (by === 'host' || by === 'subnet'));
  // The frame of the values where nothing waits: its list is read from the topology, like the machine it leads to.
  const rest = $derived(chosen === 'fold:rest' && (by === 'host' || by === 'subnet') ? by : undefined);

  // ── the topology: read for a machine, a broker, a sub-network or the addresses alone
  const side = $derived<'brokers' | 'machines' | undefined>(kind === 'broker' && value ? 'brokers' : (kind === 'host' && value) || kind === 'subnet' || addresses || rest ? 'machines' : undefined);
  let topo = $state.raw<ConsumerTopology>();
  const poll = new Poll();
  $effect(() => {
    const [c, s, d, query] = [cluster, side, at, { q: q || undefined, ...filters }];
    topo = untrack(() => (topo?.side === s ? topo : undefined));
    if (!s) return;
    untrack(() =>
      poll.start(async (signal) => {
        const r = await api.consumerTopology(c, { ...query, side: s, at: d }, signal);
        if (!signal.aborted) topo = r;
      }, d === undefined),
    );
    return () => poll.stop();
  });
  const read = $derived(topo?.side === side ? topo : undefined);
  const host = $derived(kind === 'host' ? read?.hosts?.find((h) => h.host === value) : undefined);
  const broker = $derived(kind === 'broker' ? read?.brokers?.find((b) => String(b.id) === value) : undefined);

  const say = (lu: string) =>
    detailOf({
      lu,
      rows: board?.rows ?? [],
      values,
      nets: read?.nets ?? [],
      folded,
      past: at !== undefined,
      mayAlert: !!session.info?.super,
      words: { t, tn },
      state: stateOf,
      icon,
    });
  // A machine or a broker is told by the panel; what is gone gives the column back to the choice by default.
  const said = $derived.by(() => {
    if (!chosen || rest || ((kind === 'host' || kind === 'broker') && value)) return null;
    return say(chosen) ?? (fallback ? say(fallback) : null);
  });

  function to(w: Way, name: string): string {
    const page = `${base}/g/${enc(name)}`;
    switch (w.id) {
      case 'sheet':
        return keep(page);
      case 'lag':
        return keep(page, { view: 'topics' });
      case 'members':
        return keep(page, { view: 'members' });
      case 'alert':
        return href(`/c/${enc(cluster)}/alerts`, { view: 'rules', new: 1, metric: 'group.lag_seconds', scope: 'group', object: name });
      case 'topic':
        return keep(`${base}/t/${enc(name)}`);
      case 'table':
        return keep(`${base}/org`, { tab: 'groups', ...w.params });
    }
  }
  const TESTID = { sheet: 'sheet', lag: 'go-lag', members: 'go-members', alert: 'alert', table: 'table', topic: 'topic' } as const;
  // The table is this very screen, filtered: no way out of it, a gesture.
  const one = $derived(kind === 'group' && !!said);
  const links = $derived((said?.ways ?? []).filter((w) => w.id !== 'table' && (!one || w.id === 'alert')).map((w) => ({ href: to(w, said!.title), testid: `groups-detail-${TESTID[w.id]}` })));
  const actions = $derived((said?.ways ?? []).filter((w) => w.id === 'table').map((w) => ({ text: t('gboard.detail.table'), onclick: () => router.go(to(w, said!.title)), testid: 'groups-detail-table' })));
</script>

{#snippet box()}
  <Around {cluster} target={{ kind: 'group', name: said!.title }} {keep} {at} testids={{ selfTestid: 'groups-detail-sheet', flowTestid: 'groups-flow-physical', lagTestid: 'groups-detail-go-lag', membersTestid: 'groups-detail-go-members' }} />
{/snippet}

{#if side && !read && poll.status === 'failed'}
  <p class="banner warn" role="alert" data-testid="groups-detail-failed">{t('gboard.detail.failed')} {poll.message} <button type="button" onclick={() => poll.reload()} data-testid="groups-detail-retry">{t('lagtrend.state.retry')}</button></p>
{/if}
{#if host}
  <TopologyPanel {cluster} {base} {at} {q} {filters} {host} {keep} {register} onclose={() => router.set({ lu: values.some((v) => v.value === host.host) ? null : 'fold:rest' }, false)} />
{:else if broker && read}
  <TopologyPanel {cluster} {base} {at} {q} {filters} {broker} brokers={read.brokers ?? []} totals={{ groups: read.groups, offsets: read.offsets_partitions_total ?? 0, commits: read.commits_rate_total, live: read.live, stream: read.stream }} {keep} {register} onclose={() => router.set({ lu: null }, false)} />
{:else if rest && read}
  <RestList axis={rest} {read} taken={new Set(values.map((v) => v.value))} {onpick} {onclose} />
{:else if said}
  <div data-testid="groups-detail" data-lu={picked ? chosen : undefined}>
    <ObjectDetail icon={said.icon} title={said.title} rows={said.rows} {links} {actions} around={one ? box : undefined} {onclose} closeTestid="groups-detail-close">
      {#snippet below()}
        {#if said!.names?.length}
          <ul class="names">
            {#each said!.names as n (n)}
              <li><button type="button" class="link" use:tip={n} onclick={() => onpick(`group:${n}`)} data-testid="groups-detail-name">{n}</button></li>
            {/each}
          </ul>
        {/if}
      {/snippet}
    </ObjectDetail>
  </div>
{:else if addresses && read}
  <section class="follow" data-testid="topo-follow">
    {#if read.unread}
      <p data-testid="topo-follow-unread">{t('topo.follow.unread')}{#if read.read_ms} {t('topo.follow.unreadSince', { at: timeOfDay(read.read_ms) })}{/if}</p>
    {:else if read.churning}
      <p data-testid="topo-follow-churning">{t('topo.follow.churning')}{#if read.new_24h} {tn('topo.follow.new24h', read.new_24h)}{/if}</p>
    {:else}
      {#if (read.gone_hosts_total ?? 0) > 0}
        <p>{t('topo.follow.gone')}</p>
        <ul data-testid="topo-gone-hosts">
          {#each read.gone_hosts ?? [] as g (g.host)}
            <li data-testid="topo-gone-host" data-host={g.host}><CurveIcon name="machine" size={14} /> <b use:tip={g.host}>{g.host}</b> <span>{t('topo.follow.goneHost', { last: timeOfDay(g.last_ms), span: duration(g.span_ms) })}</span></li>
          {/each}
        </ul>
        {#if (read.gone_hosts_total ?? 0) > (read.gone_hosts?.length ?? 0)}<p>{tn('group.clients.more', (read.gone_hosts_total ?? 0) - (read.gone_hosts?.length ?? 0))}</p>{/if}
      {/if}
      {#if read.gone_from_ms && read.gone_from_ms > Date.now()}
        <p data-testid="topo-follow-goneFrom">{read.started_ms ? t('topo.follow.goneFrom.started', { started: endedAt(read.started_ms / 1000, Date.now() / 1000), at: onward(read.gone_from_ms / 1000, Date.now() / 1000) }) : t('topo.follow.goneFrom', { at: onward(read.gone_from_ms / 1000, Date.now() / 1000) })}</p>
      {/if}
      {#if read.since_ms && read.ready_ms && read.ready_ms > Date.now()}
        <p data-testid="topo-follow-ready">{t('topo.follow.ready', { since: when(read.since_ms / 1000, Date.now() / 1000), ready: onward(read.ready_ms / 1000, Date.now() / 1000) })}</p>
      {/if}
    {/if}
  </section>
{/if}

<style>
  .names {
    margin: var(--s2) 0;
    padding: 0;
    list-style: none;
  }
  .names button {
    max-width: 100%;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .follow {
    color: var(--muted);
    font-size: var(--t2);
  }
  .follow ul {
    padding: 0;
    list-style: none;
  }
  .follow li {
    overflow-wrap: anywhere;
  }
  .follow b {
    color: var(--text);
  }
</style>
