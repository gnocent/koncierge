<script lang="ts">
  import { menuOuvert } from '../lib/menu';
  // The home of a cluster, racks and brokers (v34, lot P1, step a2), and the zoom on a rack or a machine. Not routed yet (a4): the script is
  // that of the overview in `Cluster.svelte`, the map is `ClusterMap` as it is. The gestures, the band, the issues and the layers come after.
  import { untrack, type Snippet } from 'svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import BrokerSheet from '../components/physique/BrokerSheet.svelte';
  import BrokersTable, { type Col } from '../components/physique/BrokersTable.svelte';
  import ClusterMap from '../components/ClusterMap.svelte';
  import AgentMetrics from '../components/AgentMetrics.svelte';
  import BrokerEvolution from '../components/BrokerEvolution.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Icon from '../components/Icon.svelte';
  import IssuesPanel from '../components/IssuesPanel.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import RackFlow from '../components/physique/RackFlow.svelte';
  import RackRibbons from '../components/physique/RackRibbons.svelte';
  import SimPanel from '../components/SimPanel.svelte';
  import ZoomGroups from '../components/ZoomGroups.svelte';
  import PlacementAction from '../components/PlacementAction.svelte';
  import { closed } from '../lib/actions';
  import { api, type ActionBody, type Exposure, type Flow, type MapBroker, type ObjectLevel, type Scope } from '../lib/api';
  import { BrokerHealth, layoutKey } from '../lib/brokerHealth.svelte';
  import { clusters } from '../lib/clusters.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import { dateTime } from '../lib/format';
import { levelOf } from '../lib/level';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import { ageText, originBubble } from '../lib/healthText';
  import { t, tnk, type Key } from '../lib/i18n';
  import { BAND_KEYS, bandSource, sumSeries, type BandKey, type BandSerie } from '../lib/physique/bandSeries';
  import { periodColumns } from '../lib/period';
  import { PlaceData } from '../lib/placeData.svelte';
  import { placeBrokers, type PlaceRef } from '../lib/placeFil';
  import { diskRows, lossModel, machineRows } from '../lib/placeDesc';
  import { placeIssues, placeState } from '../lib/placeState';
  import Identity from './place/Identity.svelte';
  import DescLoss from './place/DescLoss.svelte';
  import DescMachines from './place/DescMachines.svelte';
  import DescDisks from './place/DescDisks.svelte';
  import PlaceBand from './place/FilBand.svelte';
  import PlaceFil from './place/Fil.svelte';
  import FilDisk from './place/FilDisk.svelte';
  import FilResources from './place/FilResources.svelte';
  import { homeState } from '../lib/physique/state';
  import { rackFlowColumns, type RackBroker } from '../lib/physique/flow';
  import { layerIdOf, layersOf } from '../lib/physique/layers';
  import { mapFocus } from '../lib/issues';
  import { link } from '../lib/links';
  import { preparedPlan } from '../lib/plan.svelte';
  import { loadOverview, overviewBlocks, type OverviewData } from '../lib/overviewSummary';
  import { Poll } from '../lib/poll.svelte';
  import { eachBroker, formatSim, parseSim, Reading } from '../lib/reading.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { tip } from '../lib/tip';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    view = 'cluster',
    rack,
    machine,
    fil,
    banners,
    onreading,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The route: the overview, or the zoom on a rack or a machine. */
    view?: 'cluster' | 'rack' | 'machine';
    rack?: string;
    machine?: string;
    /** The levels above the screen and the banners of the cluster: the page gives them. */
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
    /** Gives the reading of the page to the frame (banners, replay window, crumbs); `null` when the page goes. */
    onreading?: (r: Reading | null) => void;
  } = $props();

  const reading = new Reading();
  // The figures of the cards of the brokers: the map, and the bytes that `/brokers` adds, read once a minute.
  const health = new BrokerHealth(() => reading.map, () => clusters.diskTarget());
  // A reply to the replay of the parent: it waits for this reading too.
  $effect(() => register(reading.poll));
  $effect(() => {
    onreading?.(reading);
    return () => onreading?.(null);
  });

  // What the last action said belongs to the cluster it was done on (the lines of `Cluster.svelte` 107-118).
  const here = $derived(cluster);
  $effect(() => {
    void here;
    return () => {
      acting = null;
      // Racks stays mounted from one cluster to the next: a form filled by the assistant and the row of the simulation are of the cluster left.
      initial = undefined;
      picking = false;
      // A refresh asked on one cluster says nothing of the next one.
      refreshed = null;
      refreshing = false;
    };
  });

  const focusId = $derived(router.query.get('focus'));
  const simParam = $derived(router.query.get('sim'));
  const sim = $derived(parseSim(simParam));
  const info = $derived(clusters.byId(cluster));
  $effect(() => {
    const [c, d, s] = [cluster, at, parseSim(simParam)];
    return untrack(() => reading.watch(c, d, s));
  });

  // The overview shows the map, or the brokers over the period of the band: `map=evolution` in the address .
  const evolution = $derived(router.query.get('map') === 'evolution');
  /** The view « Flux » (S-4): `map=flow`. */
  const flowTab = $derived(router.query.get('map') === 'flow');
  /** The view « Tableau » (a21, rule 12, always the last): `map=table`; its sort is in the address (`sort`, `dir=desc`). */
  const tableTab = $derived(router.query.get('map') === 'table');
  const COLS: Col[] = ['id', 'rack', 'machine', 'state', 'disk', 'in', 'out', 'leaders'];
  const tableSort = $derived<Col>(COLS.find((c) => c === router.query.get('sort')) ?? 'id');
  const tableDesc = $derived(router.query.get('dir') === 'desc');
  const sortTable = (col: Col) => router.set(col === tableSort ? { dir: tableDesc ? null : 'desc' } : { sort: col, dir: null });
  const mapped = $derived(!!reading.map);
  const hasAgents = $derived(!!info?.agents);
  const layout = $derived(layoutKey(reading.map));
  // The cards are not drawn while the view Évolution is: nothing is read for them then.
  const cardsShown = $derived(mapped && !(view === 'cluster' && evolution));
  // The flow of the physical view with its replication links (a19), read from the collection through the API of the flow, never from the cluster.
  // It is read only when something shows it: the view « Flux », or the ribbons of the map once its layer « Réplication » is chosen (no heavy request otherwise).
  let physFlow = $state.raw<Flow | null>(null);
  let physFlowOf = '';
  const flowPoll = new Poll();
  $effect(() => {
    const [c, d, wanted] = [cluster, at, flowWanted];
    if (!wanted) {
      untrack(() => flowPoll.stop());
      return;
    }
    untrack(() => {
      if (physFlowOf !== `${c}|${d ?? ''}`) physFlow = null;
      physFlowOf = `${c}|${d ?? ''}`;
      flowPoll.start(async (signal) => void (physFlow = await api.flow(c, { view: 'physical', replication: '1' }, d, signal)), d === undefined);
    });
    return () => untrack(() => flowPoll.stop());
  });
  const mapBrokers = $derived.by(() => {
    const out: RackBroker[] = [];
    if (reading.map) eachBroker(reading.map, (b, _m, r) => void out.push({ id: b.id, rack: r }));
    return out;
  });
  const flowCols = $derived(rackFlowColumns(physFlow, mapBrokers));
  let flowCalque = $state<'flow' | 'replication'>('flow');
  // At a date in the past each image of a replay asks for another: the readings wait for it to stop for a moment.
  const SETTLE_MS = 300;
  $effect(() => {
    const [c, d, agents] = [cluster, at, hasAgents];
    void layout;
    if (!cardsShown) {
      untrack(() => health.stop());
      return;
    }
    const timer = setTimeout(() => untrack(() => health.start(c, d, agents)), d === undefined ? 0 : SETTLE_MS);
    return () => clearTimeout(timer);
  });
  $effect(() => () => health.stop());

  // What the band and the layers will read (a3): the blocks that the map does not hold, once a minute (and once at a past date).
  let overview = $state.raw<OverviewData | null>(null);
  const overviewPoll = new Poll();
  let overviewOf = '';
  $effect(() => {
    const [c, d] = [cluster, at];
    if (view !== 'cluster') {
      untrack(() => overviewPoll.stop());
      return;
    }
    const timer = setTimeout(
      () =>
        untrack(() => {
          if (overviewOf !== c) overview = null;
          overviewOf = c;
          overviewPoll.start(
            async (signal) => {
              const r = await loadOverview(c, d, signal);
              if (!signal.aborted) overview = r;
            },
            d === undefined,
            60_000,
          );
        }),
      d === undefined ? 0 : SETTLE_MS,
    );
    return () => clearTimeout(timer);
  });
  $effect(() => () => overviewPoll.stop());

  // The micro-curves of the band (produced, read, storage): the series of the brokers over the period of the band, summed (`bandSeries`), once a minute.
  // They come after the values: the band is drawn from the map and the overview, the curves are added when they arrive.
  let bandCurves = $state.raw<Partial<Record<BandKey, BandSerie>>>({});
  let bandCurvesOf = '';
  const curvePoll = new Poll();
  $effect(() => {
    const [c, d, w] = [cluster, at, router.query.get('win')];
    void layout;
    if (view !== 'cluster') {
      untrack(() => curvePoll.stop());
      return;
    }
    const timer = setTimeout(
      () =>
        untrack(() => {
          const kind = `${c}|${w}`;
          if (bandCurvesOf !== kind) bandCurves = {};
          bandCurvesOf = kind;
          curvePoll.start(
            async (signal) => {
              const map = reading.map;
              if (!map) return;
              const ids: number[] = [];
              eachBroker(map, (b) => void ids.push(b.id));
              const { cols, step } = periodColumns(w);
              const to = d ?? Date.now();
              const out: Partial<Record<BandKey, BandSerie>> = {};
              await Promise.all(
                BAND_KEYS.map(async (q) => {
                  const kindOf = bandSource(q, 0).kind;
                  const keys = ids.map((id) => bandSource(q, id).key);
                  const rows: (number | null)[][] = [];
                  let from = to / 1000 - cols * step;
                  for (let i = 0; i < keys.length; i += 200) {
                    const g = await api.grid(c, kindOf, { keys: keys.slice(i, i + 200) }, to - cols * step * 1000, to, cols, d, signal).catch(() => null);
                    if (!g) continue;
                    from = g.from;
                    for (const r of g.rows) rows.push(r.cells);
                  }
                  const serie = sumSeries(rows, from, step);
                  if (serie) out[q] = serie;
                }),
              );
              if (!signal.aborted) bandCurves = out;
            },
            d === undefined,
            60_000,
          );
        }),
      d === undefined ? 1000 : SETTLE_MS,
    );
    return () => clearTimeout(timer);
  });
  $effect(() => () => curvePoll.stop());

  const issue = $derived(reading.issues?.items?.find((i) => i.id === focusId));
  const focus = $derived(issue && reading.map ? mapFocus(issue.focus, reading.map) : null);
  const simLost = $derived(reading.exposure ? new Set(reading.exposure.brokers) : null);
  // Since when each broker that is out of the layout has been: the problem that holds it (the broker, its machine or its rack lost).
  const offlineSince = $derived.by(() => {
    const out = new Map<number, number>();
    const map = reading.map;
    if (!map) return out;
    for (const i of reading.issues?.items ?? []) {
      if (!['broker_lost', 'machine_lost', 'rack_lost'].includes(i.kind) || !i.since) continue;
      const named = new Set(i.focus.brokers ?? []);
      eachBroker(map, (b, m, r) => {
        if (b.lost && (named.has(b.id) || m === i.focus.machine || r === i.focus.rack) && !out.has(b.id)) out.set(b.id, i.since as number);
      });
    }
    return out;
  });

  // --- the gestures of the overview: the lines of `Cluster.svelte` 243-266, 285-286, 319-322, 449-474, 536-545, 711-723 ---------
  const shut = $derived(closed(cluster, at));
  let acting = $state<'rebalance' | 'leaders' | null>(null);
  // A plan of the assistant on the whole cluster: its form, filled.
  let initial = $state<ActionBody | undefined>(undefined);
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (view !== 'cluster' || !(kind === 'placement.rebalance' || (kind === 'placement.leaders' && !body.topic))) return false;
      initial = body;
      acting = kind === 'placement.rebalance' ? 'rebalance' : 'leaders';
      return true;
    },
  );

  // A link of the home screen or of a problem (leaders_not_preferred) opens the election of the preferred leaders. The address is
  // consumed: it is taken out of it once the form is open, so that closing the form, or the end of the election, does not open it again.
  $effect(() => {
    if (view === 'cluster' && router.query.get('act') === 'leaders') {
      untrack(() => {
        // The address is consumed either way; at a past date the form does not open: kept behind the date, it would come up by itself on the
        // way back to the present. (A reader and a closed cluster never see the form: `shut`, which is not known yet when the page loads.)
        if (at === undefined) acting = 'leaders';
        router.set({ act: null });
      });
    }
  });

  // The map as the screen has it: the answer of the API, whole, for the date of the view.
  const exportMap = (_as: Format, when: number) => snapshotJob({ cluster, view: 'map', at: when, filters: {}, format: 'json', items: () => reading.map });

  const toggle = (kind: 'rebalance' | 'leaders') => () => {
    initial = undefined;
    acting = acting === kind ? null : kind;
  };

  // How fresh the configurations are.
  const configState = $derived(reading.map?.config?.at ? reading.map.config : null);
  let refreshing = $state(false);
  let refreshed = $state<number | null>(null);
  async function refreshConfigs() {
    refreshing = true;
    const r = await api.refresh(cluster).catch(() => null);
    if (r) refreshed = r.at;
    refreshing = false;
  }
  // The state of the home (VP-7, VP-11, SO-15): the verdict of the list of problems, the age of the reading and its rhythm, and the origin of the data
  // when it is not normal (the cells of the health of Koncierge that are late or partial; none at a past date).
  const sourceCells = $derived(at === undefined ? (konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets' || x.source === 'agents') && (x.level === 'warn' || x.level === 'bad')) ?? []) : []);
  const etat = $derived.by(() => {
    const status = reading.poll.status;
    const empty = status === 'nodata';
    const first = status === 'waiting';
    const ready = !!reading.map && !!reading.issues;
    if (!empty && !first && !ready) return undefined;
    const items = reading.issues?.items ?? [];
    const late = sourceCells.filter((c) => c.source !== 'agents' && c.state === 'late' && c.age_ms > 0);
    const e = homeState(
      {
        past: at !== undefined,
        empty,
        first,
        bad: items.filter((i) => i.severity === 'severe').length,
        warn: items.filter((i) => i.severity === 'warn').length,
        stale: late.length ? { age: ageText(Math.max(...late.map((c) => c.age_ms))) } : undefined,
        mute: [...new Set(sourceCells.flatMap((c) => c.muted ?? []))].sort((a, b) => a - b),
        brokers: reading.map?.counts.brokers ?? 0,
        agents: sourceCells.some((c) => c.source === 'agents'),
      },
      (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)),
    );
    // The pieces of advice that come from a source lead to the cell of their own source on the health page, and carry the bubble of the v33 icon.
    const cl = konciergeHealth.data?.clusters.find((c) => c.id === cluster);
    const bulle = cl ? originBubble(cl.cells.filter((c) => c.level === 'warn' || c.level === 'bad').map((cell) => ({ cl, cell }))) : undefined;
    const cellOf: Record<string, (typeof sourceCells)[number] | undefined> = {
      'phys-home-stale': late[0],
      'phys-home-mute': sourceCells.find((c) => c.muted?.length),
      'phys-home-agents': sourceCells.find((c) => c.source === 'agents'),
    };
    let linked = 0;
    for (const c of e.conseils ?? []) {
      if (!c.texteTestid || !(c.texteTestid in cellOf)) continue;
      const cell = cellOf[c.texteTestid] ?? sourceCells[0];
      if (!cell) continue;
      // The first link keeps the `data-testid` of the v34 a7; the next ones carry the name of their source.
      Object.assign(c, { bulle, href: href('/koncierge/health', { cluster, source: cell.source }), lien: t('phys.home.advice.originLink'), testid: linked++ ? `phys-home-origin-link-${cell.source}` : 'phys-home-origin-link' });
    }
    // The age of the reading of the configurations and its rhythm, when they are known.
    if (configState && !empty) {
      const readAt = t('config.readAt', { date: dateTime(refreshed ?? configState.at) });
      e.conseils?.push({ texte: `${readAt} · ${t('config.pace', { every: span(configState.every_ms), advice: span(configState.advice_ms) })}`, texteTestid: 'phys-home-read' });
    }
    // A rack or a machine that exists says its own state (the worst problem that touches it), not the verdict of the cluster; the first reading,
    // the empty collection, the silent source and the late reading keep what the home says.
    if (placeRef && ready && !empty && !first && !late.length && e.niveau !== 'mute' && reading.map) {
      const mine = placeIssues(items, placeRef, placeBrokers(reading.map)).own;
      const { niveau, texte, court } = placeState({ scope: placeRef.scope, lost: zoom?.lost ?? false, own: mine, level: zoom?.level }, (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)));
      Object.assign(e, { niveau, texte, court });
    }
    return e;
  });
  const mapShown = $derived(reading.poll.status !== 'nodata' && !!reading.map && !!reading.issues);
  // « Simuler une perte »: the bar opens a row of blocks, one for each broker that is up (the racks and the machines have their button on the map).
  let picking = $state(false);
  $effect(() => {
    if (sim) picking = false;
  });
  const upBrokers = $derived.by(() => {
    const out: number[] = [];
    if (reading.map) eachBroker(reading.map, (b) => void (!b.lost && out.push(b.id)));
    return out;
  });
  const overviewItems = $derived<ActionItem[]>([
    ...(mapShown && !sim
      ? [{ id: 'sim-open', libelle: t('phys.home.sim.open'), presse: picking, onclick: () => (picking = !picking), testid: 'sim-open', icone: 'bolt' }]
      : []),
    ...(shut === null
      ? [
          { id: 'rebalance', libelle: t('action.rebalance'), presse: acting === 'rebalance', onclick: toggle('rebalance'), testid: 'cluster-rebalance-action', icone: 'move' },
          { id: 'leaders', libelle: t('action.leaders'), presse: acting === 'leaders', onclick: toggle('leaders'), testid: 'cluster-leaders-action', icone: 'user' },
        ]
      : []),
  ]);
  // A later reading says the same or better.
  $effect(() => {
    if (refreshed !== null && configState && configState.at >= refreshed) refreshed = null;
  });

  // The six indicators of the band: the blocks of the overview (`ov.*` texts), each a link to the screen that explains it (decision 4 of the plan).
  const HREFS: Record<string, () => string> = {
    brokers: () => keep(base),
    topics: () => keep(`${base}/org`, { tab: 'topics' }),
    groups: () => keep(`${base}/org`, { tab: 'groups' }),
    produced: () => keep(`${base}/flow`),
    read: () => keep(`${base}/flow`),
    storage: () => keep(base + '/spread', { measure: 'disk' }),
  };
  const band = $derived.by<Indicateur[]>(() => {
    const lost = { n: 0 };
    if (reading.map) eachBroker(reading.map, (b) => void (b.lost && lost.n++));
    return overviewBlocks(reading.map, overview).map((b) => ({
      id: b.key,
      valeur: [b.value || '—', b.sub].filter(Boolean).join(' '),
      libelle: b.label,
      detail: b.detail ?? '',
      picto: b.picto,
      // What the bubble of the value said in v33: the whole value, then how it is worked out or why it is "—".
      bulle: [b.value && b.sub ? `${b.value} ${b.sub}` : b.value, b.tip].filter(Boolean).join('\n') || undefined,
      niveau: b.key === 'brokers' && reading.map ? (lost.n ? 'bad' : 'ok') : undefined,
      href: HREFS[b.key]?.() ?? keep(base),
      testid: `summary-${b.key}`,
      serie: bandCurves[b.key as BandKey],
    }));
  });
  // The period of the configurations, in a short form.
  const span = (ms: number) => (ms >= 60_000 ? `${Math.round(ms / 60_000)} min` : `${Math.round(ms / 1000)} s`);
  async function openStop(name: string) {
    const g = await api.group(cluster, name, at).catch(() => null);
    const worst = [...(g?.positions ?? [])].sort((a, b) => (b.lag ?? 0) - (a.lag ?? 0))[0];
    router.go(worst ? keep(`${base}/t/${enc(worst.topic)}`, { tab: 'messages', group: name }) : keep(`${base}/g/${enc(name)}`));
  }
  const views = $derived([
    { id: 'map', titre: t('map.view.map'), picto: 'overview' as const, testid: 'map-view-map' },
    { id: 'flow', titre: t('phys.map.flow'), picto: 'flow' as const, testid: 'map-view-flow' },
    { id: 'evolution', titre: t('map.view.evolution'), picto: 'chart-line' as const, testid: 'map-view-evolution' },
    { id: 'table', titre: t('phys.map.table'), picto: 'configuration' as const, testid: 'map-view-table' },
  ]);
  const mode = $derived(flowTab ? 'flow' : evolution ? 'evolution' : tableTab ? 'table' : 'map');
  // The brokers of the machine or the rack in zoom: the groups they touch are counted under the map.
  const zoomBrokers = $derived.by(() => {
    const out: number[] = [];
    const map = reading.map;
    if (map && (view === 'machine' || view === 'rack'))
      eachBroker(map, (b, m, r) => {
        if ((view === 'machine' ? m === machine : r === rack) && !b.lost) out.push(b.id);
      });
    return out;
  });

  // The layers of the map (a12): the figures of the cards, read once by the page; none while they are not there.
  const layerId = $derived(layerIdOf(router.query.get('layer')));
  const ribbonsOn = $derived(view === 'cluster' && layerId === 'replication' && !evolution && !flowTab && !tableTab && !sim);
  const flowWanted = $derived(view === 'cluster' && mapped && (flowTab || ribbonsOn));
  const layers = $derived.by(() => {
    const figures = health.summary?.figures;
    if (!figures) return undefined;
    return layersOf(
      [...figures.values()].map((f) => ({ id: f.id, online: f.online, leaders: f.leaders, disk: f.disk, read: f.read, readEstimated: f.readEstimated })),
      { agents: hasAgents },
    );
  });

  // The broker open in the column (a14): `b` in the address, so a link, a reload and the replay keep it. A second click on its blade, or the button, closes it.
  const openId = $derived.by(() => {
    const raw = router.query.get('b');
    return raw !== null && /^\d+$/.test(raw) ? Number(raw) : null;
  });
  const opened = $derived.by(() => {
    const map = reading.map;
    if (!map || openId === null) return null;
    const found: { broker: MapBroker; rack: string; machine: string }[] = [];
    eachBroker(map, (b, m, r) => void (b.id === openId && found.push({ broker: b, rack: r, machine: m })));
    return found[0] ?? null;
  });
  const openSheet = (id: number) => router.set({ b: openId === id ? null : String(id) });
  const closeSheet = () => router.set({ b: null });

  function select(id: string | null) {
    router.set({ focus: id });
  }
  function simulate(scope: Scope, name: string) {
    router.set({ sim: formatSim({ scope, name }), focus: null }, false);
  }
  function leaveSim() {
    router.set({ sim: null }, false);
  }
  function keydown(e: KeyboardEvent) {
    if (e.key !== 'Escape' || menuOuvert()) return;
    if (simParam) leaveSim();
    else if (focusId) select(null);
  }

  // --- zoom on a rack or a machine --------------------------------------------------------
  // The simulation of a rack or a machine is offered only once the cluster is read.
  const zoomItems = $derived<ActionItem[]>(reading.poll.status === 'nodata' || !reading.map || !reading.issues ? [] : [
    {
      id: 'sim',
      libelle: view === 'machine' ? t('sim.ask.machine', { name: machine ?? '' }) : t('sim.ask.rack', { name: rack ?? '' }),
      onclick: () => (view === 'machine' ? simulate('machine', machine ?? '') : simulate('rack', rack ?? '')),
      testid: 'sim-this',
      icone: 'bolt',
    },
  ]);
  const exists = $derived.by(() => {
    const map = reading.map;
    if (!map) return true;
    if (rack !== undefined) return map.racks.some((d) => d.name === rack);
    if (machine !== undefined) return map.racks.some((d) => d.machines.some((m) => m.name === machine));
    return true;
  });
  const screenId = $derived(view === 'cluster' ? 'brokers' : view);
  // The object of the zoom, when it exists in the map: the only case where something is read for its head (never on the home, a broker or an unknown name).
  const placeRef = $derived<PlaceRef | null>(
    !reading.map || !exists ? null : view === 'rack' && rack !== undefined ? { scope: 'rack', name: rack } : view === 'machine' && machine !== undefined ? { scope: 'machine', name: machine } : null,
  );
  const DISK_THRESHOLD = 0.85;
  // One reading for the head and the thread, built here (not in a pane): changing pane reads nothing again.
  const place = new PlaceData(() => ({ cluster, ref: placeRef, map: reading.map, win: router.query.get('win'), at, agents: hasAgents, health: health.summary, diskThreshold: DISK_THRESHOLD }));
  const zoom = $derived.by(() => {
    const [map, ref] = [reading.map, placeRef];
    if (!map || !ref) return null;
    const brokers: MapBroker[] = [];
    let [machines, lost, rackName, leaders] = [0, false, '', 0];
    let level: ObjectLevel | undefined;
    for (const r of map.racks)
      for (const m of r.machines) {
        for (const b of m.brokers) leaders += b.leaders;
        if (ref.scope === 'rack' ? r.name !== ref.name : m.name !== ref.name) continue;
        machines++;
        rackName = r.name;
        lost = ref.scope === 'rack' ? r.lost : m.lost;
        level = ref.scope === 'rack' ? r.level : m.level;
        brokers.push(...m.brokers);
      }
    const own = brokers.reduce((n, b) => n + b.leaders, 0);
    return { brokers, machines, lost, level, rack: rackName, share: leaders > 0 ? own / leaders : null, controller: brokers.find((b) => b.quorum_leader)?.id ?? null };
  });
  const placeBase = $derived(view === 'rack' ? `${base}/rack/${enc(rack ?? '')}` : `${base}/m/${enc(machine ?? '')}`);
  // The time of the cells of the curves of the band.
  const placeGrid = $derived.by(() => {
    if (at === undefined) void health.summary;
    const { cols, step } = periodColumns(router.query.get('win'));
    const end = Math.floor((at ?? Date.now()) / 1000 / step) * step;
    return { from: end - cols * step, step };
  });
  const placeAgent = $derived(placeRef?.scope === 'machine' && place.resources ? { state: place.resources.state } : null);
  // The panes of a rack (its description, its activity) and of a machine (the same, and its health: `AgentMetrics`). `pane=` in the address; the
  // description is the default, an unknown value is the description, and a link that carries a mark of the map (`focus`, `sim`, `b`, `layer`) lands on it.
  const paneIds = $derived<readonly ('map' | 'activity' | 'health')[]>(view === 'machine' ? ['map', 'activity', 'health'] : view === 'rack' ? ['map', 'activity'] : []);
  const pane = $derived.by<'map' | 'activity' | 'health'>(() => {
    const asked = router.query.get('pane');
    const onMap = ['focus', 'sim', 'b', 'layer'].some((k) => router.query.get(k) !== null);
    return !onMap && (asked === 'activity' || asked === 'health') && paneIds.includes(asked) ? asked : 'map';
  });
  const machinePane = $derived(pane);
  const machinePanes = $derived(
    paneIds.map((id) => ({
      id,
      titre: t(id === 'map' ? 'phys.zoom.pane.map' : id === 'activity' ? 'phys.zoom.pane.activity' : 'phys.zoom.pane.health'),
      href: keep(placeBase, { pane: id === 'map' ? undefined : id }),
      testid: `${view}-pane-${id}`,
    })),
  );
  const placeAt = $derived(at === undefined ? undefined : String(at));
  const hrefOfBroker = (id: number) => keep(`${base}/b/${id}`, { at: placeAt, win: router.query.get('win') ?? undefined });
  const hrefOfRack = (name: string) => keep(`${base}/rack/${enc(name)}`);
  const hrefOfMachine = (name: string) => keep(`${base}/m/${enc(name)}`);
  // The column of a rack or of a machine: its own problems only, and the way to the others of the cluster (the home keeps the whole list).
  const placeScoped = $derived.by(() => {
    if (!placeRef || !reading.map || !reading.issues) return undefined;
    const { own, others } = placeIssues(reading.issues.items ?? [], placeRef, placeBrokers(reading.map));
    return { own: new Set(own.map((i) => i.id)), others, href: keep(base), title: tnk(`phys.place.issues.title.${placeRef.scope}`, own.length) };
  });
  const hrefOfTopic = (name: string) => keep(`${base}/t/${enc(name)}`);

  // --- Description: what the loss of the object would cost ---------------------------------
  // Read once when the pane opens, again only when its key changes (cluster, object, date, brokers lost of the map); never in the poll of the
  // map (each poll gives a new `reading.map`: the effect depends on primitives only). The groups touched come from `ZoomGroups` (bind).
  let groupsTotal = $state<number | null>(null);
  let exposed = $state.raw<Exposure | null>(null);
  let exposedState = $state<'loading' | 'ok' | 'failed'>('loading');
  let exposedAttempt = $state(0);
  let exposedKey = '';
  let exposedCtl: AbortController | null = null;
  const lostKey = $derived.by(() => {
    const ids: number[] = [];
    if (reading.map) eachBroker(reading.map, (b) => void (b.lost && ids.push(b.id)));
    return ids.sort((a, b) => a - b).join(',');
  });
  const refScope = $derived(placeRef?.scope ?? null), refName = $derived(placeRef?.name ?? null);
  const selfLost = $derived(zoom?.lost ?? false);
  const selfSim = $derived(!!sim && sim.scope === refScope && sim.name === refName);
  const descOpen = $derived(refScope !== null && pane === 'map');
  $effect(() => {
    const [open, c, scope, name, d, lk, lostSelf, self] = [descOpen, cluster, refScope, refName, at, lostKey, selfLost, selfSim];
    void exposedAttempt;
    if (!open || scope === null || name === null || lostSelf || self) return;
    const key = JSON.stringify([c, scope, name, d, lk]);
    if (key === exposedKey) return;
    exposedKey = key;
    exposedCtl?.abort();
    const ctl = (exposedCtl = new AbortController());
    untrack(() => (exposedState = 'loading'));
    api.exposure(c, scope, name, d, ctl.signal).then(
      (e) => { if (!ctl.signal.aborted) { exposed = e; exposedState = 'ok'; } },
      () => { if (!ctl.signal.aborted) { exposed = null; exposedState = 'failed'; } },
    );
  });
  $effect(() => () => exposedCtl?.abort());
  const retryExposed = () => { exposedKey = ''; exposedAttempt++; };
  const descExposure = $derived(selfLost ? null : selfSim ? reading.exposure : exposed);
  const descState = $derived<'loading' | 'ok' | 'failed'>(selfLost ? 'ok' : selfSim ? (reading.exposure ? 'ok' : reading.exposureFailed ? 'failed' : 'loading') : exposedState);
  const descLoss = $derived(lossModel(descExposure, sim ? null : groupsTotal));
  const descMachines = $derived.by(() => (reading.map && refScope === 'rack' ? reading.map.racks.find((r) => r.name === refName)?.machines ?? [] : []));
  const descRows = $derived(machineRows({ machines: descMachines, perMachine: place.perMachine }));
  const descDisks = $derived(diskRows({ fs: place.fs, fsOthers: place.fsOthers, brokers: refScope === 'machine' ? zoom?.brokers ?? [] : [], threshold: DISK_THRESHOLD }));
</script>

<svelte:window onkeydown={keydown} />

{#snippet zoomTitle()}
  <h1><Icon name={view} size={20} /> {view === 'machine' ? t('zoom.machine', { name: machine ?? '' }) : t('zoom.rack', { name: rack ?? '' })}</h1>
{/snippet}

{#snippet zoomActions()}
  <ActionBar items={zoomItems} />
{/snippet}

{#snippet disk()}
  {#if placeRef}<FilDisk ref={placeRef} data={place} {hrefOfBroker} />{/if}
{/snippet}

{#snippet resources()}
  {#if placeRef}<FilResources ref={placeRef} data={place} healthHref={keep(placeBase, { pane: 'health' })} />{/if}
{/snippet}

{#snippet panes()}
  <PanelTabs items={machinePanes} courant={machinePane} />
{/snippet}

{#snippet viewbar()}
  <!-- The bar of the overview: the map, the evolution or the gaps, and how fresh the configurations are; its actions are in the bar of the header. -->
  <div class="viewbar overview" data-testid="viewbar">
    <span data-testid="map-view"><ViewSwitch items={views} valeur={mode} onchange={(id) => router.set({ map: id === 'map' ? null : id })} /></span>
    <a class="spreadlink" href={keep(base + '/spread')} data-testid="map-view-spread"><Icon name="balance" size={16} />{t('map.view.spread')} ↗</a>
    {#if configState && reading.poll.status !== 'nodata'}
      {@const readAt = t('config.readAt', { date: dateTime(refreshed ?? configState.at) })}
      <span class="muted fleet" use:tip={`${readAt}\n${t('config.pace', { every: span(configState.every_ms), advice: span(configState.advice_ms) })}`} data-testid="config-state">{readAt}</span>
    {/if}
  </div>
{/snippet}

{#snippet overviewActions()}
  <ActionBar items={overviewItems}>
    {#if configState && reading.poll.status !== 'nodata'}
      <button type="button" class="act pict" disabled={refreshing} aria-label={t(refreshing ? 'config.refreshing' : 'config.refresh')} use:tip={t(refreshing ? 'config.refreshing' : 'config.refresh')} onclick={refreshConfigs} data-testid="config-refresh"><Icon name="replay" size={16} /></button>
    {/if}
    {#if reading.map}
      <ExportButton compact {cluster} view="map" title={t('export.title.map')} {at} filters={{}} formats={[{ id: 'json' }]} start={exportMap} />
    {/if}
    {#if shut === 'past'}
      <p class="muted past" data-testid="actions-past">{t('action.past')}</p>
    {/if}
  </ActionBar>
{/snippet}

{#snippet problems()}
  <!-- The verdict and the list of the problems: always in the column on the right (rule 21), whatever the map shows. A simulation stands
       above them, it no longer takes their place. `past` and `canElect` are those of the page of v33. -->
  <div data-anchor="problems">
    {#if sim && reading.exposure}
      <SimPanel exposure={reading.exposure} />
    {/if}
    {#if reading.issues}
      <IssuesPanel issues={reading.issues} past={at !== undefined} selected={focusId} canElect={shut === null} scoped={placeScoped} {base} {link} {keep} onselect={select} ongroup={(name) => router.go(keep(`${base}/flow`, { group: name }))} onstopped={openStop} />
    {/if}
  </div>
{/snippet}

{#snippet side()}
  <!-- The column, from top to bottom: the card of the blade clicked (capped, it scrolls in its block), then the list of the problems, always there (rule 21). -->
  {#if opened && !evolution}
    {#key opened.broker.id}
      <BrokerSheet
        broker={opened.broker}
        rack={opened.rack}
        machine={opened.machine}
        {base}
        {keep}
        figures={health.summary?.figures.get(opened.broker.id)}
        health={health.summary}
        {layers}
        curve={{ cluster, at, win: router.query.get('win') }}
        simLost={!!simLost?.has(opened.broker.id)}
        onclose={closeSheet}
      />
    {/key}
  {/if}
  <!-- On a rack or a machine: its problems, the way to the others, then its consumer groups. -->
  {@render problems()}
  {#if (view === 'machine' || view === 'rack') && exists && !sim}
    <ZoomGroups {cluster} brokers={zoomBrokers} {at} {base} {keep} bind:total={groupsTotal} />
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} titre={view === 'cluster' ? undefined : zoomTitle} volets={view === 'machine' || view === 'rack' ? panes : undefined} actions={view === 'cluster' ? overviewActions : zoomItems.length > 0 ? zoomActions : undefined} droite={mapShown ? side : undefined}>
  {@render banners?.()}
  {#if view === 'cluster' && !mapShown}{@render viewbar()}{/if}
  {#if reading.poll.status === 'nodata'}
    <div class="state panel" data-testid="no-data">
      <strong>{t('panel.noData')}</strong>
      <p class="muted">{t('panel.noDataHelp')}</p>
    </div>
  {:else if !reading.map || !reading.issues}
    <div class="state panel">
      {#if reading.poll.status === 'failed'}
        <strong>{t('common.error', { msg: reading.poll.message })}</strong>
      {:else if reading.poll.status === 'waiting'}
        <strong class="loading" data-testid="first-reading">{t('panel.firstReading')}</strong>
        <p class="muted">{t('panel.firstReadingHelp')}</p>
        {#if reading.early?.items?.length}
          <div class="early" data-testid="early-issues">
            <IssuesPanel waiting issues={reading.early} selected={null} {base} {link} {keep} onselect={() => {}} ongroup={() => {}} onstopped={() => {}} />
          </div>
        {/if}
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    </div>
  {:else}
    {#if !exists}
      <div class="banner warn">{view === 'machine' ? t('zoom.unknownMachine', { name: machine ?? '' }) : t('zoom.unknownRack', { name: rack ?? '' })}</div>
    {/if}
    {#if placeRef && zoom}
      <Identity ref={placeRef} brokers={zoom.brokers} machines={zoom.machines} leadersShare={zoom.share} controller={zoom.controller} rack={zoom.rack} rackHref={keep(`${base}/rack/${enc(zoom.rack)}`)} agent={placeAgent} />
      <PlaceBand ref={placeRef} band={place.band} grid={placeGrid} hrefOf={(pane) => keep(placeBase, { pane })} cap={levelOf({ level: zoom.level }).niveau} />
    {/if}
    <div class="right" data-anchor="map">
    <!-- The band comes first under the title line, the bar of the view under it (the band stands at the same place on every screen that has one, frame.spec.ts). -->
    {#if view === 'cluster'}<Indicators items={band} testid="summary-band" />{/if}
    {#if view === 'cluster'}{@render viewbar()}{/if}
    {#if view === 'cluster' && picking && !sim}
      <div class="pick" role="group" aria-label={t('phys.home.sim.pick')} data-testid="sim-pick">
        {#each upBrokers as id (id)}
          <button type="button" class="act" onclick={() => simulate('broker', String(id))} data-testid={`sim-pick-${id}`}>{t('phys.home.sim.broker', { id })}</button>
        {/each}
      </div>
    {/if}
    {#if view === 'cluster' && shut === null && acting}
      {#key acting}
        <PlacementAction
          {cluster}
          kind={acting}
          {initial}
          onclose={() => {
            acting = null;
            initial = undefined;
          }}
        />
      {/key}
    {/if}
    {#if placeRef && pane === 'activity'}
      <PlaceFil ref={placeRef} data={place} win={router.query.get('win')} {at} {hrefOfBroker} {hrefOfRack} {hrefOfMachine} {disk} {resources} />
    {:else if view === 'machine' && machinePane === 'health'}
      {#if machine !== undefined && exists && info?.agents}
        {#key machine}<AgentMetrics {cluster} host={machine} {at} win={router.query.get('win')} />{/key}
      {:else}
        <p class="muted none" data-testid="machine-health-none">{t('phys.zoom.noAgent')}</p>
      {/if}
    {:else if view === 'cluster' && evolution && !sim}
      <BrokerEvolution {cluster} map={reading.map} {at} agents={hasAgents} {link} {base} />
    {:else if view === 'cluster' && flowTab && !sim}
      <div class="flowview" data-testid="flow-view">
        {#if flowCols}
          <RackFlow cols={flowCols} bind:calque={flowCalque} onopen={openSheet} />
        {:else if flowPoll.status === 'failed' && !physFlow}
          <p class="muted none" data-testid="flow-view-error">{t('phys.fv.error', { msg: flowPoll.message })}</p>
        {:else if !physFlow}
          <p class="muted none" data-testid="flow-view-loading">{t('phys.fv.loading')}</p>
        {:else}
          <p class="muted none" data-testid="flow-view-empty">{t('phys.fv.empty')}</p>
        {/if}
      </div>
    {:else if view === 'cluster' && tableTab && !sim}
      <BrokersTable map={reading.map} health={health.summary} curve={{ cluster, at, win: router.query.get('win') }} sort={tableSort} desc={tableDesc} onsort={sortTable} onopen={openSheet} {openId} />
    {:else}
      {#if ribbonsOn && flowCols}<RackRibbons cols={flowCols} />{/if}
      <ClusterMap
        map={reading.map}
        {base}
        {link}
        health={health.summary}
        offline={offlineSince}
        agents={hasAgents}
        only={view === 'rack' ? { rack } : view === 'machine' ? { machine } : undefined}
        focus={sim ? null : focus}
        severity={issue?.severity}
        {simLost}
        changed={reading.changed}
        generation={reading.generation}
        onsim={simulate}
        {layers}
        {layerId}
        curve={{ cluster, at, win: router.query.get('win') }}
        onopen={openSheet}
        {openId}
      />
      {#if placeRef && exists && pane === 'map'}
        <div class="descwrap">
          <div class="desc" data-testid="place-desc">
            <DescLoss ref={placeRef} model={descLoss} state={descState} lost={selfLost} onretry={retryExposed} onsim={() => simulate(placeRef.scope, placeRef.name)} {hrefOfTopic} />
            {#if placeRef.scope === 'rack'}
              <DescMachines model={descRows} {hrefOfMachine} />
            {:else}
              <DescDisks model={descDisks} threshold={DISK_THRESHOLD} healthHref={keep(placeBase, { pane: 'health' })} agents={hasAgents && place.resources?.state !== 'no_agent'} loading={hasAgents && place.state.resources === 'loading'} />
            {/if}
          </div>
        </div>
      {/if}
    {/if}
    </div>
  {/if}
</Screen>

<style>
  .right {
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  /* The column already spaces its children, by the gap of the tiles: the own margins of the bar of views and of the band
     would double it (two rows of tiles at 1280 px: the map of 36 brokers has to hold in 800 px). */
  .right > :global(.band),
  .right > .viewbar {
    margin-bottom: 0;
  }
  .descwrap {
    container-type: inline-size;
  }
  .desc {
    display: grid;
    grid-template-columns: 2fr 1fr;
    gap: var(--s3);
    align-items: start;
  }
  @container (max-width: 1099px) {
    .desc {
      grid-template-columns: 1fr;
    }
  }
  .viewbar {
    display: flex;
    align-items: center;
    gap: var(--s3);
  }
  .spreadlink {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    white-space: nowrap;
  }
  .flowview {
    min-width: 0;
  }
  .none {
    margin: 0;
  }
  .past {
    margin: 0;
  }
  .pict {
    justify-content: center;
  }
  .pick {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .fleet {
    font-variant-numeric: tabular-nums;
  }
  /* The bar of the overview stays one line on a wide screen: the date of the configurations gives way, cut, whole in its bubble. */
  @media (min-width: 900px) {
    .viewbar > :global(*) {
      flex-shrink: 0;
    }
    .viewbar > .fleet {
      flex-shrink: 1;
      min-width: 0;
      overflow: hidden;
      text-overflow: ellipsis;
      white-space: nowrap;
    }
  }
  .state {
    padding: var(--s5);
    text-align: center;
  }
  .state p {
    margin: var(--s2) 0 0;
  }
  .early {
    margin-top: var(--s5);
    text-align: left;
  }
</style>
