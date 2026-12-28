<script lang="ts">
  import See from '../components/frame/See.svelte';
  import { MediaQuery } from 'svelte/reactivity';
  import { operationFailure } from '../lib/operationError';
  // The operations declared on a cluster: a rolling restart, patches of the systems, an upgrade. Declaring writes nothing to
  // the cluster: Koncierge follows each unit, advises, does not send the alerts the operation expects, and writes a report.
  // From here one can also elect the preferred leaders, and open the reassignments.
  import { untrack } from 'svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import PhotoButton from '../components/compose/PhotoButton.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { viewPhoto } from '../lib/photoView';
  import { snapshotJob, type Format } from '../lib/export';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import type { ComponentProps, Snippet } from 'svelte';
  import { pillOf } from './operations/past/top';
  import PastTable from './operations/past/Table.svelte';
  import { detailState, exportRows, type Row } from './operations/past/rows';
  import Detail from './operations/live/Detail.svelte';
  import { pick } from './operations/live/pick';
  import OperationAdvice from '../components/operations/OperationAdvice.svelte';
  import OperationDeclare from '../components/operations/OperationDeclare.svelte';
  import OperationJob from '../components/operations/OperationJob.svelte';
  import SeenRestart from '../components/operations/SeenRestart.svelte';
  import OperationReport from '../components/operations/OperationReport.svelte';
  import Board from './operations/live/Board.svelte';
  import PastDetail from './operations/past/Detail.svelte';
  import LiveTable from './operations/live/Table.svelte';
  import PastBoard from './operations/past/Board.svelte';
  import { LiveData } from './operations/live/data.svelte';
  import { topline, unjudged, type TodoLink } from './operations/live/top';
  import { clusterChanges, isTable, paneOf, translate, type Pane } from './operations/address';
  import PlacementAction from '../components/PlacementAction.svelte';
  import { closed, closedWhy, jobActive, type Closed } from '../lib/actions';
  import { api, type Around, type MoveJob, type MoveSummary, type Operation, type OperationBody, type OperationDetail, type OperationList } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { eventKinds } from '../lib/events';
  import { t, tk, tn, type Key } from '../lib/i18n';
  import { adviceLevel, adviceText, headingOf, lineOf } from '../lib/operations';
  import type { Etat } from '../lib/frame.svelte';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { router } from '../lib/router.svelte';

  let {
    cluster,
    base,
    at,
    keep,
    screenId,
    fil,
    banners,
  }: {
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
    cluster: string;
    base: string;
    at?: number | undefined;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
  } = $props();

  const FOLLOW_MS = 5_000;
  const poll = new Poll();
  let list = $state.raw<OperationList | null>(null);
  let detail = $state.raw<OperationDetail | null>(null);
  let period = $state.raw<[number, number]>([0, 0]);
  // When the list on screen was read: the period ends at the date looked at, not then.
  let readAt = $state(0);
  let electing = $state(router.query.get('elect') === '1');
  let busy = $state(false);
  let failure = $state('');

  const wanted = $derived(router.num('op'));
  // A job of moves opened here (?job=): its report as the reassignments give it, and what happened near it.
  const wantedJob = $derived(router.num('job'));
  // What was read of it, by cluster: reading (nothing said yet), read, or failed (said in words, never left blank).
  type Read<T> = { cluster: string; id: number; state: 'reading' | 'failed' } | ({ cluster: string; id: number; state: 'read' } & T);
  let one = $state.raw<Read<{ job: MoveJob; summary?: MoveSummary | undefined; around?: Around | undefined }> | null>(null);
  const sleep = (ms: number, signal: AbortSignal) => new Promise<void>((done) => { const h = setTimeout(done, ms); signal.addEventListener('abort', () => { clearTimeout(h); done(); }); });
  // Read again while the job runs or its around waits to be worked out.
  $effect(() => {
    const [c, id] = [cluster, wantedJob];
    if (id === undefined) return void (one = null);
    one = { cluster: c, id, state: 'reading' };
    const ctrl = new AbortController();
    (async () => {
      while (!ctrl.signal.aborted) {
        try {
          const r = await api.moveJob(c, id, { limit: 1, offset: 0 }, ctrl.signal);
          const around = r.job.ended ? await api.operationAround(c, { job: id }, ctrl.signal).catch(() => undefined) : undefined;
          if (ctrl.signal.aborted) return;
          one = { cluster: c, id, state: 'read', job: r.job, summary: r.summary, around };
          if (!(jobActive(r.job) || around?.state === 'pending')) return;
        } catch {
          if (ctrl.signal.aborted) return;
          if (one?.state !== 'read') {
            one = { cluster: c, id, state: 'failed' };
            return;
          }
        }
        await sleep(FOLLOW_MS, ctrl.signal);
      }
    })();
    return () => ctrl.abort();
  });
  // A restart seen (?seen=), key of its group: its check and what happened nearby.
  const wantedSeen = $derived(router.num('seen'));
  const seenGroup = $derived(wantedSeen === undefined ? undefined : list?.seen?.find((g) => g.from === wantedSeen || g.restarts.some((r) => r.down === wantedSeen)));
  let seenAround = $state.raw<Read<{ around: Around }> | null>(null);
  // A group still open (`to` absent) has nothing to read yet: the route answers 409, so it is not asked.
  const seenClosed = $derived(seenGroup?.to ? seenGroup.from : undefined);
  $effect(() => {
    const [c, id] = [cluster, seenClosed];
    if (id === undefined) return void (seenAround = null);
    seenAround = { cluster: c, id, state: 'reading' };
    const ctrl = new AbortController();
    (async () => {
      while (!ctrl.signal.aborted) {
        try {
          const around = await api.operationAround(c, { seen: id }, ctrl.signal);
          if (ctrl.signal.aborted) return;
          seenAround = { cluster: c, id, state: 'read', around };
          if (around.state !== 'pending') return;
        } catch {
          if (ctrl.signal.aborted) return;
          if (seenAround?.state !== 'read') {
            seenAround = { cluster: c, id, state: 'failed' };
            return;
          }
        }
        await sleep(FOLLOW_MS, ctrl.signal);
      }
    })();
    return () => ctrl.abort();
  });
  const progress = new LiveData({
    get cluster() { return cluster; },
    get at() { return at; },
    get op() { return wanted; },
  });
  const top = $derived(at === undefined && progress.live ? topline(progress.live, progress.readAt, { t, tn }, progress.poll.status === 'failed') : null);
  const todoHref = (link: TodoLink) => (link === 'health' ? '/koncierge/health' : link === 'copies' ? keep(base, { by: 'replication' }) : keep(`${base}/${link}`));
  const win = $derived(router.query.get('win'));
  const live = $derived(!!list?.operations?.some((o) => o.state !== 'ended'));
  // The operation in front: the one asked for, else the one in progress, else the next one programmed.
  const current = $derived<Operation | undefined>(
    list?.operations?.find((o) => o.id === wanted) ?? list?.operations?.find((o) => o.state === 'active') ?? list?.operations?.find((o) => o.state === 'programmed'),
  );

  $effect(() => {
    const [c, id, d, w, every] = [cluster, wanted, at, win, live ? FOLLOW_MS : LIVE_MS];
    untrack(() =>
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const from = to - windowMs(w);
        // Operations still to come are in the list too: the period has no end when the date is now.
        const l = await api.operations(c, from, d === undefined ? 0 : to, signal);
        const pick = l.operations?.find((o) => o.id === id) ?? l.operations?.find((o) => o.state === 'active') ?? l.operations?.find((o) => o.state === 'programmed');
        const one = pick ? await api.operation(c, pick.id, signal) : null;
        if (signal.aborted) return;
        list = l;
        detail = one;
        period = [from, to];
        readAt = Date.now();
      }, true, every),
    );
    return () => poll.stop();
  });

  // The form: opened by a button, or by the link of the assistant, which carries what it was asked
  // (?declare=1&kind=&unit=&parallel=&hours=&brokers=1,2&start=).
  const declaring = $derived(router.query.get('declare') === '1');
  const seeded = $derived.by<Partial<OperationBody>>(() => {
    const q = router.query;
    const kind = q.get('kind');
    const unit = q.get('unit');
    const ids = (q.get('brokers') ?? '').split(',').filter((x) => x !== '').map(Number).filter((n) => Number.isInteger(n) && n >= 0);
    const start = Number(q.get('start'));
    return {
      ...(kind === 'rolling_restart' || kind === 'system_patches' || kind === 'version_upgrade' ? { kind } : {}),
      ...(unit === 'broker' || unit === 'machine' || unit === 'rack' ? { unit } : {}),
      ...(q.get('parallel') === '2' ? { parallel: 2 as const } : {}),
      ...(Number(q.get('hours')) >= 1 && Number(q.get('hours')) <= 12 ? { hours: Number(q.get('hours')) } : {}),
      ...(ids.length ? { brokers: ids } : {}),
      ...(start > 0 ? { start } : {}),
    };
  });
  // The two panes of line 2: In progress (no `block`) and the history. The old addresses are translated once, when they can be.
  const pane = $derived(paneOf(router.query));
  const paneHref = (v: Pane) => keep(`${base}/operations`, { block: v === 'history' ? v : undefined });
  $effect(() => {
    const patch = translate(router.query, progress.opState);
    if (patch) untrack(() => router.set(patch, false));
  });
  // The form stands in In progress: opening it leads there.
  const declare = (on: boolean) => router.set({ declare: on ? '1' : null, ...(on ? { block: null } : {}) });
  const declared = (id: number) => {
    router.set({ declare: null, block: null, kind: null, unit: null, parallel: null, hours: null, brokers: null, start: null, op: String(id) });
    poll.reload();
    progress.poll.reload();
  };
  /** A write of an operator: the page reads again at once, what failed is said in words. */
  async function run(call: () => Promise<unknown>) {
    busy = true;
    failure = '';
    try {
      await call();
      poll.reload();
      progress.poll.reload();
    } catch (e) {
      failure = operationFailure(e);
    } finally {
      busy = false;
    }
  }
  // « Reprogrammer » : the form again, filled from the operation that ended.
  function redo(o: Operation) {
    router.set({
      declare: '1',
      block: null,
      op: null,
      kind: o.kind,
      unit: o.unit,
      parallel: String(o.parallel),
      hours: String(Math.min(12, Math.max(1, Math.round((o.end - o.start) / 3600_000)))),
      brokers: (o.scope.brokers ?? []).join(','),
      start: null,
    });
  }
  const unknown = $derived(wanted !== undefined && !!list && !list.operations?.some((o) => o.id === wanted));
  const opHref = (id: number) => keep(`${base}/operations`, { op: String(id) });
  const seenHref = (from: number) => keep(`${base}/operations`, { seen: String(from) });
  // The events of the window of an operation: the window ends when it ended and is the shortest one that holds it whole; a type
  // opens the family of events it belongs to (the page filters by family).
  const WINDOWS = ['1h', '6h', '24h', '7d', '15d'];
  const eventsOf = (op: Operation, type?: string) => eventsIn(op.started ?? op.start, op.ended ?? op.end, type);
  const eventsOfJob = (j: MoveJob, type?: string) => eventsIn(j.created, j.ended ?? j.updated, type);
  function eventsIn(from: number, to: number, type?: string) {
    const win = WINDOWS.find((w) => windowMs(w) >= (to - from) * 1.1) ?? '15d';
    const kind = type ? Object.keys(eventKinds).find((k) => eventKinds[k].includes(type)) : undefined;
    return keep(`${base}/events`, { at: String(to), win, kind });
  }
  const jobReportHref = (id: number) => keep(`${base}/operations`, { job: String(id), op: undefined });
  const jobHref = (id: number) => keep(`${base}/moves`, { job: String(id) });
  const operates = $derived(clusters.operates(cluster));
  const canElect = $derived(closed(cluster, undefined) === null);
  // Where the operation in front is read: the one asked for by `op` is in front wherever the person is; else the one in progress, else the next programmed one.
  const currentShown = $derived(!current ? false : wanted !== undefined ? true : pane === 'follow' && current.state !== 'ended');
  // The gestures that write stay in the bar when they are closed: grey, with their reason in a bubble, and they open nothing.
  const shut = $derived(closed(cluster, at));
  // The one condition of the election: the bar, « Élire » of the report and of a restart seen, the panel and every path that opens it read it.
  const electOpen = $derived(shut === null);
  const electWhy = $derived(shut === 'readonly' ? t('operation.launch.elect.closed') : closedWhy(shut));
  // The gestures of the column on the right (« Rendre ») are read at the present only: the cluster closed or a reader closes them.
  const awayWhy = $derived(closedWhy(closed(cluster, undefined)));
  // Another cluster: what was read of the other goes, and the election form with it. A gesture that closes takes the form too.
  const otherCluster = clusterChanges(untrack(() => cluster));
  $effect.pre(() => {
    const c = cluster;
    untrack(() => {
      if (!otherCluster(c)) return;
      electing = false;
      list = null;
      detail = null;
      period = [0, 0];
      pastTodo = undefined;
      pastFront = undefined;
      pastListed = undefined;
      failure = '';
      poll.reset();
    });
  });
  $effect(() => {
    if (shut !== null) untrack(() => (electing = false));
  });
  // The advice cut at the names of its objects: the odd parts are theirs, the longest first so that « broker 1 » never eats « broker 12 ».
  const cutAt = (text: string, names: string[] | undefined) =>
    names?.length ? text.split(new RegExp(`(${[...names].sort((a, b) => b.length - a.length).map((n) => n.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')).join('|')})`)) : [text];
  // At the width of a phone the whole name is cut: the short one there.
  const phone = new MediaQuery('max-width: 480px');
  const barItems = $derived<ActionItem[]>([
    { id: 'declare', libelle: t('operation.declare'), court: phone.current ? t('operation.declare.short') : undefined, primaire: true, presse: declaring, ferme: !operates ? t('operation.readonly') : shut === 'past' ? closedWhy(shut) : undefined, onclick: () => { if (operates && shut !== 'past') declare(!declaring); }, testid: 'operation-declare', icone: 'plus' },
    {
      id: 'elect',
      libelle: t('operation.launch.elect'),
      court: t('operation.elect.court'),
      presse: electing,
      ferme: electWhy,
      onclick: () => {
        if (!electOpen) return;
        electing = !electing;
      },
      testid: 'operation-launch-elect',
      icone: 'crown',
    },
    { id: 'moves', libelle: t('operation.launch.rebalance'), href: keep(`${base}/moves`), testid: 'operation-launch-moves', icone: 'balance' },
  ]);
  // « Exporter l'historique »: one row per operation of the period on screen, with its units counted by state.
  const operationRows = () =>
    (list?.operations ?? []).map((o) => ({
      id: o.id,
      kind: o.kind,
      unit: o.unit,
      scope: o.scope,
      parallel: o.parallel,
      state: o.state,
      start: o.start,
      end: o.end,
      started: o.started,
      ended: o.ended,
      ended_by: o.ended_by,
      author: o.author,
      closer: o.closer,
      note: o.note,
      units: o.units,
      reported: o.reported,
    }));
  let noteHost = $state<HTMLElement>();
  let pastListed = $state.raw<Row[] | undefined>(undefined);
  // In progress and in the drawing of the past, the declared operations with all they hold; the table of the past exports its lines, the
  // four origins under one shape.
  const exportOperations = (as: Format, when: number) => {
    const lines = pane === 'history' && (isTable(router.query) || !list?.operations?.length);
    return snapshotJob({ cluster, view: 'operations', at: when, filters: {}, format: as === 'csv' ? 'csv' : 'json', items: () => (lines ? exportRows(pastListed ?? []) : operationRows()) });
  };
  const exportable = $derived((pane === 'history' && !!pastListed?.length) || ((pane === 'follow' || !isTable(router.query)) && !!list?.operations?.length));
  // The photo is dated by the period on screen, or by the reading of what is in progress; none while no reading is known.
  const photo = () => {
    const r = router.route;
    const when = router.num('at') ?? (pane === 'history' ? period[1] : (progress.live?.at ?? 0));
    return when > 0 ? viewPhoto({ name: r.name, params: r.params, path: router.path, query: router.query, clusterName: clusters.byId(cluster)?.name ?? cluster, at: when }) : null;
  };
  // The report of a reassignment (`job=`), or of the operation that ended and is in front, is read in the column on the right.
  const historyReport = $derived(!!current && currentShown && current.state === 'ended' && detail?.operation.id === current.id && !!detail.report);
  const closeReport = () => router.set(wantedJob !== undefined ? { job: null } : seenGroup ? { seen: null } : { op: null });
  const inProgress = $derived(!!current && currentShown);
  let pastTodo = $state.raw<{ niveau: Etat['niveau']; texte: string; name?: string | undefined } | undefined>(undefined);
  let pastFront = $state.raw<ComponentProps<typeof PastBoard>['front']>(undefined);
  // The state and what to do: the advice of the operation in progress (computed by the server at each capture), then what the page cannot find
  // and the reading role. The identifiers of the banners of v33 are kept on the sentences.
  // The identifiers of the banners of v33, which the advice keeps.
  const IDS = { unknown: { testid: 'operation-unknown' }, seen: { testid: 'operation-seen-unknown' }, reader: { testid: 'operation-reader' } };
  const seenUnknown = $derived(pane === 'history' && wantedSeen !== undefined && !!list && !seenGroup);
  const advising = $derived(poll.status !== 'failed' && !!detail && !!current && inProgress && detail.operation.id === current.id && current.state === 'active');
  const etat = $derived.by<Etat | undefined>(() => {
    if (pane === 'follow' && top && !unknown) {
      const { text } = top.todo;
      const said: NonNullable<Etat['conseils']> = [{ texte: '', suite: advised }];
      if (!operates) said.push({ texte: t('operation.readonly'), texteTestid: IDS.reader.testid });
      return { niveau: top.pill.level, court: top.pill.words, texte: text, conseils: said };
    }
    // In progress is not read at a date: nothing is judged then.
    if (pane === 'follow' && at !== undefined) return { niveau: 'mute', texte: t('opb.past') };
    // Without the direct, the list alone does not say that nothing goes on.
    const direct = pane === 'follow' && !unknown ? unjudged(progress.live, progress.poll.status === 'failed', { t, tn }) : undefined;
    if (direct) return direct === 'reading' ? undefined : direct;
    if (!list) return undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    let niveau: Etat['niveau'] = 'ok';
    let texte = inProgress ? t('operation.state.' + (current?.state ?? 'active') as Key) : t('operation.follow.none');
    // A past date says no advice.
    const past = pane === 'history' && at !== undefined;
    const unread = pane === 'history' && (poll.status === 'failed' || !!list.seen_journal_missing || !!list.outside_missing);
    if (past) texte = t('opb.past');
    if (pane === 'history' && pastTodo && !past) {
      niveau = pastTodo.niveau;
      texte = pastTodo.texte;
      conseils.push({ texte: '', suite: pastAdvised });
    }
    // An empty History that was not read whole is not « nothing to do ».
    if (pane === 'history' && !past && !pastTodo && (poll.status === 'failed' || list.seen_journal_missing)) conseils.push({ texte: t(poll.status === 'failed' ? 'opb.h.todo.stale' : 'opb.h.todo.partial') });
    if (advising && !past && detail && current) {
      const a = detail.advice;
      const units = detail.units ?? [];
      const first = units.length > 0 && units.every((u) => u.state === 'pending');
      niveau = !a ? 'mute' : adviceLevel(a);
      texte = a ? adviceText(a, first, (a.touch ?? []).join(', ')) : t('operation.advice.none');
      conseils.push({ texte: t('operation.advice.title'), suite: advice });
    }
    if (unknown) {
      niveau = 'warn';
      texte = t('operation.unknown', { id: wanted ?? '' });
      conseils.push({ texte, texteTestid: IDS.unknown.testid });
    }
    if (seenUnknown) {
      niveau = 'warn';
      texte = t('operation.seen.unknown');
      conseils.push({ texte, texteTestid: IDS.seen.testid });
    }
    if (!operates) conseils.push({ texte: t('operation.readonly'), texteTestid: IDS.reader.testid });
    // In History the word beside the title stays that of what goes on now.
    const now = pane === 'history' ? top?.pill : undefined;
    return { niveau: pillOf({ own: niveau, now: now?.level, unread, past }), texte, ...(now ? { court: now.words } : {}), ...(conseils.length ? { conseils } : {}) };
  });

  // Whether the column carries the box of a broker: the foot of the screen then says nothing of it.
  const boxed = $derived.by(() => {
    if (pane === 'history') return pastFront?.row.brokers.length === 1;
    const live = progress.live;
    if (!live || router.query.get('at')) return false;
    const lu = pick(live, router.query.get('lu'));
    return lu?.kind === 'broker' || (lu?.kind === 'unit' && live.operation?.defs?.find((d) => d.id === lu.name)?.brokers.length === 1);
  });
</script>

{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'follow', titre: t('operation.pane.follow'), href: paneHref('follow'), testid: 'operations-block-follow' },
      { id: 'history', titre: t('operation.pane.history'), href: paneHref('history'), testid: 'operations-block-history' },
      { id: 'to-versions', titre: t('versions.block.versions') + ' ↗', href: keep(`${base}/versions`), testid: 'operations-block-versions' },
    ]}
    courant={pane}
  />
{/snippet}

{#snippet side()}
  <Detail {cluster} {base} data={progress} {keep} {operates} {canElect} {awayWhy} {busy} {failure} {run} />
{/snippet}

{#snippet pastSide()}
  {#if pastFront}
    {@const { row, detail: read, asked, failed } = pastFront}
    <PastDetail
      {cluster}
      {row}
      detail={read}
      {failed}
      {asked}
      now={period[1]}
      operates={operates}
      hrefs={{
        compare: keep(`${base}/compare`, { from: String(row.from), to: String(row.to ?? period[1]) }),
        events: eventsIn(row.from, row.to ?? period[1]),
        job: row.job ? jobHref(row.job.id) : undefined,
      }}
      onredo={() => row.op && redo(row.op)}
      full={{ show: () => router.set({ op: row.op ? String(row.op.id) : null, job: row.job ? String(row.job.id) : null, seen: row.seen ? String(row.seen.from) : null }), body: bilan }}
    />
  {/if}
{/snippet}

{#snippet advice()}
  {#if detail && current}<OperationAdvice op={current} {detail} advice={detail.advice} />{/if}
{/snippet}

{#snippet bilan()}
  <div class="bilan" data-testid="operation-bilan">
    <button type="button" class="act" onclick={closeReport} data-testid="operation-bilan-close">{t('operation.report.close')}</button>
    {#if wantedJob !== undefined}
      {#if one?.id === wantedJob && one.cluster === cluster && one.state === 'read'}
        {@const j = one.job}
        <OperationJob job={j} summary={one.summary} around={one.around} movesHref={jobHref(one.job.id)} eventsHref={(kind) => eventsOfJob(j, kind)} groupHref={(g) => keep(`${base}/g/${encodeURIComponent(g)}`)} brokerHref={(b) => keep(`${base}/b/${b}`)} operator={operates} />
      {:else if one?.id === wantedJob && one.cluster === cluster && one.state === 'failed'}
        <div class="banner warn" data-testid="operation-job-failed">{t('operation.job.failed', { id: wantedJob })}</div>
      {:else}
        <p class="muted loading" data-testid="operation-job-reading">{t('operation.job.reading')}</p>
      {/if}
    {:else if seenGroup}
      <SeenRestart group={seenGroup} around={seenAround?.id === seenGroup.from && seenAround.cluster === cluster && seenAround.state === 'read' ? seenAround.around : undefined} reading={!seenAround || seenAround.id !== seenGroup.from || seenAround.cluster !== cluster || seenAround.state === 'reading'} electable={electOpen} onelect={() => electOpen && (electing = true)} eventsHref={(kind) => eventsIn(seenGroup.from, seenGroup.to ?? Date.now(), kind)} groupHref={(g) => keep(`${base}/g/${encodeURIComponent(g)}`)} brokerHref={(b) => keep(`${base}/b/${b}`)} {jobHref} operator={operates} />
    {:else if current && detailState(detail, current.id, poll.status === 'failed') !== 'read'}
      {#if poll.status === 'failed'}
        <div class="banner warn" data-testid="operation-bilan-failed">{t('operation.failed', { msg: poll.message })}</div>
      {:else}
        <p class="muted loading" data-testid="operation-bilan-reading">{t('common.loading')}</p>
      {/if}
    {:else if current && detail?.report}
      <OperationReport op={current} report={detail.report} canAct={operates} electable={electOpen} onelect={() => electOpen && (electing = true)} onredo={() => redo(current)} alertsHref={keep(`${base}/alerts`)} around={detail.around} eventsHref={(kind) => eventsOf(current, kind)} groupHref={(g) => keep(`${base}/g/${encodeURIComponent(g)}`)} brokerHref={(b) => keep(`${base}/b/${b}`)} {jobHref} operator={operates} />
    {/if}
  </div>
{/snippet}

{#snippet table()}
  <section class="panel zone">
    <LiveTable data={progress} />
  </section>
{/snippet}

{#snippet pastTable(rows: Row[], chosen: string | undefined, onpick: (id: string) => void)}
  <PastTable {rows} now={period[1]} {chosen} {onpick} href={(r) => (r.op ? opHref(r.op.id) : r.job ? jobReportHref(r.job.id) : r.seen ? seenHref(r.seen.from) : undefined)} />
{/snippet}

{#snippet pastAdvised()}
  {@const text = pastTodo?.texte ?? ''}
  {@const name = pastTodo?.name}
  <span data-testid="operations-past-todo">{#if name && text.includes(name)}{text.slice(0, text.indexOf(name))}<b>{name}</b>{text.slice(text.indexOf(name) + name.length)}{:else}{text}{/if}</span>
{/snippet}

{#snippet foot()}
  {#if photo()}<PhotoButton photo={() => photo()!} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="operations-photo" />{/if}
  <!-- A restart seen is annotated from its detail, its bounds filled. -->
  {#if pane === 'follow' || pastFront?.row.origin !== 'seen'}<ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />{/if}
  {#if exportable}
    <ExportButton {cluster} view="operations" title={t('export.title.operations')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportOperations} what={t('export.what.operations')} />
  {/if}
{/snippet}

{#snippet declareForm()}
  {#key JSON.stringify(seeded)}
    <OperationDeclare {cluster} initial={seeded} onclose={() => declare(false)} ondeclared={declared} topics={keep(`${base}/org`, { tab: 'topics' })} />
  {/key}
{/snippet}

{#snippet bar()}
  <ActionBar items={barItems} />
{/snippet}

{#snippet advised()}
  {#if top}
    {@const { text, link, strong } = top.todo}
    <span data-testid="operations-live-todo">{#each cutAt(text, strong) as part, i (i)}{#if i % 2}<b>{part}</b>{:else}{part}{/if}{/each}</span>
    {#if link}<p><See href={todoHref(link)} testid="operations-live-todo-link" /></p>{/if}
  {/if}
{/snippet}

<Screen id={screenId} voies={boxed ? undefined : [{ href: keep(base), testid: 'operations-physical' }]} pied={foot} tient={pane === 'follow' && !electing} {fil} {etat} aide={t('pagehelp.operations')} volets={panes} actions={bar} droiteSansTitre conseilsEnTete droite={pane === 'history' && pastFront ? pastSide : pane === 'history' && (wantedJob !== undefined || !!seenGroup || historyReport) ? bilan : pane === 'follow' && !router.query.get('at') ? side : undefined}>
{@render banners?.()}
<div class="note-host" bind:this={noteHost}></div>
{#if electing && electOpen}<PlacementAction {cluster} kind="leaders" onclose={() => (electing = false)} />{/if}
{#if pane === 'follow'}
  <Board {cluster} data={progress} {top} {at} historyHref={paneHref('history')} recentHref={keep(`${base}/operations`, { block: 'history', win: '15d' })} declare={operates ? () => declare(true) : undefined} {table} form={declaring && operates ? declareForm : undefined} />
{/if}
{#if pane === 'history' && list}
  <PastBoard {cluster} {at} {list} now={period[1]} failure={poll.status === 'failed' ? { message: poll.message, read: readAt, retry: () => poll.reload() } : undefined} table={pastTable} bind:listed={pastListed} bind:todo={pastTodo} bind:front={pastFront} />
{/if}

{#if poll.status === 'failed' && !list}
  <div class="banner warn">{t('operation.failed', { msg: poll.message })}</div>
{:else if !list}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  {#if pane === 'history' && current && currentShown}
    <section class="panel zone current" data-testid="operation-current" data-operation={current.id} data-state={current.state}>
      <header>
        <h2>{headingOf(current)}</h2>
        <span class="pill {current.state}" data-testid="operation-state">{t(current.state === 'ended' && current.ended_by === 'cancelled' ? 'operation.state.cancelled' : (`operation.state.${current.state}` as Key))}</span>
        <span class="muted small">{lineOf(current)}</span>
        <span class="spacer"></span>
      </header>
    </section>
  {/if}
{/if}

</Screen>

<style>
  .way {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
  }
  .note-host:empty {
    display: none;
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  header {
    display: flex;
    align-items: center;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .bilan {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .current h2 {
    font-size: var(--t3);
  }
  .pill {
    padding: 0 var(--s2);
    border-radius: 999px;
    border: 1px solid var(--border);
    font-size: var(--t1);
    font-weight: 500;
    white-space: nowrap;
    background: var(--layer);
  }
  .pill.active {
    color: var(--surface);
    border-color: var(--role-moving);
    background: var(--role-moving);
  }
  .pill.programmed {
    color: var(--warn-ink);
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 12%, transparent);
  }
  .pill.ended {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  header {
    flex-wrap: wrap;
  }
</style>
