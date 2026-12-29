<script lang="ts">
  // Data, Topics: which topics weigh, and which ones are in trouble? The verdict and five figures, then one map of the topics whose
  // surface follows their size. All of it is in the address; an address of the former screen is translated once, on arrival.
  import { topicCriteres } from '../../lib/criteres';
  import type { FootCurve } from './footReading';
  import { silentSources } from '../../lib/collection';
  import { onMount, untrack, type Snippet } from 'svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import { viewPhoto } from '../../lib/photoView';
  import { clusters } from '../../lib/clusters.svelte';
  import TopicCreate from '../../components/TopicCreate.svelte';
  import TopicNatureFilter from '../../components/TopicNatureFilter.svelte';
  import OrgOrphans from '../../components/OrgOrphans.svelte';
  import ActionBar, { type ActionItem } from '../../components/frame/ActionBar.svelte';
  import Card from '../../components/frame/Card.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import Empty from '../../components/frame/Empty.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import Screen from '../../components/frame/Screen.svelte';
  import DrawBox from '../../components/group/draw/DrawBox.svelte';
  import DrawDefs from '../../components/group/draw/DrawDefs.svelte';
  import Sign from '../../components/group/draw/Sign.svelte';
  import { closed } from '../../lib/actions';
  import { api, type ShortTopicsPage } from '../../lib/api';
  import type { Distribution } from '../../lib/api/topics';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../../lib/export';
  import { health as konciergeHealth } from '../../lib/health.svelte';
  import type { Etat } from '../../lib/frame.svelte';
  import { shortTime } from '../../lib/format';
  import { t, tn, tk, tnk } from '../../lib/i18n';
  import { tint } from '../../lib/groupDraw';
  import { count, span } from '../../lib/groupSay';
  import { spanWords } from '../../lib/heat';
  import { periodColumns } from '../../lib/period';
  import { listFilters, FILTER_PARAMS } from '../../lib/listFilters';
  import { again } from '../../lib/again.svelte';
  import { heldFilters, topicsUndo, topicsZoom } from '../../lib/zoomOn';
  import type { Poll } from '../../lib/poll.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import { RED_STATES, statePills, stateKey, type StateStroke } from '../../lib/topicState';
  import { lineFits } from '../../lib/topFit';
  import { readAddress, toggleStates, translate } from './address';
  import { TopicsData } from './data.svelte';
  import Detail from './Detail.svelte';
  import FamilyDetail from './FamilyDetail.svelte';
  import Filters from './Filters.svelte';
  import Drawing from './Map.svelte';
  import { MANY } from './map';
  import Heavy from './Heavy.svelte';
  import Batches, { batchesHeight } from './batches/Batches.svelte';
  import BatchesTable from './batches/BatchesTable.svelte';
  import { BatchesData } from './batches/data.svelte';
  import { lotAdvice, lotSentence } from './batches/lotAdvice';
  import LotsDetail from './batches/LotsDetail.svelte';
  import LotsSuite from './batches/LotsSuite.svelte';
  import Split from './Split.svelte';
  import { faultyCount, heaviestRows, listed, splitAlone, splitCause, splitLines, splitRest, SPLIT_ALONE_H, SPLIT_LINE_H, SPLIT_NARROW } from './split';
  import SplitAlone from './SplitAlone.svelte';
  import Table from './Table.svelte';
  import Time from './Time.svelte';
  import type { TimeAxisKind } from './time';
  import { advice, axisCounts, cardSays, choose, orphansSaid, topline } from './top';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  onMount(() => {
    const patch = translate(router.query);
    if (patch) router.set(patch);
  });

  const address = $derived(readAddress(router.query));
  // The chips and the field of the head, which lie on the first line of the map.
  let fieldW = $state(0);
  const q = $derived(router.query.get('q') ?? '');
  const filters = $derived(listFilters(router.query, 'topics'));
  const states = $derived(address.states.join(',') || undefined);
  const data: TopicsData = new TopicsData({
    get cluster() { return cluster; },
    get at() { return at; },
    get query() { return { q: q || undefined, ...filters, state: states }; },
    get curves() { return wanted; },
    get time() { return timed; },
    get split() { return splitting; },
  });
  const lots = new BatchesData({ get cluster() { return cluster; }, get at() { return at; }, get keep() { return lotsKeep; } });
  // The filters of the screen narrow the axis Lots: by the names of the list when it is read whole, else by the text searched in the name.
  const lotsKeep = $derived.by((): ((name: string) => boolean) | undefined => {
    if (!filtered || !page || !settled) return undefined;
    if (rows.length >= page.total) {
      const names = new Set(rows.map((r) => r.name));
      return (n) => names.has(n);
    }
    const needle = q.trim().toLowerCase();
    return needle ? (n) => n.toLowerCase().includes(needle) : undefined;
  });
  const OFFERED = ['size', 'produced', 'read', 'lag', 'retention'] as const;
  const axis = $derived(OFFERED.find((a) => a === address.axis) ?? 'size');
  const splittable = $derived(!!data.page?.summary?.split);
  const splitting = $derived(address.axis === 'split' && splittable);
  // The batches are read for the tag of their axis; the axis is drawn while they are read, then only when they are measured.
  const lotting = $derived(address.axis === 'batches' && (lots.pending || lots.measured));
  const lotSay = (k: string, v?: Record<string, string | number>) => tk(k, v);
  const lotsChosen = $derived(lots.chosen(address.lu?.kind === 'topic' ? address.lu.name : undefined, address.view === 'table'));
  const lotA = $derived(lotting && lots.batching ? lotAdvice(lotsChosen.topic, !lots.toRegroup.length && !address.lu ? lots.nothing : undefined, lotSay, lots.batching.regroup) : undefined);
  const staleAt = $derived(lots.stale === undefined ? undefined : t('tboard.lots.stale', { h: shortTime(lots.stale) }));
  const gathered = $derived(data.page?.summary?.split?.concentrated);
  $effect(() => {
    void [cluster, at];
    untrack(() => register(data.poll));
  });
  const page: ShortTopicsPage | null = $derived(data.page);
  const rows = $derived(page?.items ?? []);
  const settled = $derived(data.settled({ q: q || undefined, ...filters, state: states }));
  const failed = $derived(data.poll.status === 'failed');
  const says = $derived(cardSays({ page: !!page, settled, rows: rows.length, failed }));
  const inTime = $derived(address.view === 'time' && axis !== 'retention');
  const win = $derived(router.query.get('win'));
  const length = $derived(periodColumns(win));
  const timed = $derived(
    inTime && page
      ? { of: rows.length > MANY ? ('families' as const) : ('topics' as const), bys: axis === 'produced' || axis === 'read' ? (['produced', 'read'] as const).slice() : axis === 'size' ? (['size', 'growth'] as const).slice() : [axis as 'lag'], win }
      : null,
  );
  const overTime = $derived(data.time(data.timeKey({ cluster, at, curves: null, time: timed, split: false, query: { q: q || undefined, ...filters, state: states } })));
  const parts = $derived(data.split(data.splitKey({ cluster, at, curves: null, time: null, split: splitting, query: { q: q || undefined, ...filters, state: states } })));
  const alone = $derived(parts && faultyCount(parts.view.header) === 1 ? splitAlone(parts) : null);
  const byName = $derived(new Map(rows.map((r) => [r.name, r])));
  const lines = $derived(parts && faultyCount(parts.view.header) > 1 ? splitLines(parts.view, (n) => byName.get(n)?.rate) : []);
  const heavyRows = $derived(parts && address.view === 'table' ? heaviestRows(parts.view.heaviest) : null);
  // Since when nothing answers: the figures on screen are those of then.
  const stale = $derived(data.poll.status === 'failed' && data.page ? data.readAt / 1000 : undefined);
  // A curve for each tile only as long as each has a name; crowded, only the box of a family of one topic has the room for one.
  const crowded = $derived(rows.length > MANY);
  const lone = $derived.by(() => {
    const held = new Map<string, number>();
    for (const r of rows) held.set(r.family ?? r.name, (held.get(r.family ?? r.name) ?? 0) + 1);
    return [...held.values()].includes(1);
  });
  const wanted: 'read' | 'produced' | 'lag' | null = $derived(page && !inTime && !splitting && !lotting && (!crowded || lone) ? (axis === 'retention' ? null : axis === 'read' || axis === 'lag' ? axis : ('produced' as const)) : null);
  const heat = $derived(data.heat(data.curvesKey({ cluster, at, curves: wanted, time: null, split: false, query: { q: q || undefined, ...filters, state: states } })));
  const curves = $derived(new Map<string, FootCurve>(heat.map((r) => [r.name, r])));
  const usual = $derived(new Map<string, { now: number; value: number }>(heat.flatMap((r) => (r.usual?.rate?.now !== undefined && r.usual.rate.value !== undefined ? [[r.name, { now: r.usual.rate.now, value: r.usual.rate.value }]] : []))));

  // ── the figures
  let width = $state(0);
  const top = $derived.by(() => {
    if (!page?.summary || !settled) return null;
    const of = (narrow: boolean) => topline({ rows, summary: page.summary!, stale, now: Date.now() / 1000, narrow, words: { t: tk, tn: tnk }, readAt: page.read_at });
    const long = of(false);
    return !width || lineFits(long.verdict, long.items, width) ? long : of(true);
  });
  // Each figure leads to the list it counts: the filters of the address stay, a figure of one state sets it.
  const held = $derived(heldFilters(router.query, ['q', ...FILTER_PARAMS]));
  const items = $derived((top?.items ?? []).map((i) => ({ ...i, href: keep(`${base}/org`, { ...held, tab: 'topics', ...(i.state ? { state: i.state } : {}) }) })));
  const muted = $derived(at === undefined ? (silentSources(konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells ?? [])) : []);
  const etat = $derived.by<Etat | undefined>(() => {
    const s = page?.summary;
    // Before the first reading nothing is said sound: an empty advice would read « Nothing ».
    if (!page && !failed) return { niveau: 'mute', texte: t('tboard.reading'), conseils: [{ texte: t('tboard.reading') }] };
    if (page && !settled) {
      const texte = t(failed ? 'tboard.failed' : 'tboard.reading');
      return { niveau: 'mute', texte, conseils: [{ texte }] };
    }
    if (!top || !s) return undefined;
    // Read, and none: not « not read yet ».
    if (!s.total) return { niveau: 'mute', texte: t('tboard.top.none'), rien: t(filtered ? 'tboard.advice.noMatch' : 'tboard.empty') };
    // A silent source: the figures are those it last gave, so nothing is said sound or at fault.
    if (muted.length) return { niveau: 'mute', texte: t('tboard.pill.unknown'), conseils: advices };
    const act = RED_STATES.reduce((a, c) => a + (s.states[c] ?? 0), 0);
    const niveau = top.verdict.niveau === 'note' ? 'mute' : top.verdict.niveau;
    const texte = act ? tn('tboard.pill.act', act) : niveau === 'mute' ? t('tboard.pill.mute') : niveau === 'ok' ? t(s.total > 1 ? 'tboard.pill.sound' : 'tboard.pill.one') : top.verdict.nom;
    return { niveau, texte, conseils: advices };
  });

  // « Que faire ? »: one sentence and the way it sends to.
  const said = $derived.by(() => {
    const s = page?.summary;
    if (!s) return undefined;
    // A source that no longer answers comes first: every other sentence would rest on what it last said.
    const silent = muted[0];
    if (silent) return { texte: t('donnees.topics.advice.mute'), texteTestid: 'topics-advice-mute', href: href('/koncierge/health', { cluster, source: silent.source }), testid: 'topics-advice-mute-link' };
    // On the lots, it is about the lots of the topic chosen, and of nothing else.
    // A topic asked for by the address and not measured is named too.
    const lotName = lotsChosen.name ?? (address.lu?.kind === 'topic' ? address.lu.name : undefined);
    if (lotA) return { texte: lotSentence(lotA, lotName ?? '', lotSay), gras: [lotName], texteTestid: `topics-advice-lots-${lotA.kind}`, suite: lotsSuite };
    // On the partitioning, the advice is about the topic to take up again.
    if (splitting && lines.length && at === undefined && stale === undefined) {
      const l = lines.find((x) => x.topic === chosen?.name) ?? lines[0];
      const texte = l.none === 'enough' ? t('tboard.split.advice.enough', { topic: l.topic })
        : l.reason?.kind === 'consumers' && l.reason.group ? t('tboard.split.advice.members', { group: l.reason.group })
        : l.proposed !== null ? tn('tboard.split.advice.add', l.proposed, { topic: l.topic, from: l.partitions, to: l.proposed }) : t('tboard.split.advice.look', { topic: l.topic });
      return { texte, gras: [l.topic, l.reason?.group], texteTestid: 'topics-advice-split', href: keep(`${base}/t/${enc(l.topic)}`), testid: 'topics-advice-split-link' };
    }
    if (splitting && alone && at === undefined && stale === undefined) {
      const shares = alone.shares?.produced;
      const texte = alone.none === 'enough'
        ? t(shares === undefined || shares === null ? 'tboard.split.advice.enough' : alone.hot.length === 2 ? 'tboard.split.advice.two' : 'tboard.split.advice.enoughShare', { topic: alone.topic, list: listed(alone.hot.slice(0, 3).map((i) => `p${i}`), (a, b) => t('tboard.split.and', { a, b })), p: t('tboard.split.percent', { v: String(Math.round((shares ?? 0) * 100)) }) })
        : alone.proposed !== null ? tn('tboard.split.advice.add', alone.proposed, { topic: alone.topic, from: alone.partitions, to: alone.proposed }) : t('tboard.split.advice.look', { topic: alone.topic });
      return { texte, gras: [alone.topic], texteTestid: 'topics-advice-split', href: keep(`${base}/t/${enc(alone.topic)}`), testid: 'topics-advice-split-link' };
    }
    const a = advice({ rows, summary: s, chosen, stale, past: at !== undefined, words: { t: tk, tn: tnk } });
    if (!a) return undefined;
    const to = a.health ? href('/koncierge/health', { cluster }) : a.group ? keep(`${base}/g/${enc(a.group)}`) : a.topic ? keep(`${base}/t/${enc(a.topic)}`) : undefined;
    const kind = a.health ? 'mute' : a.group || a.topic ? 'faulty' : s.states.no_reader ? 'unread' : 'none';
    return { texte: a.texte, gras: [a.topic, a.group], texteTestid: `topics-advice-${kind}`, href: to, testid: `topics-advice-${kind}-link` };
  });

  // ── the card
  const filtered = $derived(!!q || states !== undefined || FILTER_PARAMS.some((p) => !!router.query.get(p)));
  // A family chosen on the map takes the column: no topic is then chosen.
  const family = $derived(address.lu?.kind === 'family' && rows.some((r) => r.family === address.lu!.name) ? address.lu.name : undefined);
  const chosen = $derived(page?.summary && !family && !(lotting && !lotsChosen.name) ? choose(rows, page.summary, lotting ? { kind: 'topic', name: lotsChosen.name! } : address.lu ?? (splitting && (alone || lines.length) ? { kind: 'topic', name: alone?.topic ?? lines[0].topic } : null)) : undefined);
  const row = $derived(chosen && rows.find((r) => r.name === chosen.name));
  // Said only of a list read whole: a topic out of the filters or of the page may well exist.
  const gone = $derived(address.lu?.kind === 'topic' && page && !filtered && rows.length >= page.total && !rows.some((r) => r.name === address.lu!.name) ? address.lu.name : undefined);
  const clearFilters = () => router.set(Object.fromEntries(['q', 'offset', ...FILTER_PARAMS].map((p) => [p, null])));
  // The partitioning has a narrow form, whose height is the sum of its boxes.
  let splitWidth = $state(0);
  const narrowSplit = $derived(splitWidth > 0 && splitWidth < SPLIT_NARROW);
  // Few topics to take up again leave room under their lines: the one chosen is told there.
  const few = $derived(splitting && lines.length > 0 && parts !== null && faultyCount(parts.view.header) <= 4);
  const under = $derived(few ? (lines.find((l) => l.topic === row?.name) ?? lines[0]).topic : null);
  /** Where the drawing of the one chosen starts: its boxes come under the last line. */
  const underAt = $derived(narrowSplit ? 74 + lines.length * SPLIT_LINE_H + 40 : 44 + 44 * lines.length);
  let toldRead = $state.raw<{ topic: string; dist: Distribution | null; members: number; failed?: string } | null>(null);
  $effect(() => {
    const [c, name] = [cluster, under];
    if (name === null) return;
    const stop = new AbortController();
    Promise.all([api.distribution(c, name, undefined, stop.signal), api.topicGroups(c, name, undefined, stop.signal)]).then(
      ([dist, readers]) => (toldRead = { topic: name, dist, members: Math.max(0, ...readers.map((r) => r.members)) }),
      (e: unknown) => {
        if (!stop.signal.aborted) toldRead = { topic: name, dist: null, members: 0, failed: e instanceof Error ? e.message : String(e) };
      },
    );
    return () => stop.abort();
  });
  const told = $derived(parts && toldRead && toldRead.topic === under ? splitAlone({ view: parts.view, dist: toldRead.dist, members: toldRead.members }, toldRead.topic) : null);
  // The first click chooses; the second shows a family alone, and opens the page of a topic where the menu holds it.
  const zoom = again({ narrow: topicsZoom, widen: topicsUndo });
  const onpick = (name: string) => zoom.pick(`topic:${name}`);
  // A topic with no family stands for itself on the map.
  const onfamily = (name: string) => (rows.some((r) => r.family === name) ? zoom.pick(`family:${name}`) : onpick(name));
  const nextOf = (kind: 'topic' | 'family', name: string) => zoom.next(`${kind}:${name}`, name);
  const splitHeight = $derived(
    !narrowSplit ? (few ? underAt + 356 : 400) : alone ? SPLIT_ALONE_H + 90 : 74 + lines.length * SPLIT_LINE_H + 60 + (few ? SPLIT_ALONE_H : 0) + 90,
  );
  let noteHost = $state<HTMLElement>();
  // A line of the time is a topic, or a family where they are too many.
  const ontime = (key: string, families: boolean) => (families ? onfamily(key) : onpick(key));
  // Over 7 days and more the server keeps what it computed: the bubble of the title says how old it is.
  const aged = $derived.by(() => {
    const made = inTime && at === undefined && length.step >= 7200 ? overTime.period?.computed : undefined;
    return made && Date.now() - made >= 60_000 ? t('otime.age', { d: span((Date.now() - made) / 1000) }) : undefined;
  });
  // Under this height the lines would run into one another: the drawing scrolls.
  const timeHeight = $derived(Math.max(320, 62 + 15 * (crowded ? new Set(rows.map((r) => r.family ?? r.name)).size : rows.length)));

  // The legend of the states filters the map: a pill holds the codes of one word.
  const pills = $derived(page?.summary ? statePills(page.summary.states, address.states) : []);
  function onstate(word: string) {
    const pill = pills.find((p) => p.word === word);
    if (pill) router.set({ state: toggleStates(address.states, pill.codes) }, false);
  }
  const counts = $derived(page?.summary && settled ? axisCounts(page.summary) : undefined);
  const late = $derived(counts?.lag ? t('tboard.axis.of', { n: counts.lag, total: page!.summary!.total }) : undefined);

  // ── the legend (its snippets are declared in the markup, hence read only when drawn)
  const SIGNS: Record<StateStroke, Snippet> = $derived({ bad: badSign, warn: warnSign, dashed: dashedSign, hatched: hatchedSign, plain: plainSign });
  const timeLegend = $derived([
    ...(axis === 'produced' || axis === 'read'
      ? [{ signe: daySign, texte: t('tboard.time.produced') }, { signe: underSign, texte: t('tboard.time.read') }]
      : axis === 'lag'
        ? [{ signe: scaleSign, texte: t('tboard.sign.scale') }]
        : [{ signe: keptSign, texte: t('tboard.time.grew') }]),
    { signe: noSign, texte: t('tboard.time.ownScale') },
  ]);
  const legend = $derived(
    [...(crowded ? [{ signe: plainSign, texte: t('tboard.sign.one') }] : []), ...(axis === 'lag'
      ? [{ signe: scaleSign, texte: t('tboard.sign.scale') }]
      : axis === 'retention'
        ? [{ signe: keptSign, texte: t('tboard.sign.kept') }, { signe: unreadSign, texte: t('tboard.sign.unread') }, ...(rows.some((r) => r.erased) ? [{ signe: stuckSign, texte: t('tboard.sign.lost') }] : [])]
      : [{ signe: washSign, texte: t(axis === 'read' ? 'tboard.sign.washRead' : 'tboard.sign.wash') }, ...(curves.size && !crowded ? [{ signe: daySign, texte: t(axis === 'read' ? 'tboard.sign.dayRead' : 'tboard.sign.dayProduced') }] : [])])]
  );

  const tabled = $derived(!splitting && !lotting && address.view === 'table');

  // The entries of the catalogue whose topic is gone are listed under the table: from the drawing, the advice counts them and leads there.
  let orphansRead = $state.raw({ cluster: '', n: 0 });
  $effect(() => {
    // Read again on every change of view: they are emptied under the table.
    const [c] = [cluster, router.query.get('as')];
    const stop = new AbortController();
    api.orphans(c, stop.signal).then((r) => (orphansRead = { cluster: c, n: r.total }), () => {});
    return () => stop.abort();
  });
  const orphans = $derived(orphansSaid(orphansRead, cluster, at));
  const orphaned = $derived(orphans && !tabled && !splitting ? { texte: tn('catalog.orphans', orphans), texteTestid: 'topics-advice-orphans', href: keep(`${base}/org`, { tab: 'topics', as: 'table' }), testid: 'topics-advice-orphans-link' } : undefined);
  const advices = $derived([said, orphaned].filter((a) => a !== undefined));
  // The topics beyond what one answer serves: the drawing is of the biggest, and leads to the table for all.
  const left = $derived(page ? page.total - rows.length : 0);
  const toTable = () => router.set({ as: 'table', sort: at === undefined ? 'bytes' : 'partitions', dir: 'desc', offset: null });
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);
  const DRAWING = { forme: 'drawing' as const, id: 'drawing', testid: 'org-as-blocks' };
  const TABLE = { forme: 'table' as const, id: 'table', testid: 'org-as-table' };
  const views = $derived(splitting || lotting || axis === 'retention' ? [DRAWING, TABLE] : [DRAWING, { forme: 'time' as const, id: 'time', testid: 'org-as-time' }, TABLE]);

  const risk = $derived(counts?.retention ? t('tboard.axis.atRisk', { n: count(counts.retention) }) : undefined);

  // ── the header and the foot of the column
  let creating = $state(false);
  const entry = $derived<ActionItem[]>(
    [null, 'past'].includes(closed(cluster, at))
      ? [{ id: 'create', libelle: t('action.title.create'), presse: creating, onclick: () => (creating = !creating), testid: 'topic-create-action', icone: 'plus', ferme: at === undefined ? undefined : t('donnees.topics.createPast') }]
      : [],
  );
  const view = 'topics';
  const tone = $derived(axis === 'read' ? '--series-2' : '--series-1');
  const exported = $derived({ q: q || undefined, ...filters, state: states, sort: router.query.get('sort') ?? 'name', desc: router.query.get('dir') === 'desc' || undefined });
  function exportJob(format: Format, when: number) {
    const f = exported;
    return listJob({
      cluster,
      view,
      at: when,
      // A live list is read as the screen shows it, its pages all of one reading (listJob); a list at a date, at that date.
      live: at === undefined,
      filters: f,
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages((offset, date, s) => api.topics(cluster, { ...f, limit: EXPORT_PAGE, offset, at: date }, s)),
    });
  }
  const exportCount = (s: AbortSignal) => api.topics(cluster, { ...exported, limit: 1, offset: 0, at }, s).then((r) => r.total);
  // The photo is dated by the reading, never by the moment of the click; none when no reading is known.
  const photo = () => {
    const r = router.route;
    const when = at ?? data.readAt;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };
</script>

{#snippet acts()}<div class="acts"><TopicNatureFilter natures={page?.natures} hidden={page?.hidden} bar /><ActionBar items={entry} /></div>{/snippet}
{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="topics-photo" />{/if}
  <!-- The note is on the topic chosen: another one, another form. -->
  {#if at === undefined && row}{#key row.name}<ObjectActs {cluster} object={{ kind: 'topic', name: row.name }} host={noteHost} />{/key}{/if}
  <ExportButton {cluster} {view} title={t('export.title.list')} {at} filters={exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} />
{/snippet}
{#snippet rest()}
  {#if left > 0}
    <p class="rest" data-testid="org-blocks-note">{t('tboard.rest.shown', { n: count(rows.length), total: count(page!.total) })} · <button type="button" class="link" onclick={toTable} data-testid="org-blocks-rest">{tn('tboard.rest.table', left, { n: count(left) })}</button></p>
  {/if}
{/snippet}
{#snippet washSign()}
  <svg width="60" height="12" viewBox="0 0 60 12" aria-hidden="true">
    <linearGradient id="tboard-wash" x1="0" x2="1">
      <stop offset="0" style="stop-color: var({tone}); stop-opacity: 0.04" />
      <stop offset="1" style="stop-color: var({tone}); stop-opacity: 0.4" />
    </linearGradient>
    <rect x="0.5" y="0.5" width="59" height="11" rx="3" fill="url(#tboard-wash)" stroke="var(--border-strong)" />
  </svg>
{/snippet}
{#snippet badSign()}<Sign kind="frame" tone="bad" />{/snippet}
{#snippet warnSign()}<Sign kind="frame" tone="warn" />{/snippet}
{#snippet dashedSign()}<Sign kind="frame" dashed />{/snippet}
{#snippet hatchedSign()}<Sign kind="missing" />{/snippet}
{#snippet plainSign()}<Sign kind="frame" />{/snippet}
{#snippet dotSign()}<Sign kind="paint" paint="color-mix(in srgb, var(--bad) 40%, var(--surface))" />{/snippet}
{#snippet keptSign()}<Sign kind="paint" paint={tint('kept', 'bed')} />{/snippet}
{#snippet unreadSign()}<Sign kind="paint" paint="url(#gd-late)" />{/snippet}
{#snippet stuckSign()}<Sign kind="stuck" />{/snippet}
{#snippet scaleSign()}<Sign kind="scale" />{/snippet}
{#snippet daySign()}<Sign kind="day" tint={axis === 'read' ? 'read' : 'produced'} />{/snippet}
{#snippet noSign()}{/snippet}
{#snippet underSign()}<Sign kind="under" />{/snippet}
{#snippet detail()}
  {#if gone}<p class="gone" data-testid="topics-detail-gone">{t('frame.gone', { name: gone })}</p>{/if}
  {#if family}
    <FamilyDetail name={family} topics={rows.filter((r) => r.family === family)} whole={rows.length >= page!.total} {filtered} {cluster} {keep} {at} />
  {:else if lotting && lotsChosen.topic}<LotsDetail topic={lotsChosen.topic} {cluster} {keep} {at} />
  {:else if row}<Detail {row} {cluster} {base} {keep} {at} />{/if}
{/snippet}
{#snippet lotsSuite()}
  {#if lotA}<LotsSuite advice={lotA} />{/if}
{/snippet}

<svelte:window onkeydown={zoom.escape} />

<Screen id="topics" criteres={topicCriteres(router.query)} {fil} {etat} aide={aged} actions={acts} pied={foot} droite={row || family || (lotting && lotsChosen.topic) ? detail : undefined} droiteSansTitre conseilsEnTete tient>
  {@render banners?.()}
  <div class="figures" bind:clientWidth={width}>{#if top}<Indicators testid="summary-band" verdict={top.verdict} {items} />{/if}</div>
  <div bind:this={noteHost} data-testid="note-host"></div>
  {#if creating}<TopicCreate {cluster} onclose={() => (creating = false)} />{/if}
  <ChoiceLine name="org-by" question={t('tboard.by.question')} axes={[{ value: 'size', text: t('donnees.area.size'), testid: 'org-by-size' }, { value: 'produced', text: t('tboard.axis.produced'), testid: 'org-by-produced' }, { value: 'read', text: t('tboard.axis.read'), testid: 'org-by-read' }, { value: 'lag', text: t('tboard.axis.lag'), tag: late, testid: 'org-by-lag' }, { value: 'retention', text: t('tboard.axis.retention'), tag: risk, off: at !== undefined, why: at === undefined ? undefined : t('tboard.axis.pastWhy'), testid: 'org-by-retention' }, ...(splittable || at !== undefined ? [{ value: 'split', text: t('tboard.axis.split'), tag: counts?.split ? t('tboard.axis.of', { n: counts.split, total: page!.summary!.total }) : undefined, off: at !== undefined, why: at === undefined ? undefined : t('tboard.axis.pastWhy'), testid: 'org-by-split' }] : []), { value: 'batches', text: t('tboard.axis.batches'), tag: lots.tag, off: !lots.measured && !lots.pending, why: lots.measured || lots.pending ? undefined : t('tboard.axis.batchesWhy'), testid: 'org-by-batches' }]} axe={lotting ? 'batches' : splitting ? 'split' : axis} onaxe={(v) => router.set({ by: v === 'size' ? null : v, lu: null, sort: null, dir: null, offset: null })} vues={views} vue={inTime ? 'time' : address.view === 'table' ? 'table' : 'drawing'} onvue={(v) => router.set({ as: v === 'drawing' ? null : v, sort: null, dir: null, offset: null })} />
  <!-- The table has its own reading: it stays when the whole one fails, and the failure is said above it. -->
  {#if failed && (tabled ? says !== 'none' : says === 'rows' || says === 'none')}
    <p class="failed" role="alert">{page ? '' : `${t('tboard.failed')} `}{data.poll.message} <button type="button" onclick={() => data.poll.reload()} data-testid="org-list-retry">{t('tboard.retry')}</button></p>
  {/if}
  <Card
    testid="org"
    plein={!tabled}
    filtres={splitting || lotting ? undefined : pills.map((p) => ({ id: p.word, texte: t(stateKey(p.codes[0])), compte: count(p.count), signe: crowded && p.codes.includes('late') ? dotSign : SIGNS[p.stroke], on: p.on, testid: `org-state-${p.word}` }))}
    onfiltre={onstate}
    legende={rows.length && !splitting && !lotting && !tabled ? (inTime ? timeLegend : legend) : undefined}
  >
    {#snippet filtre()}
      <div class="field" bind:clientWidth={fieldW}><Filters teams={teams} counts={{ natures: page?.natures, readIdles: page?.read_idles, splits: at === undefined ? page?.summary?.split : undefined }} hidden={page?.hidden} past={at !== undefined} /></div>
    {/snippet}
    {#if tabled && says !== 'none'}
      <!-- Its lines are a reading of their own: they do not wait for that of the whole screen, long where the topics are thousands. -->
      <div class="listed" data-inline-search><Table {cluster} {base} {at} {axis} {keep} {register} filters={{ ...filters, state: states }} teams={teams.length > 0} chosen={row?.name} {onpick} next={row ? nextOf('topic', row.name) : undefined} /></div>
      <OrgOrphans {cluster} />
    {:else if says === 'failed' || says === 'reading'}
      {#if says === 'failed'}
        <Empty testid="org-list-failed" phrase={`${t('tboard.failed')} ${data.poll.message}`} action={{ texte: t('tboard.retry'), testid: 'org-list-retry', onclick: () => data.poll.reload() }} />
      {:else}
        <Empty testid="topics-reading" phrase={t('tboard.reading')} />
      {/if}
    {:else if says === 'none'}
      {#if filtered}
        <Empty testid="org-no-match" phrase={t('tboard.noMatch')} action={{ texte: t('tboard.clearFilters'), testid: 'topics-map-clear', onclick: clearFilters }} />
      {:else}
        <Empty testid="org-nothing" phrase={t('tboard.empty')} action={closed(cluster, at) === null ? { texte: t('action.title.create'), testid: 'topics-empty-create', onclick: () => (creating = true) } : undefined} />
      {/if}
      {#if tabled}<OrgOrphans {cluster} />{/if}
    {:else if splitting}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="drawing" data-testid="org-split-view" bind:clientWidth={splitWidth} onclick={zoom.outside}>
        {#if !parts}
          <Empty testid="topics-split-reading" phrase={data.splitPoll.status === 'failed' ? data.splitPoll.message : t('tboard.reading')} />
        {:else if heavyRows}
          <Heavy rows={heavyRows} chosen={row?.name} {onpick} next={row ? nextOf('topic', row.name) : undefined} />
        {:else}
          {@const head = parts.view.header}
          <DrawBox label={t('tboard.split.draw')} minW={320} minH={splitHeight}>
            {#snippet children(w, h)}
              <g data-testid="org-split">
              {#if alone}
                <text x="14" y="27"><tspan class="b">{tn('tboard.split.head', 1, { n: 1 })}</tspan> {t('tboard.split.again')}{alone.hot.length ? ` : ${tn('tboard.split.over', alone.hot.length, { n: count(alone.hot.length) })}` : ''}</text>
                <SplitAlone m={alone} row={rows.find((r) => r.name === alone!.topic)} {w} {h} />
              {:else if lines.length}
                <Split {lines} view={parts.view} rest={(named) => splitRest(parts.view, named.map((l) => ({ family: byName.get(l.topic)?.family })))} cause={splitCause(parts.view)} chosen={row?.name} {w} h={few ? underAt + 72 : h} {onpick} next={(name) => nextOf('topic', name)} />
                {#if told}
                  <g transform="translate(0 {underAt})" data-testid="org-split-told">
                    <SplitAlone m={told} row={rows.find((r) => r.name === told.topic)} {w} h={h - underAt} />
                  </g>
                {:else if few && toldRead?.topic === under && toldRead?.failed}
                  <text class="m" x="14" y={underAt + 64}>{toldRead.failed}</text>
                {/if}
              {/if}
              <g transform="translate(0 {w < SPLIT_NARROW ? -38 : 0})">
                <circle cx="23" cy={h - 20} r="8" fill="none" stroke="var(--ok)" stroke-width="1.4" />
                <path d="M19 {h - 19.5}l3 3 5.5-6" fill="none" stroke="var(--ok)" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" />
                <text class="m" x="40" y={h - 15.5}>{tn('tboard.split.fine', head.fine, { n: count(head.fine) })}{head.unknown && w >= SPLIT_NARROW ? `, ${tn('tboard.split.unknown', head.unknown, { n: count(head.unknown) })}` : ''}{gathered && w >= SPLIT_NARROW ? `, ${tn('tboard.split.gathered', gathered, { n: count(gathered) })}` : ''}</text>
                {#if head.unknown && w < SPLIT_NARROW}<text class="m" x="40" y={h + 4.5}>{tn('tboard.split.unknown', head.unknown, { n: count(head.unknown) })}</text>{/if}
              </g>
              <text class="m" x={w - 14} y={h - 15.5} text-anchor="end">{head.rule_broken ? tn('tboard.split.broken', head.rule_broken, { n: count(head.rule_broken) }) : t(w < 1000 ? 'tboard.split.noneShort' : head.over ? 'tboard.split.noneBroken' : 'tboard.split.none')}</text>
              </g>
            {/snippet}
          </DrawBox>
        {/if}
      </div>
    {:else if lotting}
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="drawing" data-testid="org-batches-view" onclick={zoom.outside}>
        {#if lots.batching}
          {@const got = lots.batching}
          {#if filtered && !lots.all.length}
            <Empty testid="org-no-match" phrase={t('tboard.noMatch')} action={{ texte: t('tboard.clearFilters'), testid: 'topics-map-clear', onclick: clearFilters }} />
          {:else if address.view === 'table'}
            <BatchesTable rows={lots.all} chosen={lotsChosen.name} stale={staleAt} {onpick} />
          {:else}
            <DrawBox label={t('tboard.lots.draw')} minW={900} minH={batchesHeight(lots.toRegroup.length)}>
              {#snippet children(w, h)}
                <Batches batching={got} list={lots.toRegroup} chosen={lotsChosen.name} little={lots.little} nothing={lots.nothing} filtered={lots.filtered} stale={staleAt} {onpick} onmore={() => router.set({ as: 'table', sort: null, dir: null, offset: null })} {w} {h} />
              {/snippet}
            </DrawBox>
          {/if}
        {:else}
          <Empty testid="topics-batches-reading" phrase={t('tboard.lots.reading')} />
        {/if}
      </div>
    {:else if inTime}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="drawing" data-testid="org-time" onclick={zoom.outside}>
        <!-- Over 7 and 15 days the server takes some seconds the first time: the screen says what it waits for. -->
        {#if at === undefined && length.step >= 7200 && !overTime.period}<p class="rest" data-testid="org-time-computing">{t('tboard.time.computing', { p: spanWords(length.cols * length.step) })}</p>{/if}
        <DrawBox label={t('tboard.time.draw')} minH={timeHeight}>
          {#snippet children(w, h)}
            <Time {rows} {family} {nextOf} axis={axis as TimeAxisKind} heat={overTime.heat} period={overTime.period} {win} families={crowded} chosen={row?.name} past={at !== undefined} {w} {h} onpick={ontime} />
          {/snippet}
        </DrawBox>
        {@render rest()}
      </div>
    {:else}
      <DrawDefs />
      <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
      <div class="drawing" data-testid="org-blocks" data-inline-search onclick={zoom.outside}>
        <DrawBox label={t('tboard.draw')} minH={420}>
          {#snippet children(w, h)}
            <Drawing {rows} {axis} chosen={row?.name} {w} {h} {fieldW} {curves} {usual} {onpick} {family} {onfamily} {nextOf} />
          {/snippet}
        </DrawBox>
        {@render rest()}
      </div>
    {/if}
  </Card>
</Screen>

<style>
  .gone {
    margin: 0 0 var(--s2);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .acts {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .failed {
    margin: 0;
    color: var(--bad-ink);
  }
  .rest {
    flex: none;
    margin: 0;
    padding: var(--s1) var(--s3);
    color: var(--muted);
  }
  .drawing :global(tspan.b) {
    font-weight: 600;
  }
  .field {
    min-width: 0;
  }
  .listed {
    height: 100%;
    min-height: 0;
  }
  /* The field takes no line of its own: it sits at the right of the first line of the map and of the table. */
  @media (min-width: 700px) {
    :global([data-testid='org']:has([data-inline-search])) {
      position: relative;
    }
    :global([data-testid='org']:has([data-inline-search]) > .tete) {
      position: absolute;
      z-index: 2;
      top: 0;
      right: 0;
      max-width: 70%;
    }
    /* Neither shrinks: the head is as wide as they are, and the line of the map gives way to it. */
    :global([data-testid='org']:has([data-inline-search]) .champ) {
      flex: none;
      width: 14rem;
      min-width: 0;
    }
    :global([data-testid='org']:has([data-inline-search]) .filters .chip),
    :global([data-testid='org']:has([data-inline-search])) .field {
      flex: none;
    }
  }
  .drawing {
    display: flex;
    flex-direction: column;
    height: 100%;
  }
</style>
