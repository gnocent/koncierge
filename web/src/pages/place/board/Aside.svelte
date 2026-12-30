<script lang="ts">
  // The right column of a rack and of a machine, under « What to do? »: what a stop would touch, and who is around.
  import { untrack, type Snippet } from 'svelte';
  import Around from '../../../components/frame/Around.svelte';
  import { api, type ClusterMap, type Issue } from '../../../lib/api';
  import { healthApi, type DiskItem } from '../../../lib/api/health';
  import type { Exposure } from '../../../lib/api/home';
  import { fitMiddle, textWidth } from '../../../lib/fitText';
  import { count } from '../../../lib/groupSay';
  import { t, tnk, type Key } from '../../../lib/i18n';
  import { issueTitle } from '../../../lib/issues';
  import { pictos } from '../../../lib/pictos';
  import { placeIssues } from '../../../lib/placeState';
  import { Poll } from '../../../lib/poll.svelte';
  import { enc, router } from '../../../lib/router.svelte';
  import { tip } from '../../../lib/tip';
  import { groupsOf } from '../../health/broker/side';
  import type { PlaceProps } from '../screen';
  import type { Facts } from './facts';
  import { firstFull, placeOf, touched, type PlaceKind } from './placeTop';
  import { topologyKey } from './read.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    kind,
    name,
    map,
    facts,
    issues,
    all,
    loss,
    lost = false,
    kept,
  }: Pick<PlaceProps, 'cluster' | 'base' | 'at' | 'keep'> & {
    kind: PlaceKind;
    name: string;
    map: ClusterMap;
    facts: Facts;
    /** The problems of the cluster; those of the place are picked here. */
    issues: Issue[];
    /** Every topic touched, in place of the rest of the column. */
    all: boolean;
    /** « If it stops », drawn by who gives it, once the effect of a stop is read. */
    loss?: Snippet<[Exposure]>;
    /** The map could not be read again: no effect of a stop is kept beside it. */
    lost?: boolean;
    /** The effect of a stop already read, for the life of the page: the column goes away with the Activity and comes back. */
    kept: { stopped: { key: string; exposure: Exposure | null } | null };
  } = $props();

  const place = $derived(placeOf(facts, kind, name));
  const ids = $derived((place?.brokers ?? []).map((b) => b.id).sort((a, b) => a - b));

  // The effect of a stop and the groups are read again when the topology changes, not at every reading of the map.
  let exposure = $state.raw<Exposure | null>(null);
  let groups = $state.raw<(ReturnType<typeof groupsOf>) | null>(null);
  const subject = $derived(`${cluster}|${kind}|${name}|${at ?? ''}`);
  const topology = $derived(topologyKey(map));
  const stop = new Poll();
  const around = new Poll();
  $effect(() => {
    void subject;
    exposure = groups = null;
  });
  // An effect that could not be read is asked again with the next reading of the map.
  let again = $state(0);
  $effect(() => {
    void map;
    untrack(() => stop.status === 'failed' && again++);
  });
  $effect(() => {
    // Not the map itself: a change of the address reads it again, the same.
    void [subject, topology, again];
    if (at !== undefined) return;
    // A place that is off or holds nothing is not asked about, and keeps no earlier answer.
    if (idle) return void (exposure = null);
    return untrack(() => {
      const [c, scope, n, k] = [cluster, kind, name, `${subject}|${topology}`];
      if (kept.stopped?.key === k) return void (exposure = kept.stopped.exposure);
      stop.start(async (s) => {
        exposure = await api.exposure(c, scope, n, undefined, s).catch((e) => {
          if (!s.aborted) exposure = null;
          throw e;
        });
        kept.stopped = { key: k, exposure };
      }, false);
      return () => stop.stop();
    });
  });
  const key = $derived(ids.join(','));
  $effect(() => {
    const [c, broker, d] = [cluster, key, at];
    return untrack(() => {
      if (!broker) return;
      around.start(async (s) => {
        const board = await api.groupsBoard(c, { broker, at: d }, s);
        groups = groupsOf(board.rows, board.groups_partial);
      }, d === undefined);
      return () => around.stop();
    });
  });

  // The pace of the disks of a rack: live only; the page of a machine says it under its disks.
  let disks = $state.raw<DiskItem[]>([]);
  const trends = new Poll();
  $effect(() => {
    const [c, d, k] = [cluster, at, kind];
    disks = [];
    if (d !== undefined || k !== 'rack') return;
    return untrack(() => {
      trends.start(async (s) => void (disks = (await healthApi.disks(c, s)).items), false);
      return () => trends.stop();
    });
  });
  const full = $derived(place ? firstFull(place.brokers, disks) : undefined);

  const words = { t: (k: string, v?: Record<string, string | number>) => t(k as Key, v), tn: (k: string, n: number, v?: Record<string, string | number>) => tnk(k, n, v) };
  const points = $derived(placeIssues(issues, { scope: kind, name }, facts.brokers).own);
  const told = $derived(lost || at !== undefined ? null : exposure);
  const reached = $derived(told && touched(told, all));
  // A name that does not hold beside its count is cut in the middle, so that two of a family stay apart.
  let width = $state(0);
  const cut = (topic: string, value: string) => {
    if (!width) return topic;
    const family = getComputedStyle(document.documentElement).getPropertyValue('--font') || 'sans-serif';
    return fitMiddle(topic, width - textWidth(value, `600 13px ${family}`) - textWidth('↗', `13px ${family}`) - 34, `13px ${family}`);
  };
  // Nothing to lose on a place that is off or holds nothing: no « if it stops ».
  const idle = $derived(!place || place.brokers.every((b) => b.lost) || place.brokers.every((b) => !b.map.replicas));
</script>

<div class="aside" data-testid="board-aside">
  <h4 class="name">
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke-width="1.25" stroke-linejoin="round" stroke-linecap="round" aria-hidden="true">{@html pictos[kind === 'rack' ? 'rack' : 'host']}</svg>
    <span use:tip={name}>{kind === 'rack' ? t('pb.rack', { name }) : name}</span>
  </h4>
  {#if full}<p class="full" data-testid="board-full">{t('pb.place.fullOn', { id: full.id, day: full.day })}</p>{/if}
  {#if stop.status === 'failed'}<p class="muted">{t('pb.place.stopUnread')}</p>
  {:else if loss && told && !idle && !all}{@render loss(told)}{/if}
  {#if reached}
    <p class="head"><b>{all ? tnk('pb.place.touchedAll', reached.total, { n: `${count(reached.total)}${reached.cut ? '+' : ''}` }) : t('pb.place.touched')}</b><span>{t(`pb.place.what.${reached.what}`)}</span></p>
    <div class="box" data-ways bind:clientWidth={width}>
    <ul data-testid="board-touched">
      {#each reached.rows as r (r.name)}
        <li>
          <a data-way data-go href={keep(`${base}/t/${enc(r.name)}`)} use:tip={r.name}>
            <span class="t">{cut(r.name, t('pb.place.of', { n: count(r.hit), total: count(r.partitions) }))}</span>
            <i class:bad={reached.what !== 'short'}>{t('pb.place.of', { n: count(r.hit), total: count(r.partitions) })}</i>
            <span class="go" aria-hidden="true">↗</span>
            <span class="bar" style:width="{Math.max(3, (100 * r.partitions) / reached.most)}%"><span class:bad={reached.what !== 'short'} style:width="{(100 * r.hit) / r.partitions}%"></span></span>
          </a>
        </li>
      {/each}
    </ul>
    {#if reached.rest > 0 && !all}
      <button type="button" class="fold" data-testid="board-touched-more" onclick={() => router.set({ all: 'topics' })}>{tnk('pb.place.more', reached.rest, { n: count(reached.rest) })} ▾</button>
    {/if}
    </div>
    {#if reached.rest > 0 && all}
      <p class="muted">{tnk('pb.place.firstOnly', reached.rows.length, { n: count(reached.rows.length), total: count(reached.total) })}</p>
    {/if}
  {/if}
  {#if all}
    <button type="button" class="fold" data-testid="board-touched-back" onclick={() => router.set({ all: null })}>{t('pb.place.back')}</button>
  {:else}
    {#if around.status === 'failed'}
      <p class="muted">{t('pb.place.groupsUnread')}</p>
    {:else if groups?.total === 0}
      <p class="muted">{t(groups.partial ? 'bdesc.detail.groupsUnread' : 'pb.place.noGroups')}</p>
    {/if}
    <Around
      {cluster}
      target={{ kind, name, ids, hosts: place?.brokers.map((b) => b.machine) }}
      {keep}
      {at}
      titled
      testids={{ groupsTestid: 'board-groups' }}
      extra={[
        ...(kind === 'rack' && facts.racks.length > 1 ? [{ href: keep(base, { by: 'exchanges' }), testid: 'board-exchanges' }] : []),
        { href: keep(base), testid: 'board-to-map' },
        ...points.filter((p) => p.kind !== 'no_reader').map((p) => ({ href: keep(base, { focus: p.id }), name: issueTitle(p, at), testid: 'board-points', under: p.severity === 'severe' ? [{ text: t('pb.elsewhere.severe.one', { n: 1 }), tone: 'bad' as const }] : [] })),
      ]}
    />
  {/if}
</div>

<style>
  .aside {
    font-size: var(--t2);
  }
  p {
    margin: var(--s2) 0 0;
  }
  h4 {
    margin: 0 0 var(--s2);
    font-size: var(--t3);
  }
  .name {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .name span,
  .t {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .head {
    display: flex;
    flex-wrap: wrap;
    justify-content: space-between;
    gap: 0 var(--s2);
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
  }
  .box .fold {
    width: 100%;
    padding: 0 var(--s2);
    border-top: 1px solid var(--border);
    text-align: left;
  }
  .box {
    margin: var(--s2) 0 0;
    padding: 0;
    list-style: none;
    border: 1px solid var(--border-strong);
    border-radius: var(--r1);
    background: var(--surface);
    overflow: hidden;
  }
  li + li {
    border-top: 1px solid var(--border);
  }
  li a {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto;
    align-items: center;
    gap: 0 var(--s2);
    min-height: 28px;
    padding: 0 var(--s2);
    color: var(--text);
    text-decoration: none;
  }
  li a:hover {
    background: var(--accent-soft);
  }
  i {
    font-style: normal;
    font-weight: 600;
  }
  i.bad {
    color: var(--bad-ink);
  }
  .go {
    color: var(--muted);
  }
  .bar {
    grid-column: 1 / -1;
    height: 3px;
    background: var(--border);
  }
  .bar span {
    display: block;
    height: 100%;
    background: color-mix(in srgb, var(--muted) 45%, var(--surface));
  }
  .bar span.bad {
    background: var(--bad);
  }
  @media (max-width: 800px) {
    li a {
      min-height: 44px;
    }
  }
  .full {
    color: var(--warn-ink);
  }
  .head b,
  .head span {
    white-space: nowrap;
  }
  .fold {
    display: block;
    min-height: 28px;
    padding: 0;
    border: 0;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-family: var(--font);
    font-size: var(--t2);
    cursor: pointer;
  }
</style>
