<script lang="ts">
  // The page of one connector, at /c/:cl/connect/:connect/:connector. It reads the connector from the collection (never Connect
  // at render) and, of its Connect cluster, the line of the list that says its version, its gestures and whether it answers.
  import { untrack, type Snippet } from 'svelte';
  import Blocks from '../components/Blocks.svelte';
  import Curve from '../components/Curve.svelte';
  import MarksPick from '../components/MarksPick.svelte';
  import ConnectorRecurrence from '../components/connect/ConnectorRecurrence.svelte';
  import ConnectorJournal from '../components/connect/ConnectorJournal.svelte';
  import ConnectorTimeline from '../components/connect/ConnectorTimeline.svelte';
  import ConnectorCauses from '../components/connect/ConnectorCauses.svelte';
  import ConnectorEventPanel from '../components/connect/ConnectorEventPanel.svelte';
  import ConnectorNodePanel from '../components/connect/ConnectorNodePanel.svelte';
  import ConfigReadable from '../components/connect/ConfigReadable.svelte';
  import ConnectorDLQ from '../components/connect/ConnectorDLQ.svelte';
  import ConnectorRejects from '../components/connect/ConnectorRejects.svelte';
  import ConnectorSankey from '../components/connect/ConnectorSankey.svelte';
  import ConnectorSink from '../components/connect/ConnectorSink.svelte';
  import ConnectorTopics from '../components/connect/ConnectorTopics.svelte';
  import OffsetBars from '../components/connect/OffsetBars.svelte';
  import ManagedLine from '../components/connect/ManagedLine.svelte';
  import TaskBars from '../components/connect/TaskBars.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Icon from '../components/Icon.svelte';
  import ConnectorAction, { type Mode } from '../components/ConnectorAction.svelte';
  import ConnectorConfig from '../components/ConnectorConfig.svelte';
  import ConnectorOffsetsForm from '../components/connect/ConnectorOffsetsForm.svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import { closed } from '../lib/actions';
  import { copyText } from '../lib/clipboard';
  import { api, type ActionPlan, type ConnectHistory, type ConnectView, type ConnectList, type ConnectRecurrence, type Connector, type Issues } from '../lib/api';
  import { firstLine, isMasked, isReference, middleCut, reasonOf } from '../lib/connect';
  import { authorOf, bandsOf, journalOf, lanesOf, lastFailure, marksOf, ranThroughout, recurrenceSentence, sinceText, stateWord as historyState, type JournalKind } from '../lib/connectHistory';
  import { connectorSankey } from '../lib/connectorSankey';
  import { connectorConfigGroups } from '../lib/connectorConfigGroups';
  import { connectorFigures } from '../lib/connectorSummary';
  import { dateTime, num, rate as shortRate, shortDate } from '../lib/format';
  import { tip } from '../lib/tip';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { pageMarks } from '../lib/marksRead.svelte';
  import { Poll } from '../lib/poll.svelte';
  import { enc, router } from '../lib/router.svelte';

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
        const d = await api.connector(c, cn, name, signal);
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
  const onActivity = $derived(router.query.get('view') === 'history');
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
  const lastFail = $derived(hist ? lastFailure(hist, here?.state ?? '') : undefined);
  const failures7 = $derived(hist && histRange ? hist.items.filter((i) => i.type === 'connector.failed' && i.at > histRange!.to - 7 * DAY && i.at <= histRange!.to).length : 0);
  const lanes = $derived(hist && histRange ? lanesOf(hist, histRange.from, histRange.to) : []);
  const lines = $derived(hist && histRange ? journalOf(hist, histRange.from, histRange.to) : []);
  const marks = $derived(marksOf(lines));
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
  let pickedCell = $state<string | null>(null);
  const recurFailed = $derived(!recur && recurPoll.status === 'failed' ? recurPoll.message : '');
  $effect(() => {
    const [c, cn, name, shown] = [cluster, connect, connector, onActivity];
    untrack(() => {
      recur = null;
      pickedCell = null;
    });
    if (!shown) return;
    untrack(() =>
      recurPoll.start(async (signal) => {
        const r = await api.connectorRecurrence(c, cn, name, signal);
        if (!signal.aborted) recur = r;
      }, true, FOLLOW_MS),
    );
    return () => recurPoll.stop();
  });
  /** A failure date of the map: the journal opens at that day (the band of dates at its instant, 24 h), or at the present. */
  const openJournalAt = (instant: number | null) => (jfilter = 'all', router.set({ activity: 'journal', at: instant === null ? null : String(instant), win: instant === null ? null : '24h' }));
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
  /** The frise (the default, never in the address) or the journal, last view (`activity=journal`). */
  const journalView = $derived(router.query.get('activity') === 'journal');
  const activityViews = [
    { id: 'frise', titre: t('connector.act.frise'), picto: 'stopwatch' as const, testid: 'connector-activity-frise-view' },
    { id: 'journal', titre: t('connector.act.journal'), picto: 'note' as const, testid: 'connector-activity-journal-view' },
  ];
  let jfilter = $state<JournalKind>('all');
  /** The event chosen, on the frise or in the journal (`event=<line>` in the address): its detail opens on the right, in the view that was clicked. */
  const pickedEvent = $derived(onActivity ? (lines.find((l) => l.key === router.query.get('event')) ?? null) : null);
  const pickEvent = (key: string) => router.set({ event: pickedEvent?.key === key ? null : key });

  // The panes (the table of the tree): the summary opens the page, so it has no `view` in the address.
  const PANES = ['summary', 'flow', 'config', 'history'] as const;
  type Pane = (typeof PANES)[number];
  const pane = $derived<Pane>(PANES.find((p) => p !== 'summary' && p === router.query.get('view')) ?? 'summary');
  const paneHref = (v: Pane) => keep(`${base}/connect/${enc(connect)}/${enc(connector)}`, { view: v === 'summary' ? undefined : v });

  /** The tasks as bars (the default, never in the address) or as the table of v33 (`tasks=table`). */
  const tasksTable = $derived(router.query.get('tasks') === 'table');

  /** The flow as a sankey (the default, never in the address) or as the table of the topics (`flow=table`). */
  const flowTable = $derived(router.query.get('flow') === 'table');
  const flowViews = [
    { id: 'sankey', titre: t('connector.flow.sankey'), picto: 'overview' as const, testid: 'connector-flow-sankey-view' },
    { id: 'table', titre: t('connector.flow.table'), picto: 'configuration' as const, testid: 'connector-flow-table-view' },
  ];
  /** The configuration readable by families (the default, never in the address) or raw, key and value (`config=raw`). */
  const configRaw = $derived(router.query.get('config') === 'raw');
  const configViews = [
    { id: 'readable', titre: t('connector.cfg.readable'), picto: 'overview' as const, testid: 'connector-config-readable-view' },
    { id: 'raw', titre: t('connector.cfg.raw'), picto: 'note' as const, testid: 'connector-config-raw-view' },
  ];
  /** The positions as bars (the default, never in the address) or as a table (`offsets=table`). */
  const offsetsTable = $derived(router.query.get('offsets') === 'table');
  const offsetViews = [
    { id: 'bars', titre: t('connector.off.bars'), picto: 'overview' as const, testid: 'connector-offsets-bars-view' },
    { id: 'table', titre: t('connector.off.table'), picto: 'configuration' as const, testid: 'connector-offsets-table-view' },
  ];
  const configGroups = $derived(connectorConfigGroups(here?.config));
  const configKeys = $derived(Object.keys(here?.config ?? {}).sort());
  const sankey = $derived(here ? connectorSankey(here) : undefined);
  /** The topic chosen in the drawing (`node=<topic>` in the address), shown in the column on the right. */
  const picked = $derived(pane === 'flow' && !flowTable ? (sankey?.topics.find((x) => x.name === router.query.get('node')) ?? null) : null);
  const pick = (name: string) => router.set({ node: picked?.name === name ? null : name });
  /** The topics the collection holds no series for (the old ones among them), folded under the drawing. */
  const unmeasured = $derived((here?.flows ?? []).filter((f) => !f.read).map((f) => f.topic));

  // The state of the page, from the reading already there: a failed connector, tasks that failed under a connector that runs, a pause.
  const etat = $derived.by(() => {
    if (!here) return undefined;
    const failedTasks = here.task_states?.FAILED ?? 0;
    const word = tk(`connect.state.${here.state}`, {}, here.state);
    if (here.state === 'FAILED') return { niveau: 'bad' as const, texte: t('connector.etat.failed'), court: t('connector.etat.failed.short') };
    if (failedTasks > 0) return { niveau: 'bad' as const, texte: tn('connector.etat.tasks', failedTasks), court: tn('connector.etat.tasks.short', failedTasks) };
    if (here.state === 'PAUSED') return { niveau: 'warn' as const, texte: t('connector.etat.paused'), court: t('connector.etat.paused.short') };
    if (here.state === 'RUNNING') return { niveau: 'ok' as const, texte: t('connector.etat.running'), court: t('connector.etat.running.short') };
    return { niveau: 'warn' as const, texte: t('connector.etat.other', { state: word }), court: word };
  });

  // The band, over the four panes: the figures of the sheet, a dash where the sheet does not carry them (the flows come with C5.9).
  const DASH = '–';
  const band = $derived.by<Indicateur[]>(() => {
    if (!here) return [];
    return connectorFigures(here).map((f): Indicateur => {
      const common = { id: f.id, niveau: f.niveau, libelle: t(`connector.ind.${f.id}` as Key), bulle: t(`connector.ind.${f.id}Tip` as Key), href: paneHref(f.pane), testid: `connector-sheet-ind-${f.id}` };
      if (f.value === null) return { ...common, valeur: DASH, detail: f.noQueue ? t('connector.ind.dlqNone') : t('connector.ind.noData') };
      if (f.id === 'tasks') return { ...common, valeur: `${num(f.value)} / ${num(f.of ?? 0)}`, detail: t('connector.ind.tasksDetail'), picto: 'plug' };
      if (f.id === 'failed') return { ...common, valeur: num(f.value), detail: f.value > 0 ? tn('connector.ind.failedDetail', f.value) : t('connector.ind.failedNone'), picto: 'caution' };
      if (f.id === 'rate') return { ...common, valeur: shortRate(f.value), detail: t('connector.ind.rateDetail'), picto: 'gauge' };
      if (f.id === 'lag') return { ...common, valeur: num(f.value), detail: t('connector.ind.lagDetail'), picto: 'hourglass' };
      return { ...common, valeur: num(f.value), detail: t('connector.ind.dlqDetail'), picto: 'note' };
    });
  });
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
        detail = d;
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
    // The old panel offers the offsets of a stopped connector that has some, and greys them on a Connect that cannot change them.
    out.push({
      id: 'offsets',
      libelle: t('connector.off.title'),
      ferme: here.type === 'sink' ? `${t('connect.offsets.sink')} ${here.sink?.group ?? ''}`.trim() : !gates.offsets_read || here.offsets?.unsupported ? t('connect.offsets.unsupported', { v: home?.version ?? '?' }) : state !== 'STOPPED' ? t('connect.offsets.needStop') : !off ? t('connect.offsets.empty') : gates.offsets_write === false ? t('connect.offsets.gate', { v: home?.version ?? '?' }) : undefined,
      presse: acting === 'offsets',
      onclick: () => toggle('offsets'),
      testid: 'connector-action-offsets',
    });
    out.push({ id: 'delete', libelle: t('connect.act.delete'), court: t('connector.act.delete'), danger: true, presse: acting === 'delete', onclick: () => toggle('delete'), testid: 'connector-action-delete' });
    return out;
  });
</script>

{#snippet summary()}
  <div class="sumln" data-testid="connector-summary">
    {#if etat}<span data-testid="summary-state" data-niveau={etat.niveau}>{etat.texte}</span>{/if}
    {#if hist && histRange}
      <b data-testid="summary-failures" data-n={failures7}>{tn('connect.sum.failures', failures7)}</b>
      {#if lastFail}
        <span data-testid="summary-last">{t('connect.sum.last', { date: dateTime(lastFail.at), what: lastFail.what, issue: lastFail.issue ? `, ${lastFail.issue}` : '' })}</span>
      {/if}
      <span class="muted" data-testid="summary-since">{sinceText(hist)}</span>
      {#if recur && recur.strongest}<span data-testid="summary-recurrence">{recurrenceSentence(recur)}</span>{/if}
    {:else}
      <span class="muted">{t('common.loading')}</span>
    {/if}
  </div>
{/snippet}

{#snippet historySection()}
  <section class="flow" aria-label={t('connector.pane.history')} data-testid="connector-history" data-truncated={hist?.truncated ?? false} data-view={journalView ? 'journal' : 'frise'}>
    <header>
      <h3>{t('connector.pane.history')} <a data-go class="act sm" href={keep(`${base}/alerts`)} title={t('connect.j.alertsHelp')} data-testid="history-alerts">{t('connect.j.alerts')} ↗</a></h3>
      <ViewSwitch items={activityViews} valeur={journalView ? 'journal' : 'frise'} onchange={(v) => router.set({ activity: v === 'journal' ? 'journal' : null })} />
    </header>
    {#if hist && histRange}
      <p class="muted small" data-testid="history-window">{t('connect.hist.window', { from: dateTime(histRange.from), to: at === undefined ? t('connect.hist.now') : dateTime(histRange.to) })}</p>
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
      {#if hist.truncated}
        <div class="banner warn" data-testid="history-truncated">{t('connect.hist.truncated', { date: dateTime(hist.loaded_from) })}</div>
      {/if}
      {#if !hist.audit_readable}
        <div class="banner warn" data-testid="history-audit-unreadable">{t('connect.hist.auditUnreadable')}</div>
      {/if}
      {#if earlier}
        <div class="banner note" data-testid="history-earlier" data-kind={earlier.kind}>{earlier.text}</div>
      {/if}
      {#if journalView}
        <ConnectorJournal {lines} {base} {quiet} filter={jfilter} onfilter={(k) => (jfilter = k)} focus={pickedEvent?.key} onpick={pickEvent} />
      {:else}
        <ConnectorTimeline {lanes} {marks} from={histRange.from} to={histRange.to} observed={hist.complete_from || undefined} observedSay={t('connect.hist.observedSay', { date: dateTime(hist.complete_from) })} onmark={pickEvent}>
          {#snippet curve()}
            <MarksPick scope={chron.scope} read={chron.read} onchange={chron.set} />
            {#if here?.type === 'source' || (!here && hist?.deleted?.type === 'source')}
              {#if topicsHere.length > 1}
                <Blocks label={t('connect.curve.topic')} choices={topicsHere.map((x) => ({ value: x, text: x }))} value={rateTopic} onchange={(v) => (curveTopic = v)} name="connector-curve-topic" />
              {/if}
              {#if rateTopic}
                <Curve {cluster} kind="topic_end" key={rateTopic} title={t('connect.curve.rate')} {at} {win} bands={curveBands} format={shortRate} icon="messages" />
              {:else}
                <p class="muted small" data-testid="connector-curve-none">{t('connect.curve.noTopic')}</p>
              {/if}
            {:else if here?.group || hist?.deleted?.group}
              <Curve {cluster} kind="group_total" key={here?.group ?? hist?.deleted?.group ?? ''} title={t('connect.curve.lag')} {at} {win} bands={curveBands} format={num} icon="people" />
            {:else}
              <p class="muted small" data-testid="connector-curve-none">{t('connect.curve.noGroup')}</p>
            {/if}
          {/snippet}
        </ConnectorTimeline>
      {/if}
    {:else if histPoll.status === 'failed'}
      <p data-testid="history-error"><strong>{t('common.error', { msg: histPoll.message })}</strong></p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
    <ConnectorRecurrence rec={recur} failed={recurFailed} onopen={openJournalAt} picked={pickedCell} onpick={(k) => (pickedCell = k)} />
    <p class="muted small" data-testid="history-source">{t('connect.hist.source')}</p>
    <p class="muted small" data-testid="recurrence-fixed">{t('connector.ev.fixed')}</p>
  </section>
{/snippet}

{#snippet bar()}
  <ActionBar {items}>
    {#if shut === 'readonly'}<span class="muted small" data-testid="connect-readonly">{t('connect.readonly')}</span>{/if}
    {#if shut === 'past'}<span class="muted" data-testid="actions-past">{t('action.past')}</span>{/if}
    {#if shut === null}<button type="button" class="act" onclick={copyConfig} data-testid="connector-copy" use:tip={copied ? t('connect.copy.done') : t('connect.copy')}><Icon name="copy" size={14} /><span class="copylabel">{copied ? t('connect.copy.done') : t('connect.copy')}</span></button>{/if}
    {#if following}<span class="muted small" role="status" data-testid="connector-following">{t('connect.following')}</span>{/if}
  </ActionBar>
{/snippet}

{#snippet title()}
  <h1 class="mono" data-testid="connector-name" data-state={here?.state ?? (detailPoll.status === 'notfound' ? 'gone' : undefined)} use:tip={(here?.name ?? connector ?? '').length > 48 ? (here?.name ?? connector) : undefined}><Icon name="plug" size={20} /> {middleCut(here?.name ?? connector ?? '')}</h1>
{/snippet}

{#snippet panes()}
  <PanelTabs items={PANES.map((v) => ({ id: v, titre: t(`connector.pane.${v}` as Key), href: paneHref(v), testid: `connector-tab-${v}` }))} courant={pane} />
{/snippet}

{#snippet side()}
  {#if pickedEvent && here}
    <ConnectorEventPanel
      line={pickedEvent}
      taskHref={paneHref('summary')}
      workerHref={keep(`${base}/connect`, { connect, as: 'workers' })}
      onclose={() => router.set({ event: null })} />
  {:else if picked && here}
    <ConnectorNodePanel
      topic={picked}
      type={here.type}
      topicHref={keep(`${base}/t/${enc(picked.name)}`)}
      messagesHref={keep(`${base}/messages`, { topic: picked.name })}
      groupHref={here.group ? keep(`${base}/g/${enc(here.group)}`) : undefined}
      onclose={() => router.set({ node: null })} />
  {/if}
{/snippet}

<Screen id={screenId} {fil} {etat} titre={title} actions={here && shut !== 'reader' ? bar : undefined} volets={detailPoll.status === 'notfound' || ((detailPoll.status === 'nodata' || detailPoll.status === 'failed') && !here) ? undefined : panes} droite={picked || pickedEvent ? side : undefined}>
  {@render banners?.()}
  {#if detailPoll.status === 'notfound'}
    <p class="muted" data-testid="connector-gone">{hist?.deleted ? t('connect.deleted', { date: dateTime(hist.deleted.at) }) : t('connect.gone')}</p>
    {#if hist}{@render summary()}{/if}
    {@render historySection()}
  {:else if detailPoll.status === 'failed' && !here}
    <p data-testid="connector-error"><strong>{t('common.error', { msg: detailPoll.message })}</strong></p>
  {:else if !here}
    <p class="muted loading">{detailPoll.status === 'waiting' ? t('panel.firstReading') : t('common.loading')}</p>
  {:else}
    <Indicators items={band} testid="connector-sheet-band" />
    {#if home && !home.reachable && shut === null}
      <p class="banner warn" data-testid="connect-down" data-reason={reasonOf(home)}>{t('connect.down', { why: t(`connect.reason.${reasonOf(home)}` as Key), at: home.at ? dateTime(home.at, true) : t('connect.silentNever') })}</p>
    {/if}
    {#if managed === 'repository'}
      <p class="banner warn" data-testid="connector-managed">
        {t('action.warning.managed_elsewhere')}
        <button type="button" class="act" onclick={copyConfig} data-testid="connector-managed-copy"><Icon name="copy" size={14} /> {copied ? t('connect.copy.done') : t('connect.copy.masked')}</button>
      </p>
    {/if}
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
    {@render summary()}
    <div data-testid="connector-pane-{pane}" data-ready={home?.reachable === false ? 'silent' : 'ok'} data-gates={gates.stop ? 'stop' : ''}>
      {#if pane === 'summary'}
        <div class="summary">
          <div class="col">
            <section class="identity" aria-label={t('connector.sum.identity')} data-testid="connector-summary-identity">
              <dl>
                <dt>{t('connector.sum.type')}</dt>
                <dd><span class="badge" data-type={here.type} data-testid="connector-summary-type">{t(`connect.type.${here.type}` as Key)}</span></dd>
                <dt>{t('connector.sum.class')}</dt>
                <dd class="mono" data-testid="connector-summary-class">{here.class}</dd>
                <dt>{t('connector.sum.worker')}</dt>
                <dd class="mono" data-testid="connector-summary-worker">{here.worker ?? t('connector.sum.noWorker')}</dd>
                <dt>{t('connector.sum.managed')}</dt>
                <dd data-testid="connector-summary-managed" data-managed={managed ?? ''}>
                  {#if managed}{t(`connector.sum.managed.${managed}` as Key)}{:else}<ManagedLine {managed} />{/if}
                </dd>
              </dl>
            </section>
            <ConnectorCauses connector={here} {base} canAct={shut === null} onrestart={(id) => (acting = `task:${id}`)} onconfig={() => (acting = 'config')} />
            {#each [{ key: 'connector', trace: here.trace, title: t('connect.trace.connector') }, ...here.tasks.filter((x) => x.trace).map((x) => ({ key: `task-${x.id}`, trace: x.trace, title: t('connect.trace.task', { id: x.id }) }))] as tr (tr.key)}
              {#if tr.trace}
                <details class="trace" data-testid="connector-sheet-trace" data-trace={tr.key}>
                  <summary>{tr.title} <span class="mono muted">{firstLine(tr.trace)}</span></summary>
                  <pre class="code mono">{tr.trace}</pre>
                </details>
              {/if}
            {/each}
          </div>
          <div class="col">
            <TaskBars tasks={here.tasks} table={tasksTable} canAct={shut === null} acting={actingTask} onrestart={(id) => toggle(`task:${id}`)} onview={(v) => router.set({ tasks: v === 'table' ? 'table' : null })} />
            {#if here.sink || here.dlq}
              <ConnectorSink connector={here} {base} />
              <ConnectorDLQ connector={here} {base} />
              <ConnectorRejects dlq={here.dlq} href={paneHref('flow')} />
            {:else}
              <p class="muted small" data-testid="connector-sheet-nosink">{t('connector.sink.none')}</p>
            {/if}
          </div>
        </div>
      {:else if pane === 'flow'}
        <section class="flow" aria-label={t('connector.pane.flow')} data-testid="connector-flow">
          <header>
            <h3>{t('connector.pane.flow')}</h3>
            <ViewSwitch items={flowViews} valeur={flowTable ? 'table' : 'sankey'} onchange={(v) => router.set({ flow: v === 'table' ? 'table' : null })} />
          </header>
          {#if flowTable}
            <ConnectorTopics topics={topicsHere} {base} />
          {:else if sankey}
            <ConnectorSankey {sankey} picked={picked?.name} onpick={pick} />
            {#if unmeasured.length > 0}
              <details class="others" data-testid="connector-flow-others">
                <summary>{tn('connector.flow.others', unmeasured.length)}</summary>
                <ConnectorTopics topics={unmeasured} {base} />
              </details>
            {/if}
          {/if}
        </section>
      {:else if pane === 'config'}
        <section class="flow" aria-label={t('connector.pane.config')} data-testid="connector-configuration">
          <header>
            <h3>{t('connector.pane.config')}</h3>
            <ViewSwitch items={configViews} valeur={configRaw ? 'raw' : 'readable'} onchange={(v) => router.set({ config: v === 'raw' ? 'raw' : null })} />
          </header>
          <p class="muted small">{t('connect.configHelp')}</p>
          {#if configKeys.length === 0}
            <p class="muted" data-testid="connector-config-empty">{t('connector.cfg.empty')}</p>
          {:else if configRaw}
            <table class="data dense" data-testid="connector-config">
              <tbody>
                {#each configKeys as key (key)}
                  {@const value = here.config[key]}
                  <tr data-key={key}>
                    <td class="mono key">{key}</td>
                    <td class="mono value" class:masked={isMasked(value)} class:reference={isReference(value)} data-testid="connector-config-value">{value}</td>
                  </tr>
                {/each}
              </tbody>
            </table>
          {:else}
            <ConfigReadable groups={configGroups} />
          {/if}
          <section class="offsets" aria-label={t('connector.off.title')} data-testid="connector-positions">
            <header>
              <h3>{t('connector.off.title')}</h3>
              <ViewSwitch items={offsetViews} valeur={offsetsTable ? 'table' : 'bars'} onchange={(v) => router.set({ offsets: v === 'table' ? 'table' : null })} />
            </header>
            {#if here.type === 'source' && (!gates.offsets_read || here.offsets?.unsupported)}
              <p class="banner note" data-testid="offsets-unsupported">{t('connect.offsets.unsupported', { v: home?.version ?? '?' })}</p>
            {:else}
              <OffsetBars connector={here} table={offsetsTable} />
            {/if}
          </section>
          <!-- C5.16: the foot of the settings, from what the page has read already. Connect gives no date of change: the date is that of the reading. -->
          <dl class="foot muted small" data-testid="connector-config-foot">
            <dt>{t('connector.cfg.version')}</dt>
            <dd data-testid="connector-config-foot-version">{home?.version ?? t('connector.cfg.unknown')}</dd>
            <dt>{t('connector.sum.managed')}</dt>
            <dd data-testid="connector-config-foot-managed">{managed ? t(`connector.cfg.managed.${managed}` as Key) : t('connector.cfg.unknown')}</dd>
            <dt>{t('connector.cfg.read')}</dt>
            <dd data-testid="connector-config-foot-read">{here?.at ? dateTime(here.at) : t('connector.cfg.unknown')}</dd>
          </dl>
        </section>
      {:else if pane === 'history'}
        {@render historySection()}
      {/if}
    </div>
  {/if}
</Screen>

<style>
  /* The title of a sheet is read whole up to 40 characters (20 on a narrower line): the zoom and the crumbs give way first. */
  h1[data-testid='connector-name'] {
    flex: 0 1 auto;
    min-width: min(calc(20ch + 2rem), 100%);
    max-width: calc(40ch + 2rem);
  }
  @media (min-width: 1500px) {
    h1[data-testid='connector-name'] {
      flex-shrink: 0;
    }
  }
  /* Under 1440 px the header of the sheet has no room for the words of this button: its icon stays, the words stay for the readers and the bubble. */
  @media (max-width: 1440px) {
    .copylabel {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
    }
  }
  .sumln {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin: var(--s2) 0;
  }
  .offsets {
    display: grid;
    gap: var(--s3);
    margin-top: var(--s4);
    min-width: 0;
  }
  .offsets header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
  }
  .offsets h3 {
    margin: 0;
  }
  .banner {
    margin: 0;
  }
  .banner.note {
    border-color: var(--note-border);
    background: var(--note);
    color: var(--note-ink);
  }
  .foot { display: grid; grid-template-columns: max-content 1fr; gap: var(--s2) var(--s5); margin: var(--s5) 0 0; }
  .foot dd { margin: 0; }
  .summary {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    gap: var(--s4) var(--s5);
    margin-top: var(--s4);
    align-items: start;
  }
  .col {
    display: grid;
    gap: var(--s4);
    min-width: 0;
  }
  @media (min-width: 1200px) {
    .summary {
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
    }
  }
  .flow {
    display: grid;
    gap: var(--s3);
    margin-top: var(--s4);
    min-width: 0;
  }
  .flow header {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--s3);
  }
  .flow h3 {
    margin: 0;
  }
  .small {
    font-size: var(--t1);
    margin: 0;
  }
  .key {
    width: 40%;
    word-break: break-all;
  }
  .value {
    word-break: break-all;
  }
  .value.masked,
  .value.reference {
    color: var(--muted);
  }
  .others summary {
    cursor: pointer;
  }
  .trace pre {
    max-height: 14rem;
    overflow: auto;
    margin: var(--s2) 0 0;
  }
  .trace summary {
    cursor: pointer;
    overflow-wrap: anywhere;
  }
  .identity dl {
    display: grid;
    grid-template-columns: max-content 1fr;
    gap: var(--s2) var(--s4);
    margin: 0;
    max-width: 44rem;
  }
  .identity dt {
    color: var(--muted);
    font-size: var(--t2);
  }
  .identity dd {
    margin: 0;
    min-width: 0;
    overflow-wrap: anywhere;
  }
</style>
