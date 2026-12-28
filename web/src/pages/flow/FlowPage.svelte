<script lang="ts">
  // The Flow screen: is what is produced read, and where does it wait? This file reads the flow and puts the figures, the line of choice
  // and the card together.
  import { silentSources } from '../../lib/collection';
  import { untrack, type Snippet } from 'svelte';
  import Named from '../../components/frame/Named.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import { api, ApiError, type Flow } from '../../lib/api';
  import { dateFoot } from '../../lib/curveFoot.svelte';
  import { snapshotJob, type Format } from '../../lib/export';
  import { windowHelp, windowWords, type RateWindow } from '../../lib/flow';
  import { timeOfDay } from '../../lib/format';
  import type { Etat } from '../../lib/frame.svelte';
  import { health as konciergeHealth } from '../../lib/health.svelte';
  import { count, kilo } from '../../lib/groupSay';
  import { t, tn } from '../../lib/i18n';
  import { onlyNatures, onlyUnread, parseNatures } from '../../lib/flowFilter';
  import { periodColumns } from '../../lib/period';
  import { Poll } from '../../lib/poll.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { lineFits } from '../../lib/topFit';
  import { openPage, type Next } from '../../lib/again.svelte';
  import { pageOf } from '../../lib/objectPage';
  import { escapes, flowZoom, inVoid, pressOn } from '../../lib/zoomOn';
  import { menuOuvert } from '../../lib/menu';
  import { visite } from '../../lib/aide/visite.svelte';
  import { chooseAxis, chooseLu, chooseView, fineParams, opening, readAddress, removeZoom, type Axis, type Lu, type Zoom } from './address';
  import { askedPlace, brokersSaid } from './understood';
  import { adviceOf } from './advice';
  import Brokers from './Brokers.svelte';
  import Compare from './Compare.svelte';
  import { compared, failureOf, marksOf, type Failure } from './compare';
  import { brokersFrame, brokersHeight, onBroker } from './brokers';
  import Defs from './Defs.svelte';
  import Filter from './Filter.svelte';
  import Detail from './Detail.svelte';
  import { nodeOf } from './detail';
  import { absentOnPath } from './pathDetail';
  import { recounted } from './issues';
  import { columns as columnsOf, flowFrame, roomOf } from './frame';
  import Lanes from './Lanes.svelte';
  import Path from './Path.svelte';
  import { coloursOf, pathColumns } from './path';
  import PathDetail from './PathDetail.svelte';
  import { flowLines, idOf } from './model';
  import { pairRows } from './table';
  import { pathExportRows } from './pathTable';
  import PathTable from './PathTable.svelte';
  import Table from './Table.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import { clusters } from '../../lib/clusters.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { prefs } from '../../lib/prefs.svelte';
  import { headOf, topline } from './top';
  import { topicsOf } from '../../lib/technical';

  interface Crumb { label: string; type?: string; href: string; objet?: boolean; partie?: boolean }
  let {
    cluster,
    base,
    at,
    keep,
    register,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    /** Builds a link that keeps the date and the window. */
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** Tells the replay which reading to wait for. */
    register: (p: Poll) => void;
    screenId: string;
    fil?: Crumb[];
    banners?: Snippet;
  } = $props();

  // An address written before this screen is translated once.
  const old = untrack(() => opening(router.query));
  if (old) router.set(old);

  const address = $derived(readAddress(router.query));
  const q = $derived(router.query.get('q') ?? undefined);
  const trouble = $derived(router.query.get('trouble') === '1' ? '1' : undefined);
  const unread = $derived(router.query.get('unread') === '1');
  const natures = $derived(parseNatures(router.query.get('nature')));
  const family = $derived(address.zoom?.family);
  const columns = $derived(periodColumns(router.query.get('win')));
  // The comparison with an older date (`vs`): read once, the flow drawn is that of the newer side.
  // Not offered end to end: the chains of two dates are not set side by side.
  const vs = $derived(address.axis === 'path' ? undefined : router.num('vs'));
  // It could not be read: the flow is drawn without it, with the reason, and read again as a flow is.
  let compareFailed = $state<Failure | null>(null);

  // What is asked of the server, as one string: a choice that changes nothing of it (the chosen ribbon of a kept node) reads nothing again.
  const ask = $derived(
    JSON.stringify({
      ...address.zoom,
      level: address.axis === 'path' ? 'auto' : address.axis === 'topic' && !address.zoom ? 'topics' : undefined,
      view: address.axis === 'broker' || address.axis === 'path' ? 'physical' : undefined,
      paths: address.axis === 'path' ? '1' : undefined,
      // The table of the topics has one line a consumer group, even in a crowd, with the names of its members.
      ...(address.table && address.axis === 'topic' ? { people: '1' } : { groups: 'auto' }),
      // End to end, the whole cluster goes through its racks; what is shown alone, through the very brokers.
      middle: address.axis === 'broker' || (address.axis === 'path' && !address.zoom) ? 'racks' : address.axis === 'path' ? undefined : 'none',
      keep: address.lu ? [idOf(address.lu)] : undefined,
      q,
      trouble,
      // End to end, the server leaves the other topics out: what the brokers carry is then that of those topics alone.
      unread: address.axis === 'path' && unread ? '1' : undefined,
      vs: vs === undefined ? undefined : String(vs),
    }),
  );

  const poll = new Poll();
  let flow = $state.raw<Flow | null>(null);
  // What the flow drawn was asked: until the next one comes, it may not hold the object just chosen.
  let flowAsk = $state.raw('');
  // The family zoomed that this cluster does not have, at this date.
  let unknownName = $state<string | undefined>(undefined);
  let known: { key: string; none: boolean } | null = null;

  $effect(() => {
    const [c, d, asked, cols] = [cluster, at, ask, columns];
    untrack(() => {
      register(poll);
      poll.start(async (signal) => {
        const zoom = JSON.parse(asked) as Parameters<typeof api.flow>[1];
        const to = d ?? Date.now();
        const range = { series: '1', cols: String(cols.cols), from: String(to - cols.cols * cols.step * 1000), to: String(to) };
        let r: Flow;
        let failed: Failure | null = null;
        try {
          r = await api.flow(c, { ...zoom, ...range }, d, signal);
        } catch (e) {
          failed = zoom?.vs && !signal.aborted && e instanceof ApiError ? failureOf(e.code) : null;
          if (!failed) throw e;
          r = await api.flow(c, { ...zoom, vs: undefined, ...range }, d, signal);
        }
        // A family with nothing in its scope is one the cluster does not have, or one the search leaves empty: the list of families tells which.
        let none = false;
        if (zoom.family && !r.scope?.length) {
          const key = `${c}|${zoom.family}|${d ?? ''}`;
          if (known?.key !== key) {
            const list = await api.families(c, { q: zoom.family, limit: 1000, offset: 0, at: d }, signal);
            if (signal.aborted) return;
            known = { key, none: !(list.items ?? []).some((f) => f.name === zoom.family) };
          }
          none = known.none;
        } else known = null;
        if (signal.aborted) return;
        compareFailed = failed;
        flow = r;
        flowAsk = asked;
        unknownName = none ? zoom.family : undefined;
      }, () => d === undefined && (!(JSON.parse(asked) as { vs?: string }).vs || compareFailed !== null));
    });
    return () => poll.stop();
  });
  // End to end, the choice has a second answer reduced to it: the figures of its column. Kept while the first one does not change
  // (its key is the question), read again at the pace of the live, dropped as soon as the choice changes.
  const fineAsk = $derived.by(() => {
    const lu = address.lu;
    const extra = address.axis === 'path' && lu ? fineParams(lu, address.zoom, idsOfRack(lu.name)) : null;
    return extra ? JSON.stringify({ ...JSON.parse(ask), ...extra, middle: undefined, keep: undefined }) : null;
  });
  const finePoll = new Poll();
  let fineRead = $state.raw<{ key: string; flow: Flow } | null>(null);
  $effect(() => {
    const [c, d, asked] = [cluster, at, fineAsk];
    if (!asked) return untrack(() => void (fineRead = null));
    untrack(() => {
      finePoll.start(async (signal) => {
        const r = await api.flow(c, JSON.parse(asked) as Parameters<typeof api.flow>[1], d, signal);
        if (!signal.aborted) fineRead = { key: asked, flow: r };
      }, () => d === undefined);
    });
    return () => finePoll.stop();
  });
  const fine = $derived(fineRead && fineRead.key === fineAsk ? filteredOf(fineRead.flow) : null);
  const comparison = $derived(vs === undefined || !flow ? null : compared({ compare: flow.compare, vs, failed: compareFailed, at, flowAt: flow.at, live: flow.live }));
  // « Comparer à » at the foot takes the date.
  $effect(() => (address.axis === 'path' ? undefined : dateFoot.declare({ recent: () => comparison?.recent ?? at ?? flow?.at ?? Date.now(), reload: () => poll.reload() })));
  // The replay between the two dates leaves the comparison: it shows successive dates, not two states.
  const playHref = (from: number, to: number) => keep(`${base}/flow`, { ...Object.fromEntries(router.query), vs: undefined, at: undefined, play_from: String(from), play_to: String(to) });

  function filteredOf(of: Flow): Flow {
    const kept = onlyNatures(unread && address.axis !== 'path' ? onlyUnread(of) : of, natures);
    return natures.length ? recounted(kept) : kept;
  }
  const shown = $derived(flow ? filteredOf(flow) : null);
  // Reduced to brokers, the head still speaks of the whole cluster: from the flow without that reduction.
  const headed = $derived(flow?.unreduced ? filteredOf(flow.unreduced) : shown);
  // Only live: a past date is read from the history, which says nothing of the collection of today.
  const silent = $derived(at === undefined ? (silentSources(konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells ?? [])) : []);
  const mute = $derived(silent.length > 0);
  const filtered = $derived(!!(q || trouble || unread || natures.length));
  const nothing = $derived(!!shown && !shown.scope?.length && !shown.topics?.length && !shown.groups?.length);
  const unknown = $derived(!!family && unknownName === family);

  // The export holds what was asked of the server; the curves are what the screen adds for its period.
  const filters = $derived({ ...address.zoom, level: address.axis === 'topic' && !address.zoom ? 'topics' : undefined, view: address.axis === 'broker' || address.axis === 'path' ? 'physical' : undefined, q, trouble, vs: vs === undefined ? undefined : String(vs) });
  function whole() {
    if (!flow) return flow;
    const { unreduced, series_from, series_step, produced_series, read_series, lag_series, intake_series, behind_series, series_unavailable, ...plain } = flow;
    void [unreduced, series_from, series_step, produced_series, read_series, lag_series, intake_series, behind_series, series_unavailable];
    return plain;
  }
  const exportJob = (as: Format, when: number) =>
    snapshotJob({ cluster, view: address.table ? 'flow-list' : 'flow', at: when, filters, format: as === 'csv' ? 'csv' : 'json', items: () => (address.table ? (shown ? (address.axis === 'path' ? pathExportRows(shown) : pairRows(shown)) : []) : whole()) });

  // Behind the bubble of the title: the window of the rates and the copies read, which are deduced.
  const help = $derived.by(() => {
    // The rates are those of the sliding window of readings, or at a date those of the slices of 5 minutes.
    const window: RateWindow = at === undefined && vs === undefined ? 'flux' : 'slice';
    const lines = [t('flow.help'), `${t('flow.rateWindow', { window: windowWords(window) })} : ${windowHelp(window)}`];
    if (flow) lines.push(flow.rack_aware ? tn('flow.deduced', flow.copies.rack + flow.copies.rack_any) : t('flow.leaderOnly'));
    if (flow?.copies.cross_rack) lines.push(tn('flow.copies.cross', flow.copies.cross_rack));
    return lines.join('\n');
  });

  let width = $state(0);
  let room = $state(0);
  // The short words as soon as the long ones would be cut.
  const top = $derived.by(() => {
    if (!headed) return null;
    const of = (narrow: boolean, named?: number) => {
      const line = topline({ flow: headed, mute, filtered, unreadOnly: unread, narrow, named, words: { t, tn } });
      return { ...line, verdict: headOf(line.verdict, { reduced: !!flow?.unreduced, zoom: address.zoom, filtered, words: { t, tn } }) };
    };
    // Fewer names first: the other words stay long as long as they hold.
    for (const named of [3, 2, 1]) {
      const long = of(false, named);
      if (lineFits(long.verdict, long.items, width)) return long;
    }
    return of(true);
  });
  const HREF: Record<string, () => string> = {
    produced: () => keep(`${base}/org`, { tab: 'topics', as: 'time', by: 'produced' }),
    read: () => keep(`${base}/org`, { tab: 'topics', as: 'time', by: 'read' }),
    unread: () => keep(`${base}/org`, { tab: 'topics', readers: 'none' }),
    stopped: () => keep(`${base}/org`, { tab: 'groups', sort: 'lag', dir: 'desc' }),
  };
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: HREF[i.id]() })));
  const etat = $derived.by<Etat | undefined>(() => {
    // Read, and nothing to judge: there is nothing to do, which is not « not read yet ».
    if (!top?.etat) return shown ? { niveau: 'mute', texte: '', rien: t('frame.todo.none') } : undefined;
    const conseils: NonNullable<Etat['conseils']> = mute ? [{ texte: t('flowp.top.muteWhy'), href: href('/koncierge/health', { cluster, source: silent[0].source }), testid: 'flow-advice-mute-link' }] : [];
    // Only the topics nobody reads are drawn: nothing is advised about readings.
    if (advice && !nothing && !unknown && !(unread && !advice.note)) {
      // The sentence is written by `advised`, which sets the advised name apart.
      conseils.unshift({ texte: '', suite: advised });
    }
    return { ...top.etat, conseils };
  });
  const advice = $derived(shown ? adviceOf({ flow: shown, axis: address.axis, zoom: address.zoom, mute, filtered: !!(q || trouble), words: { t, tn } }) : null);
  const onlyLate = $derived(shown && !unread && !trouble && shown.reads.late > 0 ? keep(`${base}/flow`, { ...Object.fromEntries(router.query), trouble: '1' }) : null);
  const todo = $derived((unread ? advice?.note : advice?.text) ?? '');
  /** The object the advice says to open. */
  const opened = $derived.by(() => {
    const brokers = (shown?.broker_load ?? []).map((b) => t('flowp.broker.name', { n: String(b.id) }));
    return [...brokers, ...[...(shown?.groups ?? []), ...(shown?.topics ?? [])].map((n) => n.name)].filter((n) => n && todo.includes(n)).sort((a, b) => b.length - a.length)[0];
  });
  // The object chosen in the address that this drawing does not have: it is said, and the default is told under it.
  const missing = $derived.by(() => {
    const lu = address.lu;
    if (!shown || !lu || (address.axis === 'path' && flowAsk !== ask)) return false;
    if (lu.kind === 'broker') return !!shown.broker_load && !shown.broker_load.some((b) => String(b.id) === lu.name);
    // Only the view by broker reads the loads.
    if (lu.kind === 'rack') return !!shown.broker_load && !idsOfRack(lu.name).length;
    // End to end, the drawing holds every kind of object, the consumers too.
    if (address.axis === 'path') return absentOnPath(shown, fine, lu, fineAsk !== null);
    if (lu.kind === 'member') return false;
    return !nodeOf(shown, lu);
  });
  // The column tells the chosen object, or without a choice the first of the drawing: the latest in trouble, the busiest broker.
  const told = $derived.by<Lu | null>(() => {
    if (!shown || nothing || unknown) return null;
    if (address.lu && !missing) return address.lu;
    if (address.axis === 'path') return null;
    if (advice?.lu) return advice.lu;
    if (address.axis === 'broker') {
      const most = [...(shown.broker_load ?? [])].sort((a, b) => b.rate + b.read + b.replication - (a.rate + a.read + a.replication))[0];
      return most ? { kind: 'broker', name: String(most.id) } : null;
    }
    const first = flowLines(shown, null, { topics: 100, groups: 100 }, !!q).topics.find((l) => l.kind === 'topic' || l.kind === 'family');
    return first ? { kind: first.kind as 'topic' | 'family', name: first.name } : null;
  });

  // The physical flows of what the person chose or zoomed on: never of the object the column tells by default.
  const physical = $derived.by(() => {
    const lu = address.lu && !missing && address.lu.kind !== 'broker' && address.lu.kind !== 'rack' ? { [address.lu.kind]: address.lu.name } : {};
    return keep(`${base}/flow`, { ...address.zoom, ...lu, view: 'physical' });
  });
  // At the foot of the column: the photo of the screen, dated by the reading, and the note, on the object told; a family has
  // no notes of its own, the note is then one of the cluster and the person names the object.
  const noted = $derived(at !== undefined || !flow ? undefined : !missing && told && (told.kind === 'topic' || told.kind === 'group' || told.kind === 'broker') ? told : { kind: 'cluster', name: cluster });
  let noteHost = $state<HTMLElement>();
  const photo = () => {
    const r = router.route;
    const when = at ?? flow?.at ?? 0;
    const query = new URLSearchParams(router.query);
    if (told) query.set('lu', `${told.kind}:${told.name}`);
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };

  const axisChoices = $derived(
    (['path', 'family', 'topic', 'broker'] as const).map((v) => ({
      value: v,
      text: t(`flowp.by.${v}`),
      tag: flow && v !== 'path' ? count(v === 'family' ? flow.whole.families : v === 'topic' ? topicsOf(flow.whole.topics, flow.whole.technical, tn, count).n : flow.whole.brokers) : '',
      tagTip: flow && v === 'topic' ? topicsOf(flow.whole.topics, flow.whole.technical, tn, count).tip : undefined,
      testid: `flow-by-${v}`,
    })),
  );
  // End to end stands before the word "by": "Flow [End to end] by [Family] [Topic] [Broker]".
  const before = $derived(axisChoices.filter((c) => c.value === 'path'));
  const axes = $derived(axisChoices.filter((c) => c.value !== 'path'));
  // ── the drawing of the axes Family and Topic
  const byPathAxis = $derived(address.axis === 'path');
  const lanes = $derived(address.axis !== 'broker' && address.axis !== 'path' && !address.table);
  const byPath = $derived(address.axis === 'path' && !address.table);
  const crowd = $derived(shown?.groups_by === 'family');
  // Without a choice, the first topic or family of the drawing: the latest of those in trouble, else the busiest.
  function frameOf(w: number, h: number) {
    const lines = flowLines(shown!, address.lu, roomOf(h), !!q);
    return { f: flowFrame({ lines, w, h, crowd }), chosen: told ? idOf(told) : null, marks: marksOf(vs === undefined || compareFailed ? undefined : shown!.compare, lines) };
  }
  // ── the drawing of the axis Broker
  const byBroker = $derived(address.axis === 'broker' && !address.table);
  const alone = $derived(shown && address.zoom?.broker ? onBroker(shown, address.zoom.broker.split(',')) : shown);
  const idsOfRack = (name: string) => (shown?.broker_load ?? []).filter((b) => b.rack === name).map((b) => b.id);
  const zoomOf = (lu: Lu) => flowZoom(router.query, lu, lu.kind === 'rack' ? idsOfRack(lu.name) : []);
  function brokersOf(w: number, h: number) {
    const f = brokersFrame(alone!, address.lu, w, h);
    // Without a choice, the broker that carries the most.
    return { f, chosen: address.lu && !missing ? idOf(address.lu) : f.most === null ? null : `b:${f.most}` };
  }
  // The topics the chosen object names upstream of it.
  let lit = $state.raw<string[]>([]);
  const onlit = (ids: string[]) => {
    if (ids.length || untrack(() => lit.length)) lit = ids;
  };
  // The guided tour leaves no choice in the history: its clicks replace the entry (one Back leaves the tour's screen).
  const go = (query: string) => router.go(`${router.path}?${query}`, visite.enCours);
  function onpick(lu: Lu) {
    if (pressOn(idOf(lu), address.lu && idOf(address.lu), null) === 'choose') router.set(chooseLu(lu));
    else onagain(lu);
  }
  const close = () => router.set(chooseLu(null));
  // A second click, and « Keep only this path » of the column of the end to end drawing: the flow is reduced to the thing; alone already,
  // its own page opens when it is of this menu (a consumer group).
  const sheetOf = (lu: Lu) => pageOf(router.path, router.query, `${lu.kind}:${lu.name}`);
  function onagain(lu: Lu) {
    const to = zoomOf(lu);
    if (to !== null) return go(to);
    const page = sheetOf(lu);
    if (page) openPage(page);
  }
  /** What a second click on the thing does, said by its magnifier; none when it leads nowhere. */
  const nextOf = (lu: Lu, name = lu.name): Next | undefined => (zoomOf(lu) !== null ? { name } : sheetOf(lu) ? { name, open: true } : undefined);
  // The whole cluster again: every name of the zoom goes, the choice with them.
  function seeAll() {
    const next = new URLSearchParams(router.query);
    for (const k of ['family', 'topic', 'group', 'group_family', 'broker', 'on', 'member', 'lu']) next.delete(k);
    go(next.toString());
  }
  // The chosen thing that a second click shows alone.
  const open = $derived.by(() => {
    const lu = missing ? null : address.lu;
    const next = lu && nextOf(lu, lu.kind === 'broker' ? t('flowp.broker.name', { n: lu.name }) : lu.name);
    return next ? { ...next, id: idOf(lu!) } : null;
  });
  let drawing = $state<HTMLElement>();
  function escape(e: KeyboardEvent) {
    if (!escapes(e) || menuOuvert()) return;
    if (address.lu) return close();
    if (!address.zoom) return;
    const next = new URLSearchParams(router.query);
    for (const k of Object.keys(removeZoom(router.query))) next.delete(k);
    go(next.toString());
  }
  // What the folded lines lead to.
  const rest = $derived({
    topics: keep(`${base}/org`, { tab: 'topics', family }),
    unread: keep(`${base}/org`, { tab: 'topics', readers: 'none' }),
    groups: keep(`${base}/org`, { tab: 'groups', sort: 'lag', dir: 'desc', family: address.zoom?.group_family }),
  });
  const period = $derived.by(() => {
    const win = router.query.get('win');
    return win === '1h' ? '1 h' : win === '6h' ? '6 h' : win === '7d' ? t('flowp.period.7d') : win === '15d' ? t('flowp.period.15d') : '24 h';
  });
  // The field stands at the head of the card, left of the consumer groups; above the drawing when that one scrolls or is not drawn.
  const over = $derived(!address.table && !nothing && room >= 800);
  // End to end, between the heads « Topics » and « Brokers ».
  const right = $derived(byPath ? room - pathColumns(room).b0 + 8 : byBroker ? (room < 1200 ? 306 : 368) : room - columnsOf(room, !!crowd).g0 + 14);
  // Dashes run along the ribbons unless the system asks for less motion, or this switch stops them.
  let animate = $state(true);
  const moving = $derived(animate && !prefs.reducedMotion && !mute);
  // End to end, a topic shown alone keeps the colour it has in the whole cluster, the last time it was seen.
  let palette = $state.raw<ReadonlyMap<string, string>>(new Map());
  $effect(() => {
    void cluster;
    untrack(() => (palette = new Map()));
  });
  $effect(() => {
    // From one reading to the next a topic keeps its colour, whatever its rank becomes.
    if (address.axis === 'path' && flow?.paths && !address.zoom && !q) palette = coloursOf(flow, untrack(() => palette));
  });
  // The question of the flow on screen: the column speaks of it, not of the address, until the next answer comes.
  const answered = $derived((flowAsk ? JSON.parse(flowAsk) : {}) as Zoom & { q?: string });
  const answeredAll = $derived(!Object.entries(answered).some(([k, v]) => v && (k === 'q' || k === 'family' || k === 'topic' || k === 'group' || k === 'group_family' || k === 'broker' || k === 'member')));
  // What the column speaks of when nothing is chosen.
  const spoken = $derived.by(() => {
    // The answer on screen, not the address: the name changes with the figures.
    const z = answered;
    const q = answered.q;
    const alone = z && (z.member ? z.member.split('/').slice(1).join('/') : (z.topic ?? z.group ?? z.group_family ?? z.family ?? (z.broker ? brokersSaid(flow, z.broker, t, router.query.get('on')) : undefined)));
    return alone ?? (q ? `« ${q} »` : (clusters.byId(cluster)?.name ?? cluster));
  });

  // The brokers the flow is reduced to stand in the title, as the other names of the zoom do; a whole rack, or a whole machine, is told by its name.
  const levels = $derived.by((): Crumb[] | undefined => {
    const ids = address.zoom?.broker;
    if (!ids) return fil;
    const { view, q: word } = Object.fromEntries(router.query);
    const place = askedPlace(flow, router.query.get('on'));
    const said = place ? { type: t(`crumbs.type.${place.kind}`), label: place.name } : { type: t(ids.includes(',') ? 'crumbs.type.brokers' : 'crumbs.type.broker'), label: ids.split(',').join(', ') };
    const [top, ...under] = fil ?? [{ label: t('tab.flow'), href: keep(`${base}/flow`, { view, q: word }) }];
    return under.length ? [top, { ...said, href: keep(`${base}/flow`, { view, q: word, broker: ids }) }, ...under] : [top, { ...said, objet: true, href: '' }];
  });

  /** The drawing of the path writes the numbers of the partitions. */
  let numbered = $state(false);
  const legend = $derived.by(() => {
    if (byPath && shown && !nothing && !unknown) {
      const rows: [boolean, Snippet, string][] = [
        [true, colours, t('flowp.path.legend.colour')],
        [true, width_, t('flowp.legend.width')],
        [numbered, partNumber, t('flowp.path.legend.parts')],
        [true, cellOk, t('flowp.path.legend.upToDate')],
        [true, cellLate, t('flowp.path.legend.late')],
        [true, cellBad, t('flowp.path.legend.veryLate')],
        [!!shown.members?.some((m) => m.count > 0 && !m.partitions) || !!shown.stopped_groups, cellIdle, t('flowp.path.legend.idle')],
      ];
      return rows.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
    }
    if (!(lanes || byBroker) || !shown || nothing || unknown) return undefined;
    if (byBroker) {
      const rows: [boolean, Snippet, string][] = [
        [true, kOut, t('flowp.legend.produced')],
        [true, kIn, t('flowp.legend.read')],
        [shown.broker_median !== undefined && !mute, median, t('flowp.legend.median')],
        [!!shown.broker_load?.some((b) => b.down), stopped, t('flowp.broker.down')],
      ];
      return rows.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
    }
    const all: [boolean, Snippet, string][] = [
      [true, produced, t('flowp.legend.produced')],
      [true, upToDate, t('flowp.legend.upToDate')],
      [true, late, t('flowp.legend.late')],
      [!!shown.reads.unjudged, unjudged, t('flowp.line.unmeasured')],
      [!!shown.stopped_groups, stopped, t('flowp.legend.stopped')],
      [!!shown.topics?.some((n) => n.readers === 0 && n.no_reader), noReader, t('flowp.legend.noReader')],
      [true, width_, t('flowp.legend.width')],
    ];
    return all.filter(([on]) => on).map(([, signe, texte]) => ({ signe, texte }));
  });

  // flow-as-flow, flow-as-table: written here for the guard of the identifiers.
  const views = [
    { forme: 'drawing' as const, id: 'draw', testid: 'flow-as-flow' },
    { forme: 'table' as const, id: 'table', testid: 'flow-as-table' },
  ];
</script>

<svelte:window onkeydown={escape} />

{#snippet produced()}<svg width="26" height="9"><rect width="26" height="9" fill="url(#fl-in)" /></svg>{/snippet}
{#snippet upToDate()}<svg width="26" height="9"><rect width="26" height="9" fill="url(#fl-ok)" /></svg>{/snippet}
{#snippet late()}<svg width="26" height="9"><rect width="26" height="9" fill="url(#fl-late)" /></svg>{/snippet}
{#snippet unjudged()}<svg width="26" height="9"><rect width="26" height="9" fill="url(#fl-mute)" /></svg>{/snippet}
{#snippet stopped()}<svg width="26" height="9"><rect width="26" height="9" fill="url(#gd-stuck)" /></svg>{/snippet}
{#snippet noReader()}<svg width="24" height="12"><path d="M0 6h20" stroke="var(--disk)" stroke-width="2" stroke-dasharray="4 3" /><path d="M22 1v10" stroke="var(--disk)" stroke-width="2.4" stroke-linecap="round" /></svg>{/snippet}
{#snippet width_()}{/snippet}
{#snippet colours()}<svg width="26" height="9"><defs><linearGradient id="fl-hues" x1="0" x2="1"><stop offset="0" stop-color="var(--series-1)" /><stop offset=".34" stop-color="var(--series-3)" /><stop offset=".67" stop-color="var(--series-4)" /><stop offset="1" stop-color="var(--series-2)" /></linearGradient></defs><rect width="26" height="9" fill="url(#fl-hues)" opacity=".7" /></svg>{/snippet}
{#snippet cellOk()}<svg width="9" height="14"><rect width="9" height="14" rx="3" fill="var(--series-2)" /></svg>{/snippet}
{#snippet cellLate()}<svg width="9" height="14"><rect width="9" height="14" rx="3" fill="var(--warn)" /></svg>{/snippet}
{#snippet cellBad()}<svg width="9" height="14"><rect width="9" height="14" rx="3" fill="var(--bad)" /></svg>{/snippet}
{#snippet partNumber()}<svg width="16" height="16"><rect x=".5" y=".5" width="15" height="15" rx="4" fill="var(--surface)" stroke="var(--series-1)" /><text x="8" y="12" text-anchor="middle" font-size="12" font-weight="600" fill="var(--text)">3</text></svg>{/snippet}
{#snippet cellIdle()}<svg width="10" height="14"><rect x=".5" y=".5" width="9" height="13" rx="3" fill="none" stroke="var(--disk)" stroke-dasharray="3 3" /></svg>{/snippet}
{#snippet kOut()}<svg width="24" height="12"><rect width="24" height="12" rx="3" fill="url(#fl-k-out)" /></svg>{/snippet}
{#snippet kIn()}<svg width="24" height="12"><rect width="24" height="12" rx="3" fill="url(#fl-k-in)" /></svg>{/snippet}
{#snippet kFar()}<svg width="24" height="12"><rect width="24" height="12" rx="3" fill="url(#fl-k-far)" /></svg>{/snippet}
{#snippet median()}<svg width="24" height="12"><path d="M0 6h24" stroke="var(--text)" stroke-width="1.5" stroke-dasharray="2 3" /></svg>{/snippet}
{#snippet animation()}
  <!-- The replication has its line here: it carries its total. -->
  {#if byBroker && shown}
    <span class="move" data-testid="flow-replication">{@render kFar()} {mute ? t('flowp.legend.replication') : `${t('flowp.legend.replication')}, ${t('flowp.legend.total', { v: t('flowp.top.rate', { v: kilo(shown.replication) }) })}`}</span>
  {/if}
  <label class="move"><input type="checkbox" role="switch" bind:checked={animate} disabled={prefs.reducedMotion} data-testid="flow-animate" /> {t('flowp.legend.animation')}</label>
{/snippet}

{#snippet advised()}
  <span><Named text={todo} names={[opened]} /></span>
  {#if onlyLate}<div><a class="act only-late" href={onlyLate} data-testid="flow-advice">{t('flowp.do.onlyLate')}</a></div>{/if}
{/snippet}

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: (missing ? undefined : told?.name) ?? cluster }} testid="flow-photo" />{/if}
  {#if noted}{#key `${noted.kind}:${noted.name}`}<ObjectActs {cluster} object={{ kind: noted.kind, name: noted.name }} fixed={noted.kind !== 'cluster'} host={noteHost} />{/key}{/if}
  <ExportButton {cluster} view={address.table ? 'flow-list' : 'flow'} title={t('export.title.flow')} {at} {filters} formats={address.table ? [{ id: 'csv' }, { id: 'json' }] : [{ id: 'json' }]} start={exportJob} />
{/snippet}

{#snippet detail()}
  {#if comparison && vs !== undefined}<Compare said={comparison} compare={flow?.compare} {vs} playHref={playHref(vs, comparison.recent)} onreload={() => poll.reload()} />{/if}
  {#if missing && address.lu}<p class="gone" data-testid="flow-detail-gone">{t(byPathAxis ? 'flowp.path.gone' : 'flowp.state.gone', { name: address.lu.name })}</p>{/if}
  {#if byPathAxis && shown}<PathDetail {cluster} name={spoken} entire={answeredAll} {at} {keep} flow={address.lu && !missing && fineAsk !== null ? fine : shown} whole={shown} lu={missing ? null : address.lu} {mute} onnarrow={open ? () => onagain(address.lu!) : undefined} onall={address.zoom ? seeAll : undefined} onclose={address.lu ? close : undefined} />{:else if shown && told}<Detail {cluster} {base} {at} {keep} flow={shown} here={alone === shown ? undefined : alone!} lu={told} {mute} note={advice?.note} {onlit} onclose={address.lu && !missing ? close : undefined} />{/if}
{/snippet}

<Screen id={screenId} fil={levels} {etat} aide={help} pied={flow ? foot : undefined} tient droite={told || comparison || (byPathAxis && shown && !nothing) ? detail : undefined} droiteSansTitre conseilsEnTete voies={!flow || (address.axis !== 'broker' && (address.lu?.kind === 'topic' || address.lu?.kind === 'group')) ? undefined : address.axis === 'broker' ? [{ href: keep(base), testid: 'flow-on-map' }] : [{ href: physical, testid: 'flow-physical-view', title: t('flow.viewHelp') }]}>
  {@render banners?.()}
  {#if poll.status === 'notfound' || poll.status === 'nodata'}
    <div class="state panel" data-testid="no-data"><strong>{t('panel.noData')}</strong><p class="muted">{t('panel.noDataHelp')}</p></div>
  {:else if poll.status === 'failed' && !flow}
    <div class="state panel" data-testid="flow-error">
      <strong>{t('common.error', { msg: poll.message })}</strong>
      <button type="button" onclick={() => poll.reload()}>{t('flowp.state.retry')}</button>
    </div>
  {:else if !flow || !shown || !top}
    <p class="muted loading">{poll.status === 'waiting' ? t('panel.firstReading') : t('flowp.state.reading')}</p>
  {:else}
    <div class="stack" bind:clientWidth={width}>
      {#if poll.status === 'failed'}
        <div class="banner warn" data-testid="flow-stale">{t('flowp.state.failed', { time: timeOfDay(flow.at) })} <button type="button" onclick={() => poll.reload()}>{t('flowp.state.retry')}</button></div>
      {/if}
      {#if flow.series_unavailable}<p class="banner warn">{t('flowp.state.noCurves')}</p>{/if}
      <!-- Shown alone, a broker has its own figures in the drawing: those above are not reduced to it, and say what they count. -->
      <Indicators testid="flow-band" verdict={top.verdict} {items} />
      <ChoiceLine name="flow-by" lead={t('flowp.lead')} {before} question={t('flowp.by.word')} {axes} axe={address.axis} onaxe={(v) => router.set(chooseAxis(v as Axis, address.lu, address.table))} vues={views} vue={address.table ? 'table' : 'draw'} onvue={(v) => router.set(chooseView(v === 'table', address.lu, address.axis))} />
      <div bind:this={noteHost} data-testid="note-host"></div>
      <div class="view" data-anchor="dessin">
        <Card testid="flow" plein legende={legend} apres={legend ? animation : undefined}>
          {#if !unknown}
            <div class="find" data-anchor="filtre" class:over class:ends={byPath && over} class:room={byPath && !shown?.topics?.some((n) => n.kind === 'family')} class:crowd={lanes && crowd} style:right={over ? `${right}px` : undefined} style:--libre={byPath && over ? `${pathColumns(room).b0 - 208}px` : undefined}><Filter flow={flow!} zoom={address.zoom} {natures} path={byPathAxis} /></div>
          {/if}
          {#if unknown}
            <Empty testid="flow-unknown" phrase={t('flowp.state.noFamily', { name: family ?? '' })} />
          {:else if nothing && family?.startsWith('_')}
            <!-- A leading "_" is a technical topic: the flows leave them out. -->
            <Empty testid="flow-none" phrase={t('flowp.state.internalFamily', { name: family })} action={{ texte: t('flowp.state.seeTopics'), testid: 'flow-internal-topics', href: keep(`${base}/org`, { tab: 'topics', family, nature: 'all' }) }} />
          {:else if nothing && filtered}
            <div class="none" data-testid="flow-filter-none">
              <Empty testid="flow-none" phrase={byPathAxis && q ? t('flowp.path.noMatch', { q: shown?.search?.unknown?.join(' ') || q }) : t('flowp.state.noMatch', { time: timeOfDay(flow.at) })} action={{ texte: t('flowp.state.clearFilter'), testid: 'flow-filter-none-all', onclick: () => router.set({ q: null, trouble: null, unread: null, nature: null }) }} />
            </div>
          {:else if nothing}
            <Empty testid="flow-none" phrase={t('flowp.state.empty')} />
          {:else if byBroker}
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div class="sheet" bind:this={drawing} bind:clientWidth={room} onclick={(e) => address.lu && inVoid(e) && close()}>
              <DrawDefs />
              <Defs />
              <DrawBox label={t('flowp.by')} minW={room >= 800 ? 800 : 900} minH={brokersHeight(shown)}>
                {#snippet children(w, h)}
                  {@const d = brokersOf(w, h)}
                  <Brokers f={d.f} flow={alone!} here={alone !== shown} chosen={d.chosen} {open} {mute} {moving} links={rest} {onpick} />
                {/snippet}
              </DrawBox>
            </div>
          {:else if address.table}
            <DrawDefs />
            <Defs />
            <div bind:this={drawing}>
              {#if address.axis === 'path'}<PathTable flow={shown} lu={told} {mute} {onpick} />{:else}<Table flow={shown} axis={address.axis} lu={told} {period} {mute} links={rest} {onpick} />{/if}
            </div>
          {:else if byPath}
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div class="sheet" bind:this={drawing} bind:clientWidth={room} onclick={(e) => address.lu && inVoid(e) && close()}>
              <DrawDefs />
              <Defs />
              <Path bind:numbered {mute} flow={shown} {fine} chosen={missing ? null : address.lu} zoomed={address.zoom} {at} next={nextOf} {onpick} {onagain} {palette} animated={moving} />
            </div>
          {:else if lanes}
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div class="sheet" bind:this={drawing} bind:clientWidth={room} onclick={(e) => address.lu && inVoid(e) && close()}>
              <DrawDefs />
              <Defs />
              <!-- From 800 px the columns fit; narrower, the drawing alone scrolls. -->
              <DrawBox label={t('flowp.by')} minW={room >= 800 ? 800 : 900}>
                {#snippet children(w, h)}
                  {@const d = frameOf(w, h)}
                  <Lanes f={d.f} marks={d.marks} flow={shown} {crowd} {period} chosen={d.chosen} {open} {lit} {mute} {moving} links={rest} {onpick} />
                {/snippet}
              </DrawBox>
            </div>
          {/if}
        </Card>
      </div>
    </div>
  {/if}
</Screen>

<style>
  /* A sentence of a button: it wraps in the column instead of leaving it. */
  a.act.only-late {
    height: auto;
    white-space: normal;
  }
  .stack,
  .view {
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
  }
  .stack {
    gap: var(--s2);
  }
  .view {
    flex: 1;
    min-height: 420px;
  }
  .view > :global(.carte) {
    flex: 1;
  }
  .sheet {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-width: 0;
  }
  .view > :global(.carte) {
    position: relative;
  }
  .find {
    display: flex;
    justify-content: flex-end;
    min-width: 0;
    padding-bottom: var(--s1);
  }
  .find.over {
    position: absolute;
    top: var(--s2);
    z-index: 2;
    padding: 0;
  }
  .find :global(.champ) {
    width: 11rem;
    height: 28px;
  }
  /* In a crowd the head « msg/s » stands left of the field. */
  .find.over.crowd :global(.champ:not(:has(.jeton))) {
    width: 9rem;
  }
  .find :global(.champ:has(.jeton)) {
    width: 19rem;
  }
  /* End to end, the field never covers the head « Topics » (--libre: what is left between the two heads). */
  .find.ends :global(.champ) {
    max-width: var(--libre);
  }
  .find.ends :global(.champ:has(.jeton)) {
    width: 13rem;
  }
  .find.ends.room :global(.champ:has(.jeton)) {
    width: 17rem;
  }
  @media (min-width: 1400px) {
    .find.ends :global(.champ:not(:has(.jeton))) {
      width: 15rem;
    }
  }
  @media (min-width: 1280px) {
    /* A token and the words typed beside it, « payments broker 3 » in whole. */
    .find.ends.room :global(.champ:has(.jeton)) {
      width: 19rem;
    }
  }
  .find :global(.champ input:placeholder-shown) {
    text-overflow: ellipsis;
  }
  .find :global(.champ .jeton) {
    max-width: 12rem;
  }
  .find :global(.champ input),
  .find :global(.vide) {
    min-width: 3rem;
  }
  /* On a phone the total of the copies takes a second line rather than widen the page. */
  @media (max-width: 800px) {
    .view :global(.carte .apres) {
      flex-shrink: 1;
      min-width: 0;
      white-space: normal;
    }
  }
  .move {
    display: inline-flex;
    align-items: center;
    gap: var(--s2);
    margin: 0;
  }
  .move + .move {
    margin-left: var(--s4);
  }
  /* A switch: the knob slides to the right when the dashes run. */
  .move input {
    appearance: none;
    position: relative;
    width: 30px;
    height: 16px;
    margin: 0;
    border-radius: 999px;
    background: var(--border-strong);
    cursor: pointer;
  }
  .move input::after {
    content: '';
    position: absolute;
    top: 2px;
    left: 2px;
    width: 12px;
    height: 12px;
    border-radius: 50%;
    background: var(--surface);
  }
  .move input:checked {
    background: var(--accent);
  }
  .move input:checked::after {
    left: 16px;
  }
  .gone {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .none {
    display: flex;
    flex: 1;
    height: 100%;
  }
</style>
