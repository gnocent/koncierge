<script lang="ts">
  // Reassignments: when will it be done, and what holds it? The answer and its figures at the head, the line of choice, then the job or the
  // past ones. A screen read every few seconds while a job has something to do; the job, the axis and the view are in the address. That a
  // broker can be stopped stands on a reading of it, not on the job alone: a topic created in the meantime may have landed there.
  import { untrack, type Snippet } from 'svelte';
  import type { Way } from '../../lib/ways';
  import Screen from '../../components/frame/Screen.svelte';
  import Indicators from '../../components/frame/Indicators.svelte';
  import ChoiceLine from '../../components/frame/ChoiceLine.svelte';
  import ActionBar, { type ActionItem } from '../../components/frame/ActionBar.svelte';
  import ExportButton from '../../components/ExportButton.svelte';
  import ObjectActs from '../../components/ObjectActs.svelte';
  import PhotoButton from '../../components/compose/PhotoButton.svelte';
  import { screenPhoto } from '../../lib/photoObjects';
  import { clusters } from '../../lib/clusters.svelte';
  import MovesOutside from '../../components/moves/MovesOutside.svelte';
  import MovePause from '../../components/moves/MovePause.svelte';
  import NewMove, { type Which } from '../../components/moves/NewMove.svelte';
  import Report from './Report.svelte';
  import PlacementAction from '../../components/PlacementAction.svelte';
  import { brokerOf, closed, errorText, jobActive, jobTitle, toRate } from '../../lib/actions';
  import { api, ApiError, type ActionBody, type BrokerLot, type MoveItem, type MoveItemState, type MoveJob, type MoveProgress, type MoveRow, type MoveScope, type MoveSummary as Summary } from '../../lib/api';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../../lib/export';
  import { dateTime, bytes, num } from '../../lib/format';
  import { t, tn, type Key } from '../../lib/i18n';
  import { middle, perBrokerOf } from '../../lib/moves';
  import { LIVE_MS, Poll } from '../../lib/poll.svelte';
  import { itemErrorText } from '../../lib/refusals';
  import { enc, router } from '../../lib/router.svelte';
  import { preparedPlan } from '../../lib/plan.svelte';
  import JobDetail from './JobDetail.svelte';
  import { windowMs } from '../../components/TimeBand.svelte';
  import type { Outside } from '../../lib/api/outside';
  import type { Etat } from '../../lib/frame.svelte';
  import { asTime, luParam, readAddress, translate, pastPane, type Lu } from './address';
  import Drawing from './Drawing.svelte';
  import Crowd from './Crowd.svelte';
  import Zoom from './Zoom.svelte';
  import Around from '../../components/frame/Around.svelte';
  import { again } from '../../lib/again.svelte';
  import { pageMark } from '../../lib/pageMark';
  import { movesZoom, widened } from '../../lib/zoomOn';
  import MachineDetail from './MachineDetail.svelte';
  import BrokerDetail from './BrokerDetail.svelte';
  import Past from './Past.svelte';
  import Time from './Time.svelte';
  import Table from './Table.svelte';
  import Rest from './Rest.svelte';
  import Outside_ from './Outside.svelte';
  import Leaders from './Leaders.svelte';
  import { lineCount, linesStale, ROWS_MS } from './lines';
  import { busyOf, crowdOf, modelOf } from './model';
  import { answer, idle, type Answer } from './verdict';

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
  const ROWS_MAX = 10_000;
  const states: MoveItemState[] = ['done', 'moving', 'failed', 'cancelled', 'pending'];

  // An old address is translated once, when the screen opens.
  untrack(() => {
    const changes = translate(router.query);
    if (changes) router.set(changes);
  });
  const address = $derived(readAddress(router.query));

  const poll = new Poll();
  let jobs = $state.raw<MoveJob[] | null>(null);
  let job = $state.raw<MoveJob | null>(null);
  let items = $state.raw<MoveItem[]>([]);
  let progress = $state.raw<MoveProgress | undefined>(undefined);
  let summary = $state.raw<Summary | undefined>(undefined);
  let scope = $state.raw<MoveScope | undefined>(undefined);
  let failures = $state.raw<{ error: string; n: number }[]>([]);
  // The partitions of the job shown, all of them in short lines: what the figures are counted from. Read less often than the job.
  let rows = $state.raw<MoveRow[] | null>(null);
  let rowsRead = { job: -1, at: 0, state: '' };
  // The lines were asked and not given: the job stays on the screen without them.
  let rowsUnread = $state(false);
  // The copy by broker, read for the view in time only, with the readings of the same answer.
  let series = $state.raw<{ job: number; progress: MoveProgress } | null>(null);
  // Read while no job is under way: what moves without one (null: it cannot be read), and the brokers against each other for the advice.
  let outside = $state.raw<Outside | null | undefined>(undefined);
  let lot = $state.raw<BrokerLot | null>(null);
  let readAt = $state<number | null>(null);
  let outAt = 0;
  // The choice of what to cancel or remove of what others left, opened by a click.
  let choosing = $state(false);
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
    const [c, id, state, from, every, error, past] = [cluster, wanted, filter, offset, following ? FOLLOW_MS : LIVE_MS, reason, address.axis === 'past'];
    untrack(() =>
      poll.start(async (signal) => {
        const list = await api.moves(c, signal);
        const shown = id ?? (past ? list.find((j) => !jobActive(j)) : (list.find(jobActive) ?? list[0]))?.id;
        const detail = shown === undefined ? null : await api.moveJob(c, shown, { state, error, limit: PAGE, offset: from }, signal);
        const stale = !!detail && linesStale(rowsRead, { id: detail.job.id, state: detail.job.state, active: jobActive(detail.job) }, Date.now());
        const short = shown !== undefined && stale ? await api.moveRows(c, shown, { limit: ROWS_MAX }, signal).catch(() => null) : undefined;
        const resting = !list.some(jobActive);
        // During a job too, what others move is said beside it; less often then.
        const out = resting || Date.now() - outAt >= ROWS_MS ? await api.outside(c, false, signal).catch(() => null) : outside;
        if (out !== outside) outAt = Date.now();
        const brokers = resting && out && !out.move_partitions && !out.moves_unread ? await api.brokerLot(c, 'broker', undefined, signal).catch(() => null) : null;
        const emptied = detail?.job.kind === 'placement.drain' && detail.job.state === 'done' ? brokerOf(detail.job.target) : undefined;
        // The map of the cluster carries the count of replicas of each broker; the detail of one
        // lists every replica it holds (up to a megabyte) for the sake of this single number.
        const map = emptied === undefined ? null : await api.map(c, undefined, signal).catch(() => null);
        if (signal.aborted) return;
        jobs = list;
        readAt = Date.now();
        outside = out;
        lot = brokers;
        if (short !== undefined) rowsUnread = short === null;
        if (short) {
          rows = short.items;
          rowsRead = { job: shown!, at: Date.now(), state: detail!.job.state };
        } else if (shown === undefined) rows = null;
        job = detail?.job ?? null;
        items = detail?.items ?? [];
        progress = detail?.progress;
        summary = detail?.summary;
        scope = detail?.scope;
        failures = detail?.failures ?? [];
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

  // The job is shown as it is now: the links of the boxes, which count what is now, leave the date of the address.
  const now = (path: string, extra?: Record<string, string | undefined>) => keep(path, { ...extra, at: undefined });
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
  const drained = $derived(job?.kind === 'placement.drain' && job.state === 'done' ? brokerOf(job.target) : undefined);
  // A balance of the leaders changes orders only: it copies nothing and has no throttle.
  const reorders = $derived(job?.kind === 'placement.leaders');
  // The cluster has not been read for a while: the figures are the last it gave, and the job has stopped itself (the engine's rule).
  const STALE_MS = 5 * 60_000;
  const silent = $derived(progress?.capture_at !== undefined && job && jobActive(job) && Date.now() - progress.capture_at > STALE_MS ? progress.capture_at : undefined);
  // The job the screen followed while it ran: it stays open when it ends under the eyes of who watches.
  let followed = $state<number>();
  $effect(() => {
    const active = jobs?.find(jobActive);
    if (active) followed = active.id;
  });
  // Asked for by the address, by a filter of its partitions, or followed until now.
  const opened = $derived(wanted !== undefined || !!filter || !!reason || (address.axis !== 'past' && job?.id !== undefined && job.id === followed));
  // What the figures and the drawing are counted from, once the partitions of the job shown are read.
  const listed = $derived(!!job && !!rows && rowsRead.job === job.id);
  // Without the lines the figures of the job and of its brokers still stand.
  const model = $derived(job && (listed || rowsUnread) ? modelOf(listed ? rows! : [], progress, job) : null);
  // The answer at the head: of the job when one is under way or asked for, else of what moves without one.
  const said = $derived.by<Answer | null>(() => {
    const words = { t, tn };
    if (poll.status === 'failed' && jobs) return idle({ words, outside: null, since: readAt, now: Date.now() });
    if (!jobs) return null;
    if (job && (jobActive(job) || opened)) {
      if (!model) return null;
      return answer({ words, job, progress, model, now: Date.now(), silentSince: silent, drained: drained === undefined ? undefined : { broker: Number(drained), left } });
    }
    return outside === undefined ? null : idle({ words, outside, last: job ?? undefined, lot, now: Date.now() });
  });
  // The broker clicked in the drawing, as long as the job shown knows it.
  const picked = $derived.by(() => {
    const lu = address.lu;
    return lu?.kind === 'broker' && model && [...model.receivers, ...model.givers].some((b) => b.broker === lu.id) ? lu.id : null;
  });
  const crowd = $derived(model ? crowdOf(model) : null);
  const pickedHost = $derived((crowd || asTime(router.query)) && address.lu?.kind === 'machine' ? address.lu.host : null);
  // The column opens on the machine that holds the end, until another one is picked.
  const shownHost = $derived(pickedHost ?? (crowd && picked === null && job?.state === 'running' && silent === undefined ? (progress?.slow_host?.host ?? null) : null));
  // In a crowd a receiving broker is shown alone, `broker=`.
  const zoomed = $derived(crowd ? model?.receivers.find((b) => b.broker === router.num('broker')) : undefined);
  // A receiver at the throttle has an advice of its own.
  const advice = $derived.by(() => {
    const r = model?.receivers.find((b) => b.broker === picked);
    return r && busyOf(r) && r.pace === 'capped' && r.rate !== undefined && job && jobActive(job) && !paused && job.state !== 'cancelling' && silent === undefined
      ? tn('movesp.broker.capped', r.partitions, { rate: `${bytes(r.rate)}/s` })
      : said?.advice;
  });
  const etat = $derived<Etat | undefined>(
    said ? { niveau: said.pill.niveau === 'note' ? 'ok' : said.pill.niveau, texte: said.pill.texte, conseils: advice ? [{ texte: '', suite: advised }] : [] } : undefined,
  );
  // A second click shows alone a receiving broker that the drawing of a crowd draws by itself: nowhere else.
  const openable = (): number[] => (partsView === 'flow' && crowd && !crowd.takers && model?.pairs.length ? model.receivers.map((r) => r.broker) : []);
  const gestures = again({
    narrow: (q, lu) => movesZoom(q, lu, openable()),
    widen: (q) => (partsView === 'flow' ? widened(q, ['broker']) : null),
  });
  const pick = (id: number) => gestures.pick(luParam({ kind: 'broker', id })!);
  const pickHost = (host: string) => gestures.pick(luParam({ kind: 'machine', host })!);
  // What their second click does, for the magnifier.
  const nextOf = (id: number, name: string) => gestures.next(luParam({ kind: 'broker', id })!, name);
  const nextHost = (host: string) => gestures.next(luParam({ kind: 'machine', host })!, host);
  // Only a broker that receives has a drawing of its own: one that only gives narrows nothing.
  const takes = (id: number) => !!crowd && !!model?.receivers.some((r) => r.broker === id);
  // Asked for by its name, a receiving broker of a crowd is shown alone at once, as « Back » can undo.
  function find(lu: Lu) {
    const alone = lu.kind === 'broker' && takes(lu.id);
    router.set({ lu: luParam(lu), broker: lu.kind === 'broker' && alone ? lu.id : null }, !alone);
  }
  // The box of the links of a machine speaks of all its brokers, not only those of the job: read from the map.
  let held = $state.raw<{ cluster: string; hosts: Map<string, number[]> } | null>(null);
  // A map that could not be read is asked again: until it is, the machine has no box.
  let mapTries = $state(0);
  $effect(() => {
    const c = cluster;
    void mapTries;
    if (shownHost === null || untrack(() => held?.cluster === c)) return;
    const stop = new AbortController();
    let later: ReturnType<typeof setTimeout>;
    void api.map(c, undefined, stop.signal).then(
      (m) => !stop.signal.aborted && (held = { cluster: c, hosts: new Map(m.racks.flatMap((r) => r.machines).map((h) => [h.name, h.brokers.map((b) => b.id)])) }),
      () => !stop.signal.aborted && (later = setTimeout(() => mapTries++, 10_000)),
    );
    return () => (clearTimeout(later), stop.abort());
  });
  const hostIds = $derived.by(() => {
    if (!model || shownHost === null || held?.cluster !== cluster) return null;
    return held.hosts.get(shownHost) ?? null;
  });
  const figures = $derived(
    (said?.items ?? []).map((i) => (i.id === 'failed' && job ? { ...i, href: keep(`${base}/moves`, { job: String(job.id), view: 'table', state: 'failed' }) } : i)),
  );
  const running = $derived(jobs?.find(jobActive));
  const onPast = $derived(address.axis === 'past' || !running || (!!job && !jobActive(job)));
  const jobTime = $derived(!reorders && asTime(router.query) && (!onPast || opened));
  const pane = $derived(onPast && !jobTime ? pastPane(address.view, opened) : 'job');
  // A balance of the leaders copies nothing: its partitions stay a list, and it has no copy in time.
  const partsView = $derived(jobTime ? 'time' : reorders || address.view === 'table' ? 'list' : 'flow');

  const SERIES_MS = 30_000;
  const seriesPoll = new Poll();
  $effect(() => {
    const [c, id] = [cluster, jobTime ? job?.id : undefined];
    if (id === undefined) return;
    untrack(() =>
      seriesPoll.start(async (signal) => {
        const d = await api.moveJob(c, id, { limit: 1, offset: 0, series: 1 }, signal);
        if (!signal.aborted && d.progress) series = { job: id, progress: d.progress };
      }, true, SERIES_MS),
    );
    return () => seriesPoll.stop();
  });
  const timed = $derived(job && progress && series?.job === job.id ? { ...progress, samples: series.progress.samples, series: series.progress.series } : null);
  const axes = $derived.by(() => {
    const other = !running && outside && !outside.moves_unread ? (outside.move_partitions > 0 ? t('movesp.axis.running') : outside.brokers.length || outside.throttle_topics ? t('movesp.kept.title') : null) : null;
    const done = jobs?.filter((j) => !jobActive(j)).length ?? 0;
    return [
      ...(other ? [{ value: 'running', text: other, testid: 'moves-axis-running' }] : []),
      ...(running ? [{ value: 'running', text: t('movesp.axis.running'), tag: '1', testid: 'moves-axis-running' }] : []),
      ...(done ? [{ value: 'past', text: t('movesp.axis.past'), tag: num(done), testid: 'moves-axis-past' }] : []),
    ];
  });

  // Nothing of Koncierge under way and no job asked for: what others left takes the screen.
  const kept = $derived(!!outside && (outside.throttle_topics > 0 || outside.brokers.length > 0));
  const away = $derived(!running && wanted === undefined && address.axis !== 'past' && !!outside && !outside.moves_unread ? (outside.move_partitions > 0 ? 'moves' : kept ? 'throttle' : null) : null);
  const beside = $derived(!!running && !!outside && (outside.move_partitions > 0 || kept));
  const choose = () => (choosing = true);

  // Nothing moves and nothing was ever asked: one card says it, over the whole height, with the way to start.
  const bare = $derived(!!jobs && !job && !away && poll.status !== 'failed' && poll.status !== 'notfound' && !!outside && !outside.moves_unread);
  let noteHost = $state<HTMLElement>();
  // Dated by the reading, never by the moment of the click.
  const takePhoto = () => screenPhoto(cluster, '', t('tab.moves'), readAt!, said!.verdict, figures);
  const full = $derived(job ? jobTitle(job.kind, job.target, job.request) : '');
  // What the card of the job has to say beyond the head and the column; with nothing, it is not drawn.
  const told = $derived(!!job && (undoing || retrying || (next && !!job.request)));
  const drawn = $derived(partsView === 'time' || (partsView === 'flow' && !!model?.pairs.length));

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

  // The broker the rows are kept to: the one chosen, else the one the drawing showed alone.
  const ofBroker = $derived(address.lu?.kind === 'broker' ? address.lu.id : zoomed?.broker);

  // The partitions of the job shown, all of them, at the filter of the screen.
  function exportJob(format: Format, when: number) {
    const [id, state, error, broker] = [job!.id, filter, reason, address.view === 'table' ? ofBroker : undefined];
    return listJob({
      cluster,
      view: 'moves',
      at: when,
      filters: { job: id, state, error, broker },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => {
        const d = await api.moveJob(cluster, id, { state, error, limit: EXPORT_PAGE, offset: from, broker }, signal);
        const total = lineCount(d.job.counts, state, error, d.failures);
        // The words of the error go next to it, on the lines that have one only.
        const said = (it: MoveItem) => (it.error ? { error_text: itemErrorText(it.error) } : {});
        return { items: d.items.map((it) => ({ ...it, before: it.before.join(' '), after: it.after.join(' '), ...said(it) })), total };
      }),
    });
  }
  const jobHref = (id: number) => keep(`${base}/moves`, { job: String(id) });
  // The past jobs keep to a period only when the address asks for one.
  const period = $derived.by<[number, number] | undefined>(() => {
    void jobs;
    if (!router.query.has('win') && router.num('at') === undefined) return undefined;
    const end = router.num('at') ?? Date.now();
    return [end - windowMs(router.query.get('win')), end];
  });
  // The five gestures are in the bar in every state: the only place a reassignment starts from. None for a reader; closed, with their reason, when the cluster is.
  const GESTURES: { id: Which; testid: string; icone: string }[] = [
    { id: 'rebalance', testid: 'move-new-button', icone: 'balance' },
    { id: 'drain', testid: 'move-start-drain', icone: 'out' },
    { id: 'move', testid: 'move-start-move', icone: 'move' },
    { id: 'replication', testid: 'move-start-replication', icone: 'copy' },
    { id: 'leaders', testid: 'move-start-leaders', icone: 'crown' },
  ];
  const entry = $derived<ActionItem[]>(
    closed(cluster, undefined) === 'reader'
      ? []
      : GESTURES.map((g) => ({
          id: `new-${g.id}`,
          libelle: t(`move.start.${g.id}` as Key),
          court: t(`move.start.${g.id}.short` as Key),
          presse: creating === g.id,
          ferme: !canAct ? t('move.new.closed') : running ? t('movesp.shut.job') : outside?.move_partitions && g.id !== 'leaders' ? t('movesp.shut.outside') : undefined,
          onclick: () => (creating = creating === g.id ? null : g.id),
          testid: g.testid,
          icone: g.icone,
        })),
  );
  const ways = $derived<Way[]>([
    { href: keep(base), testid: 'moves-physical', title: t('flow.viewHelp') },
    // A job over that is opened has its own view in time: the jobs in time are one link away.
    ...(onPast && opened && !away ? [{ href: keep(`${base}/moves`, { job: undefined, by: 'past' }), name: t('movesp.time.back'), testid: 'moves-past-all' }] : []),
  ]);
</script>

<!-- A job has its actions in its own block; the entry is in the bar of the header, the photo, the note and the export at the foot of the column. -->
{#snippet acts()}
  <ActionBar items={entry} />
{/snippet}

<!-- The advice, the brokers it names set apart. -->
{#snippet advised()}
  <span data-testid="moves-advice">{#each (advice ?? '').split(progress?.slow_host ? new RegExp(`(broker \\d+|${progress.slow_host.host.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')})`) : /(broker \d+)/) as part, i (i)}{#if i % 2}<strong>{part}</strong>{:else}{part}{/if}{/each}</span>
{/snippet}


{#snippet foot()}
  {#if said && readAt}<PhotoButton photo={takePhoto} title={clusters.byId(cluster)?.name ?? cluster} object={{ cluster, name: cluster }} testid="moves-photo" />{/if}
  <ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} host={noteHost} />
  {#if job}
    <ExportButton {cluster} view="moves" title={t('export.title.moves')} at={undefined} filters={{ job: job.id, state: filter, error: reason, broker: address.view === 'table' ? ofBroker : undefined }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.moves')} />
  {/if}
{/snippet}

{#snippet pauseDetail()}
  {#if job && progress?.pause}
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
{/snippet}

{#snippet report()}
  {#if job}
    <Report {job} {summary} {canAct} onnext={() => (next = true)} {failures} picked={reason} pick={(e) => router.set({ state: e ? 'failed' : null, error: e ?? null, offset: null, view: e ? 'table' : router.query.get('view') })} {drained} {left} brokerHref={(id) => keep(`${base}/b/${id}`)} />
  {/if}
{/snippet}

{#snippet sheet()}
  {#if away === 'moves' && outside}
    <Outside_ part="side" failedSince={poll.status === 'failed' ? readAt : null} {cluster} {base} {keep} {outside} canAct={canAct} onchoose={choose} />
  {:else if away === 'throttle'}
    <Rest part="side" {cluster} {keep} {base} {outside} failedSince={poll.status === 'failed' ? readAt : null} onchoose={choose} />
  {:else if job && model && picked !== null}
    {@const taker = crowd ? model.receivers.find((r) => r.broker === picked) : undefined}
    <BrokerDetail id={picked} {model} perBroker={perBrokerOf(job)} stopped={paused || job.state === 'cancelling' || silent !== undefined} back={jobHref(job.id)} topicHref={(name) => keep(`${base}/t/${enc(name)}`, { tab: 'partitions' })} machine={taker ? keep(`${base}/m/${enc(taker.host)}`) : undefined} alone={zoomed?.broker === picked} />
    <Around {cluster} target={{ kind: 'broker', ids: [picked] }} keep={now} at={undefined} testids={{ selfTestid: 'move-broker-open' }} />
  {:else if job}
    {#if model && shownHost !== null}
      <MachineDetail host={shownHost} {model} drawn={!crowd?.takers} netHref={(id) => keep(`${base}/b/${id}`)} brokerHref={(id) => keep(`${base}/moves`, { job: String(job!.id), lu: luParam({ kind: 'broker', id })!, broker: takes(id) ? String(id) : undefined })} back={pickedHost === null ? undefined : jobHref(job.id)} />
    {/if}
    {#if reorders}<Leaders side leaders={progress?.leaders} />{/if}
    <JobDetail
      {job}
      {cluster}
      {reorders}
      {silent}
      {drained}
      {scope}
      failed={model ? rows?.find((r) => r.state === 'failed') : undefined}
      failedHref={keep(`${base}/moves`, { job: String(job.id), view: 'table', state: 'failed' })}
      {canAct}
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
      faster={progress?.faster}
      {typed}
      {chosenPer}
      ontype={(v) => (typed = v)}
      onrate={applyRate}
      onpick={(n) => (chosenPer = n)}
      onper={applyPer}
      pause={paused && progress?.pause ? pauseDetail : undefined}
      {report}
      {progress}
    />
    {#if shownHost !== null && hostIds}
      <Around {cluster} target={{ kind: 'machine', name: shownHost, ids: hostIds }} keep={now} at={undefined} testids={{ selfTestid: 'move-machine-open' }} />
    {/if}
  {/if}
{/snippet}

{#snippet outsidePanel()}
  {@const running = jobs?.find(jobActive)}
  <!-- Opened to tick its lists, it is as long as them: the screen scrolls, or their button stays under the foot of the page. -->
  <div id="moves-outside" use:pageMark={choosing || !!seeded ? 'gesture' : false}><MovesOutside {cluster} seed={seeded} activeJob={running?.id} activeHref={running ? `/c/${cluster}/moves?job=${running.id}` : undefined} /></div>
{/snippet}

{#snippet jobsBlock()}
  <section class="panel zone jobs" aria-label={t('movesp.pastJobs')} data-testid="moves-jobs" data-view={pane === 'table' ? 'table' : 'timeline'}>
    {#if jobs}
      <Past {jobs} shown={job?.id} table={pane === 'table'} {period} href={jobHref} allHref={keep(`${base}/moves`, { job: undefined, by: 'past', view: 'table' })} />
    {/if}
  </section>
{/snippet}

<svelte:window onkeydown={gestures.escape} />

<Screen id={screenId} tient={drawn || (partsView === 'list' && address.view === 'table' && !!job) || bare || (onPast && !!job && !away)} {fil} {etat} pied={foot} voies={ways} conseilsEnTete actions={entry.length ? acts : undefined} droite={job || away ? sheet : undefined} droiteSansTitre={picked !== null}>
{@render banners?.()}
<div class="note-host" bind:this={noteHost} data-testid="note-host"></div>
{#if said && !bare}
  <Indicators testid="moves-indicators" verdict={said.verdict} items={figures} />
{/if}
{#if jobs && (job || (away && axes.length > 1))}
  <ChoiceLine
    name="moves-by"
    question={t(running ? 'movesp.jobs' : 'movesp.pastJobs')}
    {axes}
    axe={onPast && !away ? 'past' : 'running'}
    onaxe={(v) => router.set({ by: v === 'past' ? 'past' : null, job: null, lu: null, broker: null, state: null, error: null, offset: null, as: null }, false)}
    vues={away ? [] : [
      ...(!onPast || opened ? [{ forme: 'drawing' as const, id: 'draw', testid: 'moves-view-draw' }] : []),
      ...(job && !reorders && (!onPast || opened) ? [{ forme: 'time' as const, id: 'time', testid: 'moves-view-time' }] : []),
      ...(onPast && (!opened || reorders) ? [{ forme: 'time' as const, id: opened ? 'jobs' : 'draw', testid: 'moves-view-timeline' }] : []),
      { forme: 'table', id: 'table', testid: 'moves-view-table' },
    ]}
    vue={jobTime ? 'time' : address.view === 'table' ? 'table' : onPast && opened && address.view === 'time' ? 'jobs' : 'draw'}
    onvue={(id) => router.set({ view: id === 'draw' || id === 'time' ? null : id === 'jobs' ? 'time' : id, as: id === 'time' ? 'time' : null }, false)}
  />
{/if}

{#if creating && canAct}
  {#key creating}<section class="panel zone"><NewMove {cluster} start={creating} onclose={() => (creating = null)} /></section>{/key}
{/if}

<!-- Out of the panes: the buttons that ask for these forms are in the column, which the past jobs and the table show too. -->
{#if told && job}
<section class="panel zone current" aria-label={full} data-testid="move-job" data-job={job.id} data-state={job.state}>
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
</section>
{/if}

{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="move-unknown">{t('move.unknown', { id: wanted ?? '' })}</div>
{:else if poll.status === 'failed' && !jobs}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !jobs}
  <p class="muted loading">{t('common.loading')}</p>
{:else if away === 'moves' && outside}
  <Outside_ part="main" failedSince={poll.status === 'failed' ? readAt : null} {cluster} {base} {keep} {outside} {canAct} onchoose={choose} />
{:else if away === 'throttle'}
  <Rest part="throttle" {cluster} {keep} {base} {outside} {lot} failedSince={poll.status === 'failed' ? readAt : null} />
{:else if !job}
  <Rest part="empty" {cluster} {keep} {base} onstart={() => (creating = 'rebalance')} />
{:else}
  {#if beside && outside}<Outside_ part="beside" failedSince={poll.status === 'failed' ? readAt : null} {cluster} {base} {keep} {outside} {canAct} onchoose={choose} />{/if}
  {#if pane !== 'job'}
  {@render jobsBlock()}
  {:else}
  <!-- With no card above, the job is this one. -->
  <div class="job" data-testid={told ? undefined : 'move-job'} data-job={told ? undefined : job.id} data-state={told ? undefined : job.state}>
  {#if !told}<h2 class="unseen" title={full}>{middle(full)}</h2>{/if}
  <!-- A click in the empty of a drawing closes the detail; the list keeps its filter. -->
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <section class="panel zone parts" aria-label={t('move.detail')} data-testid="move-parts" data-view={partsView} onclick={partsView === 'list' ? undefined : gestures.outside}>
    {#if rowsUnread && !listed && partsView !== 'time'}
      <p class="muted" data-testid="moves-rows-unread">{t('movesp.time.rowsUnread')} <button type="button" class="link" onclick={() => poll.reload()}>{t('movesp.time.retry')}</button></p>
    {/if}
    {#if partsView === 'time'}
      {#if job && model && timed}
        <Time {job} progress={timed} racks={model.racks} {silent} {picked} {pickedHost} {nextOf} {nextHost} onpick={pick} onhost={pickHost} />
      {:else}
        <p class="muted loading">{t('common.loading')}</p>
      {/if}
    {:else if partsView === 'flow'}
      {#if !model}
        <p class="muted loading">{t('common.loading')}</p>
      {:else if model.pairs.length && zoomed}
        <Zoom {job} {model} receiver={zoomed} {silent} onfind={find} onclose={() => router.set({ lu: null, broker: null }, false)} />
      {:else if model.pairs.length && crowd}
        <Crowd {job} {model} {crowd} {progress} {silent} {picked} {pickedHost} state={filter} onpick={pick} onhost={pickHost} onstate={(v) => router.set({ state: v, error: null, offset: null })} onfind={find} {nextOf} {nextHost} />
      {:else if model.pairs.length}
        <Drawing {job} {model} {progress} {silent} {picked} {nextOf} onpick={pick} />
      {:else if listed}
        <p class="muted" data-testid="move-flow-empty">{t('phys.moves.flow.none')}</p>
      {/if}
    {:else if reorders && address.view !== 'table' && !filter}
      <Leaders {items} total={sum(job.counts)} allHref={keep(`${base}/moves`, { job: String(job.id), view: 'table' })} topicHref={(name) => keep(`${base}/t/${enc(name)}`)} />
    {:else}
      <Table {cluster} {job} {items} {progress} {failures} perBroker={perBrokerOf(job)} brokerHref={(id) => keep(`${base}/b/${id}`)} broker={address.view === 'table' ? ofBroker : undefined} {filter} {reason} {offset} page={PAGE} topicHref={(name) => keep(`${base}/t/${enc(name)}`)} />
    {/if}
  </section>
  </div>
  {/if}

{/if}
<!-- Always at the foot of the screen, with or without a job shown. -->
<!-- A reading of what moves without a job that failed is said by the panel, never taken for nothing outside. -->
{#if jobs && (choosing || seeded || outside === null)}{@render outsidePanel()}{/if}
</Screen>

<style>
  /* Empty, the host of the note would still take a gap of the column and push the figures down. */
  .note-host:empty {
    display: none;
  }
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
    min-width: 0;
  }
  .job,
  .parts {
    display: flex;
    flex-direction: column;
  }
  /* A line said in place of the drawing starts where the table does. */
  .parts > p {
    margin-top: 0;
  }
  .job > .parts {
    flex: 1;
    min-height: 0;
    overflow: auto;
  }
  /* The jobs over take what is left of the screen and scroll in their card. */
  :global(.screen.tient .contenu > [data-testid='moves-jobs']) {
    flex: 1 !important;
    min-height: 0;
    overflow: auto;
  }
  /* Under a drawing, what moves outside takes its own height only: the drawing has the rest. */
  :global(.screen.tient .contenu) > .job {
    flex: 1 !important;
    min-height: 0;
  }
  /* The rows of the table scroll under their head, the filters above them stay. */
  :global(.screen.tient .parts > [data-testid='move-items']) {
    display: flex;
    flex-direction: column;
    min-height: 0;
  }
  :global(.screen.tient .parts > [data-testid='move-items'] > *) {
    flex: none;
  }
  :global(.screen.tient .parts > [data-testid='move-items'] > [data-table]) {
    flex: 0 1 auto;
    min-height: 0;
  }
  :global(.screen.tient .contenu > #moves-outside) {
    flex: none !important;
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
  /* The name of the job is drawn in the drawing: this heading is for who reads the page without seeing it. */
  .unseen {
    position: absolute;
    width: 1px;
    height: 1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
  }
  .current h2 {
    font-size: var(--t3);
  }
</style>
