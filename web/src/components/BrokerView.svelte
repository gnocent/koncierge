<script lang="ts">
  // The zoom on a broker: what it holds, tile by tile, its disks and its
  // configuration, at the date of the band.
  import { tick, untrack } from 'svelte';
  import { closed } from '../lib/actions';
  import { api, type ActionBody, type BrokerDetail, type ClusterMap, type Exposure, type Replica } from '../lib/api';
  import type { Health } from '../lib/brokerHealth.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { duration, num, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { brokerState, type Say } from '../lib/physique/state';
  import type { Etat } from '../lib/frame.svelte';
  import Summary from '../pages/broker/Summary.svelte';
  import Head from '../pages/broker/Head.svelte';
  import Description from '../pages/broker/Description.svelte';
  import Replicas from '../pages/broker/Replicas.svelte';
  import HealthPane from '../pages/broker/Health.svelte';
  import RestartsPane from '../pages/broker/Restarts.svelte';
  import SettingsPane from '../pages/broker/Settings.svelte';
  import ActivityPane from '../pages/broker/Activity.svelte';
  import { brokerDisk } from '../lib/limits';
  import { Poll } from '../lib/poll.svelte';
  import { BrokerData } from '../lib/brokerData.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import ObjectActs from './ObjectActs.svelte';
  import ActionBar, { type ActionItem } from './frame/ActionBar.svelte';
  import PanelTabs from './frame/PanelTabs.svelte';
  import { keep } from '../lib/links';
  import Screen from './frame/Screen.svelte';
  import type { Snippet } from 'svelte';
  import { brokerPhoto } from '../lib/photoObjects';
  import { photoSay } from '../lib/photoSay';
  import { pageMarks } from '../lib/marksRead.svelte';
  import CurveIcon from './CurveIcon.svelte';
  import Icon from './Icon.svelte';
  import Info from './Info.svelte';
  import PlacementAction from './PlacementAction.svelte';

  let {
    cluster,
    id,
    at,
    exposure,
    health = null,
    map = null,
    onsim,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    id: number;
    at: number | undefined;
    exposure: Exposure | null;
    /** The figures of the brokers of the cluster, read by the page: the throughput, the CPU and the RAM of this one. */
    health?: Health | null;
    /** The map of the cluster, read by the page: the neighbours of the broker on the Résumé. */
    map?: ClusterMap | null;
    onsim: () => void;
    /** The line of the table of the tree, the levels above the broker and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; href: string; type?: string }[];
    banners?: Snippet;
  } = $props();

  /** From this length of silence, the banner adds how long it has lasted (ms). */
  const MUTE_LONG = 3_600_000;

  /** The objective of filling of the cluster (alerts.disk_target): the gauge and the curve of the disk say it. */
  const diskLimits = $derived(brokerDisk(clusters.diskTarget(cluster)));
  const poll = new Poll();
  // Only the window itself: choosing a partition or a comparison in the address must not read again.
  const win = $derived(router.query.get('win'));
  let broker = $state.raw<BrokerDetail | null>(null);

  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      if (broker && broker.id !== b) broker = null;
      poll.start(async (signal) => {
        const r = await api.broker(c, b, d, signal);
        if (!signal.aborted) broker = r;
      }, d === undefined);
    });
    return () => poll.stop();
  });

  // The readings of the band and of the thread: built once, outside any pane, so that changing pane reads nothing again.
  const data = new BrokerData({
    get cluster() { return cluster; }, get id() { return id; }, get broker() { return broker; }, get win() { return win; },
    get at() { return at; }, get map() { return map; }, get health() { return health; }, get diskThreshold() { return diskLimits.warn; },
  });

  const replicas = $derived<Replica[]>(broker?.items ?? []);
  const moving = $derived(replicas.filter((r) => r.moving).length);
  const used = $derived(broker && broker.disk_total > 0 ? 1 - broker.disk_usable / broker.disk_total : null);
  const simLost = $derived(!!exposure?.brokers.includes(id));
  // Set aside by the collection: the figures below are the last it heard.
  const stale = $derived(!!broker?.stale_since && !broker.lost);
  // What a silent broker says of itself (the state and the advice of the screen): since when, for how long once it is long, and the date of the values.
  const silent = $derived.by(() => {
    const since = broker?.stale_since;
    if (!stale || !since) return undefined;
    // The length of the silence is told once it is long, when the time of day alone no longer shows it at a glance.
    const lasted = (at ?? Date.now()) - since;
    return {
      since: timeOfDay(since, true),
      age: lasted >= MUTE_LONG ? t('phys.broker.sum.muteAge', { d: duration(lasted) }) : '',
      values: broker?.values_at ? t('phys.broker.sum.muteValues', { values: timeOfDay(broker.values_at, true) }) : '',
    };
  });
  const say: Say = (key, params, n) => {
    const v = Object.fromEntries(Object.entries(params ?? {}).map(([k, x]) => [k, typeof x === 'number' ? num(x) : x]));
    return n === undefined ? t(key as Key, v) : tn(key as Parameters<typeof tn>[0], n, v);
  };
  // The state of the broker (the pill) and what to do about it (« Que faire ? »): isolated, lost, stale, silent. `past` stays false: the server says at the
  // date asked whether the broker was silent then (`stale_since`), so a past date shows it too.
  const etat = $derived.by<Etat | undefined>(() => {
    if (!broker) return undefined;
    const state = brokerState(
      { past: false, fenced: !!broker.fenced, lost: !!broker.lost, stale: stale && broker.stale_since ? { at: timeOfDay(broker.stale_since) } : undefined, mute: silent },
      say,
    );
    // The isolated broker keeps the icon of its v33 flag, after its sentence.
    return { ...state, conseils: state.conseils?.map((c) => (c.texteTestid === 'broker-fenced' ? { ...c, suite: fencedIcon } : c)) };
  });
  const shut = $derived(closed(cluster, at));
  let acting = $state<'drain' | 'move' | 'leaders' | null>(null);
  // The question « prêt à redémarrer ? » of this broker, and the brokers whose leaders it proposes to take away.
  // `asked` counts the asks: each one opens the Redémarrages pane and gives the focus to the answer; 0 is « not asked », no focus at the arrival.
  let asked = $state(0);
  let awayFrom = $state<number[]>([]);
  // A plan of the assistant on this broker: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  // Another broker: the form and the answer of the first do not follow.
  let seen = untrack(() => `${cluster}|${id}`);
  $effect(() => {
    const now = `${cluster}|${id}`;
    if (now === seen) return;
    seen = now;
    [acting, asked, awayFrom, initial] = [null, 0, [], undefined];
  });
  // The form is only there while the gesture is open (a past date, a closed cluster, a reader: closed): it falls when the guard does.
  $effect(() => {
    if (shut !== null) [acting, awayFrom, initial] = [null, [], undefined];
  });
  // The form of the removal is opened by the answer of the Redémarrages pane: the pane left, the answer that justified it is no longer followed, the form goes.
  $effect(() => {
    if (tab !== 'restarts' && untrack(() => acting) === 'leaders') [acting, awayFrom] = [null, []];
  });
  // One write form at a time on the sheet: a gesture of the bar opening closes « Rendre » of the Redémarrages pane (and the other way round, by `onundo`).
  let undone = $state(0);
  $effect(() => {
    if (acting) {
      void awayFrom;
      untrack(() => undone++);
    }
  });
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (shut !== null) return false;
      const mine = (kind === 'placement.drain' && body.broker === id) || (kind === 'placement.move' && !body.topic && !!body.from?.includes(id));
      if (!mine) return false;
      initial = body;
      acting = kind === 'placement.drain' ? 'drain' : 'move';
      return true;
    },
    // `shut` says « reader » or « readonly » until the clusters are read: the plan is offered once, so it waits for them.
    () => clusters.loaded,
  );

  let noteHost = $state<HTMLElement>();
  // The form of the removal of the leaders opens above the panes, where the answer that asked for it may be out of the window: it is brought in view and takes the
  // focus on its container, never on a button that writes.
  let formHost = $state<HTMLElement>();
  $effect(() => {
    if (acting !== 'leaders') return;
    void awayFrom;
    tick().then(() => {
      formHost?.focus({ preventScroll: true });
      formHost?.scrollIntoView({ block: 'nearest' });
    });
  });
  /** The detail of the node clicked in the flow of the summary: the column on the right opens on it, « Que faire ? » folds. */
  let side = $state.raw<Snippet | undefined>(undefined);
  const marks = pageMarks(() => ({ cluster, kind: 'broker', name: String(id), at, win, on: true }));

  const toggleAct = (kind: 'move' | 'drain') => () => {
    initial = undefined;
    acting = acting === kind ? null : kind;
  };
  // The six panes of the broker (lot P2, decision 1 of the plan): `tab` names the pane, without it the Description (the Activity is `tab=summary`).
  const PANES = ['description', 'summary', 'replicas', 'health', 'restarts', 'config', 'activity'] as const;
  // A link that frames a partition (`focus=`, from the leader of a partition of a topic) lands on the Replicas pane, where the frame is drawn.
  const tab = $derived((PANES as readonly string[]).includes(router.query.get('tab') ?? '') ? router.query.get('tab')! : router.query.get('focus') ? 'replicas' : 'description');
  // The detail on the right belongs to the pane that drew it: another pane starts without one, « Que faire ? » is open again.
  $effect(() => {
    void tab;
    untrack(() => (side = undefined));
  });
  const paneHref = (v: (typeof PANES)[number]) =>
    keep(`/c/${enc(cluster)}/b/${id}`, {
      tab: v === 'description' ? undefined : v,
      dir: at === undefined ? (router.query.get('dir') ?? undefined) : undefined,
      // The marks of the curves are the ones of Santé and of Activité: they go with those panes only.
      marks: v === 'health' || v === 'activity' || v === 'summary' ? (router.query.get('marks') ?? undefined) : undefined,
    });
  // A gesture asked from here or by a plan opens the pane whose block carries it: the removal of the leaders is the question of the restarts.
  const ask = () => {
    if (tab !== 'restarts') router.set({ tab: 'restarts' });
    asked += 1;
  };
  // The bar is the same on every pane. « Ready to restart? » is the main action (it only asks); the three gestures that write on the cluster stand after the
  // separator, in red; they always stand in place, and when the cluster is closed to actions, the account only reads or the date is past they are closed, with the reason in the bubble.
  const why = $derived(shut === 'past' ? t('action.past') : shut === 'reader' ? t('action.reader') : shut === 'readonly' ? t('action.readonly') : undefined);
  const items = $derived<ActionItem[]>(
    broker
      ? [
          ...(at === undefined ? [{ id: 'ready', libelle: t('ready.title'), primaire: true, presse: tab === 'restarts' && asked > 0, onclick: () => ask(), testid: 'broker-ready-action', icone: 'check' }] : []),
          { id: 'sim', libelle: t('sim.ask.broker', { name: broker.id }), onclick: onsim, testid: 'sim-this-broker', icone: 'bolt' },
          ...([
                {
                  id: 'leaders',
                  libelle: t('phys.broker.act.leaders'),
                  presse: acting === 'leaders' || (tab === 'restarts' && asked > 0),
                  onclick: () => {
                    initial = undefined;
                    ask();
                  },
                  testid: 'broker-leaders-action',
                  icone: 'crown',
                },
                { id: 'move', libelle: t('action.moveBroker'), presse: acting === 'move', onclick: toggleAct('move'), testid: 'broker-move-action', icone: 'move' },
                { id: 'drain', libelle: t('action.drain'), presse: acting === 'drain', onclick: toggleAct('drain'), testid: 'broker-drain-action', icone: 'out' },
              ] satisfies ActionItem[]).map((i) => ({ ...i, danger: true, ferme: why })),
        ]
      : [],
  );
</script>

{#snippet fencedIcon()}<span use:tip={t('map.tileFenced')}><CurveIcon name="fence" size={14} testid="broker-fenced-icon" /></span>{/snippet}

{#snippet title()}
  <h1><Icon name="broker" size={20} /> {t('broker.title', { id: broker?.id ?? id })}</h1>
  {#if broker?.quorum_leader}<span class="badge">{t('broker.quorum')}</span>{:else if broker?.voter}<span class="badge">{t('broker.voter')}</span>{/if}
{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if at === undefined && broker}<ObjectActs {cluster} object={{ kind: 'broker', name: String(id) }} photo={() => brokerPhoto(broker!, cluster, photoSay, num)} host={noteHost} onposted={() => marks.read.reload()} />{/if}
    {#if shut === 'past'}
      <span class="muted past" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  </ActionBar>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: t(`phys.broker.pane.${v}` as Key), href: paneHref(v), testid: `broker-tab-${v}` }))} courant={tab} />
{/snippet}

<Screen id={screenId} {fil} {etat} titre={title} actions={broker ? bar : undefined} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !broker) ? undefined : panes} droite={side}>
{@render banners?.()}
{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="broker-unknown">{t('broker.unknown', { id })}</div>
{:else if poll.status === 'nodata' && !broker}
  <div class="banner warn">{t('panel.noData')}</div>
{:else if !broker}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  <div class="head">
    <span class="mono muted">{broker.host}:{broker.port}</span>
    {#if tab !== 'description'}<a data-go class="act" href={href(`/c/${enc(cluster)}/org`, { tab: 'groups', as: 'topology', side: 'brokers', pick: String(broker.id), at: router.query.get('at') })} data-testid="broker-to-topology" use:tip={t('broker.toTopologyTip')}><CurveIcon name="people" size={14} testid="broker-to-topology-icon" /> {t('broker.toTopology')}</a>{/if}
  </div>
  <div bind:this={noteHost} data-testid="note-host"></div>

  {#if acting && shut === null}
    <div bind:this={formHost} class="form-host" tabindex="-1" data-testid="broker-write-form">
    {#key `${acting}|${id}|${awayFrom.join()}`}
      <PlacementAction
        {cluster}
        kind={acting}
        broker={acting === 'leaders' ? undefined : id}
        away={acting === 'leaders' ? awayFrom : undefined}
        {initial}
        onclose={() => {
          acting = null;
          initial = undefined;
        }}
      />
    {/key}
    </div>
  {/if}

  <div data-testid="broker-head">
    <Head {broker} {id} {cluster} {at} {map} {health} {simLost} {stale} hrefOf={(pane) => paneHref(pane as (typeof PANES)[number])} {data} />
  </div>

  {#if tab === 'summary'}
  <Summary {broker} {id} {cluster} {at} {diskLimits} {data} />

  {:else if tab === 'description'}
    <Description {broker} {id} {cluster} {at} {map} {health} {used} {diskLimits} {stale} hrefOf={(pane) => paneHref(pane as (typeof PANES)[number])} {onsim} onside={(d) => (side = d)} />
  {:else if tab === 'replicas'}
    <Replicas {broker} {id} {cluster} {at} {replicas} {moving} {stale} onside={(d) => (side = d)} />
  {:else if tab === 'health'}
    <HealthPane {broker} {id} {cluster} {at} {win} {marks} {diskLimits} {health} {used} {stale} hrefOf={(pane) => paneHref(pane as (typeof PANES)[number])} />
  {:else if tab === 'restarts'}
    <RestartsPane
      {id}
      {cluster}
      {at}
      {asked}
      lost={!!broker.lost}
      silentSince={stale ? broker.stale_since : undefined}
      {undone}
      onundo={() => [acting, awayFrom, initial] = [null, [], undefined]}
      onaway={(ids) => {
        // null: the answer no longer offers it (another scope, another verdict): the form of the removal goes with it.
        if (!ids) {
          if (acting === 'leaders') [acting, awayFrom] = [null, []];
          return;
        }
        if (shut !== null) return;
        awayFrom = ids;
        initial = undefined;
        acting = 'leaders';
      }}
    />
  {:else if tab === 'config'}
    <SettingsPane {broker} {id} {cluster} {at} />
  {:else}
    <ActivityPane {id} {cluster} {at} {win} {marks} />
  {/if}
{/if}
</Screen>

<style>
  .form-host:focus {
    outline: none;
  }
  .head {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h1 {
    margin: 0;
  }
  .past {
    font-size: var(--t1);
  }
</style>
