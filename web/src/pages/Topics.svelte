<script lang="ts">
  // The topics of the cluster (v34, lot D1): blocks by default, whose area follows the size, the rate produced or read, or the lag; the
  // timeline, the table and the split of the partitions. The API filters, sorts and pages: 25,000 topics are never loaded at once. All of it is in
  // the address. The script is that of the topics branch of `Organization`; the children of v33 are mounted as they are.
  import { untrack, type Snippet } from 'svelte';
    import ExportButton from '../components/ExportButton.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import ToolsSlot from '../components/frame/ToolsSlot.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Info from '../components/Info.svelte';
  import TopicsMap from '../components/topics/TopicsMap.svelte';
  import TopicsFilters from '../components/topics/TopicsFilters.svelte';
  import TopicNatureFilter from '../components/TopicNatureFilter.svelte';
  import OrgList, { type Column } from '../components/OrgList.svelte';
  import OrgNoMatch from '../components/OrgNoMatch.svelte';
  import OrgSplit from '../components/OrgSplit.svelte';
  import OrgTime from '../components/OrgTime.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import OrgOrphans from '../components/OrgOrphans.svelte';
  import { activeFilters, filterPatch } from '../lib/topics/filters';
  import Deviation from '../components/Deviation.svelte';
  import VolumeBytes from '../components/VolumeBytes.svelte';
  import TopicCreate from '../components/TopicCreate.svelte';
  import { closed } from '../lib/actions';
  import { api, type ListQuery, type NatureCounts, type TopicRow } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { producedWords, rateWords, readWords, windowHelp, windowWords, type RateWindow } from '../lib/flow';
  import { bytes, bytesFit, num, times, utc } from '../lib/format';
  import { tk, tnk, t, tn, type Key } from '../lib/i18n';
  import { listFilters } from '../lib/listFilters';
  import { orgBlocks, orgFigures, type OrgFigures } from '../lib/orgSummary';
  import { lastWriteFull, lastWriteWords, newestWords } from '../lib/lastWrite';
  import { lastReadWords } from '../lib/lastRead';
  import { approxCount, bubbleFill, bubbleRetention, listFill, listRetention, nearMaxPercent } from '../lib/retentionEffective';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import { MAP_COLORS, type MapColor } from '../lib/topics/map';
  import { listFacts, listState, type ListFacts } from '../lib/topics/state';
  import { rateFit, topicVolume } from '../lib/volume';
  import { periodColumns } from '../lib/period';
  import { packets } from '../lib/topics/series';
  import SparkPair from '../components/SparkPair.svelte';
  import { sizeCell, sizeShare, fillGauge, lagCell, padsCell, type CellRow } from '../components/topics/TopicCells.svelte';
  import type { TileSeries } from '../components/topics/TopicTile.svelte';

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
    /** The levels above the screen and the banners of the cluster: the page gives them, the screen is `topics`. */
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  type Measure = 'size' | 'produced' | 'read' | 'lag';
  type Mode = 'blocks' | 'time' | 'table' | 'split';

  // The first reading of the server has none before it: the rates of the list are then those of the window of the flow, not of the last two readings.
  let topicsFlux = $state(false);
  // The date of the last list read: the « il y a » of the columns count from the reading, not from the clock of the browser.
  let listedAt = $state.raw<number>();
  // The natures of the topics that the last page counted, and those it hid: the filter by nature reads them from the list, it asks nothing itself.
  let topicNatures = $state.raw<NatureCounts>();
  let topicHidden = $state.raw<NatureCounts>();
  let topicReadIdles = $state.raw<Partial<Record<string, number>>>();
  // The curves of the rows of the table: one `grid` call for the page (cut by 200 keys), never one per row.
  let pageNames = $state.raw<string[]>([]);
  let tableSeries = $state.raw(new Map<string, TileSeries>());
  const tableWin = $derived(router.query.get('win'));
  $effect(() => {
    const [on, c, names, d, w] = [table, cluster, pageNames, at, tableWin];
    if (!on || !names.length) {
      untrack(() => (tableSeries = new Map()));
      return;
    }
    const ctl = new AbortController();
    untrack(() => {
      const { cols, step } = periodColumns(w);
      const to = d ?? Date.now();
      Promise.all(packets(names).map((ks) => api.grid(c, 'topic_end', { keys: ks }, to - cols * step * 1000, to, cols, d, ctl.signal).catch(() => null))).then((grids) => {
        if (ctl.signal.aborted) return;
        const m = new Map<string, TileSeries>();
        for (const g of grids) for (const r of g?.rows ?? []) m.set(r.key, { from: g!.from, step: g!.step, intake: r.cells, read: [] });
        tableSeries = m;
      });
    });
    return () => ctl.abort();
  });
  const withSeries = (r: TopicRow): CellRow => ({ ...r, series: tableSeries.get(r.name) });
  const loadTopics = (l: ListQuery, s: AbortSignal) =>
    api.topics(cluster, l, s).then((p) => {
      topicNatures = p.natures ?? {};
      topicHidden = p.hidden;
      topicReadIdles = p.read_idles ?? {};
      listedAt = p.at;
      pageNames = (p.items ?? []).map((r) => r.name);
      topicsFlux = (p.items ?? []).some((r) => r.rate_over === 'flux');
      return p;
    });
  const clock = () => listedAt ?? at ?? Date.now();

  const family = $derived(router.query.get('family') ?? '');
  const q = $derived(router.query.get('q') ?? '');
  const team = $derived(router.query.get('team') ?? '');
  const tag = $derived(router.query.get('tag') ?? '');
  // The view « Temporel » (v28): the topics over the period of the band, a row each.
  const time = $derived(router.query.get('as') === 'time');
  // The view « Découpage » (v31): the verdicts on the partitions of the topics, from the collection.
  const split = $derived(router.query.get('as') === 'split');
  // A sort is a question for the table: a link that sorts opens it.
  const table = $derived(!time && !split && (router.query.get('as') === 'table' || router.query.has('sort')));
  // The map (v34 a15) is the view of office: no `as`, `as=map`, and the `as=blocks` of v33 links.
  const map = $derived(!time && !split && !table);
  const mode = $derived<Mode>(time ? 'time' : split ? 'split' : table ? 'table' : 'blocks');
  const measures: Measure[] = ['size', 'produced', 'read', 'lag'];
  const by = $derived<Measure>(measures.find((m) => m === router.query.get('by')) ?? 'size');
  // The growth (v32): bytes gained or lost by column, in the view « Temporel ».
  const timeBy = $derived<Measure | 'growth'>(time && router.query.get('by') === 'growth' ? 'growth' : by);
  const choices = $derived<(Measure | 'growth')[]>(time ? ['size', 'growth', ...measures.slice(1)] : measures);
  // The teams of the configuration, when there are some: a filter of the list.
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);

  // « Aire » on the blocks and the map; the timeline keeps the names of v33 (it has the growth).
  const measureChoices = $derived<Choice<Measure | 'growth'>[]>(choices.map((m) => ({ value: m, text: time ? t(`org.by.${m}`) : t(`donnees.area.${m as Measure}`) })));
  // The layer of colour of the map: none taken is the state (the edge of the tiles); a click on the layer taken drops it.
  const colorTaken = $derived<MapColor>(MAP_COLORS.find((c) => c === router.query.get('color')) ?? 'state');
  const colorChoices = $derived<Choice<string>[]>(MAP_COLORS.map((c) => ({ value: c, text: t(`donnees.color.${c}`) })));
  const teamChoices = $derived<Choice<string>[]>([{ value: '', key: 'all', text: t('team.all') }, ...teams.map((name) => ({ value: name, text: name })), { value: '-', key: 'none', text: t('team.none') }]);

  // Filters that leave no topic on the map: the way out is to clear them.
  const noFilterMatch = $derived(activeFilters(router.query).length > 0 || !!q);
  const clearFilters = () => router.set({ ...filterPatch(activeFilters(router.query), [], !!q), q: null });

  let creating = $state(false);
  const entry = $derived<ActionItem[]>(
    [null, 'past'].includes(closed(cluster, at))
      ? [{ id: 'create', libelle: t('action.title.create'), presse: creating, onclick: () => (creating = !creating), testid: 'topic-create-action', icone: 'plus', ferme: at === undefined ? undefined : t('donnees.topics.createPast') }]
      : [],
  );

  // The counts of the block « Découpage » of the filters: the header of the view of the partitioning (live only), at the family and the team of the list.
  const splitPoll = new Poll();
  let splitCounts = $state.raw<Partial<Record<string, number>>>();
  $effect(() => {
    const [c, on, d, f, tm, nat, qq, tg] = [cluster, !time && !split, at, family, team, router.query.get('nature'), q, tag];
    if (!on || d !== undefined) {
      splitCounts = undefined;
      return;
    }
    untrack(() => {
      splitPoll.start(async (signal) => {
        const v = await api.partitioning(c, { family: f || undefined, team: tm || undefined, nature: nat || undefined, q: qq || undefined, tag: tg || undefined }, signal).catch(() => null);
        if (signal.aborted) return;
        splitCounts = v?.live ? { under: v.header.under, over: v.header.over, concentrated: v.header.concentrated, rule: v.header.rule_broken_topics } : undefined;
      }, true);
    });
    return () => splitPoll.stop();
  });

  // The state of the list and what to do (SO-15 included: a source that does not answer heads the advice, with the link to the health page).
  // The names come from the first hundred rows of the worst, and of those no group reads; the counts of the second are the server's.
  const factsPoll = new Poll();
  let facts = $state.raw<ListFacts>();
  $effect(() => {
    const [c, d, f, tm, tg] = [cluster, at, family, team, tag];
    untrack(() =>
      factsPoll.start(async (signal) => {
        const scope = { family: f || undefined, team: tm || undefined, tag: tg || undefined, limit: 100, offset: 0, at: d };
        const [worst, none] = await Promise.all([api.topics(c, { ...scope, sort: 'problems', desc: true }, signal), api.topics(c, { ...scope, readers: 'none', sort: 'name' }, signal)]);
        if (signal.aborted) return;
        const fa = listFacts(worst.items ?? []);
        const un = listFacts(none.items ?? []);
        facts = { ...fa, unread: un.unread, unreadN: none.total - ((none.items ?? []).length - un.unread.length), total: worst.total };
      }, d === undefined),
    );
    return () => factsPoll.stop();
  });
  const sourceCells = $derived(at === undefined ? (konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets') && (x.level === 'warn' || x.level === 'bad')) ?? []) : []);
  const etat = $derived.by(() => {
    const mute = sourceCells.length > 0;
    if (!facts && !mute) return undefined;
    const e = listState({ total: 0, faulty: [], unread: [], ...facts, mute }, (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)));
    const first = e.conseils?.find((c) => c.texteTestid === 'topics-advice-mute');
    if (first) Object.assign(first, { href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), lien: t('donnees.topics.advice.muteLink'), testid: 'topics-advice-mute-link' });
    return e;
  });

  // The rows of the map: the 150 biggest by the area, at the filters of the list.
  const mapPoll = new Poll();
  let mapPage = $state.raw<{ items: TopicRow[]; total: number }>();
  $effect(() => {
    const [on, query] = [map, { q: q || undefined, ...filters, sort: sortOf[by], desc: true, limit: 150, offset: 0, at }];
    if (!on) {
      mapPage = undefined;
      return;
    }
    untrack(() => {
      register(mapPoll);
      mapPoll.start(async (signal) => {
        const p = await loadTopics(query, signal);
        if (!signal.aborted) mapPage = { items: p.items ?? [], total: p.total };
      }, at === undefined);
    });
    return () => mapPoll.stop();
  });

  // The band of six indicators, on the list as a whole: a zoom on a family leaves it out.
  const bandPoll = new Poll();
  let figures = $state.raw<OrgFigures | null>(null);
  $effect(() => {
    const [c, on, d] = [cluster, !family, at];
    if (!on) {
      figures = null;
      return;
    }
    untrack(() =>
      bandPoll.start(async (signal) => {
        const r = await orgFigures(c, 'topics', d, signal);
        if (!signal.aborted) figures = r;
      }, d === undefined),
    );
    return () => bandPoll.stop();
  });
  // Where each indicator leads: the list, in the view that says it.
  const bandHref = (key: string) =>
    ({
      topics: keep(`${base}/org`, { tab: 'topics' }),
      produced: keep(`${base}/org`, { tab: 'topics', as: 'time', by: 'produced' }),
      read: keep(`${base}/org`, { tab: 'topics', as: 'time', by: 'read' }),
      size: keep(`${base}/org`, { tab: 'topics', by: 'size' }),
      unread: keep(`${base}/org`, { tab: 'topics', readers: 'none' }),
      under: keep(`${base}/org`, { tab: 'topics', health: 'under_replicated' }),
    })[key] ?? keep(`${base}/org`, { tab: 'topics' });
  const band = $derived.by<Indicateur[] | null>(() => {
    if (!figures) return null;
    const c = figures.counts;
    return orgBlocks('topics', figures, at).map((b) => ({
      id: b.key,
      valeur: b.value ?? '—',
      libelle: [b.label, b.sub?.replace(/^·\s*/, ''), b.detail].filter(Boolean).join(' · '),
      niveau: b.key === 'under' && c ? (facts?.underWorst ?? 'mute') : undefined,
      href: bandHref(b.key),
      testid: `summary-${b.key}`,
    }));
  });

  let timer: ReturnType<typeof setTimeout> | undefined;
  function filter(e: Event) {
    const v = (e.target as HTMLInputElement).value;
    clearTimeout(timer);
    timer = setTimeout(() => router.set({ q: v || null, offset: null }), 220);
  }
  // Left before the moment: the filter must not land in the next screen's address.
  $effect(() => () => clearTimeout(timer));

  // What the view Temporel takes of the filters of the list: the name, the family, the team and the tag. The others are dropped from the
  // address when it is entered, so that the screen and the export say the same thing.
  const IGNORED_IN_TIME = ['health', 'readers', 'state', 'coordination', 'activity', 'verdict', 'topic', 'type', 'read_idle', 'min_bytes', 'min_lag', 'min_partitions', 'min_mean_size', 'nature', 'host', 'net', 'coordinator', 'broker', 'balance'];
  // The view Découpage takes the nature, the family, the team and the tag, like the view Temporel but for the nature.
  const IGNORED_IN_SPLIT = ['health', 'readers', 'read_idle', 'min_bytes', 'min_lag', 'min_partitions', 'min_mean_size', 'split'];
  function show(as: string) {
    router.set({
      as: as === 'blocks' ? null : as,
      sort: null,
      dir: null,
      offset: null,
      ...(as === 'time' ? Object.fromEntries(IGNORED_IN_TIME.map((k) => [k, null])) : {}),
      ...(as === 'split' ? Object.fromEntries(IGNORED_IN_SPLIT.map((k) => [k, null])) : {}),
    });
  }
  // The map, the time, the split of the partitions, the table last.
  const views = $derived([
    { id: 'blocks', titre: t('donnees.view.map'), picto: 'overview' as const, testid: 'org-as-blocks' },
    { id: 'time', titre: t('donnees.view.timeShort'), picto: 'hourglass' as const, testid: 'org-as-time' },
    { id: 'split', titre: t('donnees.view.split'), picto: 'balance' as const, testid: 'org-as-split' },
    { id: 'table', titre: t('donnees.view.table'), picto: 'configuration' as const, testid: 'org-as-table' },
  ]);

  // Bytes a second for what is produced and read, estimated from the mean size of the messages: of the present only.
  const unit = $derived<'msg' | 'bytes'>(router.query.get('unit') === 'bytes' && at === undefined ? 'bytes' : 'msg');
  const units = $derived<Choice<'msg' | 'bytes'>[]>([
    { value: 'msg', text: t('otime.unit.msg') },
    { value: 'bytes', text: t('otime.unit.bytes'), off: at !== undefined, why: at !== undefined ? t('otime.bytesPast') : undefined },
  ]);
  // The filters of the list that the route of the grid takes.
  const timeFilters = $derived({ q: q || undefined, family: family || undefined, team: team || undefined, tag: tag || undefined });
  const timeHref = (name: string) => keep(`${base}/t/${enc(name)}`, { tab: 'activity' });

  // The size in bytes is a current state: a date sorts on the partitions.
  const sizeKey = $derived(at === undefined ? 'bytes' : 'partitions');
  const sortOf = $derived<Record<Measure, string>>({ size: sizeKey, produced: 'rate', read: 'read', lag: 'lag' });
  const lagWords = (n: number | undefined) => t('org.lagWords', { n: num(n ?? 0) });
  /** The read of a topic adds up its groups, and says how many; none, it says so. */
  const readOf = (n: number | undefined, groups: number | undefined) => (groups ? readWords(n ?? 0, groups) : t('org.noState'));

  // The bytes/s beside the messages/s of a column of what is produced: a block to sort on them.
  const bytesSort = $derived({ sort: 'bytes_rate', label: t('vol.sortBytes'), help: t('vol.sortBytes.help'), testid: 'sort-produced-bytes' });

  // What the rates of the table are computed over: the last two readings of the offsets for what is produced into a topic, live, and the window
  // of the flow for what groups read; at a date, the slices of 5 minutes for all.
  const producedOver: RateWindow = $derived(at !== undefined ? 'slice' : topicsFlux ? 'flux' : 'last');
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
  const producedHelp = $derived(windowHelp(producedOver));
  const readHelp = $derived(`${t('col.readHelp')}\n${windowHelp(readOver)}`);
  // What the blocks « produit » and « lu » of the measure are computed over (v33 wrote it in the bubble of an arrow): said in words beside the blocks, the meaning in a bubble.
  const measureOver = $derived<RateWindow | undefined>(by === 'produced' ? producedOver : by === 'read' ? readOver : undefined);

  function health(r: TopicRow): string {
    const trouble = r.offline
      ? t('fact.offline', { n: num(r.offline) })
      : r.under_min_isr
        ? t('fact.underMin', { n: num(r.under_min_isr) })
        : r.under_replicated
          ? t('fact.underReplicated', { n: num(r.under_replicated) })
          : '';
    // Usually written to and silent: said next to the replication trouble, or alone.
    if (r.silent) return trouble ? `${trouble} · ${t('health.silent')}` : t('health.silent');
    return trouble || t('health.ok');
  }

  /** The team of an object, as a line of a block. */
  const owner = (name: string | undefined) => (name ? [t('team.badge', { name })] : []);


  // « — » for a topic without message, « une partition » for a topic of one; the ratio otherwise.
  const skewText = (r: TopicRow): string => (r.partitions === 1 ? t('topiclist.skew.single') : r.skew === undefined ? '—' : times(r.skew));
  const skewTone = (r: TopicRow) => (r.skew !== undefined && r.skew >= 4 ? 'sk-bad' : r.skew !== undefined && r.skew >= 2 ? 'sk-warn' : '');
  const writeColumns: Column<TopicRow>[] = $derived([
    { id: 'last_write', label: t('col.lastWrite'), sort: 'last_write', text: (r) => lastWriteFull(r, clock()), num: true, help: t('col.lastWriteHelp'), hint: (r) => (r.last_write ? utc(r.last_write) : undefined), cell: lastWriteCell },
    { id: 'mean_size', label: t('col.meanSize'), sort: 'mean_size', text: (r, rows) => (r.mean_size === undefined ? '—' : bytesFit(rows.map((x) => x.mean_size))(r.mean_size)), num: true, help: t('col.meanSizeHelp'), hint: (r) => (r.compacted ? t('topic.noMeanSize') : r.mean_size === undefined && !r.never_written ? t('topic.notReadYet') : undefined), cell: meanSizeCell },
    { id: 'purged', label: t('col.purged'), text: (r) => (r.purge_rate === undefined ? '—' : rateWords(r.purge_rate)), num: true, help: t('col.purgedHelp'), hint: (r) => (r.compacted ? t('topic.noPurge') : r.purge_rate === undefined && !r.never_written ? t('topic.notReadYet') : undefined) },
    { id: 'retention', fold: 'panel', label: t('topiclist.col.retention'), sort: 'kept', text: (r) => listRetention(r), help: t('topiclist.col.retentionHelp'), hint: (r) => (r.retention_by ? tk(`reteff.verdict.${r.retention_by}`) : undefined), cell: topicRetentionCell },
    { id: 'fill', label: t('topiclist.col.fill'), sort: 'fill', text: (r) => listFill(r) || '—', num: true, help: t('topiclist.col.fillHelp'), hint: (r) => (r.retention_fill !== undefined ? t('topiclist.fill.tip') : undefined), cell: fillC },
  ]);

  // The retention and the fill are computed live only: at a date the columns stay, and say it.
  const liveOnlyColumns: Column<TopicRow>[] = $derived([
    { id: 'retention', label: t('topiclist.col.retention'), text: () => t('reteff.liveShort'), cell: liveOnlyCell },
    { id: 'fill', label: t('topiclist.col.fill'), text: () => t('reteff.liveShort'), cell: liveOnlyCell },
  ]);

  // What the columns that fold in a narrow panel say, kept in the bubble of the row.
  const foldedFacts = (r: TopicRow) =>
    [
      `${t('col.replication')} : ${r.replication} · ${t('col.minIsr')} : ${r.min_isr}`,
      `${t('topiclist.col.retention')} : ${at === undefined ? listRetention(r) : t('reteff.liveShort')}`,
      `${t('col.read')} : ${r.read === undefined ? '—' : rateWords(r.read)}`,
    ].join('\n');
  const topicColumns: Column<TopicRow>[] = $derived([
    { id: 'name', label: t('col.name'), sort: 'name', text: (r) => r.name, hint: foldedFacts },
    { id: 'partitions', label: t('col.partitions'), sort: 'partitions', text: (r) => num(r.partitions), num: true, cell: partitionsCell },
    { id: 'replication', fold: 'panel', label: t('col.replication'), text: (r) => r.replication, num: true },
    { id: 'min_isr', fold: 'panel', label: t('col.minIsr'), text: (r) => r.min_isr, num: true },
    { id: 'bytes', label: t('col.size'), sort: 'bytes', text: (r, rows) => (r.bytes ? bytesFit(rows.map((x) => x.bytes))(r.bytes) : '—'), num: true, hint: (r, rows) => (r.bytes ? t('donnees.cell.size', { size: bytes(r.bytes), pct: Math.round(sizeShare(r, rows) * 100) }) : undefined), cell: sizeC },
    { id: 'produced', label: t('col.produced'), sort: 'rate', text: (r) => (r.rate === undefined ? '—' : rateWords(r.rate)), num: true, gesture: 'produced', help: producedHelp, alt: at === undefined ? bytesSort : undefined, cell: topicProduced },
    // The last write, the mean size and the purge come from the offsets of the live reading: nothing of them at a date.
    ...(at === undefined ? writeColumns : []),
    ...(at === undefined ? [] : liveOnlyColumns),
    // The skew between the partitions comes from the collection: live only.
    ...(at === undefined ? [{ id: 'skew', fold: true, label: t('topiclist.col.skew'), sort: 'skew', text: skewText, num: true, help: t('topiclist.col.skewHelp'), cell: skewCell } satisfies Column<TopicRow>] : []),
    { id: 'read', fold: 'panel', label: t('col.read'), sort: 'read', text: (r) => (r.read === undefined ? '—' : rateWords(r.read)), num: true, gesture: 'read', help: readHelp },
    { id: 'readers', fold: 'wide', label: t('col.groups'), sort: 'readers', text: (r) => num(r.readers ?? 0), num: true },
    { id: 'messages', fold: 'wide', label: t('col.messagesApprox'), sort: 'messages', text: (r) => (r.messages_approx === undefined ? '—' : approxCount(r.messages_approx) + (r.compacted ? ` · ${t('reteff.list.compacted')}` : '')), num: true, help: t('col.messagesApproxHelp') },
    { id: 'last_read', fold: true, label: t('col.lastRead'), sort: 'last_read', text: (r) => lastReadWords(r, clock(), at !== undefined), help: t('col.lastReadHelp'), hint: (r) => (r.last_read ? utc(r.last_read) : undefined) },
    // A group that did not give its lag adds nothing to it: the sum is then said to be that of the others ("≥"), not the whole.
    { id: 'lag', label: t('col.lag'), sort: 'lag', text: (r) => (r.lag_unreadable ? '≥ ' : '') + num(r.lag ?? 0), num: true, hint: (r) => (r.lag_unreadable ? t('topic.lagPartial') : undefined), cell: lagC },
    { id: 'brokers', fold: 'wide', label: t('col.brokers'), text: (r) => r.brokers?.length ?? 0, num: true },
    ...(teams.length ? [{ id: 'team', label: t('team.label'), text: (r: TopicRow) => r.team ?? '—' }] : []),
    { id: 'health', label: t('col.health'), sort: 'problems', text: health, tone: (r) => (r.silent ? 'warn' : undefined), hint: (r) => (r.silent ? t('health.silentTip') : undefined) },
  ]);

  // --- export ----------------------------------------------------------------------------
  // The whole list at the filters of the screen, read page by page: not the page shown.
  const view = 'topics';
  // What the list takes, as OrgList and OrgBlocks send it. A link may carry filters that the view Temporel ignores: the export leaves them out as the screen does.
  const filters = $derived.by(() => {
    const all = listFilters(router.query, view);
    return time ? { family: all.family, team: all.team, tag: all.tag } : all;
  });
  const exported = $derived({
    q: q || undefined,
    ...filters,
    sort: router.query.get('sort') ?? 'name',
    desc: router.query.get('dir') === 'desc' || undefined,
  });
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

  const legend: Key[] = ['org.legend.ok', 'org.legend.warn', 'org.legend.bad'];
  const swatches = ['var(--ok)', 'var(--warn)', 'var(--bad)'];
</script>

{#snippet acts()}
  <ActionBar items={entry}>
    <TopicNatureFilter natures={topicNatures} hidden={topicHidden} bar />
    <ExportButton {cluster} {view} title={t('export.title.list')} {at} filters={exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} compact />
  </ActionBar>
{/snippet}

<Screen id="topics" {fil} {etat} actions={acts}>
  {@render banners?.()}
  <!-- The band comes first under the title line, the bar of the view under it (the band stands at the same place on every screen that has one, frame.spec.ts). -->
  {#if band}<Indicators items={band} testid="summary-band" />{/if}
  <div class="viewbar" data-testid="viewbar">
    <ViewSwitch items={views} valeur={mode} onchange={show} />
    {#if !table && !split}
      <Blocks label={time ? t('otime.measure') : t('donnees.area')} choices={measureChoices} value={timeBy} onchange={(m) => router.set({ by: m === 'size' ? null : m })} said={measureOver ? t('donnees.by.over', { window: windowWords(measureOver) }) : undefined} name="org-by" bare />
      {#if time && (by === 'produced' || by === 'read')}
        <Blocks label={t('otime.unit')} choices={units} value={unit} onchange={(v) => router.set({ unit: v === 'msg' ? null : v })} name="org-unit" />
      {/if}
      {#if measureOver}<Info text={windowHelp(measureOver)} />{/if}
    {/if}
    <input type="search" placeholder={t('org.search')} aria-label={t('org.search')} value={q} oninput={filter} data-testid="org-filter" />
    {#if family}
      <span class="chip" data-testid="org-family">{t('org.family', { name: family })} <a href={keep(`${base}/org`, { tab: 'topics', as: router.query.get('as') ?? undefined, by: router.query.get('by') ?? undefined, unit: router.query.get('unit') ?? undefined })} aria-label={t('org.allTopics')}>×</a></span>
    {/if}
    {#if tag}
      <span class="chip" data-testid="org-tag">{t('tag.chip', { name: tag })} <a href={keep(`${base}/org`, { tab: 'topics', team: team || undefined })} aria-label={t('tag.remove')} data-testid="org-tag-remove">×</a></span>
    {/if}
  </div>
  <!-- The teams are as many as the cluster has: their filter stands under the bar, which keeps one line at the same height on every tab. -->
  {#if teams.length}
    <div class="teams" data-testid="org-team-filter">
      <Blocks label={t('team.filter')} choices={teamChoices} value={team} onchange={(v) => router.set({ team: v || null, offset: null })} name="org-team" bare />
    </div>
  {/if}
  {#if creating}
    <TopicCreate {cluster} onclose={() => (creating = false)} />
  {/if}

  <section class="panel zone" data-testid="org">
  <ToolsSlot off={time || split}>
    <TopicsFilters counts={{ natures: topicNatures, splits: at === undefined ? splitCounts : undefined, readIdles: topicReadIdles }} past={at !== undefined} />
    <TopicNatureFilter natures={topicNatures} hidden={topicHidden} note />
  </ToolsSlot>
  <!-- The colour and its key are under the bar of the view, not in it: the bar keeps one line, at the same height on every tab, from 1280 px. -->
  {#if map}
    <div class="key" data-testid="org-key">
      <Blocks label={t('donnees.color')} choices={colorChoices} value={colorTaken === 'state' ? null : colorTaken} onchange={(c) => router.set({ color: c === colorTaken ? null : c })} name="org-color" />
      <div class="legend">
        {#each legend as key, i (key)}
          <span><span class="sw" style:background={swatches[i]}></span>{t(key)}</span>
        {/each}
      </div>
      <Info text={t('org.help')} />
    </div>
  {/if}

    {#if split}
      <div class="defile">
      <OrgSplit {cluster} {base} {at} family={family || undefined} team={team || undefined} nature={router.query.get('nature') || undefined} q={q || undefined} tag={tag || undefined} {keep} />
      </div>
    {:else if time}
      <div class="defile">
        <OrgTime {cluster} of="topics" by={timeBy} {unit} {at} win={router.query.get('win')} filters={timeFilters} href={timeHref} />
      </div>
    {:else if table}
      <OrgList columns={topicColumns} load={loadTopics} {at} {filters} {empty} {register} testid="org-topics">
        {#snippet name(r: TopicRow)}<a href={keep(`${base}/t/${enc(r.name)}`)} title={r.name}>{r.name}</a>{#if r.nature && r.nature !== 'user'}<span class="nat" data-testid="org-row-nature" data-nature={r.nature}>{tk(`nature.badge.${r.nature}`)}</span>{/if}{#if r.shown_for_problem}<span class="nat" data-testid="org-row-shown" title={t('nature.shownForProblem.tip')}>{t('nature.shownForProblem')}</span>{/if}{#each r.tags ?? [] as label (label)}<a class="tag" href={keep(`${base}/org`, { tab: 'topics', tag: label, team: team || undefined })} data-testid="org-row-tag">{label}</a>{/each}{/snippet}
      </OrgList>
    {:else}
      {#if mapPage && mapPage.items.length === 0 && noFilterMatch}
        <div class="none" data-testid="topics-map-empty">
          <p><b>{t('donnees.topics.noMatch')}</b></p>
          <OrgNoMatch {view} />
          <button type="button" onclick={clearFilters} data-testid="topics-map-clear">{t('frame.filter.clear')}</button>
        </div>
      {:else if mapPage}
        <TopicsMap rows={mapPage.items} total={mapPage.total} {cluster} {base} measure={by} color={colorTaken} mute={sourceCells.length > 0} {at} win={router.query.get('win')} />
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    {/if}
    <OrgOrphans {cluster} />
  </section>
</Screen>

{#snippet empty()}<OrgNoMatch {view} />{/snippet}
{#snippet liveOnlyCell()}<span class="muted" data-testid="org-live-only">{t('reteff.liveShort')}</span>{/snippet}
{#snippet topicRetentionCell(r: TopicRow)}<span data-testid="org-retention" data-verdict={r.retention_by}>{listRetention(r)}</span>{/snippet}
{#snippet sizeC(r: TopicRow, rows: TopicRow[])}{@render sizeCell(r, rows)}{/snippet}
{#snippet fillC(r: TopicRow)}{@render fillGauge(r)}{/snippet}
{#snippet lagC(r: TopicRow, rows: TopicRow[])}{@render lagCell(withSeries(r), rows)}{/snippet}
{#snippet partitionsCell(r: TopicRow)}{@render padsCell(r)}{#if r.split === 'under' || r.split === 'over'}<a class="mark {r.split}" href={keep(`${base}/t/${enc(r.name)}`, { tab: 'partitions', view: 'balance' })} title={t(`topiclist.mark.${r.split}.tip` as Key)} data-testid="org-split-mark" data-split={r.split}>{t(`topiclist.mark.${r.split}` as Key)}</a>{/if}{#if r.concentrated}<span class="mark neutral" title={t('topiclist.mark.concentrated.tip')} data-testid="org-split-concentrated">{t('topiclist.mark.concentrated')}</span>{/if}{#if r.rule_broken}<span class="mark neutral" title={t('topiclist.mark.rule.tip', { n: r.rule_broken })} data-testid="org-split-rule">{t('topiclist.mark.rule')}</span>{/if}{/snippet}
{#snippet skewCell(r: TopicRow)}<span class={skewTone(r)} data-testid="org-skew">{skewText(r)}</span>{#if r.skew !== undefined && r.skew_on === 'size'}{' '}<span class="muted">{t('topiclist.skew.size')}</span>{/if}{/snippet}
{#snippet lastWriteCell(r: TopicRow)}{@const n = newestWords(r)}{lastWriteWords(r, clock())}{#if n}<span class="newest">{n}</span>{/if}{/snippet}
{#snippet meanSizeCell(r: TopicRow, rows: TopicRow[])}{r.mean_size === undefined ? '—' : bytesFit(rows.map((x) => x.mean_size))(r.mean_size)}{#if r.near_max}{@const pct = nearMaxPercent(r) ?? 50} <span class="nearmax" data-testid="org-near-max" title={t('topiclist.nearMax.tip', { pct, max: bytes(r.max_message_bytes ?? 0) })}>{t('topiclist.nearMax', { pct })}</span>{/if}{/snippet}
{#snippet spark(r: TopicRow)}{@const s = tableSeries.get(r.name)}{#if s}<SparkPair read={s.read} intake={s.intake} from={s.from} step={s.step} w={64} h={16} testid="topic-cell-spark" />{' '}{/if}{/snippet}
{#snippet topicProduced(r: TopicRow, rows: TopicRow[])}{#if r.rate === undefined}—{:else if at !== undefined}{rateWords(r.rate)}{:else}{@render spark(r)}{rateWords(r.rate)} <Deviation figure={r.usual?.rate} unit="rate" /> · <VolumeBytes said={topicVolume(r, rateFit(rows))} />{/if}{/snippet}

<style>
  .none {
    padding: var(--s3);
    text-align: center;
  }
  .newest {
    display: block;
    max-width: 9rem;
    margin-left: auto;
    white-space: normal;
    font-size: var(--t1);
    color: var(--muted);
  }
  .nat,
  .mark,
  .nearmax {
    margin-left: var(--s2);
    padding: 0 var(--s1);
    border-radius: var(--r1);
    background: var(--layer);
    font-size: var(--t1);
    white-space: nowrap;
  }
  .nat {
    color: var(--muted);
  }
  .mark {
    text-decoration: none;
    color: var(--warn-ink);
  }
  .mark.neutral {
    color: var(--muted);
  }
  .nearmax {
    color: var(--warn-ink);
  }
  .sk-warn {
    color: var(--warn-ink);
  }
  .sk-bad {
    color: var(--bad-ink);
    font-weight: 600;
  }
  /* The colour is chosen beside its key, under the bar of the view: the bar keeps one line from 1280 px. */
  .key :global(.choice) {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .teams {
    margin: 0 0 var(--s2);
  }
  .key {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
  }
  .legend {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  .sw {
    display: inline-block;
    width: 0.7rem;
    height: 0.6rem;
    border-radius: var(--r1);
    margin-right: var(--s1);
    border: 1px solid var(--border);
  }
  .chip {
    display: inline-flex;
    gap: var(--s2);
    align-items: center;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--t2);
  }
  .defile {
    max-height: 70vh;
    overflow: auto;
  }
  .zone {
    padding: var(--s2);
    min-width: 0;
  }
  .tag {
    margin-left: var(--s2);
    padding: 0 var(--s2);
    border: 1px solid var(--border-strong);
    border-radius: 999px;
    font-size: var(--t1);
    color: var(--muted);
  }
  .tag:hover {
    color: var(--accent);
  }
</style>
