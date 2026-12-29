<script lang="ts">
  // The zoom on a broker: what it holds, tile by tile, its disks and its
  // configuration, at the date of the band.
  import Absent from './Absent.svelte';
  import { absentState } from '../lib/absent';
  import { wholeSize } from '../pages/through/bands';
  import { tick, untrack } from 'svelte';
  import { closed } from '../lib/actions';
  import { api, type ActionBody, type BrokerDetail, type ClusterMap, type Exposure } from '../lib/api';
  import type { Health } from '../lib/brokerHealth.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { duration, num, sinceClock, timeOfDay } from '../lib/format';
  import { t, tn, type Key } from '../lib/i18n';
  import { brokerState, type Say } from '../lib/physique/state';
  import { objectEtat, unsaidBy, type AdviceGesture, type AdviceTarget } from '../lib/objectAdvice';
  import { prefs } from '../lib/prefs.svelte';
  import type { Etat } from '../lib/frame.svelte';
  import type { Way } from '../lib/ways';
  import Around from './frame/Around.svelte';
  import { again } from '../lib/again.svelte';
  import { activityUndo, replicasUndo, replicasZoom } from '../lib/zoomOn';
  import Through from '../pages/through/Through.svelte';
  import Description from '../pages/broker/Description.svelte';
  import Replicas from '../pages/broker/replicas/Replicas.svelte';
  import HealthPane from '../pages/health/broker/Broker.svelte';
  import { blindHead } from '../pages/health/served';
  import RestartsPane from '../pages/broker/restarts/Restarts.svelte';
  import SettingsPane from '../pages/broker/settings/Settings.svelte';
  import ActivityPane from '../pages/broker/past/Past.svelte';
  import { brokerDisk } from '../lib/limits';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';
  import ObjectActs from './ObjectActs.svelte';
  import PhotoButton from './compose/PhotoButton.svelte';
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

  // For the Health pane: when the broker was read, and the words of an old reading it reports.
  let brokerAt = $state(0);
  // What the Health and Replicas panes could not read again: the words of the pill.
  let unseen = $state.raw<{ words: string; old: boolean }>();
  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      if (broker && broker.id !== b) broker = null;
      poll.start(async (signal) => {
        const r = await api.broker(c, b, d, signal, false);
        if (!signal.aborted) [broker, brokerAt] = [r, Date.now()];
      }, d === undefined);
    });
    return () => poll.stop();
  });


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
  // What the reading says of a broker that is isolated, lost, stale or silent. `past` stays false: the server says at the date asked whether the broker was
  // silent then (`stale_since`), so a past date shows it too.
  const reading = $derived(
    broker
      ? brokerState(
          { past: false, level: broker.level, fenced: !!broker.fenced, lost: !!broker.lost, stale: stale && broker.stale_since ? { at: timeOfDay(broker.stale_since) } : undefined, mute: silent },
          say,
        )
      : undefined,
  );
  const shut = $derived(closed(cluster, at));
  let acting = $state<'drain' | 'move' | 'leaders' | 'rebalance' | null>(null);
  // The brokers whose leaders the Redémarrages pane proposes to take away.
  let awayFrom = $state<number[]>([]);
  // A plan of the assistant on this broker: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  // Another broker: the form and the answer of the first do not follow.
  let seen = untrack(() => `${cluster}|${id}`);
  $effect(() => {
    const now = `${cluster}|${id}`;
    if (now === seen) return;
    seen = now;
    [acting, awayFrom, initial] = [null, [], undefined];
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
  /** « Que faire ? » of the Replicas pane: it heads the column, before what the state of the broker advises. */
  let todo = $state.raw<Snippet | undefined>(undefined);
  /** « Exporter » of the Replicas pane, at the foot of the column. */
  let exporting = $state.raw<Snippet | undefined>(undefined);
  const myRack = $derived.by(() => {
    const found = map?.racks.find((r) => r.machines.some((m) => m.brokers.some((b) => b.id === id)));
    return found?.name ? { name: found.name, brokers: found.machines.flatMap((m) => m.brokers.map((b) => b.id)).sort((a, b) => a - b) } : undefined;
  });
  /** The ways of the pane to the other views of this broker, over the one to the map. */
  let out = $state.raw<Way[]>([]);
  const marks = pageMarks(() => ({ cluster, kind: 'broker', name: String(id), at, win, on: true }));

  // A gesture prepared by the Replicas pane: its form, filled.
  function prepare(body: ActionBody) {
    initial = body;
    acting = body.kind === 'placement.rebalance' ? 'rebalance' : body.kind === 'placement.drain' ? 'drain' : 'move';
  }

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
  // The Replicas pane holds in the window and heads its column with « Que faire ? ».
  const replicas = $derived(tab === 'replicas');
  // The Restarts pane does the same with its column, but scrolls with the page.
  // So does the Health pane, on its drawing.
  const healthDraws = $derived(tab === 'health' && !router.query.get('view'));
  const described = $derived(tab === 'description');
  // The views of Santé too: the box of the links stands under a column headed by « Que faire ? ».
  const headed = $derived(tab === 'summary' || described || replicas || tab === 'health' || tab === 'restarts' || tab === 'activity' || tab === 'config');
  // Escape and a click in the empty take the choice back, on every pane; only the Replicas are narrowed here (the Activity does
  // its own), and Escape widens them both.
  const { escape, outside } = again({ narrow: (q, lu) => (tab === 'replicas' ? replicasZoom(q, lu) : null), widen: (q) => (tab === 'replicas' ? replicasUndo(q) : tab === 'summary' ? activityUndo(q) : null) });
  // A row of a table and the scale of a frieze are not the empty.
  const onempty = (e: Event) => !(e.target as Element).closest('tr, [role="slider"]') && outside(e);
  const todoId = $derived(replicas ? 'broker-replicas-todo' : healthDraws ? 'broker-health-todo' : tab === 'activity' ? 'broker-past-todo' : tab === 'config' ? 'broker-config-todo' : 'broker-restarts-todo');
  const adviceHref = (to: AdviceTarget): string | undefined => {
    const base = `/c/${enc(cluster)}`;
    if (to.to === 'broker') return to.broker !== id ? keep(`${base}/b/${to.broker}`, { tab: 'health' }) : tab === 'health' ? undefined : paneHref('health');
    if (to.to === 'replicas') return tab === 'replicas' ? undefined : paneHref('replicas');
    if (to.to === 'topic') return keep(`${base}/t/${enc(to.topic)}`);
    if (to.to === 'config') return to.topic ? keep(`${base}/t/${enc(to.topic)}`, { tab: 'config' }) : undefined;
    if (to.to === 'group') return keep(`${base}/g/${enc(to.group)}`);
    if (to.to === 'members') return keep(`${base}/g/${enc(to.group)}`, { view: 'members' });
    if (to.to === 'connector') return keep(`${base}/connect/${enc(to.connect)}/${enc(to.connector)}`);
    if (to.to === 'map') return keep(base, { lu: `broker:${id}` });
    return to.to === 'brokers' ? keep(base) : undefined;
  };
  // What a gesture prepares, said on its button: the common « Préparer » does not name it.
  const objects = new WeakMap<() => void, Key>();
  const named = (run: () => void, key: Key) => (objects.set(run, key), run);
  const adviceGesture = (g: AdviceGesture) => {
    if (g.do === 'move') return named(() => prepare({ kind: 'placement.move', parts: [{ topic: g.topic, partitions: [g.partition] }], from: [g.from], brokers: [g.to] }), 'bdesc.act.move');
    // The broker alone receives: the others that hold something are kept out.
    if (g.do === 'give') {
      const others = map?.racks.flatMap((r) => r.machines.flatMap((m) => m.brokers)).filter((b) => b.id !== g.broker && !b.lost).map((b) => b.id);
      return others && named(() => prepare({ kind: 'placement.rebalance', avoid: others }), 'bdesc.act.rebalance');
    }
    // The leaders are elected for the whole cluster, from the map.
    return g.do === 'elect' ? () => router.go(keep(`/c/${enc(cluster)}`, { act: 'leaders' })) : undefined;
  };
  // The server judges the broker once for every pane: a pane adds its own line, the reading its banners.
  const said = $derived.by<Etat | undefined>(() => {
    if (!broker || !reading) return undefined;
    const own = headed && !described && todo ? [{ texte: '', texteTestid: todoId, suite: todo }] : [];
    // On the axis Write the pane says what to do about a write; the advice about the load of the broker is on the other axis.
    const notices = healthDraws && router.query.get('by') === 'write' && todo ? [] : unsaidBy(reading.conseils ?? [], broker.advice);
    const served = objectEtat(broker, 'broker', {
      href: adviceHref,
      gesture: shut === null ? adviceGesture : undefined,
      notices,
      own,
      tr: { t, tn, num, since: (ms) => sinceClock(ms, at ?? broker!.at), lang: prefs.lang },
    });
    // The isolated broker keeps the icon of its v33 flag.
    // On the axis Write only the advice of the pane stays: the one of the resources is said on the other axis.
    const only = healthDraws && router.query.get('by') === 'write' && todo;
    const conseils = (only ? served.conseils?.filter((c) => c.texteTestid === todoId) : served.conseils)?.map((c) => {
      const object = c.action && objects.get(c.action.run);
      const said = object ? { ...c, action: { ...c.action!, texte: t(object) } } : c;
      return c.texteTestid === 'broker-fenced' ? { ...said, suite: fencedIcon } : said;
    });
    return broker.state ? { ...served, conseils } : { ...served, niveau: reading.niveau, texte: reading.texte, conseils };
  });
  // A reading that is old or not whole says neither that the broker is well nor, once old, that there is nothing to do.
  const shown = $derived.by(() => {
    if (!(healthDraws || replicas) || !unseen || !said) return said;
    return blindHead(said, unseen.words, unseen.old ? t('csheet.side.stale') : undefined);
  });
  const paneHref = (v: (typeof PANES)[number]) =>
    keep(`/c/${enc(cluster)}/b/${id}`, {
      tab: v === 'description' ? undefined : v,
      dir: at === undefined ? (router.query.get('dir') ?? undefined) : undefined,
      // The marks of the curves are the ones of Santé and of Activité: they go with those panes only.
      marks: v === 'health' || v === 'activity' || v === 'summary' ? (router.query.get('marks') ?? undefined) : undefined,
    });
  // The bar is the same on every pane: the simulation, then the two gestures that write on the cluster, in red; they always stand in place, and when
  // the cluster is closed to actions, the account only reads or the date is past they are closed, with the reason in the bubble.
  const why = $derived(shut === 'past' ? t('action.past') : shut === 'reader' ? t('action.reader') : shut === 'readonly' ? t('action.readonly') : undefined);
  const items = $derived<ActionItem[]>(
    broker
      ? [
          { id: 'sim', libelle: t('phys.broker.act.sim'), onclick: onsim, testid: 'sim-this-broker', icone: 'bolt' },
          { id: 'move', libelle: t('action.moveBroker'), presse: acting === 'move', onclick: toggleAct('move'), testid: 'broker-move-action', icone: 'move', danger: true, ferme: why },
          { id: 'drain', libelle: t('phys.broker.act.drain'), presse: acting === 'drain', onclick: toggleAct('drain'), testid: 'broker-drain-action', icone: 'out', danger: true, ferme: why },
        ]
      : [],
  );
</script>

<svelte:window onkeydown={(e) => !router.query.get('sim') && escape(e)} />

{#snippet fencedIcon()}<span use:tip={t('map.tileFenced')}><CurveIcon name="fence" size={14} testid="broker-fenced-icon" /></span>{/snippet}

{#snippet title()}
  <h1><Icon name="broker" size={20} /> {t('broker.title', { id: broker?.id ?? id })}</h1>
  {#if broker?.quorum_leader}<span class="badge">{t('broker.quorum')}</span>{:else if broker?.voter}<span class="badge">{t('broker.voter')}</span>{/if}
{/snippet}

{#snippet acts()}
  {#if at === undefined && broker}
    <ObjectActs {cluster} object={{ kind: 'broker', name: String(id) }} photo={() => brokerPhoto(broker!, cluster, photoSay, num)} host={noteHost} onposted={() => marks.read.reload()} />
  {:else if broker}
    <PhotoButton photo={() => brokerPhoto(broker!, cluster, photoSay, num)} title={t('broker.title', { id })} object={{ cluster, name: String(id) }} testid="broker-photo" />
  {/if}
{/snippet}

<!-- Its photo and its note stand at the foot of the column on every pane, beside the export of the pane. -->
{#snippet foot()}{@render acts()}{@render exporting?.()}{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if shut === 'past'}
      <span class="muted past" data-testid="actions-past">{t('action.past')}</span>
    {/if}
  </ActionBar>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: t(`phys.broker.pane.${v}` as Key), href: paneHref(v), testid: `broker-tab-${v}` }))} courant={tab} />
{/snippet}

<Screen id={screenId} {fil} etat={poll.status === 'notfound' ? absentState(keep(`/c/${enc(cluster)}`)) : shown} conseilsEnTete={headed} tient={(described || replicas || healthDraws || tab === 'summary' || tab === 'activity' || tab === 'restarts' || tab === 'config') && !!broker} titre={title} actions={broker ? bar : undefined} volets={poll.status === 'notfound' || ((poll.status === 'nodata' || poll.status === 'failed') && !broker) ? undefined : panes} droite={side} pied={broker ? foot : undefined}>
  {#snippet liens()}
    {#if broker}<Around {cluster} target={{ kind: 'broker', ids: [id] }} {keep} {at} titled testids={{ groupsTestid: 'broker-to-topology', eventsTestid: tab === 'activity' ? 'broker-activity-events-link' : undefined }} extra={[...out.filter((w) => !/\/flow\?|tab=(replicas|health)/.test(w.href ?? '')), { href: keep(`/c/${enc(cluster)}`, { lu: `broker:${id}` }) }]} />{/if}
  {/snippet}
{@render banners?.()}
{#if poll.status === 'notfound'}
  <Absent testid="broker-unknown" live={t('absent.broker', { id })} past={t('broker.unknown', { id })} list={keep(`/c/${enc(cluster)}`)} />
{:else if poll.status === 'nodata' && !broker}
  <div class="banner warn">{t('panel.noData')}</div>
{:else if poll.status === 'failed' && !broker}
  <p class="err" role="alert">{t('common.error', { msg: poll.message })} <button type="button" class="act" onclick={() => poll.reload()}>{t('act.retry')}</button></p>
{:else if !broker}
  <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
{:else}
  <!-- The identity and the band belong to Description. -->
  <div bind:this={noteHost} data-testid="note-host"></div>

  {#if acting && shut === null}
    <div bind:this={formHost} class="form-host" tabindex="-1" data-testid="broker-write-form">
    {#key `${acting}|${id}|${awayFrom.join()}|${JSON.stringify(initial?.parts)}`}
      <PlacementAction
        {cluster}
        kind={acting}
        broker={acting === 'leaders' || acting === 'rebalance' || initial?.parts ? undefined : id}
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

  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div class="void" onclick={onempty}>
  {#if tab === 'summary'}
  <Through {cluster} scope="broker" name={String(id)} {at} {win} healthHref={paneHref('health')} broker={{ id, total: wholeSize(broker), lost: !!broker.lost, fenced: broker.fenced, mute: stale ? broker.stale_since : undefined, times: broker.state?.times, leaders: broker.leaders, outOfIsr: broker.out_of_isr, valuesAt: broker.values_at }} rack={myRack} limits={diskLimits} hrefOf={(pane, extra) => keep(`/c/${enc(cluster)}/b/${id}`, { tab: pane, ...extra })} onside={(d) => (side = d)} onfoot={(f) => (exporting = f)} onways={(w) => (out = w)} />

  {:else if tab === 'description'}
    <Description {broker} {id} {cluster} {at} {map} {simLost} hrefOf={(pane) => paneHref(pane as (typeof PANES)[number])} onside={(d) => (side = d)} onfoot={(f) => (exporting = f)} onways={(w) => (out = w)} />
  {:else if tab === 'replicas'}
    <Replicas {broker} {id} {cluster} {at} {win} {stale} onblind={(b) => (unseen = b)} onside={(d) => (side = d)} onadvice={(a) => (todo = a)} onfoot={(f) => (exporting = f)} onmove={shut === null ? prepare : undefined} onways={(w) => (out = w)} />
  {:else if tab === 'health'}
    <HealthPane {broker} {id} {cluster} {at} {win} {diskLimits} hrefOf={(pane) => paneHref(pane as (typeof PANES)[number])} onside={(d) => (side = d)} onadvice={(a) => (todo = a)} onfoot={(f) => (exporting = f)} outer={poll.status === 'failed' ? brokerAt : undefined} onblind={(b) => (unseen = b)} onretry={() => poll.reload()} onways={(w) => (out = w)} />
  {:else if tab === 'restarts'}
    <RestartsPane
      {broker}
      {id}
      {cluster}
      {at}
      lost={!!broker.lost}
      silentSince={stale ? broker.stale_since : undefined}
      {undone}
      onside={(d) => (side = d)}
      onadvice={(a) => (todo = a)}
      onfoot={(f) => (exporting = f)}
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
    <SettingsPane {id} {cluster} {at} {map} onside={(d) => (side = d)} onadvice={(a) => (todo = a)} onfoot={(f) => (exporting = f)} />
  {:else}
    <ActivityPane {broker} {id} {cluster} {at} {win} hrefOf={(pane) => paneHref(pane as (typeof PANES)[number])} onside={(d) => (side = d)} onadvice={(a) => (todo = a)} onfoot={(f) => (exporting = f)} onways={(w) => (out = w)} />
  {/if}
  </div>
{/if}
</Screen>

<style>
  .void {
    display: contents;
  }
  .form-host:focus {
    outline: none;
  }
  h1 {
    margin: 0;
  }
  .past {
    font-size: var(--t1);
  }
</style>
