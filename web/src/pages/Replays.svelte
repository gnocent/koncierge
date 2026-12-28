<script lang="ts">
  // The replays of messages of a cluster: a range of a topic produced again on a
  // topic, in the background. The one running comes first, or the last one: how far
  // it went, in messages, bytes and partitions, its state and why, what can be done
  // about it, and its partitions a page at a time. It is read every second or two
  // while a job has something to do. The job is in the address, like its page. After
  // a stop, a job resumes from the last offset Kafka acknowledged, and the screen
  // says that the lot in flight may then be produced twice.
  import { menuOuvert } from '../lib/menu';
  import { escapes } from '../lib/zoomOn';
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import ReplayStart from '../components/exploitation/ReplayStart.svelte';
  import Side from '../components/replays/Side.svelte';
  import Current from '../components/replays/Current.svelte';
  import Past from '../components/replays/Past.svelte';
  import PastSide from '../components/replays/PastSide.svelte';
  import Card from '../components/frame/Card.svelte';
  import ChoiceLine from '../components/frame/ChoiceLine.svelte';
  import DrawDefs from '../components/group/draw/DrawDefs.svelte';
  import Sign from '../components/group/draw/Sign.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators from '../components/frame/Indicators.svelte';
  import Icon from '../components/Icon.svelte';
  import Empty from '../components/frame/Empty.svelte';
  import ObjectActs from '../components/ObjectActs.svelte';
  import { screenPhoto } from '../lib/photoObjects';
  import { closed, errorText, type StartShut, replayActive, replayReason, replayTarget } from '../lib/actions';
  import { clusters } from '../lib/clusters.svelte';
  import { api, type ReplayItem, type ReplayJob } from '../lib/api';
  import type { ReplayDetail } from '../lib/api/actions';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { bytes, dateTime, num } from '../lib/format';
  import type { Etat } from '../lib/frame.svelte';
  import { t, tn, type Key } from '../lib/i18n';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { when } from '../lib/groupSay';
  import { readAddress, translate } from './replays/address';
  import { aim, heldBy, maySend, ofCluster, offered, pastShut, type Command } from './replays/gestures';
  import { isPast } from './replays/past';
  import { level, byHand, keptOf, stopOf, topline } from './replays/top';
  import { DASH } from '../lib/groupSay';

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
  const FOLLOW_MS = 1_500;

  const poll = new Poll();
  // Held with its cluster: the replays of another one are never drawn, counted or advised under this name.
  let read = $state.raw<{ cluster: string; jobs: ReplayJob[] } | null>(null);
  const jobs = $derived(ofCluster(read, cluster));
  // When the list was last read: said when the source goes silent and the page only has this old reading.
  let readAt = $state(0);
  let job = $state.raw<ReplayJob | null>(null);
  // The cluster `job` was read on: a reading of another cluster is not the one this page holds.
  let jobOf = '';
  let items = $state.raw<ReplayItem[]>([]);
  // What the drawing takes beyond the job: the three rows of many partitions, the partitions of the target.
  let extra = $state.raw<Pick<ReplayDetail, 'progress' | 'target_partitions' | 'target_readers'>>({});
  // A confirmation and a failure belong to one replay: they hold its key, and are only drawn while it is the one shown.
  let asking = $state<string | null>(null);
  let busy = $state(false);
  let failure = $state<{ key: string; text: string } | null>(null);
  // The topic of the drawing whose detail takes the column.
  let picked = $state<'source' | 'target' | null>(null);
  const wanted = $derived(router.num('job'));
  // The form of a replay is open when the address names its source topic: it takes the column, the sheet of a replay is not drawn then.
  const starting = $derived(router.query.get('start') || null);
  const offset = $derived(router.num('offset') ?? 0);
  const old = translate(router.query);
  if (old) router.set(old);
  const address = $derived(readAddress(router.query));
  const view = $derived(address.view);
  // The line « Filtrer »: state, who started it, source and target, several choices each, kept in the address and applied to the past replays.
  const STATES = ['done', 'cancelled'] as const;
  const targetOf = (j: ReplayJob) => replayTarget(j.target, j.target_cluster);
  const states = $derived(address.state);
  const actors = $derived(address.actor);
  const targets = $derived(address.target);
  const sources = $derived(address.source);
  const past = $derived((jobs ?? []).filter(isPast));
  const uniq = (xs: string[]) => [...new Set(xs)].sort();
  const groupes = $derived([
    { id: 'state', titre: t('replays.filter.state'), options: STATES.map((v) => ({ id: v, titre: t(`replay.state.${v}` as Key) })) },
    { id: 'by', titre: t('replays.filter.by'), options: uniq([...past.map((j) => j.actor), ...actors]).map((v) => ({ id: v, titre: v })) },
    { id: 'from', titre: t('rps.past.read'), options: uniq([...past.map((j) => j.source), ...sources]).map((v) => ({ id: v, titre: v })) },
    { id: 'to', titre: t('replays.filter.to'), options: uniq([...past.map(targetOf), ...targets]).map((v) => ({ id: v, titre: v })) },
  ]);
  const actifs = $derived([...states.map((v) => `state:${v}`), ...actors.map((v) => `by:${v}`), ...targets.map((v) => `to:${v}`), ...sources.map((v) => `from:${v}`)]);
  const TESTIDS: Record<string, string> = { state: 'replays-state-', by: 'replays-by-', from: 'replays-from-', to: 'replays-to-' };
  const FILTER_TESTIDS = $derived<Record<string, string>>(Object.fromEntries(groupes.flatMap((g) => g.options.map((o) => [`${g.id}:${o.id}`, `${TESTIDS[g.id]}${o.id}`]))));
  function pick(next: string[]) {
    const of = (g: string) => next.filter((a) => a.startsWith(`${g}:`)).map((a) => a.slice(g.length + 1));
    const word = (g: string) => of(g).join(',') || null;
    router.set({ state: word('state'), actor: word('by'), target: word('to'), source: word('from') });
  }
  const shown = $derived(
    past.filter((j) => (!sources.length || sources.includes(j.source)) && (!states.length || states.includes(j.state)) && (!actors.length || actors.includes(j.actor)) && (!targets.length || targets.includes(targetOf(j)))),
  );
  // A job works every second; the usual pace is for the days without one.
  const following = $derived(!!jobs?.some(replayActive));

  $effect(() => {
    const [c, id, from, every] = [cluster, wanted, offset, following ? FOLLOW_MS : LIVE_MS];
    untrack(() =>
      poll.start(async (signal) => {
        const list = await api.replays(c, signal);
        const shown = id ?? (list.find(replayActive) ?? list[0])?.id;
        const detail = shown === undefined ? null : await api.replayJob(c, shown, { limit: PAGE, offset: from }, signal);
        if (signal.aborted) return;
        read = { cluster: c, jobs: list };
        readAt = Date.now();
        job = detail?.job ?? null;
        jobOf = c;
        items = detail?.items ?? [];
        extra = { progress: detail?.progress, target_partitions: detail?.target_partitions, target_readers: detail?.target_readers };
      }, true, every),
    );
    return () => poll.stop();
  });

  // The partitions of the job shown, all of them.
  function exportJob(format: Format, when: number) {
    const id = cur!.id;
    return listJob({
      cluster,
      view: 'replays',
      at: when,
      filters: { job: id },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async (from, _at, signal) => {
        const d = await api.replayJob(cluster, id, { limit: EXPORT_PAGE, offset: from }, signal);
        return { items: d.items, total: d.job.partitions };
      }),
    });
  }

  // The past replays as the filters keep them.
  function exportList(format: Format, when: number) {
    const rows = shown;
    return listJob({
      cluster,
      view: 'replays',
      at: when,
      filters: { state: states, actor: actors, source: sources, target: targets },
      format: format === 'json' ? 'json' : 'csv',
      first: 0,
      read: offsetPages(async () => ({ items: rows, total: rows.length })),
    });
  }

  // What was being asked belongs to a job.
  // The job of the address, on this cluster, and not an unknown one: the sheet, its gestures and the commands are for this one alone (a reading of the
  // previous job or cluster, still in hand until the next reading, is not).
  const cur = $derived(job && jobOf === cluster && (wanted === undefined || job.id === wanted) && poll.status !== 'notfound' ? job : null);
  const drawnKey = $derived(cur ? aim(cluster, cur.id) : null);
  $effect(() => {
    void drawnKey;
    asking = null;
    failure = null;
    picked = null;
  });

  // Operators act on a cluster open to actions; a cancel only stops, and goes through on one closed again.
  const canAct = $derived(closed(cluster, undefined) === null);
  // Starting a replay is closed as the page of the topic closes it (`closed` with the date of the address), and also while the source is
  // silent: the poll failed and only an old reading is in hand (a replay would read the topic of a cluster that does not answer).
  const at = $derived(router.num('at'));
  // The silent source closes the OPENING only: a form already mounted when the poll falls keeps its input (ReplayStart says the reason above it).
  const hardShut = $derived(closed(cluster, at));
  const mute = $derived(poll.status === 'failed');
  const startShut = $derived<StartShut | null>(hardShut ?? (mute ? 'mute' : null));
  const holding = $derived(heldBy(jobs ?? []));
  const held = $derived(holding ? t(`rps.start.${holding}`) : undefined);
  // The gestures of a replay stay in place on a past date, shut, as `closed` says it (what was refused stays refused).
  // `closed` answers `readonly` before `past`: a cluster closed to actions on a past date is a past date all the same (the cancellation passes on the first, not on the second).
  const gestShut = $derived(pastShut(at, hardShut) ? t('action.past') : undefined);
  const canCancel = $derived(canAct || closed(cluster, undefined) === 'readonly');
  // No replay at all: the card says it and holds the button, which leaves the line of the title.
  const none = $derived(jobs?.length === 0 && !job);
  let noteHost = $state<HTMLElement>();
  const photo = () => screenPhoto(cluster, '/replays', t('rps.question'), readAt, head.verdict, head.items);
  // The entry of a replay from a topic: the button only opens the choice of the topic, which poses `start=`. Absent, not shut, for a reader.
  let choosing = $state(false);
  // What was being chosen or asked does not outlive the cluster, nor a button or a gesture that closes.
  $effect(() => {
    void cluster;
    choosing = false;
    // Nor does the failure of the other one.
    untrack(() => poll.reset());
  });
  $effect(() => {
    if (startShut !== null || held) choosing = false;
  });
  $effect(() => {
    if (gestShut) asking = null;
  });
  function choose() {
    choosing = true;
    if (starting) router.set({ start: null });
  }
  const barItems = $derived<ActionItem[]>(
    startShut !== 'reader' && !(none && startShut === null)
      ? [
          {
            id: 'start',
            libelle: t('replays.start'),
            primaire: true,
            testid: 'replays-start',
            ferme: startShut ? t(`action.${startShut}` as Key) : held,
            onclick: choose,
          },
        ]
      : [],
  );
  // The state and what to do: the worst of a silent source, a replay paused on an error and lost offsets (as the server counts them), else sound.
  // Counted on all the replays, not on those the filters keep.
  const lost = $derived((jobs ?? []).reduce((n, j) => n + j.lost, 0));
  const erring = $derived((jobs ?? []).filter((j) => j.state === 'paused' && !!j.reason?.startsWith('error:')));
  const losing = $derived((jobs ?? []).find((j) => j.lost > 0));
  const etat = $derived.by<Etat | undefined>(() => {
    if (!jobs) return undefined;
    const time = dateTime(readAt);
    const conseils: NonNullable<Etat['conseils']> = [];
    const over = !!cur && keptOf(cur, readAt) === 'over';
    const niveau = level({ jobs, stopped: cur ? stopOf(cur)?.why : undefined, mute, past: at !== undefined, over });
    // An old reading advises no gesture, and a past date nothing at all.
    if (mute) conseils.push({ texte: t('replays.advice.mute', { time }), texteTestid: 'replays-advice-mute', action: { texte: t('rps.retry'), run: () => poll.reload() } });
    else if (at === undefined) {
      if (erring.length) conseils.push({ texte: t('replays.advice.error', { n: num(erring.length) }), texteTestid: 'replays-advice-error', href: to(erring[0].id), voir: { name: t('rps.axis.job', { id: erring[0].id }) }, testid: 'replays-advice-error-link' });
      const held = byHand(jobs);
      if (over) conseils.push({ texte: t('rps.advice.over'), texteTestid: 'replays-advice-over' });
      if (held) conseils.push({ texte: t('rps.advice.paused'), texteTestid: 'replays-advice-paused', ...(held === cur ? {} : { href: to(held.id), voir: { name: t('rps.axis.job', { id: held.id }) }, testid: 'replays-advice-paused-link' }) });
      if (losing) conseils.push({ texte: t('replays.advice.lost', { n: num(lost) }), texteTestid: 'replays-advice-lost', href: to(losing.id), voir: { name: t('rps.axis.job', { id: losing.id }) }, testid: 'replays-advice-lost-link' });
      if (cur && stopOf(cur)?.why === 'limit') conseils.push({ texte: tn('rps.advice.limit', cur.left_messages ?? cur.messages - cur.done_messages), texteTestid: 'replays-advice-limit' });
    }
    if (none && !mute) return { niveau: 'mute', texte: t('rps.state.none'), conseils: at === undefined ? [{ texte: t('rps.advice.none'), texteTestid: 'replays-advice-calm' }] : [] };
    const ends = cur?.state === 'running' ? cur.ends_at : undefined;
    if (!conseils.length && at === undefined) conseils.push({ texte: ends === undefined ? t('replays.advice.calm') : t('rps.advice.ends', { time: when(ends / 1000, readAt / 1000) }), texteTestid: 'replays-advice-calm' });
    const texte = mute ? t('replays.state.mute', { time }) : erring.length ? t('replays.state.error', { n: num(erring.length) }) : lost ? t('replays.state.lost', { n: num(lost) }) : t('replays.state.ok');
    // The pill says where the replay drawn stands, unless something worse is to be said.
    const hurt = jobs.filter((j) => j.lost > 0).length;
    const stands = cur && replayActive(cur) ? (cur.lost ? t(`rps.pill.${cur.state as 'running' | 'paused'}.lost`) : t(`replay.state.${cur.state}` as Key)) : hurt ? tn('rps.pill.hurt', hurt) : undefined;
    const court = !mute && !erring.length ? stands : undefined;
    return { niveau, texte, court, conseils };
  });
  // The replay going on, or the one the address asks for: with neither, only the past ones are left to show.
  const present = $derived(wanted !== undefined || !!jobs?.some(replayActive));
  const axis = $derived(address.axis === 'past' || !present ? 'past' : 'now');
  const beside = $derived(!!cur && (wanted !== undefined || axis === 'now'));
  // With no replay asked for, the past ones have their own column.
  const aside = $derived(!beside && axis === 'past' && past.length > 0);
  const lastEnded = $derived(jobs?.reduce<number | undefined>((max, j) => (j.ended && j.ended > (max ?? 0) ? j.ended : max), undefined));
  const head = $derived(topline({ job: present ? cur : null, lastEnded, stale: mute ? readAt : undefined, now: readAt, words: { t: (k, v) => t(k as Key, v), tn: (k, n, v) => tn(k as Parameters<typeof tn>[0], n, v) } }));
  const figures = $derived(head.items.map((i) => ({ ...i, href: keep(`${base}/replays`, cur ? { job: String(cur.id) } : undefined) })));
  const legend = $derived([
    { signe: readSign, texte: t('rps.sign.read') },
    { signe: writtenSign, texte: t('rps.sign.written') },
    { signe: soonSign, texte: t('rps.sign.wait') },
    ...(cur?.lost ? [{ signe: lostSign, texte: t('rps.sign.lost') }] : []),
  ]);
  const pastLegend = $derived([
    { signe: fineSign, texte: t('replay.state.done') },
    { signe: droppedSign, texte: t('rps.past.sign.cancelled') },
    ...(past.some((j) => j.lost) ? [{ signe: erasedSign, texte: t('rps.sign.lost') }] : []),
    { signe: sizeSign, texte: t('rps.past.sign.size') },
  ]);
  const allowed = $derived({ act: canAct, cancel: canCancel });
  const commands = $derived(cur ? offered(cur.state, allowed) : []);
  // The partition being read, as the drawing tells it: the first one not finished, on the first page only.
  const reading = $derived(offset ? undefined : items.find((i) => i.next < i.until));
  const share = (done: number, total: number) => (total > 0 ? Math.min(100, (done / total) * 100) : 100);

  // `aimed` is the replay that was drawn at the click: nothing leaves for another one, taken its place meanwhile.
  async function command(what: Command, aimed: string) {
    const id = cur?.id;
    if (id === undefined || !maySend(what, aimed, { key: drawnKey!, state: cur!.state }, { ...allowed, past: !!gestShut, busy })) return;
    busy = true;
    failure = null;
    try {
      await api.replayCommand(cluster, id, what);
    } catch (e) {
      if (drawnKey === aimed) failure = { key: aimed, text: errorText(e) };
    }
    asking = null;
    busy = false;
    poll.reload();
  }

  const to = (id: number) => keep(`${base}/replays`, { job: String(id) });
  const filters = (j: ReplayJob) => [j.spec.key ? `${t('messages.key')} ~ ${j.spec.key}` : '', j.spec.value ? `${t('messages.value')} ~ ${j.spec.value}` : ''].filter(Boolean).join(' · ');
</script>

{#snippet bar(done: number, total: number, cls = '')}
  <span class="bar {cls}" aria-hidden="true"><i style:width={`${share(done, total)}%`}></i></span>
{/snippet}

{#snippet acts()}
  <ActionBar items={barItems} />
{/snippet}

<!-- The foot of the column: the photo and the note at the present only, the export of what is drawn when there is something. -->
{#snippet foot()}
  {#if at === undefined}<ObjectActs {cluster} object={{ kind: 'cluster', name: '' }} {photo} host={noteHost} />{/if}
  {#if axis === 'past' && past.length}
    <ExportButton {cluster} view="replays" title={t('export.title.replays')} at={undefined} filters={{ state: states, actor: actors, source: sources, target: targets }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportList} what={t('rps.export.past')} />
  {:else if cur}
    <ExportButton {cluster} view="replays" title={t('export.title.replays')} at={undefined} filters={{ job: cur.id }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.replays')} />
  {/if}
{/snippet}

{#snippet gestes(job: ReplayJob)}
  {@const key = aim(cluster, job.id)}
  {#if commands.includes('pause')}
    <button class="act" class:closed={!!gestShut} aria-disabled={gestShut ? 'true' : undefined} title={gestShut} disabled={busy} onclick={() => command('pause', key)} data-testid="replay-pause"><Icon name="pause" size={14} /> {t('replay.pause')}</button>
  {/if}
  {#if commands.includes('resume')}
    <button class="act" class:closed={!!gestShut} aria-disabled={gestShut ? 'true' : undefined} title={gestShut} disabled={busy} onclick={() => command('resume', key)} data-testid="replay-resume"><Icon name="play" size={14} /> {t('replay.resume')}</button>
  {/if}
  {#if commands.includes('cancel')}
    <button class="act danger" class:closed={!!gestShut} aria-disabled={gestShut ? 'true' : undefined} title={gestShut} aria-pressed={asking === key} disabled={busy} onclick={() => !gestShut && (asking = asking === key ? null : key)} data-testid="replay-cancel"><Icon name="stop" size={14} /> {t('replay.cancel')}</button>
  {/if}
  {#if asking === key && commands.includes('cancel') && !gestShut}
    <p class="ask" data-testid="replay-cancel-ask">
      <span>{t('replay.cancelAsk', { target: replayTarget(job.target, job.target_cluster) })}</span>
      <button class="act danger" disabled={busy} onclick={() => command('cancel', key)} data-testid="replay-cancel-yes">{t('replay.cancelYes')}</button>
      <button class="act" onclick={() => (asking = null)} data-testid="replay-cancel-no">{t('replay.cancelNo')}</button>
    </p>
  {/if}
  {#if failure?.key === key}<p class="banner warn" role="alert" data-testid="replay-failure">{failure.text}</p>{/if}
{/snippet}

{#snippet readSign()}<Sign kind="chip" tint="read" />{/snippet}
{#snippet writtenSign()}<Sign kind="chip" tint="produced" />{/snippet}
{#snippet soonSign()}<Sign kind="frame" dashed />{/snippet}
{#snippet lostSign()}<Sign kind="stripe-bad" />{/snippet}

{#snippet fineSign()}<Sign kind="ring" tone="ok" />{/snippet}
{#snippet droppedSign()}<Sign kind="ring" dashed />{/snippet}
{#snippet erasedSign()}<Sign kind="ring" tone="bad" />{/snippet}
{#snippet sizeSign()}<Sign kind="rings" />{/snippet}

{#snippet filtre()}
  <FilterLine compact {groupes} {actifs} onchange={pick} testids={FILTER_TESTIDS} />
{/snippet}

<svelte:window onkeydown={(e) => escapes(e) && !menuOuvert() && (picked = null)} />

{#snippet side()}
  {#if aside}
    <PastSide jobs={past} now={readAt} href={to} journalHref={href(`/c/${enc(cluster)}/journal`)} />
  {:else if cur}
    {@const job = cur}
    {@const tc = job.target_cluster}
    {@const seen = !tc || !!clusters.byId(tc)}
    {@const page = (side: 'source' | 'target', tab?: string) => (side === 'source' || !tc ? keep(`${base}/t/${enc(job[side])}`, { tab }) : href(`/c/${enc(tc)}/t/${enc(job.target)}`, { tab }))}
    <Side
      {job}
      now={readAt}
      readers={extra.target_readers}
      sourceHref={page('source')}
      targetBox={!tc ? { cluster, keep } : seen ? { cluster: tc, keep: href } : undefined}
      journalHref={href(`/c/${enc(cluster)}/journal`)}
      topic={picked
        ? {
            side: picked,
            name: job[picked],
            jobs: (jobs ?? []).filter((j) => (picked === 'source' ? j.source === job.source : j.target === job.target && j.target_cluster === job.target_cluster)),
            pastHref: keep(`${base}/replays`, picked === 'source' ? { by: 'past', source: job.source } : { by: 'past', target: replayTarget(job.target, job.target_cluster) }),
            box: picked === 'source' || !tc ? { cluster, keep } : seen ? { cluster: tc, keep: href } : undefined,
            onjob: (id) => {
              picked = null;
              router.set({ job: id, by: null });
            },
            onclose: () => (picked = null),
          }
        : undefined}
      {gestes}
    />
  {/if}
{/snippet}

<!-- The column holds the replay drawn: the one of the address, or the one going on. « Que faire ? » heads it. The form of a replay is in the content, under the band. -->
<Screen id={screenId} {fil} {etat} actions={barItems.length ? acts : undefined} droite={beside || aside ? side : undefined} conseilsEnTete={!!jobs} voies={jobs && !(cur && !aside && (picked || !cur.target_cluster || clusters.byId(cur.target_cluster))) ? [{ href: keep(`${base}/flow`, { view: 'physical' }), testid: 'replays-flow-physical', title: t('flow.viewHelp') }] : undefined} pied={jobs && poll.status !== 'notfound' ? foot : undefined} aide={none ? t('rps.help') : undefined} tient={!starting && !choosing}>
{@render banners?.()}
<div bind:this={noteHost} data-testid="note-host"></div>

{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="replay-unknown">{t('replay.unknown', { id: wanted ?? '' })}</div>
{:else if poll.status === 'failed' && !jobs}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !jobs}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  {#if jobs.length}<Indicators verdict={head.verdict} items={figures} testid="replays-indicators" />{/if}
  {#if starting}
    <ReplayStart {cluster} topic={starting} shut={hardShut} {mute} {held} onclose={() => router.set({ start: null })} />
  {:else if choosing && startShut === null && !held}
    <ReplayStart {cluster} topic={null} shut={null} mute={false} onclose={() => (choosing = false)} onpick={(n) => { choosing = false; router.set({ start: n }); }} />
  {/if}
<!-- The form stands alone: under it, the drawing would push the screen past the window. The column keeps the replay. -->
{#if starting || choosing}
  <!-- nothing under the form -->
{:else if !job}
  <Card testid="replays-card-empty">
    <Empty testid="replays-empty" picto="replay" phrase={t('rps.empty')} action={none && startShut === null ? { texte: t('replays.start'), testid: 'replays-start', onclick: choose } : undefined} />
  </Card>
{:else}
  <ChoiceLine
    name="replays-by"
    question={t('rps.question')}
    axes={[
      ...(present && cur ? [{ value: 'now' as const, text: cur.state === 'running' ? t('rps.axis.running') : cur.state === 'paused' ? t('rps.axis.paused') : t('rps.axis.job', { id: cur.id }), tag: '1', testid: 'replays-by-now' }] : []),
      { value: 'past' as const, text: t('rps.axis.past'), tag: num(past.length), testid: 'replays-by-past' },
    ]}
    axe={axis}
    onaxe={(v) => router.set({ by: v === 'past' ? 'past' : null }, false)}
    vues={[
      { forme: 'drawing', id: 'draw', testid: 'replays-view-flow' },
      { forme: 'table', id: 'table', testid: 'replays-view-table' },
    ]}
    vue={view}
    onvue={(v) => router.set({ as: v === 'draw' ? null : v })}
  />
  {#if axis === 'now' && view === 'draw'}
    {#if cur}
      <Card testid="replays-block-flow" legende={legend} plein>
        <DrawDefs />
        <Current job={cur} detail={{ ...extra, items: offset ? [] : items }} now={readAt} {picked} onpick={(side) => (picked = side)} />
      </Card>
    {/if}
  {:else if axis === 'now'}
  <Card testid="replay-items" titre={t('replay.detail', { source: job.source })}>
    {#if items.length}
      <table class="data dense" data-testid="replay-partition-list">
        <thead>
          <tr>
            <th class="num">{t('messages.partition')}</th>
            <th class="num">{t('replay.col.from')}</th>
            <th class="num">{t('replay.col.next')}</th>
            <th class="num">{t('replay.col.until')}</th>
            <th>{t('replay.col.messages')}</th>
            <th class="num">{t('rps.past.col.lost')}</th>
            <th class="num">{t('replay.col.bytes')}</th>
            <th>{t('col.state')}</th>
          </tr>
        </thead>
        <tbody>
          {#each items as it (it.partition)}
            <tr data-testid="replay-item" data-partition={it.partition} data-next={it.next} data-done={it.done_messages} data-finished={it.next >= it.until}>
              <td class="num"><a href={keep(`${base}/t/${enc(job.source)}`, { tab: 'messages', partition: String(it.partition), offset: String(it.from) })}>{it.partition}</a></td>
              <td class="num mono">{num(it.from)}</td>
              <td class="num mono">{num(it.next)}</td>
              <td class="num mono">{num(it.until)}</td>
              <td class="progress">{@render bar(it.done_messages, it.messages, it.next >= it.until ? 'done' : job.state)}<span>{t('replay.of', { done: num(it.done_messages), total: num(it.messages) })}</span></td>
              <td class="num mono" class:bad={!!it.lost}>{it.lost === undefined ? DASH : num(it.lost)}</td>
              <td class="num mono">{bytes(it.done_bytes)} / {bytes(it.bytes)}</td>
              <td>{it.next >= it.until ? t('rps.row.done') : it === reading ? t(job.state === 'paused' ? 'rps.row.paused' : 'rps.row.now') : job.state === 'cancelled' ? DASH : t('rps.row.wait')}</td>
            </tr>
          {/each}
        </tbody>
      </table>
      {#if job.partitions > PAGE}
        <div class="pages">
          <button disabled={offset === 0} onclick={() => router.set({ offset: Math.max(0, offset - PAGE) || null })} data-testid="replay-prev">{t('replay.prev')}</button>
          <span class="muted" data-testid="replay-range">{t('replay.range', { from: num(offset + 1), to: num(offset + items.length), total: num(job.partitions) })}</span>
          <button disabled={offset + items.length >= job.partitions} onclick={() => router.set({ offset: offset + PAGE })} data-testid="replay-next">{t('replay.next')}</button>
        </div>
      {/if}
    {/if}
  </Card>
  {:else}
  {#if view === 'draw'}
    <Card testid="replays-block-past" legende={shown.length ? pastLegend : undefined} filtre={past.length || actifs.length ? filtre : undefined} plein>
      {#if shown.length}
        <DrawDefs />
        <Past jobs={shown} now={readAt} href={to} />
      {:else}
        <p class="muted none" data-testid="replays-none">{past.length ? t('replays.filter.none') : t('rps.past.none')}</p>
      {/if}
    </Card>
  {:else}
  <Card testid="replays-block-list" filtre={past.length || actifs.length ? filtre : undefined}>
    {#if !shown.length}
      <p class="muted none" data-testid="replays-none">{t('replays.filter.none')}</p>
    {:else}
    <table class="data dense" data-testid="replays-list">
      <thead>
        <tr>
          <th>{t('rps.past.read')}</th>
          <th>{t('rps.past.written')}</th>
          <th>{t('col.state')}</th>
          <th>{t('replay.messages')}</th>
          <th class="num">{t('rps.past.col.lost')}</th>
          <th>{t('journal.who')}</th>
          <th>{t('journal.when')}</th>
        </tr>
      </thead>
      <tbody>
        {#each shown as j (j.id)}
          <tr class:open={j.id === job.id} data-testid={`replay-row-${j.id}`} data-state={j.state}>
            <td><a href={to(j.id)} title={t('replay.title', { source: j.source, target: targetOf(j) })}>{j.source}</a></td>
            <td>{targetOf(j)}</td>
            <td><span class="pill {j.state}" class:lost={j.lost > 0}>{t(`replay.state.${j.state}` as Key)}</span></td>
            <td class="progress">{@render bar(j.done_messages, j.messages, j.state)}<span>{t('replay.of', { done: num(j.done_messages), total: num(j.messages) })}</span></td>
            <td class="num mono" class:bad={j.lost > 0}>{num(j.lost)}</td>
            <td>{j.actor}</td>
            <td class="when">{dateTime(j.created)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {/if}
  </Card>
  {/if}
  {/if}
{/if}
{/if}
</Screen>

<style>
  .none {
    margin: 0 0 var(--s2);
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
  .pill.running {
    color: var(--surface);
    border-color: var(--role-moving);
    background: var(--role-moving);
  }
  .pill.paused {
    color: var(--muted);
    border-color: var(--border-strong);
  }
  .pill.paused.lost {
    color: var(--warn-ink);
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 12%, transparent);
  }
  .pill.done {
    color: var(--ok-ink);
    border-color: var(--ok);
  }
  .act.closed {
    cursor: not-allowed;
  }
  .ask {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--bad);
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--bad) 6%, transparent);
    font-size: var(--t1);
  }
  .bar {
    display: flex;
    height: 11px;
    overflow: hidden;
    border-radius: 999px;
    background: var(--layer);
    box-shadow: inset 0 0 0 1px var(--tile-border);
  }
  .bar i {
    display: block;
    background: var(--role-moving);
    transition: width 420ms var(--ease);
  }
  .bar.done i {
    background: var(--ok);
  }
  .bar.paused i {
    background: var(--warn);
  }
  .bar.cancelled i {
    background: var(--muted);
  }
  .progress {
    min-width: 12rem;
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
  td.bad {
    color: var(--bad-ink, var(--bad));
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
</style>
