<script lang="ts">
  import { session } from '../lib/session.svelte';
  // The consumer groups of the cluster (v34, lot C2): blocks by default, whose area follows the size, the rate read or the lag; the timeline, the
  // topology of the consumers and the table. The API filters, sorts and pages. All of it is in the address. The script is that of the groups
  // branch of `Organization`; the children of v33 are mounted as they are. Not mounted yet: the switch is C2.10.
  import { untrack, type Snippet } from 'svelte';
  import type { Block } from '../components/BlockMap.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import FilterDrawer from '../components/frame/FilterDrawer.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import FilterChips from '../components/FilterChips.svelte';
  import OrgFilters from '../components/OrgFilters.svelte';
  import ToolsSlot from '../components/frame/ToolsSlot.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Info from '../components/Info.svelte';
  import OrgBlocks from '../components/OrgBlocks.svelte';
  import OrgList, { type Column } from '../components/OrgList.svelte';
  import OrgNoMatch from '../components/OrgNoMatch.svelte';
  import OrgTime from '../components/OrgTime.svelte';
  import ConsumerTopology from '../components/topology/ConsumerTopology.svelte';
  import TopologyPanel from '../components/topology/TopologyPanel.svelte';
  import Blocks, { type Choice } from '../components/Blocks.svelte';
  import Deviation from '../components/Deviation.svelte';
  import { api, type ConsumerTopology as Topology, type GroupCounts, type GroupListReading, type GroupRow, type GroupType as Kind, type ListQuery } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { rateWords, readWords, windowHelp, type RateWindow } from '../lib/flow';
  import { dateTime, duration, num, shortTime } from '../lib/format';
  import { reprocessCell, reprocessWhy } from '../lib/groupSuite';
  import { catchView } from '../lib/catchup';
  import GroupNature from '../components/GroupNature.svelte';
  import LagTrendCell from '../components/LagTrendCell.svelte';
  import { rowTrend } from '../lib/lagtrend';
  import { coincidesView, drainView, retentionView, trendView } from '../lib/lagtrendText';
  import { stateTip, stateWord } from '../lib/groupStateText';
  import { balanceCellWords } from '../lib/topologyText';
  import { balanceCell } from '../lib/topology';
  import { tip } from '../lib/tip';
  import { t, tn, type Key } from '../lib/i18n';
  import { FILTER_PARAMS, listFilters } from '../lib/listFilters';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { viewPhoto } from '../lib/photoView';
  import { groupsBlocks, groupsFigures, groupsIndicators, type GroupsFigures } from '../lib/groupsSummary';
  import { levelOf, troubleLevel } from '../lib/level';
  import { health as konciergeHealth } from '../lib/health.svelte';
  import type { Etat, Niveau } from '../lib/frame.svelte';
  import { Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { lastAdvanceOf, verdictSource, groupTone, verdictWord } from '../lib/verdict';
  import GroupType from '../components/GroupType.svelte';
  import { GROUP_TYPES, lagCause } from '../lib/shareGroup';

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
    /** The levels above the screen and the banners of the cluster: the page gives them, the screen is `groupes`. */
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  // The groups by coordination and by activity, as the last page of the list gave them: the blocks of the filters say them.
  let groupCounts = $state.raw<GroupCounts>();
  // The last reading of the topology: the machine or the broker picked (`pick`) is read in it, for the panel of the right column.
  let topo = $state.raw<Topology>();
  // The date of the last list read (the topology's): the « il y a » of the columns count from the reading, not from the clock of the browser.
  let listedAt = $state.raw<number>();
  // What the list says of the reading it stands on (live): when the offsets were read, the clock of the server when it answered, whether
  // the offsets are not there yet, and how many groups of the cluster have their commits refused. The age of a reading is the server's:
  // « now − offsets_at » at the answer, then the time the answer has been on this screen (a duration, never the browser's date).
  let offsetsAt = $state.raw<number>();
  let offsetsPending = $state(false);
  let refusedGroups = $state(0);
  let ageAtAnswer = $state(0);
  let topologyAgeAtAnswer = $state(0);
  let answeredAt = $state(Date.now());
  // A group whose commits the broker refuses (a right is missing): its lag is unknown, never 0. Never deduced from a lag that is absent,
  // and before the first reading of the offsets no group is said to be so.
  const isUnreadable = (r: GroupRow) => at === undefined && !offsetsPending && !!r.commits_refused;
  // A reading older than this is said so: the slopes are those of its date, never extrapolated.
  const STALE_MS = 5 * 60_000;
  let tick = $state(Date.now());
  $effect(() => {
    const id = setInterval(() => (tick = Date.now()), 30_000);
    return () => clearInterval(id);
  });
  const sinceAnswer = $derived(Math.max(0, tick - answeredAt));
  /** How old the offsets are, by the clock of the server; absent at a date or before a reading. */
  const offsetsAge = $derived(at === undefined && offsetsAt !== undefined ? ageAtAnswer + sinceAnswer : undefined);
  const topologyAge = $derived(at === undefined && offsetsAt !== undefined ? topologyAgeAtAnswer + sinceAnswer : undefined);
  const staleSince = $derived(offsetsAge !== undefined && offsetsAge > STALE_MS ? offsetsAt : undefined);
  // Only the offsets fail: the topology is read, the offsets are not.
  const staleOffsetsOnly = $derived(staleSince !== undefined && topologyAge !== undefined && topologyAge <= STALE_MS);
  // The date the estimated hours and the « depuis » count from: the reading of the offsets, at a date the date itself.
  const readingAt = () => (at === undefined ? offsetsAt : (listedAt ?? at));
  // What an answer that carries the counts says of the reading: the list of the groups, or the topology of the consumers.
  const takeReading = (p: GroupListReading & { at: number; counts?: GroupCounts }) => {
    groupCounts = p.counts;
    listedAt = p.at;
    offsetsAt = p.offsets_at;
    offsetsPending = !!p.offsets_pending;
    refusedGroups = p.refused ?? 0;
    answeredAt = Date.now();
    ageAtAnswer = p.now !== undefined && p.offsets_at !== undefined ? Math.max(0, p.now - p.offsets_at) : 0;
    topologyAgeAtAnswer = p.now !== undefined ? Math.max(0, p.now - p.at) : 0;
  };
  const loadGroups = (l: ListQuery, s: AbortSignal) =>
    api.groups(cluster, l, s).then((p) => {
      takeReading(p);
      return p;
    });
  const clock = () => readingAt() ?? listedAt ?? at ?? Date.now();

  // A type that the cluster has no group of falls back on « all »: a link to ?type=share on a cluster without share groups.
  // The counts of the list are those at its other filters, so the cluster itself is asked (one group) before the type is dropped.
  const typeParam = $derived(router.query.get('type') ?? '');
  $effect(() => {
    const [c, ty, d, counts] = [cluster, typeParam as Kind, at, groupCounts];
    if (!GROUP_TYPES.includes(ty) || !counts || counts.type[ty] > 0) return;
    const ctl = new AbortController();
    api
      .groups(c, { limit: 1, offset: 0, at: d }, ctl.signal)
      .then((p) => {
        if (p.counts && !(p.counts.type[ty] > 0)) router.set({ type: null, offset: null });
      })
      .catch(() => {});
    return () => ctl.abort();
  });

  type Measure = 'size' | 'read' | 'lag';
  type Mode = 'blocks' | 'time' | 'table' | 'topology';

  const family = $derived(router.query.get('family') ?? '');
  // The view « Temps » (v28): the groups over the period of the band, a row each.
  const time = $derived(router.query.get('as') === 'time');
  // A sort is a question for the table: a link that sorts opens it.
  const table = $derived(!time && (router.query.get('as') === 'table' || router.query.has('sort')));
  // The view Topologie (v31): where the consumers run and who coordinates them. A sort of the table (`sort`) opens the table; the sort of the
  // topology is `tsort`.
  const topology = $derived(router.query.get('as') === 'topology' && !router.query.has('sort'));
  const mode = $derived<Mode>(time ? 'time' : topology ? 'topology' : table ? 'table' : 'blocks');
  // A group only reads.
  const measures: Measure[] = ['size', 'read', 'lag'];
  const by = $derived<Measure>(measures.find((m) => m === router.query.get('by')) ?? 'size');
  const q = $derived(router.query.get('q') ?? '');
  const teams = $derived(clusters.byId(cluster)?.teams ?? []);
  const team = $derived(router.query.get('team') ?? '');
  const tag = $derived(router.query.get('tag') ?? '');
  const measureChoices = $derived<Choice<Measure>[]>(measures.map((m) => ({ value: m, text: time ? t(`org.by.${m}`) : t(`donnees.area.${m}`), testid: `org-by-${m}` })));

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
  function show(as: string) {
    router.set({
      as: as === 'blocks' ? null : as,
      sort: null,
      dir: null,
      offset: null,
      ...(as === 'time' ? Object.fromEntries(IGNORED_IN_TIME.map((k) => [k, null])) : {}),
    });
  }
  // Bytes a second for what is produced and read, estimated from the mean size of the messages: of the present only.
  const unit = $derived<'msg' | 'bytes'>(router.query.get('unit') === 'bytes' && at === undefined ? 'bytes' : 'msg');
  const units = $derived<Choice<'msg' | 'bytes'>[]>([
    { value: 'msg', text: t('otime.unit.msg') },
    { value: 'bytes', text: t('otime.unit.bytes'), off: at !== undefined, why: at !== undefined ? t('otime.bytesPast') : undefined },
  ]);
  // The filters of the list that the route of the grid takes.
  const timeFilters = $derived({ q: q || undefined, family: family || undefined, team: team || undefined, tag: tag || undefined });
  // A group opens its page.
  const timeHref = (name: string) => keep(`${base}/g/${enc(name)}`);

  // The size in bytes is a current state: a date sorts on the partitions.
  const sizeKey = $derived(at === undefined ? 'bytes' : 'partitions');
  // The rate of a group is what it reads: the API sorts it as its rate.
  const sortOf = $derived<Record<Measure, string>>({ size: sizeKey, read: 'rate', lag: 'lag' });
  const lagWords = (n: number | undefined) => t('org.lagWords', { n: num(n ?? 0) });
  /** The read of a family or a topic adds up its groups, and says how many; none, it says so. */
  const readOf = (n: number | undefined, groups: number | undefined) => (groups ? readWords(n ?? 0, groups) : t('org.noState'));

  // What the rates of the tables are computed over: the window of the flow for what groups read; at a date, the slices of 5 minutes.
  const readOver: RateWindow = $derived(at === undefined ? 'flux' : 'slice');
  const readHelp = $derived(`${t('col.readHelp')}\n${windowHelp(readOver)}`);
  const catchHelp = $derived(`${t('catchup.formula')}\n${windowHelp(readOver)}`);

  /** The team of an object, as a line of a block. */
  const owner = (name: string | undefined) => (name ? [t('team.badge', { name })] : []);

  // --- consumers -------------------------------------------------------------------------
  // As many topics as the API names by lag, when it knows none.
  const NAMED_TOPICS = 5;

  /** The topics a group reads, the most behind first, then how many others. */
  function readTopics(r: GroupRow): string[] {
    const named = r.topics_by_lag?.length ? r.topics_by_lag.map((x) => `${x.topic} · ${lagWords(x.lag)}`) : (r.topics ?? []).slice(0, NAMED_TOPICS);
    const rest = (r.topics?.length ?? 0) - named.length;
    return named.length ? [t('org.readTopics'), ...named, ...(rest > 0 ? [tn('org.moreTopics', rest)] : [])] : [];
  }

  // The colour of the blocks of the groups: the health (by default), or the slope of the lag.
  const colorBy = $derived(router.query.get('color') === 'trend' ? 'trend' : 'health');
  const colorChoices = $derived<Choice<string>[]>([
    { value: 'health', text: t('lagtrend.color.health') },
    { value: 'trend', text: t('lagtrend.color.trend') },
  ]);
  /** The class of colour of a block by slope: rising red, stable yellow, falling pale blue, up to date green, not measured hatched. */
  const trendState = (r: GroupRow): string => {
    const tr = rowTrend(r);
    return tr ? { rising: 'bad', stable: 'warn', falling: 'falling', up_to_date: 'ok' }[tr] : 'unmeasured';
  };

  function groupBlock(r: GroupRow): Block {
    const parts = tn('unit.partitions', r.partitions ?? 0);
    const read = readWords(r.rate ?? 0);
    // The lag that was not read is said so, not 0.
    const lagSaid = r.lag === undefined && r.lag_unreadable ? t('org.lagUnreadable') : lagWords(r.lag);
    const lead = by === 'size' ? parts : by === 'lag' ? lagSaid : read;
    return {
      name: r.name,
      value: 0,
      href: keep(`${base}/g/${enc(r.name)}`),
      state: colorBy === 'trend' ? trendState(r) : levelOf(r).niveau === 'mute' ? 'unmeasured' : levelOf(r).niveau,
      soft: r.class === 'easing',
      lead,
      note: r.state === 'Stable' ? undefined : stateWord(r.state),
      more: [...trendLines(r), ...coincidesLine(r), parts, read, ...owner(r.team)].filter((l) => l !== lead),
      tip: [r.name, stateWord(r.state), ...trendLines(r), ...coincidesLine(r), parts, read, lagSaid, ...owner(r.team), ...readTopics(r)].join('\n'),
    };
  }

  const unreadable = (r: GroupRow) => (r.lag_unreadable ? t('group.lagUnreadable.tip', { cause: lagCause(r.lag_unreadable) }) : undefined);

  // A group in good order has no date of a last advance to give: one that reads is moving (never an empty cell), and the source of what the
  // verdict says (the stream of __consumer_offsets, or the captures) is in the bubble.
  function advanceWords(r: GroupRow): string {
    const last = lastAdvanceOf(r);
    return last ? t('group.ago', { d: duration(clock() - last) }) : (r.rate ?? 0) > 0 ? t('group.advancing') : '—';
  }
  // A group that is stopped with no member, slow or on a hot partition is judged on the positions and the members of the readings (every 15 s):
  // when its verdict names no other source, the bubble says that one.
  const advanceSource = (r: GroupRow) => {
    const src = verdictSource(r) ?? (['stopped', 'slow', 'hot_partition'].includes(r.verdict?.name ?? '') ? 'captures' : undefined);
    return src ? t(`verdict.source.${src}` as Key) : undefined;
  };

  const trendWord = (r: GroupRow) => trendView(r.catchup, clock())?.main ?? '—';
  /** What a tile says under the lag: the slope with its net speed, the time to empty, and the retention when it is close. */
  function trendLines(r: GroupRow): string[] {
    const v = trendView(r.catchup, clock());
    if (!v || v.kind === 'up_to_date') return [];
    const d = drainView(r.catchup, readingAt());
    return [[v.arrow, v.main].filter(Boolean).join(' ') + (d ? ` · ${t('lagtrend.tile.drain', { d: d.word.replace('≈ ', '') })}${d.clock ? `, ${d.clock}` : ''}` : '')];
  }
  /** What coincides with the rise of a group to deal with, in one line (the tile and its bubble); none for another group. */
  const coincidesLine = (r: GroupRow): string[] => {
    const c = coincidesView(r.lag_context, r.catchup?.topic);
    return c ? [`${c.tag} ${c.text}`] : [];
  };
  // The colour class of a row: the served level (`mute` has none).
  const levelClass = (r: GroupRow) => { const n = levelOf(r).niveau; return n === 'mute' ? '' : n; };
  const groupRowClass = (r: GroupRow) => (r.class ? `cls-${r.class}` : undefined);

  const groupColumns: Column<GroupRow>[] = $derived([
    { id: 'name', label: t('col.name'), sort: 'name', text: (r) => r.name },
    // The type in Kafka and its protocol (the assignor, none for a streams group or one that assigns itself).
    { id: 'type', label: t('col.type'), sort: 'type', text: (r) => [r.type ?? 'classic', r.protocol].filter(Boolean).join(' '), help: t('col.type.help'), cell: typeCell },
    { id: 'coordination', fold: true, label: t('col.coordination'), text: (r) => (r.coordination === 'manual' ? t('group.manual') : t('coordination.coordinated')) },
    { id: 'state', label: t('col.state'), sort: 'state', text: (r) => stateWord(r.state), hint: (r) => stateTip(r.state) },
    {
      id: 'verdict',
      label: t('col.verdict'),
      sort: 'verdict',
      text: (r) => (r.verdict ? verdictWord(r.verdict.name).toLowerCase() : '—'),
      tone: (r) => groupTone(r),
      help: t('col.verdict.help'),
    },
    // The broker that coordinates the group (v31): a click puts the chip « coordonné par le broker N »; one that cannot be reached is said.
    { id: 'coordinator', fold: true, label: t('group.roles.coordinator'), text: (r) => (r.coordinator === undefined ? '—' : `b${r.coordinator}`), help: t('topo.col.coordinator.help'), cell: coordinatorCell },
    { id: 'members', label: t('col.members'), sort: 'members', text: (r) => (r.coordination === 'manual' ? '—' : r.members), num: true },
    { id: 'topics', fold: true, label: t('col.topics'), text: (r) => r.topics?.length ?? 0, num: true },
    { id: 'partitions', fold: true, label: t('col.partitions'), sort: 'partitions', text: (r) => num(r.partitions ?? 0), num: true },
    { id: 'read', label: t('col.read'), sort: 'rate', text: (r) => rateWords(r.rate ?? 0), num: true, gesture: 'read', help: windowHelp(readOver), cell: groupRead },
    // The lag of a share group that the broker did not give is a dash and its cause, never 0.
    { id: 'lag', label: t('col.lag'), sort: 'lag', text: (r) => num(r.lag), num: true, hint: unreadable, cell: groupLag },
    // How the load is shared between the members: the busiest one over the fair share, or the members with nothing to read.
    { id: 'balance', label: t('topo.col.balance'), text: (r) => balanceCellWords(balanceCell(r.balance?.state, r.balance?.worst_x, r.balance?.idle)), help: t('group.balance.title.tip'), cell: balanceCellDrawn },
    // The slope of the lag, read in the same formula as the catch-up: the fastest rise first.
    { id: 'trend', label: t('lagtrend.col'), sort: 'trend', text: (r) => trendWord(r), help: t('lagtrend.col.help'), cell: trendCell },
    // When it catches up (the lag over what is read less what is produced), its base under it; the groups that do not catch up first.
    { id: 'catchup', label: t('col.catchup'), sort: 'catchup', text: (r) => catchView(r.catchup, readOver)?.word ?? '—', help: catchHelp, cell: catchCell },
    // When the retention reaches what the group has not read, at the earliest, for every group; live only, at a date nothing is kept of the ages.
    ...(at === undefined ? [{ id: 'retention', label: t('lagtrend.ret.col'), sort: 'retention', text: (r: GroupRow) => retentionView(r.retention_left).main, help: t('lagtrend.ret.help'), cell: retentionCell }] : []),
    // What the group would read again after a hard stop (K-21): live only, folded; a dash says why in its tip.
    ...(at === undefined ? [{ id: 'reprocess', fold: true, label: t('group.reprocess.col'), sort: 'reprocess', text: (r: GroupRow) => reprocessCell(r.reprocess), num: true, help: t('group.reprocess.help'), hint: (r: GroupRow) => reprocessWhy(r.reprocess_reason) || undefined }] : []),
    { id: 'lag_max', fold: true, label: t('col.lagMax'), text: (r) => num(r.lag_max), num: true, hint: unreadable },
    // When its position last moved, as far as the list knows it: a group that assigns its partitions itself, or what its verdict dates.
    { id: 'last_advance', fold: true, label: t('group.lastAdvance'), text: advanceWords, hint: advanceSource },
    ...(teams.length ? [{ id: 'team', label: t('team.label'), text: (r: GroupRow) => r.team ?? '—' }] : []),
  ]);

  // The teams of the configuration: a block each, « all » and « none » around them (the identifiers of v33: org-team-all, org-team-<name>, org-team-none).
  const teamChoices = $derived<Choice<string>[]>([{ value: '', testid: 'org-team-all', text: t('team.all') }, ...teams.map((name) => ({ value: name, testid: `org-team-${name}`, text: name })), { value: '-', testid: 'org-team-none', text: t('team.none') }]);

  // The line « Filtrer » and its drawer: the filters that are on are in the address, the drawer holds the blocks of v33 (`OrgFilters`).
  let drawerOpen = $state(false);
  // The filters are a ghost in the time view: a drawer left open there would stay open, invisible and inert, and come back with the filters.
  $effect(() => {
    if (time) drawerOpen = false;
  });
  let drawerButton = $state<HTMLButtonElement | null>(null);
  const activeParams = $derived(FILTER_PARAMS.filter((p) => !!router.query.get(p)));
  const clearFilters = () => router.set({ ...Object.fromEntries(FILTER_PARAMS.map((p) => [p, null])), offset: null });

  // The band of six indicators, on the list as a whole: a zoom on a family leaves it out.
  const bandPoll = new Poll();
  let figures = $state.raw<GroupsFigures | null>(null);
  $effect(() => {
    const [c, on, d, w] = [cluster, !family, at, router.query.get('win')];
    if (!on) {
      figures = null;
      return;
    }
    untrack(() =>
      bandPoll.start(async (signal) => {
        const r = await groupsFigures(c, d, w, signal);
        if (!signal.aborted) figures = r;
      }, d === undefined),
    );
    return () => bandPoll.stop();
  });
  // Where each indicator leads: the list, in the view that says it.
  const bandHref = (key: string) =>
    ({
      groups: keep(`${base}/org`, { tab: 'groups' }),
      read: keep(`${base}/org`, { tab: 'groups', as: 'time', by: 'read' }),
      lag: keep(`${base}/org`, { tab: 'groups', as: 'table', sort: 'lag', dir: 'desc' }),
      trouble: keep(`${base}/org`, { tab: 'groups', as: 'table', sort: 'verdict' }),
      idle: keep(`${base}/org`, { tab: 'groups', verdict: 'idle' }),
      members: keep(`${base}/org`, { tab: 'groups', state: 'Empty' }),
    })[key] ?? keep(`${base}/org`, { tab: 'groups' });
  // The types of the groups are said in the bubble of the first indicator; the same line stays in the page, read without hovering (summary-types).
  const typesBlock = $derived(figures ? groupsBlocks(figures, at).find((b) => b.key === 'types') : undefined);
  const band = $derived<Indicateur[] | null>(figures ? groupsIndicators(figures, at, bandHref) : null);

  // The origin of the figures (SO-15): a source of Koncierge that does not answer says so at the head of the state, with the link to the health page.
  const sourceCells = $derived(at === undefined ? (konciergeHealth.data?.clusters.find((c) => c.id === cluster)?.cells.filter((x) => (x.source === 'metadata' || x.source === 'offsets') && (x.level === 'warn' || x.level === 'bad')) ?? []) : []);
  const names = (l: string[]) => l.slice(0, 3).join(', ') + (l.length > 3 ? ` +${l.length - 3}` : '');
  // The state of the screen and what to do: a silent source first (the figures are then the last known), then the groups in trouble, the one
  // that does nothing, and calm when none.
  const etat = $derived.by<Etat | undefined>(() => {
    const mute = sourceCells.length > 0;
    if (!figures && !mute) return undefined;
    const trouble = figures?.trouble ?? [];
    const conseils: NonNullable<Etat['conseils']> = [];
    if (mute) conseils.push({ texte: t('flow.advice.mute'), texteTestid: 'groups-advice-mute', href: href('/koncierge/health', { cluster, source: sourceCells[0].source }), lien: t('flow.advice.muteLink'), testid: 'groups-advice-mute-link' });
    if (trouble.length) {
      conseils.push({
        texte: tn('groups.advice.trouble', trouble.length, { names: names(trouble.map((g) => g.name)) }),
        texteTestid: 'groups-advice-trouble',
        action: { texte: t('groups.advice.troubleAction'), run: () => router.set({ as: 'table', sort: 'verdict', dir: null, offset: null }) },
      });
    }
    if (figures?.idle) conseils.push({ texte: t('groups.advice.idle', { name: figures.idle.name }), texteTestid: 'groups-advice-idle' });
    if (!conseils.length) conseils.push({ texte: t('groups.advice.calm'), texteTestid: 'groups-advice-calm' });
    const niveau: Niveau = mute ? 'mute' : trouble.length ? troubleLevel({ trouble }) : 'ok';
    // Groups in trouble with no level served: no measure, not a guessed colour.
    return { niveau, texte: mute ? t('groups.state.mute') : trouble.length && niveau === 'mute' ? t('frame.state.mute') : trouble.length ? tn(niveau === 'warn' ? 'groups.state.warn' : 'groups.state.bad', trouble.length, { n: trouble.length }) : t('groups.state.ok'), conseils };
  });

  const pickKnown = $derived.by(() => {
    const pick = router.query.get('pick') ?? '';
    if (!topology || !topo || pick === '') return false;
    return router.query.get('side') === 'brokers' ? !!topo.brokers?.some((b) => String(b.id) === pick) : !!topo.hosts?.some((h) => h.host === pick);
  });
  const view = 'groups';
  // What the list takes, as OrgList and OrgBlocks send it. A link may carry filters that the view Temps ignores: the screen drops them.
  const filters = $derived.by(() => {
    const all = listFilters(router.query, view);
    return time ? { family: all.family, team: all.team, tag: all.tag } : all;
  });


  // --- actions: the photo of the screen, the export of the list at its filters, the physical flows -------------------------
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
      read: offsetPages((offset, date, s) => api.groups(cluster, { ...f, limit: EXPORT_PAGE, offset, at: date }, s)),
    });
  }
  const exportCount = (s: AbortSignal) => api.groups(cluster, { ...exported, limit: 1, offset: 0, at }, s).then((r) => r.total);
  // The photo of the screen as it is shown (the date of the reading, never the moment of the click); none when no reading is known.
  const photo = () => {
    const r = router.route;
    const when = router.num('at') ?? readingAt() ?? 0;
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };
  const entry = $derived<ActionItem[]>([{ id: 'physical', libelle: t('groups.action.physical'), href: keep(`${base}/flow`, { view: 'physical' }), testid: 'groups-flow-physical' }]);

  const legend: Key[] = ['org.legend.group.ok', 'org.legend.group.warn', 'org.legend.group.bad'];
  const swatches = ['var(--ok)', 'var(--warn)', 'var(--bad)'];
  const trendLegend: [string, string][] = [['rising', 'var(--bad)'], ['stable', 'var(--warn)'], ['falling', 'var(--accent)'], ['upToDate', 'var(--ok)'], ['unmeasured', 'var(--well)']];
  // The blocks, the timeline, the topology, the table last.
  const views = $derived([
    { id: 'blocks', titre: t('groups.view.blocks'), picto: 'overview' as const, testid: 'org-as-blocks' },
    { id: 'time', titre: t('groups.view.time'), picto: 'hourglass' as const, testid: 'org-as-time' },
    { id: 'topology', titre: t('groups.view.topology'), picto: 'subnet' as const, testid: 'org-as-topology' },
    { id: 'table', titre: t('groups.view.table'), picto: 'configuration' as const, testid: 'org-as-table' },
  ]);
</script>

<!-- The detail column is given only for a machine or a broker the reading knows: an unknown pick opens no empty section. -->
{#snippet detail()}
  {#if topology && topo}
    {@const pick = router.query.get('pick') ?? ''}
    {@const brokersSide = router.query.get('side') === 'brokers'}
    {@const host = brokersSide ? undefined : topo.hosts?.find((h) => h.host === pick)}
    {@const broker = brokersSide ? topo.brokers?.find((b) => String(b.id) === pick) : undefined}
    {#if host}
      <TopologyPanel {cluster} {base} {at} {q} {filters} {host} {keep} {register} onclose={() => router.set({ pick: null })} />
    {:else if broker}
      <TopologyPanel {cluster} {base} {at} {q} {filters} {broker} brokers={topo.brokers ?? []} totals={{ groups: topo.groups, offsets: topo.offsets_partitions_total ?? 0, commits: topo.commits_rate_total, live: topo.live, stream: topo.stream }} {keep} {register} onclose={() => router.set({ pick: null })} />
    {/if}
  {/if}
{/snippet}

{#snippet acts()}
  <ActionBar items={entry}>
    {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="groups-photo" />{/if}
    <ExportButton {cluster} {view} title={t('export.title.list')} {at} filters={exported} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} probe={exportCount} what={t('export.what.list')} compact />
  </ActionBar>
{/snippet}

<Screen id="groupes" {fil} {etat} actions={acts} droite={pickKnown ? detail : undefined}>
  {@render banners?.()}
  <!-- The band comes first under the title line, the bar of the view under it (the band stands at the same place on every screen that has one, frame.spec.ts). -->
  {#if band}<Indicators items={band} testid="summary-band" />{/if}
  {#if typesBlock?.value}<span class="sr" data-testid="summary-types"><b>{typesBlock.value}</b>{#if typesBlock.detail} · {typesBlock.detail}{/if}</span>{/if}
  <div class="viewbar" data-testid="viewbar">
    <ViewSwitch items={views} valeur={mode} onchange={show} />
    {#if !table && !topology}
      <Blocks label={time ? t('otime.measure') : t('donnees.area')} choices={measureChoices} value={by} onchange={(m) => router.set({ by: m === 'size' ? null : m })} name="org-by" bare />
      {#if time && by === 'read'}
        <Blocks label={t('otime.unit')} choices={units} value={unit} onchange={(v) => router.set({ unit: v === 'msg' ? null : v })} name="org-unit" />
      {/if}
    {/if}
    {#if mode === 'blocks'}
      <Blocks label={t('lagtrend.color.label')} choices={colorChoices} value={colorBy} onchange={(v) => router.set({ color: v === 'trend' ? 'trend' : null })} name="org-color" bare />
    {/if}
    <input type="search" placeholder={t('org.search')} aria-label={t('org.search')} value={q} oninput={filter} data-testid="org-filter" />
    {#if family}
      <span class="chip" data-testid="org-family">{t('org.family', { name: family })} <a href={keep(`${base}/org`, { tab: 'groups', as: router.query.get('as') ?? undefined, by: router.query.get('by') ?? undefined, unit: router.query.get('unit') ?? undefined })} aria-label={t('org.allTopics')}>×</a></span>
    {/if}
  </div>
  <!-- The teams are as many as the cluster has: their filter stands under the bar, which keeps one line at the same height on every tab. -->
  {#if teams.length}
    <div class="teams" data-testid="org-team-filter">
      <Blocks label={t('team.filter')} choices={teamChoices} value={team} onchange={(v) => router.set({ team: v || null, offset: null })} name="org-team" bare />
    </div>
  {/if}
  <section class="panel zone" data-testid="org">
  <ToolsSlot off={time}>
    <div class="filtre" data-testid="filter-line">
      <span class="mot">{t('frame.filter')}</span>
      {#if activeParams.length === 0}<span class="mot">{t('frame.filter.none')}</span>{/if}
      <FilterChips view="groups" count={false} />
      <button type="button" class="tiroir-btn" bind:this={drawerButton} aria-expanded={drawerOpen} aria-haspopup="dialog" title={t('frame.filter.open')} onclick={() => (drawerOpen = !drawerOpen)} data-testid="filter-drawer-open">{t('frame.filter.drawer')} ▾</button>
    </div>
    <FilterDrawer groupes={[]} actifs={activeParams} onchange={clearFilters} ouvert={drawerOpen} onclose={() => (drawerOpen = false)} retour={drawerButton}>
      <OrgFilters view="groups" counts={groupCounts} chips={false} />
    </FilterDrawer>
  </ToolsSlot>
  <!-- The classes of the lag: the count is the server's (counts.class, every filter on); no line is added to the table, the rows say it by a bar. -->
  <ToolsSlot off={time || topology}>
      <div class="classbar" data-testid="org-classes">
        <span class="cls acting" data-testid="org-class-act" use:tip={t('lagtrend.class.help.act')}><b>{num(groupCounts?.class?.act ?? 0)}</b> {t('lagtrend.class.act')}</span>
        <span class="cls easing" data-testid="org-class-easing" use:tip={t('lagtrend.class.help.easing')}><b>{num(groupCounts?.class?.easing ?? 0)}</b> {t('lagtrend.class.easing')}</span>
        <span class="cls none" data-testid="org-class-none" use:tip={t('lagtrend.class.note')}><b>{num(groupCounts?.class?.none ?? 0)}</b> {t('lagtrend.class.none')}</span>
        <Info text={`${t('lagtrend.class.help.act')}\n${t('lagtrend.class.help.easing')}\n${t('lagtrend.class.note')}`} />
        <button type="button" class="cls prio" aria-pressed={router.query.get('sort') === 'priority'} onclick={() => router.set({ sort: 'priority', dir: null, offset: null })} use:tip={t('lagtrend.sort.priority.help')} data-testid="org-sort-priority">{t('lagtrend.sort.priority')}</button>
      </div>
  </ToolsSlot>

<ToolsSlot off={time}>
  <div class="room">
  <!-- The states that are in the way: nothing late, a reading that is old, positions that cannot be read, a date in the past. -->
  {#if at !== undefined}
    {#if !topology}<p class="note" data-testid="org-state-date">{t('lagtrend.state.date', { at: dateTime(at) })}</p>{/if}
  {:else}
    {#if offsetsPending}<p class="note" data-testid="org-state-pending">{t('lagtrend.state.pending')}</p>{/if}
    {#if staleSince !== undefined && offsetsAge !== undefined && !(topology && !staleOffsetsOnly)}
      <p class="banner warn" data-testid="org-state-stale" data-only="{staleOffsetsOnly ? 'offsets' : 'all'}">{t(staleOffsetsOnly ? 'lagtrend.state.staleOffsets' : 'lagtrend.state.stale', { at: shortTime(staleSince), d: duration(offsetsAge) })}</p>
    {/if}
    {#if refusedGroups > 0 && !offsetsPending && !topology}
      <p class="banner warn" data-testid="org-state-rights">{tn('lagtrend.state.rights', refusedGroups)} {#if session.info?.super}<a href="/koncierge/rights" data-testid="org-state-rights-link">{t('lagtrend.state.rightsLink')}</a>{/if}</p>
    {/if}
    {#if groupCounts && (groupCounts.class?.act ?? 0) + (groupCounts.class?.easing ?? 0) === 0 && (groupCounts.trend?.rising ?? 0) + (groupCounts.trend?.stable ?? 0) + (groupCounts.trend?.falling ?? 0) === 0 && (groupCounts.trend?.up_to_date ?? 0) > 0}
      <p class="note" data-testid="org-state-none">{t('lagtrend.state.none', { n: num(groupCounts.trend.up_to_date) })}</p>
    {/if}
  {/if}
</div>
</ToolsSlot>
{#if mode === 'blocks'}
  <div class="key" data-testid="org-key">
    <div class="legend">
      {#if colorBy === 'trend'}
        {#each trendLegend as [key, color] (key)}
          <span data-testid={`org-legend-${key}`}><span class="sw" style:background={color}></span>{t(`lagtrend.legend.${key}` as Key)}</span>
        {/each}
      {:else}
        {#each legend as key, i (key)}
          <span><span class="sw" style:background={swatches[i]}></span>{t(key)}</span>
        {/each}
      {/if}
    </div>
    <Info text={t('org.help')} />
  </div>
{/if}
    {#if time}
      <div class="defile">
        <OrgTime {cluster} of="groups" {by} {unit} {at} win={router.query.get('win')} filters={timeFilters} href={timeHref} />
      </div>
    {:else if topology}
      <ConsumerTopology {cluster} {base} {at} {q} {filters} {register} {keep} panel={false} onreading={(r) => ((topo = r), takeReading(r))} {staleSince} {staleOffsetsOnly} stale={offsetsAge === undefined ? '' : duration(offsetsAge)} />
    {:else if table}
      <OrgList columns={groupColumns} load={loadGroups} {at} {filters} {empty} {register} testid="org-groups" rowClass={groupRowClass}>
        {#snippet name(r: GroupRow)}<a class="nm" href={keep(`${base}/g/${enc(r.name)}`)} title={r.name}>{r.name}</a><GroupNature nature={r.nature} />{/snippet}
      </OrgList>
    {:else}
      <OrgBlocks
        load={loadGroups}
        {at}
        {filters}
        {empty}
        sort={by === 'size' ? 'partitions' : sortOf[by]}
        figure={(r: GroupRow) => (by === 'size' ? (r.partitions ?? 0) : by === 'read' ? (r.rate ?? 0) : (r.lag ?? 0))}
        block={groupBlock}
        {register}
        testid="org-blocks"
        prefix="org-group-"
      />
    {/if}
  </section>
</Screen>

{#snippet empty()}
  <div class="none" data-testid="groups-empty">
    {#if activeParams.length > 0 || q}
      <p><b>{t('groups.noMatch')}</b></p>
      <OrgNoMatch {view} />
      <button type="button" onclick={() => router.set({ ...Object.fromEntries(FILTER_PARAMS.map((p) => [p, null])), q: null, offset: null })} data-testid="groups-empty-clear">{t('frame.filter.clear')}</button>
    {:else}
      <OrgNoMatch {view} />
    {/if}
  </div>
{/snippet}

<!-- The gap to the usual is live, like the usual itself: a date in the past has none. -->
{#snippet groupRead(r: GroupRow, rows: GroupRow[])}
  {@const most = Math.max(0, ...rows.map((x) => x.rate ?? 0))}
  <span class="cell">{#if r.rate && most}<span class="barre" aria-hidden="true"><i style:width={`${Math.max((r.rate / most) * 100, 2)}%`}></i></span>{/if}<span>{rateWords(r.rate ?? 0)}{#if at === undefined} <Deviation figure={r.usual?.read} unit="rate" />{/if}</span></span>
{/snippet}

{#snippet coordinatorCell(r: GroupRow)}
  {#if r.coordinator === undefined}
    —
  {:else}
    <button type="button" class="co" onclick={() => router.set({ coordinator: String(r.coordinator), offset: null })} use:tip={t('topo.col.coordinator.tip', { id: r.coordinator })} data-testid="org-group-coordinator" data-broker={r.coordinator}>b{r.coordinator}{r.coordinator_rack ? ` ${r.coordinator_rack}` : ''}</button>{#if r.coordinator_unreachable}<span class="unr" data-testid="org-group-coordinator-unreachable" use:tip={t('group.roles.unreachable.tip', { id: r.coordinator })}>{t('topo.broker.unreachable')}</span>{/if}
  {/if}
{/snippet}

<!-- The lag: the arrow of its slope when the group has one (drawn, so the text of the cell stays the figure), else a bar against the biggest lag of the page. -->
{#snippet groupLag(r: GroupRow, rows: GroupRow[])}
  {@const slope = rowTrend(r)}
  {@const most = Math.max(0, ...rows.map((x) => x.lag ?? 0))}
  <span class="cell">
    {#if slope === 'rising' || slope === 'falling' || slope === 'stable'}<i class="fleche {slope}" aria-hidden="true"></i>
    {:else if r.lag && most}<span class="barre" aria-hidden="true"><i class="warn" style:width={`${Math.max((r.lag / most) * 100, 2)}%`}></i></span>{/if}
    <span>{num(r.lag)}{#if at === undefined} <Deviation figure={r.usual?.lag} unit="lag" />{/if}</span>
  </span>
{/snippet}

<!-- The balance of the members: a gauge of the distance to an even share (the worst member over the mean, up to four times), toned by the verdict. -->
{#snippet balanceCellDrawn(r: GroupRow)}
  {@const b = balanceCell(r.balance?.state, r.balance?.worst_x, r.balance?.idle)}
  {@const w = b.code === 'unbalanced' ? Math.min(Math.max(((b.x ?? 1) - 1) / 3, 0.1), 1) : b.code === 'idle' ? 0.3 : b.code === 'balanced' ? 0.06 : 0}
  <span class="cell">{#if w}<span class="barre" aria-hidden="true"><i class={b.code === 'balanced' ? '' : b.code === 'unbalanced' ? 'bad' : 'warn'} style:width={`${w * 100}%`}></i></span>{/if}<span>{balanceCellWords(b)}</span></span>
{/snippet}

{#snippet catchCell(r: GroupRow)}
  {@const v = catchView(r.catchup, readOver)}
  {#if !v}
    —
  {:else}
    <!-- Not catching up is no danger in itself (a group that keeps its small lag reads as fast as it is written): the colour is that of its health, never green for a figure that says not. -->
    <span class="rc {v.state === 'stopped' || v.state === 'unknown' || ((v.state === 'never' || v.state === 'keeping_pace') && levelOf(r).niveau === 'ok') ? '' : levelClass(r)}" data-testid="org-group-catchup" data-state={v.state}>
      <b>{#if v.state === 'eta' || v.state === 'never' || v.state === 'keeping_pace'}<i class="fleche {v.state === 'eta' ? 'falling' : v.state === 'never' ? 'rising' : 'stable'}" aria-hidden="true"></i>{/if}{v.word}{#if v.state === 'eta' && drainView(r.catchup, readingAt())?.clock}{' '}<span class="dr" data-testid="org-group-drain" use:tip={t('lagtrend.drain.help')}>· {drainView(r.catchup, readingAt())?.clock}</span>{/if}</b>
      <span>
        {#if v.hypothesis}<span class="hy">{v.hypothesis.tag}{v.hypothesis.time ? ` : ${v.hypothesis.time}` : ' :'}</span> {v.hypothesis.short}{:else if v.state === 'eta'}{v.baseShort}{:else if v.state === 'keeping_pace'}{v.noteShort} · {v.baseShort}{:else}{v.noteShort}{/if}
      </span>
      <!-- The hour above counts from the date of the reading: said under it, with the topic the figure is of. -->
      {#if v.state === 'eta' && r.catchup?.topic && readingAt() !== undefined}
        <span data-testid="org-group-drain-base">{t('lagtrend.drain.base', { topic: r.catchup.topic, at: shortTime(readingAt() ?? 0) })}</span>
      {/if}
    </span>
  {/if}
{/snippet}

{#snippet trendCell(r: GroupRow)}<LagTrendCell catchup={r.catchup} health={levelOf(r).niveau} now={clock()} unreadable={isUnreadable(r)} staleAt={staleSince ? shortTime(staleSince) : undefined} context={r.lag_context} />{/snippet}

{#snippet retentionCell(r: GroupRow)}
  {@const v = isUnreadable(r) ? { main: '—', sub: t('lagtrend.state.unreadable'), note: '', tone: '' as const } : retentionView(r.retention_left)}
  {@const left = !isUnreadable(r) && r.retention_left?.ms !== undefined && !r.retention_left.open && r.retention_left.retention_ms ? Math.min(Math.max(r.retention_left.ms / r.retention_left.retention_ms, 0), 1) : undefined}
  <span class="ret" data-testid="org-group-retention" data-tone={v.tone || undefined} use:tip={v.note || undefined}>
    {#if left !== undefined}<span class="barre" aria-hidden="true"><i class={v.tone || ''} style:width={`${Math.max(left * 100, 2)}%`}></i></span>{/if}
    <b class:warn={v.tone === 'warn'} class:bad={v.tone === 'bad'}>{v.main}</b>
    {#if v.sub}<span class="s">{v.sub}</span>{/if}
    {#if v.note}<span class="s">{v.note}</span>{/if}
    {#if !isUnreadable(r) && r.retention_left && (r.retention_left.ms !== undefined || r.retention_left.lost)}
      <a class="s" href={keep(`${base}/g/${enc(r.name)}`, { view: 'topics', sub: 'retention' })} data-testid="org-group-retention-link">{t('lagtrend.ret.link')}</a>
    {/if}
  </span>
{/snippet}

<!-- The type and its protocol in a narrow cell: the protocol goes under the badge when the row has no room for both. -->
{#snippet typeCell(r: GroupRow)}<span class="tp"><GroupType type={r.type} protocol={r.protocol} testid="org-group-type" /></span>{/snippet}

<style>
  /* the states keep one line whether they have something to say or not (the time view, opened by its address, has not the counts yet): the block under starts at the same y */
  .room {
    min-height: 1lh;
    display: flow-root;
  }
  /* The longer headings (the retention deadline) take two lines rather than widen their column. */
  :global([data-testid='org-groups'] th),
  :global([data-testid='org-groups'] th .sort) {
    white-space: normal;
    text-align: left;
  }
  .tp {
    display: block;
    max-width: 6rem;
  }
  .cell {
    display: flex;
    justify-content: flex-end;
    align-items: center;
    gap: var(--s2);
    font-variant-numeric: tabular-nums;
  }
  .barre {
    display: block;
    flex: none;
    width: 2rem;
    height: var(--s2);
    border-radius: var(--r1);
    background: var(--border);
    overflow: hidden;
  }
  .ret .barre {
    margin-bottom: var(--s1);
  }
  .barre i {
    display: block;
    height: 100%;
    background: color-mix(in srgb, var(--accent) 60%, transparent);
  }
  .barre i.warn {
    background: var(--warn);
  }
  .barre i.bad {
    background: var(--bad);
  }
  .fleche {
    display: inline-block;
    flex: none;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    background: var(--muted);
  }
  .fleche.rising {
    clip-path: polygon(50% 0, 100% 100%, 0 100%);
    background: var(--bad);
  }
  .fleche.falling {
    clip-path: polygon(0 0, 100% 0, 50% 100%);
    background: var(--ok);
  }
  .fleche.stable {
    clip-path: polygon(0 35%, 100% 35%, 100% 65%, 0 65%);
  }
  .none {
    padding: var(--s3);
    text-align: center;
  }
  .rc,
  .ret {
    display: block;
    max-width: 8rem;
  }
  .rc b {
    display: block;
    white-space: normal;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .rc span {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
    white-space: normal;
    min-width: 5rem;
    max-width: 10rem;
  }
  .rc.warn b {
    color: var(--warn-ink);
  }
  .rc.bad b {
    color: var(--bad-ink);
  }
  .rc.ok b {
    color: var(--ok-ink);
  }
  .note {
    margin: 0 0 var(--s2);
    font-size: var(--t2);
    color: var(--muted);
  }
  .rc .dr {
    display: inline;
    font-weight: 400;
    font-size: var(--t1);
    color: var(--muted);
  }
  .ret b {
    display: block;
    white-space: normal;
    font-weight: 600;
    font-variant-numeric: tabular-nums;
  }
  .ret b.warn {
    color: var(--warn-ink);
  }
  .ret b.bad {
    color: var(--bad-ink);
  }
  .ret .s {
    display: block;
    font-size: var(--t1);
    color: var(--muted);
    white-space: normal;
    min-width: 4rem;
    max-width: 6rem;
  }
  .rc .hy {
    display: inline;
    font-size: inherit;
    color: var(--text);
  }
  .filtre {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2);
    font-size: var(--t2);
  }
  .mot {
    color: var(--muted);
  }
  .tiroir-btn {
    margin-left: auto;
    padding: var(--s1) var(--s2);
    border: none;
    background: none;
    box-shadow: none;
    font-family: inherit;
    font-size: var(--t2);
    color: var(--accent);
    cursor: pointer;
  }
  .classbar {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    font-size: var(--t1);
  }
  .cls {
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border-strong);
    background: none;
    font-family: inherit;
    font-size: var(--t1);
    color: var(--text);
  }
  .cls.acting {
    border-color: var(--bad);
  }
  .cls.easing {
    color: var(--muted);
  }
  .cls.none {
    color: var(--muted);
    border-color: var(--border);
  }
  .cls.prio {
    margin-left: auto;
    cursor: pointer;
  }
  .cls.prio[aria-pressed='true'] {
    border-color: var(--accent);
    background: var(--accent-soft);
    color: var(--accent);
    font-weight: 600;
  }
  .teams {
    margin: 0;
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
    margin: 0;
    gap: var(--s1) var(--s3);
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
  /* A long name of a group is cut, whole in the tooltip. It gives its room to the other columns (the team, the last one a table of 1280 px
     used to push out of view) down to 8 rem: with no size of its own, the column keeps what the others leave. */
  .nm {
    display: block;
    max-width: 28rem;
    min-width: 5rem;
    contain: inline-size;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .co {
    border: 0;
    background: none;
    padding: 0;
    font-family: var(--mono);
    color: var(--accent);
    cursor: pointer;
  }
  .unr {
    margin-left: var(--s1);
    font-size: var(--t1);
    padding: 0 var(--s1);
    border-radius: 999px;
    border: 1px solid var(--bad);
    color: var(--bad-ink);
    font-weight: 600;
  }
  .sr {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
</style>
