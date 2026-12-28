<script lang="ts">
  import { ApiError } from '../lib/api/http';
  // The page of one connector, at /c/:cl/connect/:connect/:connector. It reads the connector from the collection (never Connect
  // at render) and, of its Connect cluster, the line of the list that says its version, its gestures and whether it answers.
  import { absentState } from '../lib/absent';
  import { untrack, type Snippet } from 'svelte';
  import Blocks from '../components/Blocks.svelte';
  import Curve from '../components/Curve.svelte';
  import MarksPick from '../components/MarksPick.svelte';
  import ConnectorEventPanel from '../components/connect/ConnectorEventPanel.svelte';
  import FlowPane from './connector/flow/FlowPane.svelte';
  import { keepReaders } from './connector/flow/facts';
  import Chosen from './connector/flow/Chosen.svelte';
  import { chosenOf } from './connector/flow/table';
  import { menuOuvert } from '../lib/menu';
  import { flowTop } from './connector/flow/top';
  import ConnectorDLQ from '../components/connect/ConnectorDLQ.svelte';
  import DataTable, { type Column } from '../components/frame/DataTable.svelte';
  import Card from '../components/frame/Card.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Icon from '../components/Icon.svelte';
  import ConnectorAction, { type Mode } from '../components/ConnectorAction.svelte';
  import ConnectorConfig from '../components/ConnectorConfig.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import ConnectorOffsetsForm from '../components/connect/ConnectorOffsetsForm.svelte';
  import Activity from './connector/Activity.svelte';
  import { activity } from './connector/activity';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { GroupCompare } from '../lib/groupCompare.svelte';
  import { periodColumns } from '../lib/period';
  import { screenPhoto } from '../lib/photoObjects';
  import Config from './connector/Config.svelte';
  import Detail from './connector/Detail.svelte';
  import Habit from './connector/Habit.svelte';
  import { asOf } from './connector/past';
  import { dayEnd, habit, type HabitDay } from './connector/habit';
  import Journal from './connector/Journal.svelte';
  import Summary from './connector/Summary.svelte';
  import { idle, pace, topline } from './connector/top';
  import { fitMiddle } from '../lib/fitText';
  import { lineFits } from '../lib/topFit';
  import { windowMs } from '../components/TimeBand.svelte';
  import { closed, closedWhy } from '../lib/actions';
  import { clusters } from '../lib/clusters.svelte';
  import { copyText } from '../lib/clipboard';
  import { api, type ActionPlan, type ConnectHistory, type ConnectView, type ConnectList, type ConnectRecurrence, type Connector, type CurvePoint, type Issues } from '../lib/api';
  import { isMasked, isReference, reasonOf } from '../lib/connect';
  import { authorOf, bandsOf, journalOf, lanesOf, marksOf, ranThroughout, recurrenceView, stateWord as historyState, type JournalKind } from '../lib/connectHistory';
  import { dateTime, num, rate as shortRate, shortDate } from '../lib/format';
  import { session } from '../lib/session.svelte';
  import { tip } from '../lib/tip';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { pageMarks } from '../lib/marksRead.svelte';
  import { Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';
  import See from '../components/frame/See.svelte';
  import Around from '../components/frame/Around.svelte';
  import { escapes, inVoid } from '../lib/zoomOn';
  import type { Way } from '../lib/ways';

  let {
    cluster,
    base,
    at,
    keep,
    register,
    connect,
    connector,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    at?: number;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    register: (p: Poll) => void;
    /** The Connect cluster and the connector, by their names. */
    connect: string;
    connector: string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const FOLLOW_MS = 30_000;
  const SETTLE_MS = 1000;
  const SETTLE_MAX_MS = 15_000;
  const detailPoll = new Poll();
  let noConnect = $state(false);
  const listPoll = new Poll();
  const histPoll = new Poll();
  const issuesPoll = new Poll();
  untrack(() => {
    register(detailPoll);
    register(listPoll);
    register(histPoll);
    register(issuesPoll);
  });

  // --- the connector ----------------------------------------------------------------------
  let detail = $state.raw<Connector | null>(null);
  $effect(() => {
    const [c, cn, name] = [cluster, connect, connector];
    // Another connector: what was open for the last one, and its follow-up, go.
    untrack(() => {
      detail = null;
      acting = null;
      following = false;
      followed++;
    });
    untrack(() =>
      detailPoll.start(async (signal) => {
        // The readers of the topics are read for the Flow tab only.
        // A cluster with no Kafka Connect has no such connector: the page of an absent object, not an error.
        const d = await api.connector(c, cn, name, signal, false, untrack(() => pane === 'flow')).catch((e: unknown) => {
          noConnect = e instanceof ApiError && e.code === 'no_connect';
          throw noConnect ? new ApiError(404, 'not_found', '') : e;
        });
        if (!signal.aborted) detail = d;
      }, true, FOLLOW_MS),
    );
    return () => {
      detailPoll.stop();
      followed++;
    };
  });
  // What is on screen is the connector asked for, never the one before it.
  const here = $derived(detail && detail.connect === connect && detail.name === connector ? detail : null);

  // --- its Connect cluster, as the list of the collection finds it ------------------------------
  let list = $state.raw<ConnectList | null>(null);
  $effect(() => {
    const [c, cn] = [cluster, connect];
    untrack(() => (list = null));
    untrack(() =>
      listPoll.start(async (signal) => {
        const l = await api.connect(c, { connect: cn, limit: 1, offset: 0 }, signal);
        if (!signal.aborted) list = l;
      }, true, FOLLOW_MS),
    );
    return () => listPoll.stop();
  });
  /** The Connect cluster of the connector: its version, whether it answers, when it was last read. */
  const home = $derived(list?.clusters.find((c) => c.name === connect));
  /** The gestures its version has (all of them when it does not say). */
  const gates = $derived(home?.version_gates ?? { stop: true, offsets_read: true, offsets_write: true });

  // --- its history, from the journal and the audit trail of Koncierge (never Connect), over the period of the band of dates ----------
  // At least 7 days are read (15 at most), the frise and the journal show the period.
  const DAY = 86_400_000;
  let hist = $state.raw<ConnectHistory | null>(null);
  let histRange = $state.raw<{ from: number; to: number } | null>(null);
  const win = $derived(router.query.get('win'));
  // Activity opens the page: it has no `view` (an older `view=history` opens it too).
  const PANES = ['history', 'summary', 'flow', 'config'] as const;
  type Pane = (typeof PANES)[number];
  const pane = $derived<Pane>(PANES.find((p) => p === router.query.get('view')) ?? 'history');
  const onActivity = $derived(pane === 'history');
  // Entering the Flow tab: what is shown stays while the readers are read.
  $effect(() => {
    if (pane === 'flow') untrack(() => { if (detail) detailPoll.reload(); });
  });
  const byHabit = $derived(router.query.get('by') === 'habit');
  /** The table of v33's journal is read as the table of today. */
  const asTable = $derived(router.query.get('form') === 'table' || router.query.get('activity') === 'journal');
  $effect(() => {
    const [c, cn, name, w, instant] = [cluster, connect, connector, win, at];
    untrack(() => {
      hist = null;
      histRange = null;
    });
    untrack(() =>
      histPoll.start(
        async (signal) => {
          const to = instant ?? Date.now();
          const span = windowMs(w);
          const h = await api.connectorHistory(c, cn, name, { from: to - Math.min(Math.max(span, 7 * DAY), 15 * DAY), to }, signal);
          if (signal.aborted) return;
          hist = h;
          histRange = { from: to - span, to };
        },
        instant === undefined,
        FOLLOW_MS,
      ),
    );
    return () => histPoll.stop();
  });
  const deletedBy = $derived(hist?.deleted ? authorOf({ by: hist.deleted.by, actor: hist.deleted.actor, type: 'connector.deleted' }) : undefined);
  const lanes = $derived(hist && histRange ? lanesOf(hist, histRange.from, histRange.to) : []);
  const lines = $derived(hist && histRange ? journalOf(hist, histRange.from, histRange.to) : []);
  const marks = $derived(marksOf(lines));
  const past = $derived(at !== undefined);
  /** The connector at the date of the view: at a past one, its states come from the history and the rest is not known. */
  const shown = $derived(here && at !== undefined ? asOf(here, lanes, at) : here);
  // The reading that followed failed, or has nothing to give (a server started again): the last one stays, with nothing green.
  const lost = $derived(detailPoll.status === 'failed' || detailPoll.status === 'nodata' || detailPoll.status === 'waiting');
  /** When what is shown was read, ms, if the present is not had: Connect does not answer, or the reading of the page was lost. */
  const stale = $derived(!here || past ? undefined : home && !home.reachable ? home.at || here.at : lost ? here.at : undefined);
  /** Whether the connector ran, with all its tasks, all through the period: the journal may then say that nothing happened to it. */
  const quiet = $derived(hist && histRange ? ranThroughout(hist, histRange.from, histRange.to) : false);
  const chron = pageMarks(() => ({ cluster, kind: 'connector', name: `${connect}/${connector}`, at, win, on: true }));
  // Koncierge does not write its history (the disk is full): said, so that a quiet journal is not taken for a quiet connector.
  let issues = $state.raw<Issues | null>(null);
  $effect(() => {
    const [c, shown] = [cluster, onActivity];
    if (!shown) return;
    untrack(() =>
      issuesPoll.start(async (signal) => {
        const i = await api.issues(c, undefined, signal);
        if (!signal.aborted) issues = i;
      }, true, FOLLOW_MS),
    );
    return () => issuesPoll.stop();
  });
  // The recurrence of its failures over 13 weeks, from the journal, whatever the period of the frise.
  let recur = $state.raw<ConnectRecurrence | null>(null);
  const recurPoll = new Poll();
  untrack(() => register(recurPoll));
  const recurFailed = $derived(!recur && recurPoll.status === 'failed' ? recurPoll.message : '');
  $effect(() => {
    const [c, cn, name, shown] = [cluster, connect, connector, onActivity && byHabit];
    untrack(() => (recur = null));
    if (!shown) return;
    untrack(() =>
      recurPoll.start(async (signal) => {
        const r = await api.connectorRecurrence(c, cn, name, signal);
        if (!signal.aborted) recur = r;
      }, true, FOLLOW_MS),
    );
    return () => recurPoll.stop();
  });
  /** A failure date: the journal opens at that day (the band of dates at its instant, 24 h). */
  const openJournalAt = (end: number) => ((jfilter = 'all'), router.set({ by: null, form: 'table', activity: null, at: String(end), win: '24h' }));
  const cal = $derived(recur ? habit({ recurrence: recur, weeks: recurrenceView(recur).weeks, words: { t, tn } }) : undefined);
  type Cell = ConnectRecurrence['cells'][number];
  const cellColumns: Column<Cell>[] = [
    { id: 'day', label: t('csheet.tab.day'), text: (c) => tk(`connect.rec.day.${c.day}`) },
    { id: 'hour', label: t('csheet.tab.hour'), text: (c) => `${String(c.hour).padStart(2, '0')}:00` },
    { id: 'n', label: t('csheet.tab.n'), text: (c) => num(c.n), num: true },
    { id: 'weeks', label: t('csheet.tab.weeks'), text: (c) => num(c.weeks), num: true },
    { id: 'dates', label: t('csheet.tab.dates'), text: (c) => c.at.map((a) => dateTime(a)).join(', ') },
  ];
  const cellKey = (c: Cell) => `${c.day}-${c.hour}`;
  const openCell = (key: string) => {
    const c = recur?.cells.find((x) => cellKey(x) === key);
    if (c?.at.length) openJournalAt(Math.min(Math.max(...c.at) + 1, Date.now()));
  };
  const notWritten = $derived((issues?.items ?? []).find((i) => i.kind === 'storage_failed'));
  /** The states of the connector over the period, drawn behind the curve. */
  const curveBands = $derived(lanes[0] && histRange ? bandsOf(lanes[0], histRange.to, historyState) : []);
  /** What the history does not hold of the period, and why: before the oldest event, before the first complete reading, before the creation. */
  const earlier = $derived.by((): { kind: string; text: string } | undefined => {
    if (!hist || !histRange) return undefined;
    const [from, whole, oldest] = [histRange.from, hist.complete_from, hist.journal_from];
    if (hist.created_seen && hist.observed_since > from) return { kind: 'created', text: t('connect.hist.created', { date: dateTime(hist.observed_since) }) };
    if (whole <= 0) return { kind: 'first', text: t('connect.hist.firstUnderWay') };
    if (from >= whole) return undefined;
    if (oldest > 0 && oldest < whole) return { kind: 'partial', text: t('connect.hist.partial', { oldest: dateTime(oldest), whole: dateTime(whole), connect }) };
    return { kind: 'first', text: t('connect.hist.first', { date: dateTime(whole) }) };
  });
  // The curve under the frise: the lag of the group of a sink, the rate of what a source writes in a topic (a block to choose among several).
  const topicsHere = $derived.by(() => {
    const own = (here?.config.topic ?? '').trim();
    return own && !isMasked(own) && !isReference(own) && !here?.all_topics.includes(own) ? [...(here?.all_topics ?? []), own].sort() : (here?.all_topics ?? []);
  });
  let curveTopic = $state('');
  const rateTopic = $derived(topicsHere.includes(curveTopic) ? curveTopic : (topicsHere[0] ?? ''));
  // The mean size of its messages, which gives the bytes beside the rate.
  let sized = $state.raw<{ topic: string; mean?: number }>({ topic: '' });
  $effect(() => {
    const [c, topic, when] = [cluster, onActivity ? rateTopic : '', at];
    if (!topic) return;
    const stop = new AbortController();
    api.topic(c, topic, when, stop.signal).then((r) => (sized = { topic, mean: r.summary.mean_size }), () => {});
    return () => stop.abort();
  });
  let jfilter = $state<JournalKind>('all');
  /** The event chosen, on the frise or in the journal (`event=<line>` in the address): its detail opens on the right, in the view that was clicked. */
  const pickedEvent = $derived(onActivity ? (lines.find((l) => l.key === router.query.get('event')) ?? null) : null);
  const pickEvent = (key: string) => router.set({ event: key });

  const paneHref = (v: Pane) => keep(`${base}/connect/${enc(connect)}/${enc(connector)}`, { view: v === 'history' ? undefined : v });

  /** The flow as a sankey (the default, never in the address) or as the table of the topics (`flow=table`). */
  const flowTable = $derived(router.query.get('flow') === 'table');
  /** The configuration readable by families (the default, never in the address) or raw (`config=raw`). */
  const configRaw = $derived(router.query.get('config') === 'raw');
  const configViews = [
    { id: 'readable', titre: t('connector.cfg.readable'), picto: 'overview' as const, testid: 'connector-config-readable-view' },
    { id: 'raw', titre: t('connector.cfg.raw'), picto: 'note' as const, testid: 'connector-config-raw-view' },
  ];
  const configKeys = $derived(Object.keys(here?.config ?? {}));
  /** What the column tells on the Flow tab: the topic or the reader that `node=` names, else the one that waits. */
  const node = $derived(router.query.get('node'));
  const chosen = $derived(pane === 'flow' && here ? chosenOf(here, flowTable ? null : node) : null);
  /** What `node=` names, when it is what is told: the drawing marks it; Escape or a click in the empty drops it. */
  const picked = $derived(chosen && node === ('rest' in chosen ? '+rest' : 'topic' in chosen ? chosen.topic : `group:${chosen.group}`) ? node : undefined);
  const pick = (name: string) => router.set({ node: name });
  const unpick = (e: KeyboardEvent) => {
    if ((picked || pickedEvent) && escapes(e) && !menuOuvert()) router.set({ node: null, event: null });
  };
  /** A sink: the alert on its delay, for one who may write rules. */
  const alertHere = $derived(session.info?.super && at === undefined && here?.type === 'sink' && here.group ? keep(`${base}/alerts`, { view: 'rules', new: '1', metric: 'group.lag_seconds', scope: 'group', object: here.group }) : undefined);

  // What the box of the connector does not lead to: its queue of rejects, the rule on its delay unless the node chosen offers it.
  const extra = $derived<Way[]>([
    ...(here?.dlq?.topic && !past ? [{ icon: 'queue' as const, name: t('csheet.top.queue'), onclick: () => (dlqOpen = !dlqOpen), testid: 'connector-dlq-open' }] : []),
    ...(alertHere && !(chosen && 'topic' in chosen) ? [{ href: alertHere, testid: 'connector-side-alert' }] : []),
  ]);
  /** A sink's consumer group, when the cluster has it: at a past date its delay is not that of the moment. */
  const itsGroup = $derived(here?.group ? { name: here.group, ...(past ? {} : { late: here.sink?.behind_ms ?? here.behind_ms, lag: here.sink?.read ? here.sink.lag : undefined }) } : undefined);

  // The state of the page, from the reading already there: a failed connector, tasks that failed under a connector that runs, a pause.
  const etat = $derived.by(() => {
    if (!shown) return undefined;
    // A past date, or an old reading: no gesture is advised, and nothing is green.
    const conseils = past || stale !== undefined ? [] : [{ texte: '', suite: advised }];
    const failedTasks = shown.task_states?.FAILED ?? 0;
    const word = tk(`connect.state.${shown.state}`, {}, shown.state);
    const lost = idle(shown);
    if (past && (!shown.state || shown.tasks.some((x) => !x.state))) return undefined;
    if (shown.state === 'FAILED') return { niveau: 'bad' as const, texte: t('connector.etat.failed'), conseils, court: t('connector.etat.failed.short') };
    if (failedTasks > 0) return { niveau: 'bad' as const, texte: tn('connector.etat.tasks', failedTasks), conseils, court: tn('connector.etat.tasks.short', failedTasks) };
    if (shown.state === 'PAUSED') return { niveau: 'warn' as const, texte: t('connector.etat.paused'), conseils, court: t('connector.etat.paused.short') };
    if (lost) return { niveau: 'warn' as const, texte: t('csheet.top.stalled'), conseils, court: t('csheet.top.stalled') };
    if (shown.state === 'RUNNING' && stale !== undefined) return undefined;
    if (shown.state === 'RUNNING') {
      const is = past ? 'ok' : pace(shown);
      const late = is === 'warn' || is === 'bad';
      return { niveau: is, texte: t(late ? 'csheet.top.late' : 'connector.etat.running'), conseils, court: t(late ? 'csheet.top.late' : 'connector.etat.running.short') };
    }
    return { niveau: 'warn' as const, texte: t('connector.etat.other', { state: word }), conseils, court: word };
  });

  // What waits for a sink over the period, and the age of the oldest message.
  let lag = $state.raw<CurvePoint[]>([]);
  let behind = $state.raw<CurvePoint[]>([]);
  const group = $derived(here?.type === 'sink' ? here.group : hist?.deleted?.type === 'sink' ? hist.deleted.group : undefined);
  const lagPoll = new Poll();
  untrack(() => register(lagPoll));
  $effect(() => {
    const [c, g, w, instant, shown] = [cluster, group, win, at, onActivity && !byHabit && !asTable];
    untrack(() => {
      lag = [];
      behind = [];
    });
    if (!g || !shown) return;
    untrack(() =>
      lagPoll.start(
        async (signal) => {
          const to = instant ?? Date.now();
          const [a, b] = await Promise.all((['group_total', 'group_behind'] as const).map((k) => api.curve(c, k, g, to - windowMs(w), to, instant, signal)));
          if (!signal.aborted) [lag, behind] = [a, b];
        },
        instant === undefined,
        FOLLOW_MS,
      ),
    );
    return () => lagPoll.stop();
  });
  // The columns of the period: finer than the collection, what waits would be drawn in sticks.
  const cols = $derived(periodColumns(win).cols);
  const acted = $derived(hist && histRange ? activity({ lanes, marks, lag, behind, from: histRange.from, to: histRange.to, cols, deletedAt: hist.deleted?.at }) : undefined);
  // « Comparer à », at the foot of the page, for what waits.
  const compare = new GroupCompare({
    get cluster() { return cluster; },
    get name() { return onActivity && !byHabit && !asTable ? (group ?? '') : ''; },
    get at() { return at; },
    get win() { return win; },
    what: 'lag',
    topics: [],
    marks: false,
    get columns() { return histRange ? { from: histRange.from / 1000, step: (histRange.to - histRange.from) / 1000 / cols, cols } : null; },
  });
  const refs = $derived([
    ...(compare.cmp && compare.choice ? [{ kind: 'cmp' as const, label: t(`gactivity.cmp.${compare.choice}`), cells: compare.cmp }] : []),
    ...(compare.usual ? [{ kind: 'usual' as const, label: t('gactivity.cmp.usual'), cells: compare.usual }] : []),
  ]);
  let noteHost = $state<HTMLElement>();
  const quotes = $derived(Object.fromEntries((shown?.tasks ?? []).filter((x) => 'cause_text' in x && x.cause_text).map((x) => [x.id, x.cause_text!])));
  // A date that is only a lower bound is left to the lane.
  const failedAt = $derived(Object.fromEntries((shown?.tasks ?? []).filter((x) => x.failed_since !== undefined && !x.failed_since_at_least).map((x) => [x.id, x.failed_since!])));
  const running = $derived((shown?.tasks.filter((x) => x.state === 'FAILED').length ?? 0) || (shown?.state === 'FAILED' ? 1 : 0));

  // --- the figures, and what the column on the right holds --------------------------------
  const now = $derived((at ?? Date.now()) / 1000);
  // The short words as soon as the long ones would be cut.
  let width = $state(0);
  const top = $derived.by(() => {
    if (!shown) return undefined;
    const read = stale === undefined ? undefined : stale / 1000;
    const of = (narrow: boolean) => (pane === 'flow' ? flowTop : topline)({ connector: shown, now, narrow, past, read, words: { t, tn } });
    const long = of(false);
    return lineFits(long.verdict, long.items, width) ? long : of(true);
  });
  // A name too long for the header keeps both its ends.
  const fullName = $derived(here?.name ?? connector ?? '');
  let nameEl = $state<HTMLElement | null>(null);
  let nameWidth = $state(0);
  const shownName = $derived.by(() => {
    if (!nameEl || !nameWidth) return fullName;
    // The whole name holds the box open (`.name::before`): what does not overflow is read whole, whatever the measure of a text says.
    if (nameEl.scrollWidth <= nameEl.clientWidth) return fullName;
    const css = getComputedStyle(nameEl);
    return fitMiddle(fullName, nameWidth, `${css.fontWeight} ${css.fontSize} ${css.fontFamily}`);
  });
  /** The task whose whole trace is shown (-1: the connector), and whether the dead letter queue is open. */
  let traceOf = $state<number | null>(null);
  let dlqOpen = $state(false);
  $effect(() => {
    // A date too: what was open says the present.
    void [cluster, connect, connector, at];
    untrack(() => {
      traceOf = null;
      dlqOpen = false;
    });
  });
  const trace = $derived(traceOf === null ? undefined : traceOf < 0 ? shown?.trace : shown?.tasks.find((x) => 'trace' in x && x.id === traceOf)?.trace);
  /** Who drives the connectors of its Connect cluster, as the Connect cluster says it. */
  const managed = $derived(here?.managed ?? home?.managed);

  // --- the gestures: the buttons only (the forms come with C5.24b); a click opens a gesture, it sends nothing --------------------
  // Pause, resume and restart are for the operators of a cluster open to actions, at the present (the rule of the old panel of Connect.svelte).
  const shut = $derived(closed(cluster, at));
  /** What is open: pause, resume, stop, restart, config, offsets or delete. */
  let acting = $state<string | null>(null);
  const toggle = (a: string) => (acting = acting === a ? null : a);
  const actingTask = $derived(acting?.startsWith('task:') ? Number(acting.slice(5)) : 0);
  const actingKind = $derived((acting?.startsWith('task:') ? 'task' : acting) as 'pause' | 'resume' | 'stop' | 'restart' | 'task' | 'delete');
  // From an alert: the page opens on the connector with the restart of its failed tasks prepared (`gesture=restart_failed`), its preview
  // already asked for. The gesture is not run: it starts at the click, as everywhere. The address forgets it once it is taken.
  let preset = $state<Mode | null>(null);
  $effect(() => {
    const wanted = router.query.get('gesture');
    if (wanted && shut === 'past') {
      router.set({ gesture: null });
      return;
    }
    if (wanted !== 'restart_failed' || !here || shut !== null) return;
    untrack(() => {
      preset = 'failed';
      acting = 'restart';
    });
    router.set({ gesture: null });
  });
  $effect(() => {
    if (acting !== 'restart') preset = null;
  });
  // A form hidden by the past (or a read-only mode) does not come back with the present.
  $effect(() => {
    if (shut !== null) untrack(() => (acting = null));
  });
  /** Connect is carrying out a change: the connector is read again every second. */
  let following = $state(false);
  // Changes with each follow-up and with the connector chosen: a follow-up that is not the last one ends.
  let followed = 0;
  /** The configuration of the connector as the page shows it (the secrets are masked), to carry to a repository. */
  let copied = $state(false);
  async function copyConfig() {
    if (!here) return;
    copied = await copyText(JSON.stringify({ name: here.name, config: here.config }, null, 2));
    setTimeout(() => (copied = false), 2000);
  }
  /** The connector is where the plan said, and nothing is in transit. */
  function reached(d: Connector, want: ConnectView): boolean {
    const states = [d.state, ...d.tasks.map((x) => x.state)];
    return (
      !states.some((s) => s === 'RESTARTING' || s === 'UNASSIGNED') &&
      d.state === want.state &&
      want.tasks.every((w) => d.tasks.find((x) => x.id === w.id)?.state === w.state)
    );
  }
  /** The connector is gone: back to the list of the connectors, the instant and the band of dates kept. */
  const removed = () => router.go(keep(`${base}/connect`));
  /** The line of this connector, as the export of the list serves it. */
  function exportJob(format: Format, when: number) {
    const [q, cn] = [connector, connect];
    return listJob({
      cluster,
      view: 'connectors',
      at: when,
      filters: { q, in: cn },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => {
        const l = await api.connect(cluster, { q, connect: cn, limit: EXPORT_PAGE, offset: from }, signal);
        return { items: l.items.map((c) => ({ ...c, topics: c.topics.join(' ') })), total: l.total };
      }),
    });
  }
  /** Reads the connector, and the list with it, every second until it is where the plan said, 15 s at most. */
  async function follow(plan?: ActionPlan) {
    // Only a pause, a resume and a restart leave a state to wait for.
    if (!plan || !/^(connector\.(pause|resume|stop|restart)|task\.restart)$/.test(plan.kind)) return;
    const want = plan.after as ConnectView | undefined;
    if (!want || (detail && reached(detail, want))) return;
    const token = ++followed;
    const until = Date.now() + SETTLE_MAX_MS;
    following = true;
    try {
      while (token === followed && Date.now() < until) {
        await new Promise((r) => setTimeout(r, SETTLE_MS));
        if (token !== followed) return;
        const d = await api.connector(cluster, want.connect, want.connector, undefined, true).catch(() => null);
        if (token !== followed) return;
        if (!d) continue;
        detail = keepReaders(detail ?? undefined, d);
        listPoll.reload();
        if (reached(d, want)) return;
      }
    } finally {
      if (token === followed) following = false;
    }
  }
  const items = $derived.by<ActionItem[]>(() => {
    if (!here || shut !== null) return [];
    const [state, off] = [here.state, here.offsets?.items?.length ?? 0];
    const out: ActionItem[] = [{ id: 'restart', libelle: t('connect.act.restart'), icone: 'undo', primaire: true, presse: acting === 'restart', onclick: () => toggle('restart'), testid: 'connector-action-restart' }];
    if (state === 'PAUSED' || state === 'STOPPED') out.push({ id: 'resume', libelle: t('connect.act.resume'), icone: 'play', presse: acting === 'resume', onclick: () => toggle('resume'), testid: 'connector-action-resume' });
    else out.push({ id: 'pause', libelle: t('connect.act.pause'), icone: 'pause', presse: acting === 'pause', onclick: () => toggle('pause'), testid: 'connector-action-pause' });
    if (state !== 'STOPPED') out.push({ id: 'stop', libelle: t('connect.act.stop'), icone: 'stop', ferme: gates.stop === false ? t('connect.act.tooOld', { v: home?.version ?? '' }) : undefined, presse: acting === 'stop', onclick: () => toggle('stop'), testid: 'connector-action-stop' });
    out.push({ id: 'config', libelle: t('connector.config.act'), court: t('connector.act.edit'), presse: acting === 'config', onclick: () => toggle('config'), testid: 'connector-action-edit' });
    // The positions of a source; a sink has its consumer group, linked on the right.
    if (here.type !== 'sink') out.push({
      id: 'offsets',
      libelle: t('connector.off.title'),
      ferme: !gates.offsets_read || here.offsets?.unsupported ? t('connect.offsets.unsupported', { v: home?.version ?? '?' }) : state !== 'STOPPED' ? t('connect.offsets.needStop') : !off ? t('connect.offsets.empty') : gates.offsets_write === false ? t('connect.offsets.gate', { v: home?.version ?? '?' }) : undefined,
      presse: acting === 'offsets',
      onclick: () => toggle('offsets'),
      testid: 'connector-action-offsets',
    });
    out.push({ id: 'delete', libelle: t('connect.act.delete'), court: t('connector.act.delete'), danger: true, presse: acting === 'delete', onclick: () => toggle('delete'), testid: 'connector-action-delete' });
    return out;
  });
</script>

{#snippet historyBanners()}
  {#if hist && histRange}
    {#if home && !home.reachable && !hist.deleted}
      <div class="banner warn" data-testid="history-unreachable">
        {t('connect.hist.unreachable', { name: home.name, why: t(`connect.reason.${reasonOf(home)}` as Key), when: home.at ? t('connect.hist.lastKnown', { date: dateTime(home.at, true) }) : '' })}
      </div>
    {/if}
    {#if hist.deleted}
      <div class="banner warn" data-testid="history-deleted">
        {t('connect.hist.deleted', { date: dateTime(hist.deleted.at, true), who: deletedBy ? `, ${deletedBy}` : '' })}
        {#if hist.deleted.readable_until}{t('connect.hist.readable', { date: shortDate(hist.deleted.readable_until) })}{/if}
        {#if hist.deleted.first_ms}{t('connect.hist.deletedFirst', { date: dateTime(hist.deleted.first_ms) })}{/if}
        {#if hist.deleted.group}<a class="mono" href={`${base}/g/${enc(hist.deleted.group)}`} data-testid="history-deleted-group">{hist.deleted.group} ↗</a>{/if}
      </div>
    {/if}
    {#if notWritten}
      <div class="banner warn" data-testid="history-not-written">
        {t('connect.hist.notWritten', { when: notWritten.since ? t('connect.hist.since', { date: dateTime(notWritten.since) }) : '' })}
        <a href="/koncierge/health" data-testid="history-not-written-link">{t('connect.hist.health')} ↗</a>
      </div>
    {/if}
    {#if hist.truncated}<div class="banner warn" data-testid="history-truncated">{t('connect.hist.truncated', { date: dateTime(hist.loaded_from) })}</div>{/if}
    {#if !hist.audit_readable}<div class="banner warn" data-testid="history-audit-unreadable">{t('connect.hist.auditUnreadable')}</div>{/if}
    {#if earlier}<div class="banner note" data-testid="history-earlier" data-kind={earlier.kind}>{earlier.text}</div>{/if}
  {/if}
{/snippet}

{#snippet cellName(c: ConnectRecurrence['cells'][number])}{tk(`connect.rec.day.${c.day}`)}{/snippet}

{#snippet question()}<span data-testid="history-source" use:tip={t('connect.hist.source')}>{t('csheet.view.question')}</span>{/snippet}

{#snippet historySection()}
  <section class="pane" aria-label={t('connector.pane.history')} data-testid="connector-history" data-truncated={hist?.truncated ?? false} data-view={byHabit ? 'habit' : asTable ? 'journal' : 'frise'} data-from={histRange?.from} data-to={histRange?.to}>
    {@render historyBanners()}
    <ChoiceLine
      name="connector-axis"
      question={question}
      axes={[
        { value: 'period', testid: 'connector-activity-period', text: t('csheet.view.period'), tag: running ? t('csheet.view.running', { n: num(running) }) : undefined },
        { value: 'habit', testid: 'connector-activity-habit', text: t('csheet.view.habit'), tag: t('csheet.view.weeks') },
      ]}
      axe={byHabit ? 'habit' : 'period'}
      onaxe={(v) => router.set({ by: v === 'habit' ? 'habit' : null, event: null })}
      vues={[
        { forme: 'drawing', id: 'drawing', testid: 'connector-activity-frise-view' },
        { forme: 'table', id: 'table', testid: 'connector-activity-journal-view' },
      ]}
      vue={asTable ? 'table' : 'drawing'}
      onvue={(v) => router.set({ form: v === 'table' ? 'table' : null, activity: null }, false)}
    />
    {#if byHabit}
      {#if recur && cal}
        {#if asTable}
          <Card testid="connector-habit-table">
            <DataTable columns={cellColumns} rows={recur.cells} cle={cellKey} name={cellName} sort="" down={false} onsort={() => {}} testid="connector-recurrence-cells" onchoisi={openCell} />
          </Card>
        {:else}
          <Habit h={cal} onday={(d: HabitDay) => openJournalAt(dayEnd(d.at, Date.now()))} />
        {/if}
      {:else if recurFailed}
        <p data-testid="recurrence-error"><strong>{t('common.error', { msg: recurFailed })}</strong></p>
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    {:else if hist && histRange && acted}
      {#if asTable}
        <Journal {lines} {quiet} failing={Object.values(failedAt ?? {}).filter((x) => x < histRange!.from).sort((a, b) => a - b)[0]} filter={jfilter} onfilter={(k) => (jfilter = k)} picked={pickedEvent?.key} onpick={pickEvent} />
      {:else}
        <Activity a={acted} from={histRange.from} to={histRange.to} sink={(here?.type ?? hist.deleted?.type) === 'sink'} waiting={past ? { lag: undefined, behind: undefined } : { lag: here?.sink?.read ? here.sink.lag : undefined, behind: here?.sink?.behind_ms ?? here?.behind_ms }} {quotes} since={failedAt} idle={!past && !!group && here?.sink?.members === 0} {past} observed={hist.complete_from > 0 ? hist.complete_from : undefined} {refs} picked={pickedEvent?.key} onpick={pickEvent} />
        {#if here?.type === 'source' || (!here && hist.deleted?.type === 'source')}
          <Card testid="connector-curve">
            <div class="rate">
            <MarksPick scope={chron.scope} read={chron.read} />
            {#if topicsHere.length > 1}
              <Blocks label={t('connect.curve.topic')} choices={topicsHere.map((x) => ({ value: x, text: x }))} value={rateTopic} onchange={(v) => (curveTopic = v)} name="connector-curve-topic" />
            {/if}
            {#if rateTopic}
              <Curve {cluster} kind="topic_end" key={rateTopic} title={t('connect.curve.rate')} {at} {win} bands={curveBands} format={shortRate} msgBytes={sized.topic === rateTopic ? sized.mean : undefined} icon="messages" />
            {:else}
              <p class="muted small" data-testid="connector-curve-none">{t('connect.curve.noTopic')}</p>
            {/if}
            </div>
          </Card>
        {/if}
      {/if}
    {:else if histPoll.status === 'failed'}
      <p data-testid="history-error"><strong>{t('common.error', { msg: histPoll.message })}</strong></p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  </section>
{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if shut === 'readonly'}<span class="muted small" data-testid="connect-readonly">{t('connect.readonly')}</span>{/if}
    {#if shut === 'past'}<span class="muted" data-testid="actions-past">{t('action.past')}</span>{/if}
    {#if following}<span class="muted small" role="status" data-testid="connector-following">{t('connect.following')}</span>{/if}
  </ActionBar>
{/snippet}

{#snippet title()}
  <h1 use:tip={shownName === fullName ? '' : fullName} data-testid="connector-name" data-state={(shown?.state || undefined) ?? (detailPoll.status === 'notfound' ? 'gone' : undefined)}>
    <Icon name="plug" size={20} />
    <span class="name" data-full={fullName} bind:this={nameEl} bind:clientWidth={nameWidth}><span>{shownName}</span></span>
  </h1>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: t(`connector.pane.${v}` as Key), href: paneHref(v), testid: `connector-tab-${v}` }))} courant={pane} />
{/snippet}

{#snippet side()}
  {#if pickedEvent && here}
    <ConnectorEventPanel line={pickedEvent} taskHref={paneHref('summary')} workerHref={keep(`${base}/connect`, { connect, as: 'workers' })} onclose={() => router.set({ event: null })} />
    {#if pickedEvent.audit}<See href={keep(`${base}/journal`, { entry: String(pickedEvent.audit) })} testid="journal-audit" />{/if}
    {#if pickedEvent.changes?.length || pickedEvent.added?.length || pickedEvent.removed?.length}
      <table class="data dense" data-testid="journal-config">
        <caption>{t('connect.j.keys')}</caption>
        <tbody>
          {#each pickedEvent.changes ?? [] as c (c.key)}
            <tr data-key={c.key}>
              <td class="mono key">{c.key}</td>
              {#if c.masked}<td class="muted" data-testid="journal-masked">{t('connect.j.masked')}</td>{:else}<td class="mono value">{c.before} → {c.after}</td>{/if}
            </tr>
          {/each}
          {#each pickedEvent.added ?? [] as k (k)}<tr><td class="mono key">{k}</td><td class="muted">{t('connect.j.added')}</td></tr>{/each}
          {#each pickedEvent.removed ?? [] as k (k)}<tr><td class="mono key">{k}</td><td class="muted">{t('connect.j.removed')}</td></tr>{/each}
        </tbody>
      </table>
      {#if pickedEvent.more}<p class="muted small">{t('connect.j.more', { n: num(pickedEvent.more) })}</p>{/if}
    {/if}
  {:else if here}
    {#if dlqOpen}<ConnectorDLQ connector={here} {base} />{/if}
    {#if trace}<pre class="code mono trace" data-testid="connector-sheet-trace" data-trace={traceOf! < 0 ? 'connector' : `task-${traceOf}`}>{trace}</pre>{/if}
    {#if chosen}
      <Chosen connector={here} {chosen} {base} reads={clusters.readsMasking(cluster)} alerthref={alertHere} />
      <details class="about">
        <summary>{here.name}</summary>
        {@render column('object')}
      </details>
    {:else}
      {@render column('object')}
    {/if}
  {/if}
  {#if here && pane === 'config'}{@render configFoot()}{/if}
  {#if here}
    <Around {cluster} target={{ kind: 'connector', connect, name: connector, group: itsGroup, topics: here.all_topics }} {keep} {at} titled {extra} testids={{ groupsTestid: 'connector-side-group', alertsTestid: 'history-alerts' }} />
  {/if}
{/snippet}

{#snippet column(part: 'todo' | 'object')}
  {#if here && shown}
    <Detail
      {part}
      connector={shown}
      noAdvice={past ? t('csheet.side.past') : stale !== undefined ? t('csheet.side.stale') : undefined}
      {now}
      {managed}
      ontrace={(task) => (traceOf = traceOf === task ? null : task)}
      onrestart={(id) => toggle(id < 0 ? 'restart' : `task:${id}`)}
      onconfig={() => toggle('config')}
      shut={closedWhy(shut)}
      reads={clusters.readsMasking(cluster)}
      href={(path, query) => keep(`${base}${path}`, query)} />
  {/if}
{/snippet}

{#snippet advised()}
  {@render column('todo')}
{/snippet}

{#snippet foot()}
  {#if at === undefined && here && top}
    <ObjectActs {cluster} object={{ kind: 'connector', name: `${connect}/${connector}` }} photo={() => screenPhoto(cluster, `/connect/${enc(connect)}/${enc(connector)}`, `${connect}/${connector}`, here!.at ?? Date.now(), top!.verdict, top!.items)} host={noteHost} onposted={() => chron.read.reload()} />
  {/if}
  <ExportButton {cluster} view="connectors" title={t('export.title.list')} at={undefined} filters={{ q: connector, in: connect }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.connectors')} />
{/snippet}

{#snippet configFoot()}
  <!-- Connect gives no date of change: the date is that of the reading. -->
  <dl class="foot muted small" data-testid="connector-config-foot">
    <dt>{t('connector.cfg.version')}</dt>
    <dd data-testid="connector-config-foot-version">{home?.version ?? t('connector.cfg.unknown')}</dd>
    <dt>{t('connector.sum.managed')}</dt>
    <dd data-testid="connector-config-foot-managed">{managed ? t(`connector.cfg.managed.${managed}` as Key) : t('connector.cfg.unknown')}</dd>
    <dt>{t('connector.cfg.read')}</dt>
    <dd data-testid="connector-config-foot-read">{here?.at ? dateTime(here.at) : t('connector.cfg.unknown')}</dd>
  </dl>
{/snippet}

<svelte:window onkeydown={unpick} />

<Screen id={screenId} {fil} etat={detailPoll.status === 'notfound' ? absentState(keep(`${base}/connect`)) : etat} titre={title} ongletsAuTitre actions={here && shut !== 'reader' ? bar : undefined} volets={detailPoll.status === 'notfound' || ((detailPoll.status === 'nodata' || detailPoll.status === 'failed') && !here) ? undefined : panes} tient={!!here && !acting} conseilsEnTete={!!here} droiteSansTitre droite={here ? side : undefined} pied={here ? foot : undefined}>
  {@render banners?.()}
  {#if detailPoll.status === 'notfound'}
    <p class="banner warn" data-testid="connector-gone">{noConnect ? t('connect.none') : hist?.deleted ? t('connect.deleted', { date: dateTime(hist.deleted.at) }) : t('connect.gone')} <a href={keep(`${base}/connect`)} data-testid="connector-gone-list">{t('absent.list')}</a></p>
    {#if hist}{@render historySection()}{/if}
  {:else if detailPoll.status === 'failed' && !here}
    <p data-testid="connector-error"><strong>{t('common.error', { msg: detailPoll.message })}</strong></p>
  {:else if !here || !top}
    <p class="muted loading">{detailPoll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
  {:else}
    <div class="figures" bind:clientWidth={width}><Indicators testid="connector-sheet-band" verdict={top.verdict} items={top.items} /></div>
    {#if home && !home.reachable && !past}
      <p class="banner warn" data-testid="connect-down" data-reason={reasonOf(home)}>{t('connect.down', { why: t(`connect.reason.${reasonOf(home)}` as Key), at: home.at ? dateTime(home.at, true) : t('connect.silentNever') })}</p>
    {/if}
    {#if lost && !past}
      <p class="banner warn" data-testid="connector-stale">
        {t('csheet.stale', { date: here.at ? dateTime(here.at, true) : '–', why: detailPoll.status === 'failed' ? detailPoll.message : t(detailPoll.status === 'nodata' ? 'panel.noData' : 'panel.firstReading') })}
        <button type="button" class="act" onclick={() => detailPoll.reload()}>{t('act.retry')}</button>
      </p>
    {/if}
    {#if past}<p class="banner note" data-testid="connector-past">{t('csheet.past')}</p>{/if}
    {#if managed === 'repository'}
      <p class="banner warn" data-testid="connector-managed">
        {t('action.warning.managed_elsewhere')}
        <button type="button" class="act" onclick={copyConfig} data-testid="connector-managed-copy"><Icon name="copy" size={14} /> {copied ? t('connect.copy.done') : t('connect.copy.masked')}</button>
      </p>
    {/if}
    <div bind:this={noteHost} data-testid="note-host"></div>
    {#if acting && shut === null}
      {#key acting}
        {#if acting === 'config'}
          <ConnectorConfig {cluster} connect={here.connect} connector={here.name} config={here.config} {managed} onclose={() => (acting = null)} />
        {:else if acting === 'offsets'}
          <ConnectorOffsetsForm {cluster} connect={here.connect} connector={here.name} offsets={here.offsets?.items ?? []} {managed} onclose={() => (acting = null)} ondone={() => detailPoll.reload()} />
        {:else}
          <ConnectorAction {cluster} connect={here.connect} connector={here.name} kind={actingKind} task={actingTask} mode={acting === 'restart' ? (preset ?? undefined) : undefined} {managed} onclose={() => (acting = null)} ondone={(_, plan) => (actingKind === 'delete' ? removed() : follow(plan))} />
        {/if}
      {/key}
    {/if}
    <div class="body" data-testid="connector-pane-{pane}" data-ready={home?.reachable === false ? 'silent' : 'ok'} data-gates={gates.stop ? 'stop' : ''}>
      {#if pane === 'history'}
        {@render historySection()}
      {:else if pane === 'summary'}
        {#if here.type === 'source' && (!gates.offsets_read || here.offsets?.unsupported)}
          <p class="banner note" data-testid="offsets-unsupported">{t('connect.offsets.unsupported', { v: home?.version ?? '?' })}</p>
        {/if}
        <Summary connector={here.type === 'source' && !gates.offsets_read ? { ...here, offsets: { ...here.offsets!, unsupported: true, items: [] } } : here} {now} onrestart={shut === null ? (id: number) => toggle(`task:${id}`) : undefined} restarting={acting?.startsWith('task:') ? actingTask : undefined} onsetting={() => router.set({ view: 'config' })} />
      {:else if pane === 'flow'}
        <FlowPane connector={here} {base} table={flowTable} picked={picked} onpick={pick} stale={stale !== undefined} />
      {:else}
        <section class="pane" aria-label={t('connector.pane.config')} data-testid="connector-configuration">
          <header>
            <h3 use:tip={t('connect.configHelp')}>{t('csheet.cfg.title')}</h3>
            <ViewSwitch noms items={configViews} valeur={configRaw ? 'raw' : 'readable'} onchange={(v) => router.set({ config: v === 'raw' ? 'raw' : null })} />
          </header>
          {#if configKeys.length === 0}
            <p class="muted" data-testid="connector-config-empty">{t('connector.cfg.empty')}</p>
          {:else}
            <Config connector={here} raw={configRaw} {base} />
          {/if}
        </section>
      {/if}
    </div>
  {/if}
</Screen>

<style>
  .about {
    margin-top: var(--s2);
  }
  .about summary {
    cursor: pointer;
    color: var(--accent);
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  /* The curve's small print, at the size of the rest of the screen. */
  .rate :global(:is(figcaption, .alert-here, .when, .max, .tick, .ends, .limit-label)) {
    font-size: var(--t1);
  }
  /* The title gives way to the line: the name is cut in its middle to the width that is left. */
  h1[data-testid='connector-name'] {
    display: flex;
    align-items: center;
    gap: var(--s2);
    max-width: calc(40ch + 2rem);
    /* A name of 20 characters is read whole: the crumbs and the words of the bar give way first. */
    min-width: min(calc(20ch + 2rem), 100%) !important;
  }
  .name {
    min-width: 0;
    overflow: hidden;
    white-space: nowrap;
  }
  /* The whole name, unseen, holds the width the title asks for, whatever is shown of it. */
  .name::before {
    content: attr(data-full);
    display: block;
    height: 0;
    visibility: hidden;
  }
  .figures {
    flex: none;
    min-width: 0;
  }
  .banner {
    margin: 0;
  }
  .banner.note {
    border-color: var(--note-border);
    background: var(--note);
    color: var(--note-ink);
  }
  /* The screen holds in the window: the card of the pane takes what is left. */
  .body,
  .pane {
    display: flex;
    flex: 1;
    flex-direction: column;
    gap: var(--s3);
    min-width: 0;
    min-height: 0;
  }
  .body > :global(:last-child),
  .pane > :global(:last-child) {
    flex: 1;
  }
  .pane header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
  }
  .pane h3 {
    margin: 0;
    font-size: var(--t3);
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .foot {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: var(--s1) var(--s3);
    margin: 0;
  }
  .foot dd {
    margin: 0;
  }
  .trace {
    max-height: 18rem;
    overflow: auto;
  }
  .key,
  .value {
    word-break: break-all;
  }
</style>
