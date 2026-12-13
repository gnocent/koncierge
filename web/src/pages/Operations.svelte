<script lang="ts">
  import { operationFailure } from '../lib/operationError';
  // The operations declared on a cluster: a rolling restart, patches of the systems, an upgrade. Declaring writes nothing to
  // the cluster: Koncierge follows each unit, advises, does not send the alerts the operation expects, and writes a report.
  // From here one can also elect the preferred leaders, and open the reassignments.
  import { untrack } from 'svelte';
  import { windowMs } from '../components/TimeBand.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import { snapshotJob, type Format } from '../lib/export';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import PanelTabs from '../components/frame/PanelTabs.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import Screen from '../components/frame/Screen.svelte';
  import type { Snippet } from 'svelte';
  import OperationCards from '../components/exploitation/OperationCards.svelte';
  import OperationsTable from '../components/exploitation/OperationsTable.svelte';
  import OperationAdvice from '../components/operations/OperationAdvice.svelte';
  import OperationDeclare from '../components/operations/OperationDeclare.svelte';
  import OperationJob from '../components/operations/OperationJob.svelte';
  import SeenRestart from '../components/operations/SeenRestart.svelte';
  import OperationReport from '../components/operations/OperationReport.svelte';
  import OperationUnit from '../components/operations/OperationUnit.svelte';
  import OperationMap from '../components/operations/OperationMap.svelte';
  import OperationsGantt from '../components/operations/OperationsGantt.svelte';
  import LeadershipAway from '../components/versions/LeadershipAway.svelte';
  import PlacementAction from '../components/PlacementAction.svelte';
  import { closed, closedWhy, jobActive, type Closed } from '../lib/actions';
  import { api, type Around, type MoveJob, type MoveSummary, type Operation, type OperationBody, type OperationDetail, type OperationList } from '../lib/api';
  import { clusters } from '../lib/clusters.svelte';
  import { eventKinds } from '../lib/events';
  import { num, shortDate } from '../lib/format';
  import { t, tk, type Key } from '../lib/i18n';
  import { tip } from '../lib/tip';
  import { adviceText, headingOf, lineOf } from '../lib/operations';
  import type { Etat } from '../lib/frame.svelte';
  import { operationFigures } from '../lib/operationsFigures';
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
  // The leaders held by the brokers set aside, read with the list (at the present only, and only when the route can judge them).
  let awayLeaders = $state<number | undefined>(undefined);
  let electing = $state(false);
  let selected = $state<string | undefined>(undefined);
  let asking = $state<'end' | 'cancel' | null>(null);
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
        const away = d === undefined ? await api.leadershipAway(c, signal).catch(() => undefined) : undefined;
        if (signal.aborted) return;
        list = l;
        detail = one;
        awayLeaders = away && !away.unknown ? away.away_leaders : undefined;
        period = [from, to];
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
  // The panes of line 2, by `block`: none is the operation in progress, then the declared ones, the history.
  const PANES = ['follow', 'declared', 'history'] as const;
  type Pane = (typeof PANES)[number];
  const pane = $derived<Pane>(PANES.find((v) => v !== 'follow' && v === router.query.get('block')) ?? (declaring ? 'declared' : 'follow'));
  const paneHref = (v: Pane) => keep(`${base}/operations`, { block: v === 'follow' ? undefined : v });
  // The form is in the declared ones: opening it leads there.
  const declare = (on: boolean) => router.set({ declare: on ? '1' : null, ...(on ? { block: 'declared' } : {}) });
  const declared = (id: number) => {
    router.set({ declare: null, block: 'declared', kind: null, unit: null, parallel: null, hours: null, brokers: null, start: null, op: String(id) });
    poll.reload();
  };
  /** A write of an operator: the page reads again at once, what failed is said in words. */
  async function run(call: () => Promise<unknown>) {
    busy = true;
    failure = '';
    try {
      await call();
      asking = null;
      poll.reload();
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
      block: 'declared',
      op: null,
      kind: o.kind,
      unit: o.unit,
      parallel: String(o.parallel),
      hours: String(Math.min(12, Math.max(1, Math.round((o.end - o.start) / 3600_000)))),
      brokers: (o.scope.brokers ?? []).join(','),
      start: null,
    });
  }
  const unitDef = $derived(detail?.defs?.find((d) => d.id === selected));
  const unknown = $derived(wanted !== undefined && !!list && !list.operations?.some((o) => o.id === wanted));
  const open = (id: number) => router.set({ op: String(id) });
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
  // The history is read as a frieze (`as` absent) or as a table (`as=table`, the last view); the origin filter is a choice of the page.
  const asTable = $derived(router.query.get('as') === 'table');
  const views = $derived([
    { id: 'frieze', titre: t('operation.view.frieze'), picto: 'events' as const, testid: 'operations-view-frieze' },
    { id: 'table', titre: t('operation.view.table'), picto: 'configuration' as const, testid: 'operations-view-table' },
  ]);
  type Origin = 'declared' | 'moves' | 'outside';
  const ORIGINS: Origin[] = ['declared', 'moves', 'outside'];
  let origins = $state<Origin[]>([]);
  const originGroups = $derived([{ id: 'origin', titre: t('operation.filter.origin'), options: ORIGINS.map((o) => ({ id: o, titre: t(`operation.origin.${o}` as Key) })) }]);
  const originTestids = Object.fromEntries(ORIGINS.map((o) => [`origin:${o}`, `operations-origin-${o}`]));
  const has = (o: Origin) => !origins.length || origins.includes(o);
  // What the origin filter keeps of the list: the declared operations, the jobs of Koncierge, the restarts seen and the changes outside.
  const kept = $derived<OperationList | null>(
    list && { ...list, operations: has('declared') ? list.operations : [], jobs: has('moves') ? list.jobs : [], outside: has('outside') ? list.outside : [], seen: has('outside') ? list.seen ?? [] : [] },
  );
  const jobReportHref = (id: number) => keep(`${base}/operations`, { job: String(id), op: undefined });
  const jobHref = (id: number) => keep(`${base}/moves`, { job: String(id) });
  const operates = $derived(clusters.operates(cluster));
  const canElect = $derived(closed(cluster, undefined) === null);
  // Where the operation in front is read: the one asked for by `op` is in front wherever the person is; else the one in progress in the follow-up, a programmed one in the declared ones.
  const currentShown = $derived(!current ? false : wanted !== undefined ? true : pane === 'follow' ? current.state === 'active' : pane === 'declared' ? current.state !== 'ended' : false);
  // The gestures that write stay in the bar when they are closed: grey, with their reason in a bubble, and they open nothing.
  const shut = $derived(closed(cluster, at));
  // The one condition of the election: the bar, « Élire » of the report and of a restart seen, the panel and every path that opens it read it.
  const electOpen = $derived(shut === null);
  const electWhy = $derived(shut === 'readonly' ? t('operation.launch.elect.closed') : closedWhy(shut));
  // The gestures of the column on the right (« Rendre ») are read at the present only: the cluster closed or a reader closes them.
  const awayWhy = $derived(closedWhy(closed(cluster, undefined)));
  // Another cluster, or a gesture that closes: the election form goes.
  $effect(() => {
    cluster;
    untrack(() => (electing = false));
  });
  $effect(() => {
    if (shut !== null) untrack(() => (electing = false));
  });
  const barItems = $derived<ActionItem[]>([
    { id: 'declare', libelle: t('operation.declare'), primaire: true, presse: declaring, ferme: !operates ? t('operation.readonly') : shut === 'past' ? closedWhy(shut) : undefined, onclick: () => { if (operates && shut !== 'past') declare(!declaring); }, testid: 'operation-declare', icone: 'plus' },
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
    },
    { id: 'moves', libelle: t('operation.launch.rebalance'), href: keep(`${base}/moves`), testid: 'operation-launch-moves' },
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
  const exportOperations = (as: Format, when: number) => snapshotJob({ cluster, view: 'operations', at: when, filters: {}, format: as === 'csv' ? 'csv' : 'json', items: operationRows });
  // The report of a reassignment (`job=`), or of the operation that ended and is in front, is read in the column on the right.
  const historyReport = $derived(!!current && currentShown && current.state === 'ended' && detail?.operation.id === current.id && !!detail.report);
  const closeReport = () => router.set(wantedJob !== undefined ? { job: null } : seenGroup ? { seen: null } : { op: null });
  const inProgress = $derived(!!current && currentShown);
  // The state and what to do: the advice of the operation in progress (computed by the server at each capture), then what the page cannot find
  // and the reading role. The identifiers of the banners of v33 are kept on the sentences.
  // The identifiers of the banners of v33, which the advice keeps.
  const IDS = { unknown: { testid: 'operation-unknown' }, seen: { testid: 'operation-seen-unknown' }, reader: { testid: 'operation-reader' } };
  const seenUnknown = $derived(pane === 'history' && wantedSeen !== undefined && !!list && !seenGroup);
  const advising = $derived(!!detail && !!current && inProgress && detail.operation.id === current.id && current.state === 'active');
  const etat = $derived.by<Etat | undefined>(() => {
    if (!list) return undefined;
    const conseils: NonNullable<Etat['conseils']> = [];
    let niveau: Etat['niveau'] = 'ok';
    let texte = inProgress ? t('operation.state.' + (current?.state ?? 'active') as Key) : t('operation.follow.none');
    if (advising && detail && current) {
      const a = detail.advice;
      const units = detail.units ?? [];
      const first = units.length > 0 && units.every((u) => u.state === 'pending');
      niveau = !a ? 'mute' : a.kind === 'go' || a.kind === 'done' ? 'ok' : a.kind === 'blocked' || a.kind === 'over' ? 'bad' : 'warn';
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
    return conseils.length ? { niveau, texte, conseils } : { niveau, texte };
  });
  // The band: the figures of what the page reads, each indicator leading to where it is read; a figure not read says so, never a zero.
  const fig = $derived(
    operationFigures(list, { expected: detail?.operation.state === 'active' ? (detail.expected?.length ?? 0) : undefined, leaders: awayLeaders }, period[0], period[1]),
  );
  const figure = (n: number | null) => (n === null ? '—' : num(n));
  const ind = (id: string, n: number | null, href: string, niveau?: Indicateur['niveau']): Indicateur => ({ id, valeur: figure(n), libelle: t(`operation.fig.${id}` as Key), bulle: t(`operation.fig.${id}.tip` as Key), niveau, href, testid: `operation-figure-${id}` });
  const band = $derived<Indicateur[]>([
    {
      ...ind('units', null, keep(`${base}/operations`)),
      valeur: fig.unitsDone === null || fig.unitsPlanned === null ? '—' : `${num(fig.unitsDone)}/${num(fig.unitsPlanned)}`,
      detail: fig.unitsDone === null || !fig.unitsPlanned ? undefined : `${Math.round((100 * fig.unitsDone) / fig.unitsPlanned)} %`,
    },
    ind('programmed', fig.programmed, paneHref('declared')),
    ind('seen', fig.seen, paneHref('history')),
    ind('moves', fig.moves, keep(`${base}/moves`)),
    ind('leaders', fig.leaders, paneHref('follow')),
    ind('expected', fig.expected, paneHref('follow')),
  ]);
</script>

{#snippet panes()}
  <PanelTabs
    items={[
      { id: 'follow', titre: t('operation.pane.follow'), href: paneHref('follow'), testid: 'operations-block-follow' },
      { id: 'declared', titre: t('operation.pane.declared'), href: paneHref('declared'), testid: 'operations-block-declared' },
      { id: 'history', titre: t('operation.pane.history'), href: paneHref('history'), testid: 'operations-block-history' },
      { id: 'to-versions', titre: t('versions.block.versions') + ' ↗', href: keep(`${base}/versions`), testid: 'operations-block-versions' },
    ]}
    courant={pane}
  />
{/snippet}

{#snippet side()}
  {#if detail && current && inProgress && detail.operation.id === current.id && current.state === 'active'}
    <section class="expected" data-testid="operation-expected">
      <h3>{t('operation.expected.title')}</h3>
      {#if detail.expected?.length}
        <ul>
          {#each detail.expected as e (e.id)}
            <li>{t('operation.expected.line', { kind: tk(`alerts.kind.${e.kind}`, {}, e.kind), units: (e.unit ?? []).join(', ') })}</li>
          {/each}
        </ul>
      {:else}
        <p class="muted small">{t('operation.expected.none')}</p>
      {/if}
    </section>
  {/if}
  <LeadershipAway {cluster} operates={canElect} shut={awayWhy} />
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
    {:else if current && detail?.report}
      <OperationReport op={current} report={detail.report} canAct={operates} electable={electOpen} onelect={() => electOpen && (electing = true)} onredo={() => redo(current)} alertsHref={keep(`${base}/alerts`)} around={detail.around} eventsHref={(kind) => eventsOf(current, kind)} groupHref={(g) => keep(`${base}/g/${encodeURIComponent(g)}`)} brokerHref={(b) => keep(`${base}/b/${b}`)} {jobHref} operator={operates} />
    {/if}
  </div>
{/snippet}

{#snippet bar()}
  <ActionBar items={barItems}>
    {#if pane === 'history' && list?.operations?.length}
      <ExportButton {cluster} view="operations" title={t('export.title.operations')} at={undefined} filters={{}} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportOperations} what={t('export.what.operations')} />
    {/if}
  </ActionBar>
{/snippet}

<Screen id={screenId} {fil} {etat} aide={t('pagehelp.operations')} volets={panes} actions={bar} droite={pane === 'history' && (wantedJob !== undefined || !!seenGroup || historyReport) ? bilan : pane === 'follow' && !router.query.get('at') ? side : undefined}>
{@render banners?.()}
{#if list}<Indicators items={band} testid="operations-indicators" />{/if}

{#if declaring && operates && pane === 'declared'}
  <section class="panel zone">
    {#key JSON.stringify(seeded)}
      <OperationDeclare {cluster} initial={seeded} onclose={() => declare(false)} ondeclared={declared} topics={keep(`${base}/org`, { tab: 'topics' })} />
    {/key}
  </section>
{/if}

{#if electing && electOpen}
  <section class="panel zone"><PlacementAction {cluster} kind="leaders" onclose={() => (electing = false)} /></section>
{/if}

{#if poll.status === 'failed' && !list}
  <div class="banner warn">{t('operation.failed', { msg: poll.message })}</div>
{:else if !list}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  {#if pane === 'declared'}
    <section class="panel zone" data-testid="operations-declared">
      <OperationCards operations={(list.operations ?? []).filter((o) => o.state !== 'ended')} href={opHref} shown={current?.id} />
    </section>
  {/if}
  {#if current && currentShown}
    <section class="panel zone current" data-testid="operation-current" data-operation={current.id} data-state={current.state}>
      <header>
        <h2>{headingOf(current)}</h2>
        <span class="pill {current.state}" data-testid="operation-state">{t(`operation.state.${current.state}` as Key)}</span>
        <span class="muted small">{lineOf(current)}</span>
        <span class="spacer"></span>
        {#if operates && current.state === 'active'}
          <button class="act" aria-pressed={asking === 'end'} disabled={busy} onclick={() => (asking = asking === 'end' ? null : 'end')} data-testid="operation-end">{t('operation.end')}</button>
        {:else if operates && current.state === 'programmed'}
          <button class="act danger" aria-pressed={asking === 'cancel'} disabled={busy} onclick={() => (asking = asking === 'cancel' ? null : 'cancel')} data-testid="operation-cancel">{t('operation.cancel')}</button>
        {/if}
      </header>
      {#if asking === 'end'}
        <p class="ask" data-testid="operation-end-ask">
          <span>{t('operation.end.ask')}</span>
          <button class="act" disabled={busy} onclick={() => run(() => api.operationEnd(cluster, current.id))} data-testid="operation-end-yes">{t('operation.end.yes')}</button>
          <button class="act" onclick={() => (asking = null)} data-testid="operation-end-no">{t('operation.end.no')}</button>
        </p>
      {:else if asking === 'cancel'}
        <p class="ask" data-testid="operation-cancel-ask">
          <span>{t('operation.cancel.ask')}</span>
          <button class="act danger" disabled={busy} onclick={() => run(() => api.operationCancel(cluster, current.id))} data-testid="operation-cancel-yes">{t('operation.cancel.yes')}</button>
          <button class="act" onclick={() => (asking = null)} data-testid="operation-cancel-no">{t('operation.cancel.no')}</button>
        </p>
      {/if}
      {#if failure}<p class="banner warn" role="alert" data-testid="operation-failure">{failure}</p>{/if}
      {#if pane !== 'history' && detail && detail.operation.id === current.id && current.state === 'ended' && detail.report}
        <OperationReport op={current} report={detail.report} canAct={operates} electable={electOpen} onelect={() => electOpen && (electing = true)} onredo={() => redo(current)} alertsHref={keep(`${base}/alerts`)} around={detail.around} eventsHref={(kind) => eventsOf(current, kind)} groupHref={(g) => keep(`${base}/g/${encodeURIComponent(g)}`)} brokerHref={(b) => keep(`${base}/b/${b}`)} {jobHref} operator={operates} />
      {/if}
      {#if detail && detail.operation.id === current.id && current.state === 'active'}
        <OperationMap defs={detail.defs ?? []} units={detail.units ?? []} advice={detail.advice} {selected} onselect={(u) => (selected = selected === u ? undefined : u)} brokerHref={(id) => keep(`${base}/b/${id}`)} mapHref={keep(base)} />
        {#if unitDef}
          <OperationUnit {cluster} def={unitDef} unit={detail.units?.find((u) => u.unit === unitDef.id)} canMark={operates} {busy} onmark={() => run(() => api.operationMark(cluster, current.id, unitDef.id))} />
        {/if}
      {/if}
    </section>
  {/if}
  {#if pane === 'history'}
    <section class="panel zone" data-testid="operation-frieze">
      <header>
        <h2>{t('operation.gantt.title')}</h2>
        <span class="muted small">{t('operation.gantt.period', { from: shortDate(period[0]), to: shortDate(period[1]) })}</span>
        <span class="spacer"></span>
        <FilterLine groupes={originGroups} actifs={origins.map((o) => `origin:${o}`)} onchange={(next) => (origins = next.map((a) => a.slice(7) as Origin))} testids={originTestids} />
        <ViewSwitch items={views} valeur={asTable ? 'table' : 'frieze'} onchange={(v) => router.set({ as: v === 'table' ? 'table' : null })} />
      </header>
      {#if asTable}
        <OperationsTable list={kept ?? list} now={period[1]} href={opHref} {jobReportHref} {seenHref} shown={current?.id} job={wantedJob} />
      {:else}
        <OperationsGantt list={kept ?? list} from={period[0]} to={period[1]} shown={current?.id} open={open} href={opHref} {jobHref} {jobReportHref} {seenHref} />
      {/if}
      {#if !list.operations?.length}<p class="muted none" data-testid="operations-empty">{t('operation.empty')}</p>{/if}
    </section>
  {:else if pane === 'follow'}
    {@render launch()}
  {/if}
{/if}

</Screen>

{#snippet launch()}
{#if !inProgress}
<section class="panel zone" data-testid="operation-launch">
  <header><h2>{t('operation.launch.title')}</h2></header>
  <p class="muted small">{t('operation.follow.none')}</p>
  <div class="blks" role="group" aria-label={t('operation.launch.title')}>
    <button
      type="button"
      class="blk"
      class:closed={!operates}
      aria-disabled={operates ? undefined : 'true'}
      use:tip={operates ? undefined : t('operation.readonly')}
      onclick={() => operates && declare(true)}
      data-testid="operation-launch-declare"
    >
      <span class="t">{t('operation.launch.declare')}</span><span class="s">{t('operation.launch.declare.s')}</span>
    </button>
  </div>
</section>
{/if}
{/snippet}


<style>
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
  .ask {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s1);
    font-size: var(--t1);
  }
  .bilan {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .none {
    margin: var(--s1) 0 0;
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
  .blks {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(13rem, 1fr));
    gap: var(--s2);
  }
  .blk {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    padding: var(--s2) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--panel);
    color: var(--text);
    text-align: left;
    text-decoration: none;
  }
  .blk:hover:not(.closed) {
    border-color: var(--accent);
  }
  .blk.closed {
    opacity: 0.55;
    cursor: not-allowed;
  }
  .expected h3 {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .expected ul {
    margin: 0 0 var(--s2);
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  .t {
    font-weight: 600;
    font-size: var(--t2);
  }
  .s {
    font-size: var(--t1);
    color: var(--muted);
  }
</style>
