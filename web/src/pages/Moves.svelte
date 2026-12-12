<script lang="ts">
  // The jobs of moves of a cluster. The one running comes first, or the last one:
  // how far it went, its state and why, what can be done about it, and its
  // partitions a page at a time. It is read every few seconds while a job has
  // something to do. The job is in the address, like its filter and its page. That
  // a broker can be stopped stands on a reading of it, not on the job alone: a
  // topic created in the meantime may have landed there.
  import { createRawSnippet, untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import Icon from '../components/Icon.svelte';
  import Info from '../components/Info.svelte';
  import MoveBand from '../components/moves/MoveBand.svelte';
  import MoveFlow from '../components/moves/MoveFlow.svelte';
  import MovesOutside from '../components/moves/MovesOutside.svelte';
  import MoveBrokers from '../components/moves/MoveBrokers.svelte';
  import MovePause from '../components/moves/MovePause.svelte';
  import NewMove, { type Which } from '../components/moves/NewMove.svelte';
  import MoveCurve from '../components/moves/MoveCurve.svelte';
  import JobBilan from '../components/moves/JobBilan.svelte';
  import PlacementAction from '../components/PlacementAction.svelte';
  import ReplicaChange from '../components/ReplicaChange.svelte';
  import { brokerOf, closed, errorText, jobActive, jobTitle, pauseReason, throttle, toRate } from '../lib/actions';
  import { api, ApiError, type ActionBody, type MoveItem, type MoveItemState, type MoveJob, type MovePair, type MoveProgress, type MoveScope, type ClusterMap, type MoveSummary as Summary } from '../lib/api';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { bytes, dateTime, duration, num, timeOfDay } from '../lib/format';
  import { t, tn, tnk, type Key, type PluralKey } from '../lib/i18n';
  import { commonTarget, footScope, itemPercent, middle, perBrokerOf } from '../lib/moves';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { itemErrorText, itemTold, originalOf, codedOf } from '../lib/refusals';
  import { enc, router } from '../lib/router.svelte';
  import { preparedPlan } from '../lib/plan.svelte';
  import { movesState } from '../lib/physique/state';
  import { jobIndicators, jobsTimeline } from '../lib/physique/jobs';
  import { moveFlow } from '../lib/physique/moveflow';
  import { jobLayers, jobLayerIdOf } from '../lib/physique/joblayer';
  import ClusterMapView from '../components/ClusterMap.svelte';
  import JobSheet from '../components/moves/JobSheet.svelte';
  import JobsTimeline from '../components/moves/JobsTimeline.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import { windowMs } from '../components/TimeBand.svelte';

  let {
    cluster,
    base,
    keep,
    screenId,
    fil,
    banners,
  }: {
    cluster: string;
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    /** The line of the table of the tree, the levels above and the banners of the cluster: the page gives them, the screen is this one's. */
    screenId: string;
    fil?: { label: string; type?: string; href: string }[];
    banners?: Snippet;
  } = $props();

  const PAGE = 50;
  const FOLLOW_MS = 2_500;
  const states: MoveItemState[] = ['done', 'moving', 'failed', 'cancelled', 'pending'];

  // The block of the partitions (v34 P4b u7): the flow "from where to where" (S-5) is the office, `view=list` asks for the list.
  const PARTS_OFFICE: 'flow' | 'list' = 'flow';
  const asked = $derived(router.query.get('view') ?? PARTS_OFFICE);

  const poll = new Poll();
  let jobs = $state.raw<MoveJob[] | null>(null);
  let job = $state.raw<MoveJob | null>(null);
  let items = $state.raw<MoveItem[]>([]);
  let progress = $state.raw<MoveProgress | undefined>(undefined);
  let summary = $state.raw<Summary | undefined>(undefined);
  let scope = $state.raw<MoveScope | undefined>(undefined);
  let failures = $state.raw<{ error: string; n: number }[]>([]);
  // The pairs of the flow (S-5): read only while that view is asked; 'failed' when the route did not answer.
  let pairs = $state.raw<{ pairs: MovePair[]; dropped: number } | 'failed' | null>(null);
  // The partitions in progress, read only when nothing advances: what they have in common is said.
  let moving = $state.raw<MoveItem[]>([]);
  // The next plan of a partial rebalance: its form, filled from what its job asked.
  let next = $state(false);
  // The form of the next plan is first in the job: the page brings it into view when it opens, the button being further down (the bilan).
  let nextForm = $state<HTMLElement>();
  $effect(() => {
    if (next && nextForm) nextForm.scrollIntoView?.({ block: 'nearest' });
  });
  let left = $state<number | null>(0);
  let typed = $state<string | null>(null);
  // The number of moves at once being chosen, before « Appliquer ».
  let chosenPer = $state<number | null>(null);
  let asking = $state(false);
  let undoing = $state(false);
  let retrying = $state(false);
  let busy = $state(false);
  let failure = $state('');
  // The gesture of the form of a new reassignment, under the bar; null while none is open.
  let creating = $state<Which | null>(null);

  const wanted = $derived(router.num('job'));
  const filter = $derived(states.find((s) => s === router.query.get('state')));
  const offset = $derived(router.num('offset') ?? 0);
  // The failures of the list kept on one reason (`kafka:<CODE>: <text>`, as the server groups them).
  const reason = $derived(filter === 'failed' ? (router.query.get('error') ?? undefined) : undefined);

  // A job moves every few seconds; the usual pace is for the days without one.
  const following = $derived(!!jobs?.some(jobActive));

  $effect(() => {
    const [c, id, state, from, every, error, flowAsked] = [cluster, wanted, filter, offset, following ? FOLLOW_MS : LIVE_MS, reason, asked !== 'list'];
    untrack(() =>
      poll.start(async (signal) => {
        const list = await api.moves(c, signal);
        const shown = id ?? (list.find(jobActive) ?? list[0])?.id;
        const detail = shown === undefined ? null : await api.moveJob(c, shown, { state, error, limit: PAGE, offset: from }, signal);
        const stuck = detail?.progress?.eta?.state === 'stalled' && shown !== undefined ? await api.moveJob(c, shown, { state: 'moving', limit: PAGE, offset: 0 }, signal) : undefined;
        // The pairs never hold back the first drawing of the page: they are read beside the rest and set when they answer.
        const got = flowAsked && shown !== undefined && detail && detail.job.kind !== 'placement.leaders' ? api.movePairs(c, shown, signal).catch(() => 'failed' as const) : null;
        const emptied = detail?.job.kind === 'placement.drain' && detail.job.state === 'done' ? brokerOf(detail.job.target) : undefined;
        // The map of the cluster carries the count of replicas of each broker; the detail of one
        // lists every replica it holds (up to a megabyte) for the sake of this single number.
        const map = emptied === undefined ? null : await api.map(c, undefined, signal).catch(() => null);
        if (signal.aborted) return;
        jobs = list;
        job = detail?.job ?? null;
        items = detail?.items ?? [];
        progress = detail?.progress;
        summary = detail?.summary;
        scope = detail?.scope;
        failures = detail?.failures ?? [];
        if (got) void got.then((v) => { if (!signal.aborted) pairs = v; });
        else pairs = null;
        moving = stuck?.items ?? [];
        const held = map?.racks.flatMap((r) => r.machines).flatMap((m) => m.brokers).find((b) => b.id === Number(emptied))?.replicas;
        left = emptied === undefined ? 0 : (held ?? null);
      }, true, every),
    );
    return () => poll.stop();
  });

  // What was being typed or asked belongs to a job.
  const shownId = $derived(job?.id);
  $effect(() => {
    void shownId;
    typed = null;
    chosenPer = null;
    asking = undoing = retrying = next = false;
    failure = '';
  });

  // A plan that the assistant prepared (?plan=): the form of the gesture, filled; the person checks and confirms.
  let seeded = $state.raw<{ kind: string; body: ActionBody } | undefined>(undefined);
  preparedPlan(
    () => cluster,
    (kind, body) => {
      if (kind === 'placement.retry') {
        if (job?.id !== body.job) return false;
        retrying = true;
        return true;
      }
      if (kind !== 'placement.cancel' && kind !== 'placement.unthrottle') return false;
      seeded = { kind, body };
      return true;
    },
    () => jobs !== null,
  );

  const sum = (of: Partial<Record<MoveItemState, number>>) => states.reduce((n, s) => n + (of[s] ?? 0), 0);
  const canAct = $derived(closed(cluster, undefined) === null);
  const canCancel = $derived(canAct || closed(cluster, undefined) === 'readonly');
  const paused = $derived(job?.state === 'paused');
  const stoppable = $derived(job?.state === 'running' || paused);
  const wantedRate = $derived(Number(typed?.replace(',', '.')));
  const count = $derived(job ? (filter ? (job.counts[filter] ?? 0) : sum(job.counts)) : 0);
  const drained = $derived(job?.kind === 'placement.drain' && job.state === 'done' ? brokerOf(job.target) : undefined);
  // A balance of the leaders changes orders only: it copies nothing and has no throttle.
  const reorders = $derived(job?.kind === 'placement.leaders');
  // A balance of the leaders copies nothing: its partitions stay a list.
  const partsView = $derived(reorders || asked === 'list' ? 'list' : 'flow');
  const partViews = $derived([
    { id: 'flow', titre: t('phys.moves.parts.view.flow' as Key), picto: 'flow' as const, testid: 'move-parts-view-flow', off: reorders, why: t('phys.moves.parts.flowOff' as Key) },
    { id: 'list', titre: t('phys.moves.parts.view.list' as Key), picto: 'queue' as const, testid: 'move-parts-view-list' },
  ]);
  // The block « Par broker » (v34 P4b u11): the map of the cluster with the layers of the job (RE-6) is the office, `brokers=table` asks for the table.
  const BROKERS_OFFICE: 'map' | 'table' = 'map';
  const brokersView = $derived((router.query.get('brokers') ?? BROKERS_OFFICE) === 'map' ? 'map' : 'table');
  const brokerViews = $derived([
    { id: 'map', titre: t('phys.moves.brokers.view.map' as Key), picto: 'overview' as const, testid: 'move-brokers-view-map' },
    { id: 'table', titre: t('phys.moves.brokers.view.table' as Key), picto: 'configuration' as const, testid: 'move-brokers-view-table' },
  ]);
  const jobLayerList = $derived(jobLayers(progress?.brokers ?? [], job ? perBrokerOf(job) : 5));
  // The map is read once, by the collect, when the view asks for it; no gesture on it.
  let clusterMap = $state.raw<ClusterMap | null>(null);
  $effect(() => {
    const [c, on] = [cluster, brokersView === 'map'];
    if (!on) return;
    const ctrl = new AbortController();
    api.map(c, undefined, ctrl.signal).then((m) => (clusterMap = m), () => {});
    return () => ctrl.abort();
  });
  const flow = $derived(pairs && pairs !== 'failed' ? moveFlow(pairs.pairs) : null);
  // The cluster has not been read for a while: the figures are the last it gave, and the job has stopped itself (the engine's rule).
  const STALE_MS = 5 * 60_000;
  const silent = $derived(progress?.capture_at !== undefined && job && jobActive(job) && Date.now() - progress.capture_at > STALE_MS ? progress.capture_at : undefined);
  // The state of the screen and its advice, from the list already read: what runs, what is paused, what does not move, the cap of the running job, a silent cluster.
  const etat = $derived.by(() => {
    if (!jobs) return undefined;
    const active = jobs.filter(jobActive);
    const live = active.find((j) => j.state !== 'paused' && j.kind !== 'placement.leaders' && j.rate > 0);
    return movesState(
      {
        running: active.length,
        paused: active.filter((j) => j.state === 'paused').length,
        capped: live ? throttle(live.rate) : undefined,
        stalled: active.filter((j) => j.eta?.state === 'stalled').length,
        mute: silent !== undefined,
      },
      (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)),
    );
  });
  // The strip of indicators, from the same list: what is left to do, how fast, until when, under which cap. Each is a link to where it is explained.
  // The bar of the share is drawn in line with the tokens of the charter: the brick takes a snippet without a parameter.
  const gauge = (id: string, part: number) =>
    createRawSnippet(() => ({
      render: () =>
        `<span role="img" aria-label="${Math.round(part * 100)} %" data-testid="moves-ind-${id}-gauge" data-part="${Math.round(part * 100)}" style="display:inline-block;flex:none;align-self:center;width:calc(var(--s5) * 2);height:var(--s1);border-radius:var(--r1);background:var(--border);overflow:hidden"><i style="display:block;height:100%;width:${Math.round(part * 100)}%;background:var(--accent)"></i></span>`,
    }));
  const band = $derived.by<Indicateur[]>(() => {
    if (!jobs) return [];
    const f = jobIndicators(
      jobs,
      (key, params, n) => (n === undefined ? t(key as Key, params) : tnk(key, n, params)),
      { count: num, bytes, rate: throttle, clock: timeOfDay },
    );
    const screen = `${base}/moves`;
    const at = f.focus === undefined ? undefined : String(f.focus);
    const hrefs: Record<string, string> = {
      left: keep(screen, { job: at, view: 'list', state: 'pending' }),
      cap: `${keep(screen, { job: at })}#moves-outside`,
    };
    return f.indicators.map((i) => ({
      id: i.id,
      valeur: i.valeur,
      libelle: i.libelle,
      niveau: i.niveau,
      detail: i.detail,
      bulle: i.bulle,
      suite: i.part === undefined ? undefined : gauge(i.id, i.part),
      href: hrefs[i.id] ?? keep(screen, { job: at }),
      testid: `moves-ind-${i.id}`,
    }));
  });
  const same = $derived(commonTarget(moving));
  const full = $derived(job ? jobTitle(job.kind, job.target, job.request) : '');

  async function command(what: 'pause' | 'resume' | 'cancel') {
    if (!job) return;
    busy = true;
    failure = '';
    try {
      await api.moveCommand(cluster, job.id, what);
    } catch (e) {
      failure = errorText(e);
    }
    asking = busy = false;
    poll.reload();
  }

  async function applyRate(e: SubmitEvent) {
    e.preventDefault();
    if (!job || !(wantedRate > 0)) return;
    busy = true;
    failure = '';
    try {
      await api.moveRate(cluster, job.id, toRate(wantedRate));
      typed = null;
    } catch (err) {
      failure = errorText(err);
    }
    busy = false;
    poll.reload();
  }

  async function applyPer() {
    if (!job || chosenPer === null || chosenPer === perBrokerOf(job)) return;
    busy = true;
    failure = '';
    try {
      await api.moveConcurrency(cluster, job.id, chosenPer);
      chosenPer = null;
    } catch (err) {
      failure = err instanceof ApiError && err.code === 'move_state' ? t('move.conc.refused') : errorText(err);
    }
    busy = false;
    poll.reload();
  }

  // The partitions of the job shown, all of them, at the filter of the screen.
  function exportJob(format: Format, when: number) {
    const [id, state, error] = [job!.id, filter, reason];
    return listJob({
      cluster,
      view: 'moves',
      at: when,
      filters: { job: id, state },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => {
        const d = await api.moveJob(cluster, id, { state, error, limit: EXPORT_PAGE, offset: from }, signal);
        const total = state ? (d.job.counts[state] ?? 0) : sum(d.job.counts);
        // The words of the error go next to it, on the lines that have one only.
        const said = (it: MoveItem) => (it.error ? { error_text: itemErrorText(it.error) } : {});
        return { items: d.items.map((it) => ({ ...it, before: it.before.join(' '), after: it.after.join(' '), ...said(it) })), total };
      }),
    });
  }
  const itemError = (e: string) => itemTold(e).phrase;
  // `counts` holds the failed elections but not the done ones: read alone, a job of elections that succeeded would look like a total failure.
  const withElections = (j: MoveJob) => ({ ...j.counts, done: (j.counts.done ?? 0) + (j.elections?.done ?? 0) });
  const lastError = (msg: string) => codedOf(msg)?.code ? pauseReason(msg) : msg;
  const originOf = (msg: string) => { const c = codedOf(msg); return c ? originalOf(c) : undefined; };
  const to = (id: number) => keep(`${base}/moves`, { job: String(id) });
  // The jobs block (v34 P4a r7): the table the timeline is the office, `as=table` asks for the table. The timeline looks at the period of `at` and `win` of the address.
  const OFFICE: 'table' | 'timeline' = 'timeline';
  const asTimeline = $derived((router.query.get('as') ?? OFFICE) === 'timeline');
  const views = $derived([
    { id: 'timeline', titre: t('phys.moves.tl.view.timeline' as Key), picto: 'events' as const, testid: 'moves-view-timeline' },
    { id: 'table', titre: t('phys.moves.tl.view.table' as Key), picto: 'configuration' as const, testid: 'moves-view-table' },
  ]);
  const period = $derived.by<[number, number]>(() => {
    void jobs;
    const end = router.num('at') ?? Date.now();
    return [end - windowMs(router.query.get('win')), end];
  });
  const timeline = $derived(jobsTimeline(jobs ?? [], period[0], period[1]));
  const timelineTo = (id: number) => keep(`${base}/moves`, { job: String(id) });
  // The five gestures are in the bar in every state: the only place a reassignment starts from. None for a reader; closed, with their reason, when the cluster is.
  const GESTURES: { id: Which; testid: string; icone: string }[] = [
    { id: 'rebalance', testid: 'move-new-button', icone: 'move' },
    { id: 'drain', testid: 'move-start-drain', icone: 'move' },
    { id: 'move', testid: 'move-start-move', icone: 'move' },
    { id: 'replication', testid: 'move-start-replication', icone: 'move' },
    { id: 'leaders', testid: 'move-start-leaders', icone: 'move' },
  ];
  const entry = $derived<ActionItem[]>(
    closed(cluster, undefined) === 'reader'
      ? []
      : GESTURES.map((g) => ({
          id: `new-${g.id}`,
          libelle: t(`move.start.${g.id}` as Key),
          court: t(`move.start.${g.id}.short` as Key),
          presse: creating === g.id,
          ferme: canAct ? undefined : t('move.new.closed'),
          onclick: () => (creating = creating === g.id ? null : g.id),
          testid: g.testid,
          icone: g.icone,
        })),
  );
</script>

{#snippet orig(msg: string)}
  {@const o = originOf(msg)}
  {#if o}<details class="orig" data-testid="move-orig"><summary>{t('refusal.original')}</summary><pre>{o}</pre></details>{/if}
{/snippet}

{#snippet bar(of: Partial<Record<MoveItemState, number>>)}
  {@const total = sum(of)}
  <span class="bar" aria-hidden="true">
    {#each states as s (s)}
      {#if of[s]}<i class={s} style:width={`${((of[s] ?? 0) / total) * 100}%`}></i>{/if}
    {/each}
  </span>
{/snippet}

<!-- A job has its actions in its own block; the entry and the export are in the bar of the header. -->
{#snippet acts()}
  <ActionBar items={entry}>
    {#if job}
      <ExportButton {cluster} view="moves" title={t('export.title.moves')} at={undefined} filters={{ job: job.id, state: filter }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.moves')} />
    {/if}
  </ActionBar>
{/snippet}

{#snippet sheet()}
  {#if job}
    <JobSheet
      {job}
      {cluster}
      {progress}
      {reorders}
      {silent}
      {canAct}
      {drained}
      {scope}
      {orig}
      {bar}
      {sum}
      {withElections}
      {canCancel}
      {stoppable}
      {busy}
      {asking}
      {undoing}
      {retrying}
      {failure}
      oncommand={command}
      onask={(v) => (asking = v)}
      onundo={() => (undoing = !undoing)}
      onretry={() => (retrying = !retrying)}
      {typed}
      {chosenPer}
      ontype={(v) => (typed = v)}
      onrate={applyRate}
      onpick={(n) => (chosenPer = n)}
      onper={applyPer}
    />
  {/if}
{/snippet}

{#snippet outsidePanel()}
  {@const running = jobs?.find(jobActive)}
  <div id="moves-outside"><MovesOutside {cluster} seed={seeded} activeJob={running?.id} activeHref={running ? `/c/${cluster}/moves?job=${running.id}` : undefined} /></div>
{/snippet}

{#snippet jobsBlock()}
  <section class="panel zone" aria-label={t('phys.moves.tl.title' as Key)} data-testid="moves-jobs" data-view={asTimeline ? 'timeline' : 'table'}>
    <header>
      <h2>{t('phys.moves.tl.title' as Key)}</h2>
      <span class="spacer"></span>
      <ViewSwitch items={views} valeur={asTimeline ? 'timeline' : 'table'} onchange={(v) => router.set({ as: v === OFFICE ? null : v })} />
    </header>
    {#if asTimeline && jobs && router.num('at') !== undefined}
      <p class="muted small" data-testid="moves-at-note">{t('move.tl.at', { time: dateTime(period[1]) })}</p>
    {/if}
    {#if asTimeline && jobs}
      <JobsTimeline timeline={timeline} from={period[0]} to={period[1]} shown={job?.id} href={timelineTo} beforeHref={keep(`${base}/moves`, { job: job ? String(job.id) : undefined, as: 'table' })} />
    {:else if jobs}
      <table class="data dense" data-testid="moves-list">
        <thead>
          <tr>
            <th>{t('journal.what')}</th>
            <th>{t('col.state')}</th>
            <th>{t('col.partitions')}</th>
            <th>{t('journal.who')}</th>
            <th>{t('journal.when')}</th>
          </tr>
        </thead>
        <tbody>
          {#each jobs as j (j.id)}
            <tr class:open={j.id === job?.id} data-testid={`move-row-${j.id}`} data-state={j.state}>
              <td><a href={to(j.id)}>{jobTitle(j.kind, j.target, j.request)}</a></td>
              <td><span class="pill {j.state}">{t(`move.state.${j.state}` as Key)}</span></td>
              <td class="progress">{@render bar(withElections(j))}<span>{t('move.of', { done: num(withElections(j).done ?? 0), total: num(sum(withElections(j))) })}</span></td>
              <td>{j.actor}</td>
              <td class="when">{dateTime(j.created)}</td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </section>
{/snippet}

<Screen id={screenId} {fil} {etat} actions={entry.length || job ? acts : undefined} droite={job ? sheet : undefined}>
{@render banners?.()}
{#if jobs}<Indicators items={band} testid="moves-indicators" />{/if}

{#if creating && canAct}
  {#key creating}<section class="panel zone"><NewMove {cluster} start={creating} onclose={() => (creating = null)} /></section>{/key}
{/if}

{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="move-unknown">{t('move.unknown', { id: wanted ?? '' })}</div>
{:else if poll.status === 'failed' && !jobs}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !jobs}
  <p class="muted loading">{t('common.loading')}</p>
{:else if !job}
  <section class="panel zone">
    <p class="muted none" data-testid="moves-empty">{t('move.empty')}</p>
    {#if closed(cluster, undefined) === 'reader'}
      <p class="muted small" data-testid="move-new-reader"><Icon name="lock" size={14} /> {t('move.new.reader')}</p>
    {:else if !canAct}
      <p class="muted small" data-testid="move-new-closed">{t('move.new.closed')}</p>
    {/if}
  </section>
{:else}
  {@render jobsBlock()}
  <section class="panel zone current" aria-label={jobTitle(job.kind, job.target, job.request)} data-testid="move-job" data-job={job.id} data-state={job.state}>
    <header>
      <h2 title={full}>{middle(full)}</h2>
      <span class="spacer"></span>
    </header>

    {#if undoing}
      {#key job.id}
        <PlacementAction {cluster} kind="undo" job={job.id} onclose={() => (undoing = false)} />
      {/key}
    {/if}

    {#if retrying}
      {#key job.id}
        <PlacementAction {cluster} kind="retry" job={job.id} jobRate={job.rate} onclose={() => (retrying = false)} />
      {/key}
    {/if}

    {#if next && job.request}
      <div bind:this={nextForm}>
        {#key job.id}
          <PlacementAction {cluster} kind="rebalance" initial={{ kind: 'placement.rebalance', ...job.request }} onclose={() => (next = false)} />
        {/key}
      </div>
    {/if}

    {#if paused && progress?.pause}
      <MovePause
        {job}
        pause={progress.pause}
        {canAct}
        {busy}
        onresume={() => command('resume')}
        topicHref={(name) => keep(`${base}/t/${enc(name)}`)}
        brokerHref={(id) => keep(`${base}/b/${id}`)}
        problemHref={keep(base, { focus: 'under_min_isr' })}
      />
    {/if}

    {#if !reorders}
      <div class="atelier">
      <div class="bytes" data-testid="move-bytes-block">
        {#if progress}<p class="span muted small">{t('move.bytes.span')} <Info text={t('move.bytes.spanHelp')} /></p>{/if}
        <MoveBand {job} {progress} {same} />
        {#if progress}<MoveCurve {job} {progress} />{/if}
      </div>
      {#if progress && jobActive(job)}
        <section class="brokers-block" data-testid="move-brokers-block" data-view={brokersView}>
          <div class="brokers-head">
            <span class="spacer"></span>
            <ViewSwitch items={brokerViews} valeur={brokersView} onchange={(v) => router.set({ brokers: v === BROKERS_OFFICE ? null : v })} />
          </div>
          {#if brokersView === 'map'}
            {#if silent !== undefined}<p class="muted small" data-testid="move-brokers-stale">{t('move.brokers.stale', { time: dateTime(silent) })}</p>{/if}
            {#if clusterMap}
              <ClusterMapView map={clusterMap} {base} link={(path) => keep(path)} changed={new Set()} generation={0} onsim={() => {}} layers={jobLayerList} layerId={jobLayerIdOf(router.query.get('layer'))} />
            {:else}
              <p class="muted loading">{t('common.loading')}</p>
            {/if}
          {:else}
            <MoveBrokers {cluster} {job} {progress} {silent} brokerHref={(id) => keep(`${base}/b/${id}`)} />
          {/if}
        </section>
      {/if}
      </div>
    {/if}
    {#if (summary && !jobActive(job)) || failures.length}
      <JobBilan {job} summary={jobActive(job) ? undefined : summary} {canAct} onnext={() => (next = true)} {failures} picked={reason} pick={(e) => router.set({ state: e ? 'failed' : null, error: e ?? null, offset: null, view: e ? 'list' : router.query.get('view') })} />
    {/if}


    {#if drained}
      {#if job.counts.failed}
        <p class="banner warn" data-testid="move-drained-failed">{t('move.drainedFailed', { id: drained, n: num(job.counts.failed) })}</p>
      {:else if left}
        <p class="banner warn" data-testid="move-drained-left">{tn('move.drainedLeft', left, { id: drained })}</p>
      {:else if left === 0}
        <p class="banner end" data-testid="move-drained"><Icon name="check" size={16} /> <span>{t('move.drained', { id: drained })}</span> <a href={keep(`${base}/b/${drained}`)}>{t('broker.title', { id: drained })}</a></p>
      {/if}
    {/if}
  </section>

  <section class="panel zone" aria-label={t('move.detail')} data-testid="move-parts" data-view={partsView}>
    <header>
      <h2>{partsView === 'flow' ? t('phys.moves.flow.title' as Key) : t('move.detail')}</h2>
      {#if partsView === 'flow'}<Info text={t('phys.moves.flow.help' as Key)} />{/if}
      <span class="spacer"></span>
      <ViewSwitch items={partViews} valeur={partsView} onchange={(v) => router.set({ view: v === PARTS_OFFICE ? null : v })} />
    </header>
    {#if partsView === 'flow'}
      {#if pairs === 'failed'}
        <p class="muted" data-testid="move-flow-failed">{t('phys.moves.flow.failed' as Key)}</p>
      {:else if flow}
        <MoveFlow {flow} dropped={pairs?.dropped ?? 0} {silent} brokerHref={(id) => keep(`${base}/b/${id}`)} />
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    {:else}
    <div data-testid="move-items">
      <div class="row seg filters" role="group" aria-label={t('move.detail')}>
        <button aria-pressed={!filter} onclick={() => router.set({ state: null, error: null, offset: null })} data-testid="move-filter-all">{t('move.filter.all', { n: num(sum(job.counts)) })}</button>
        {#each states as s (s)}
          <button aria-pressed={filter === s} disabled={!job.counts[s]} onclick={() => router.set({ state: s, error: null, offset: null })} data-testid={`move-filter-${s}`}><i class="sw {s}"></i>{t(`move.item.${s}` as Key)} {num(job.counts[s] ?? 0)}</button>
        {/each}
      </div>
    {#if items.length}
      <ol class="items">
        {#each items as it (`${it.topic}/${it.partition}`)}
          <li data-testid="move-item" data-state={it.state}>
            <i class="sw {it.state}"></i>
            <a class="who" href={keep(`${base}/t/${enc(it.topic)}`)}>{it.topic} <span class="muted">{t('placement.partition', { id: it.partition })}</span></a>
            <span class="change"><ReplicaChange from={it.before} to={it.after} /></span>
            <span class="muted size" data-testid="move-item-size">{#if it.state === 'moving' && it.copied !== undefined}{bytes(it.copied)} · {itemPercent(it)} %{:else}{it.bytes ? bytes(it.bytes) : ''}{/if}</span>
            <span class="state">{t(`move.item.${it.state}` as Key)}</span>
            {#if it.error}<span class="error" data-testid="move-item-error">{itemError(it.error)}{@render orig(it.error)}</span>{/if}
          </li>
        {/each}
      </ol>
      {#if count > PAGE}
        <div class="pages">
          <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - PAGE) || null })} data-testid="move-prev">{t('move.prev')}</button>
          <span class="muted" data-testid="move-range">{t('move.range', { from: num(offset + 1), to: num(offset + items.length), total: num(count) })}</span>
          <button disabled={offset + items.length >= count} onclick={() => router.set({ offset: offset + PAGE })} data-testid="move-next">{t('move.next')}</button>
        </div>
      {/if}
    {:else}
      <p class="muted none">{t('move.noItem')}</p>
    {/if}
    </div>
    {/if}
  </section>

{/if}
<!-- Always at the foot of the screen, with or without a job shown. -->
{#if jobs}{@render outsidePanel()}{/if}
</Screen>

<style>
  /* The curve and the brokers side by side when the width allows, the block under the curve when it does not; side by side,
     the map takes the larger share (its racks need the width to read their brokers whole), the curve the smaller. */
  .atelier {
    display: flex;
    flex-wrap: wrap;
    gap: 0 var(--s2);
    align-items: flex-start;
  }
  .atelier > :global(*) {
    flex: 1 1 26rem;
    min-width: 0;
  }
  .atelier > .brokers-block {
    flex: 1.6 1 40rem;
  }
  .bytes {
    margin: 0 0 var(--s2);
  }
  .bytes .span {
    display: flex;
    align-items: center;
    gap: var(--s1);
    margin: 0 0 var(--s1);
  }
  .brokers-head {
    display: flex;
    justify-content: flex-end;
    margin-bottom: var(--s1);
  }
  .brokers-head .spacer {
    flex: 1;
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .none {
    margin: 0;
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
  .pill.running,
  .pill.finishing {
    color: var(--surface);
    border-color: var(--role-moving);
    background: var(--role-moving);
  }
  .pill.paused,
  .pill.cancelling {
    color: var(--warn-ink);
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 12%, transparent);
  }
  .pill.done {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .why {
    margin: 0 0 var(--s1);
    font-size: var(--t2);
  }
  .orig {
    margin-top: var(--s1);
    font-size: var(--t1);
  }
  .orig pre {
    margin: var(--s1) 0 0;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .bar {
    display: flex;
    height: 11px;
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--layer);
    box-shadow: inset 0 0 0 1px var(--tile-border);
  }
  .bar i {
    display: block;
    transition: width 420ms var(--ease);
  }
  .progress {
    min-width: 13rem;
    font-variant-numeric: tabular-nums;
  }
  .progress .bar {
    height: 6px;
    margin-top: var(--s1);
  }
  .progress span:last-child {
    font-size: var(--t1);
    color: var(--muted);
  }
  i.done {
    background: var(--ok);
  }
  i.moving {
    background: var(--role-moving);
  }
  i.failed {
    background: var(--bad);
  }
  i.cancelled {
    background: var(--muted);
  }
  .sw {
    display: inline-block;
    flex: none;
    width: 0.6rem;
    height: 0.6rem;
    margin-right: var(--s1);
    border-radius: var(--r1);
  }
  .sw.pending {
    box-shadow: inset 0 0 0 1px var(--border-strong);
  }
  .end {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s2) 0 0;
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 10%, var(--surface));
    font-weight: 500;
  }
  .current .banner.warn {
    margin: var(--s2) 0 0;
  }
  .filters {
    margin: 0 0 var(--s2);
  }
  /* The filter of the partitions by state: a rail of pressed buttons, drawn as the tabs once were but not a tab bar (the frame has
     the only one). */
  .seg {
    display: inline-flex;
    gap: var(--s1);
    padding: var(--s1);
    border: 1px solid var(--menu-border);
    border-radius: var(--r2);
    background: var(--menu);
  }
  .seg > button {
    display: inline-flex;
    align-items: center;
    padding: 0 var(--s2);
    font-size: var(--t1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    color: var(--menu-ink);
  }
  .seg > button:hover {
    color: var(--text);
    background: var(--glass-hi);
  }
  .seg > button[aria-pressed='true'] {
    background: linear-gradient(135deg, var(--glass-hi), var(--tint));
    border-color: var(--border);
    color: var(--accent);
    box-shadow: var(--shadow);
  }
  .items {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .items li {
    display: grid;
    grid-template-columns: auto minmax(0, 18rem) auto 8rem minmax(0, 1fr);
    align-items: center;
    gap: var(--s1) var(--s2);
    padding: 0;
    font-size: var(--t1);
  }
  .items .sw {
    margin: 0;
  }
  .who {
    overflow: hidden;
    color: var(--text);
    white-space: nowrap;
    text-overflow: ellipsis;
  }
  .size {
    text-align: right;
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .error {
    grid-column: 2 / -1;
    font-size: var(--t1);
    color: var(--bad-ink);
    overflow-wrap: anywhere;
  }
  .pages {
    display: flex;
    align-items: center;
    gap: var(--s2);
    margin-top: var(--s2);
    font-size: var(--t1);
  }
  .pages button {
    padding-block: 0;
    font-size: var(--t1);
  }
  .dense th,
  .dense td {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: middle;
  }
  tr.open td {
    background: var(--row-hover);
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  @media (max-width: 700px) {
    .items li {
      grid-template-columns: auto minmax(0, 1fr);
    }
    .change,
    .size,
    .state {
      grid-column: 2;
      text-align: left;
    }
  }
</style>
