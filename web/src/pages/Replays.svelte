<script lang="ts">
  // The replays of messages of a cluster: a range of a topic produced again on a
  // topic, in the background. The one running comes first, or the last one: how far
  // it went, in messages, bytes and partitions, its state and why, what can be done
  // about it, and its partitions a page at a time. It is read every second or two
  // while a job has something to do. The job is in the address, like its page. After
  // a stop, a job resumes from the last offset Kafka acknowledged, and the screen
  // says that the lot in flight may then be produced twice.
  import { untrack, type Snippet } from 'svelte';
  import Screen from '../components/frame/Screen.svelte';
  import ActionBar, { type ActionItem } from '../components/frame/ActionBar.svelte';
  import ExportButton from '../components/ExportButton.svelte';
  import ReplayTopicSheet from '../components/exploitation/ReplayTopicSheet.svelte';
  import ReplayStart from '../components/exploitation/ReplayStart.svelte';
  import ReplaySheet from '../components/exploitation/ReplaySheet.svelte';
  import ReplayAdvance from '../components/exploitation/ReplayAdvance.svelte';
  import ReplaysSankey from '../components/exploitation/ReplaysSankey.svelte';
  import ViewSwitch from '../components/frame/ViewSwitch.svelte';
  import FilterLine from '../components/frame/FilterLine.svelte';
  import Indicators, { type Indicateur } from '../components/frame/Indicators.svelte';
  import Icon from '../components/Icon.svelte';
  import CurveIcon from '../components/CurveIcon.svelte';
  import { closed, errorText, type StartShut, replayActive, replayReason, replayTarget } from '../lib/actions';
  import { clusters } from '../lib/clusters.svelte';
  import { api, type ReplayItem, type ReplayJob } from '../lib/api';
  import { EXPORT_PAGE, listJob, offsetPages, type Format } from '../lib/export';
  import { bytes, dateTime, num } from '../lib/format';
  import type { Etat } from '../lib/frame.svelte';
  import { t, type Key } from '../lib/i18n';
  import { LIVE_MS, Poll } from '../lib/poll.svelte';
  import { enc, href, router } from '../lib/router.svelte';
  import { replaysFlowOf } from '../lib/replaysFlow';
  import { replayFigures } from '../lib/replaysFigures';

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
  let jobs = $state.raw<ReplayJob[] | null>(null);
  // When the list was last read: said when the source goes silent and the page only has this old reading.
  let readAt = $state(0);
  let job = $state.raw<ReplayJob | null>(null);
  // The cluster `job` was read on: a reading of another cluster is not the one this page holds.
  let jobOf = '';
  let items = $state.raw<ReplayItem[]>([]);
  let asking = $state(false);
  let busy = $state(false);
  let failure = $state('');
  // The topic picked in the flow: the page's own state, not the address.
  let picked = $state<string | null>(null);

  const wanted = $derived(router.num('job'));
  // The form of a replay is open when the address names its source topic: it takes the column, the sheet of a replay is not drawn then.
  const starting = $derived(router.query.get('start') || null);
  const offset = $derived(router.num('offset') ?? 0);
  // The views: the flow is the screen's own (`as` absent or unknown), the progress is `as=advance`, the table is `as=table`.
  const as = $derived(router.query.get('as'));
  const view = $derived(as === 'table' ? 'table' : as === 'advance' ? 'advance' : 'flow');
  const views = $derived([
    { id: 'flow', titre: t('replays.view.flow'), picto: 'flow' as const, testid: 'replays-view-flow' },
    { id: 'advance', titre: t('replays.view.advance'), picto: 'gauge' as const, testid: 'replays-view-advance' },
    { id: 'table', titre: t('replays.view.table'), picto: 'configuration' as const, testid: 'replays-view-table' },
  ]);
  // The line « Filtrer »: state, who started it and target, several choices each, kept in the page (not in the address) and applied to both views.
  const STATES = ['running', 'paused', 'done', 'cancelled'] as const;
  const targetOf = (j: ReplayJob) => replayTarget(j.target, j.target_cluster);
  let states = $state<string[]>([]);
  let actors = $state<string[]>([]);
  let targets = $state<string[]>([]);
  const uniq = (xs: string[]) => [...new Set(xs)].sort();
  const groupes = $derived([
    { id: 'state', titre: t('replays.filter.state'), options: STATES.map((v) => ({ id: v, titre: t(`replay.state.${v}` as Key) })) },
    { id: 'by', titre: t('replays.filter.by'), options: uniq([...(jobs ?? []).map((j) => j.actor), ...actors]).map((v) => ({ id: v, titre: v })) },
    { id: 'to', titre: t('replays.filter.to'), options: uniq([...(jobs ?? []).map(targetOf), ...targets]).map((v) => ({ id: v, titre: v })) },
  ]);
  const actifs = $derived([...states.map((v) => `state:${v}`), ...actors.map((v) => `by:${v}`), ...targets.map((v) => `to:${v}`)]);
  const TESTIDS: Record<string, string> = { state: 'replays-state-', by: 'replays-by-', to: 'replays-to-' };
  const FILTER_TESTIDS = $derived<Record<string, string>>(Object.fromEntries(groupes.flatMap((g) => g.options.map((o) => [`${g.id}:${o.id}`, `${TESTIDS[g.id]}${o.id}`]))));
  function pick(next: string[]) {
    const of = (g: string) => next.filter((a) => a.startsWith(`${g}:`)).map((a) => a.slice(g.length + 1));
    states = of('state');
    actors = of('by');
    targets = of('to');
  }
  const shown = $derived(
    (jobs ?? []).filter((j) => (!states.length || states.includes(j.state)) && (!actors.length || actors.includes(j.actor)) && (!targets.length || targets.includes(targetOf(j)))),
  );
  const flow = $derived(replaysFlowOf(shown));
  // The topic picked in the flow, when the filters still show it: its sheet is in the column unless a replay is open (`job=` wins).
  const pickedNode = $derived([...flow.sources, ...flow.targets].find((n) => n.id === picked));
  const pickedJobs = $derived(shown.filter((j) => pickedNode?.jobs.includes(j.id)));
  const pickedLinks = $derived.by(() => {
    const n = pickedNode;
    if (!n) return undefined;
    const c = n.cluster || cluster;
    if (n.cluster && !clusters.byId(n.cluster)) return undefined;
    const at = `/c/${enc(c)}/t/${enc(n.name)}`;
    return { topic: href(at), messages: href(at, { tab: 'messages' }), consumers: href(at, { tab: 'consumers' }) };
  });
  // The band: the figures of the replays kept by the filters (as the events' band), each indicator leading to the list of the replays.
  const fig = $derived(replayFigures(shown));
  const pct = (n: number | null) => (n === null ? undefined : `${n} %`);
  const band = $derived<Indicateur[]>(
    [
      { id: 'running', valeur: num(fig.running), niveau: undefined, detail: pct(fig.firstShare) },
      { id: 'paused', valeur: num(fig.paused), niveau: fig.paused ? 'warn' : undefined },
      { id: 'messages', valeur: num(fig.messages) },
      { id: 'rate', valeur: fig.rate === null ? '—' : num(fig.rate) },
      { id: 'lost', valeur: num(fig.lost), niveau: fig.lost ? 'warn' : undefined },
      { id: 'partitions', valeur: `${num(fig.partitionsDone)}/${num(fig.partitions)}`, detail: pct(fig.partitionsShare) },
    ].map((x) => ({ ...x, libelle: t(`replays.fig.${x.id}` as Key), bulle: t(`replays.fig.${x.id}.tip` as Key), href: keep(`${base}/replays`), testid: `replays-figure-${x.id}` }) as Indicateur),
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
        jobs = list;
        readAt = Date.now();
        job = detail?.job ?? null;
        jobOf = c;
        items = detail?.items ?? [];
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

  // What was being asked belongs to a job.
  // The job of the address, on this cluster, and not an unknown one: the sheet, its gestures and the commands are for this one alone (a reading of the
  // previous job or cluster, still in hand until the next reading, is not).
  const cur = $derived(job && jobOf === cluster && (wanted === undefined || job.id === wanted) && poll.status !== 'notfound' ? job : null);
  const shownId = $derived(cur?.id);
  $effect(() => {
    void shownId;
    asking = false;
    failure = '';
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
  // The gestures of a replay stay in place on a past date, shut, as `closed` says it (what was refused stays refused).
  // `closed` answers `readonly` before `past`: a cluster closed to actions on a past date is a past date all the same (the cancellation passes on the first, not on the second).
  const gestShut = $derived(at !== undefined && (hardShut === 'past' || hardShut === 'readonly') ? t('action.past') : undefined);
  const canCancel = $derived(canAct || closed(cluster, undefined) === 'readonly');
  // The entry of a replay from a topic: the button only opens the choice of the topic, which poses `start=`. Absent, not shut, for a reader.
  let choosing = $state(false);
  // What was being chosen or asked does not outlive the cluster, nor a button or a gesture that closes.
  $effect(() => {
    void cluster;
    choosing = false;
  });
  $effect(() => {
    if (startShut !== null) choosing = false;
  });
  $effect(() => {
    if (gestShut) asking = false;
  });
  const barItems = $derived<ActionItem[]>(
    startShut !== 'reader'
      ? [
          {
            id: 'start',
            libelle: t('replays.start'),
            primaire: true,
            testid: 'replays-start',
            ferme: startShut ? t(`action.${startShut}` as Key) : undefined,
            onclick: () => {
              choosing = true;
              if (starting) router.set({ start: null });
            },
          },
        ]
      : [],
  );
  // The state and what to do: the worst of a silent source, a replay paused on an error and lost offsets (as the server counts them), else sound.
  // Counted on all the replays, not on those the filters keep.
  const all = $derived(replayFigures(jobs ?? []));
  const erring = $derived((jobs ?? []).filter((j) => j.state === 'paused' && !!j.reason?.startsWith('error:')));
  const losing = $derived((jobs ?? []).find((j) => j.lost > 0));
  const etat = $derived.by<Etat | undefined>(() => {
    if (!jobs) return undefined;
    const time = dateTime(readAt);
    const conseils: NonNullable<Etat['conseils']> = [];
    if (mute) conseils.push({ texte: t('replays.advice.mute', { time }), texteTestid: 'replays-advice-mute' });
    if (erring.length) conseils.push({ texte: t('replays.advice.error', { n: num(erring.length) }), texteTestid: 'replays-advice-error', href: to(erring[0].id), lien: `${t('replays.advice.open')} ↗`, testid: 'replays-advice-error-link' });
    if (losing) conseils.push({ texte: t('replays.advice.lost', { n: num(all.lost) }), texteTestid: 'replays-advice-lost', href: to(losing.id), lien: `${t('replays.advice.open')} ↗`, testid: 'replays-advice-lost-link' });
    if (!conseils.length) conseils.push({ texte: t('replays.advice.calm'), texteTestid: 'replays-advice-calm' });
    const niveau = mute ? 'mute' : erring.length ? 'bad' : all.lost ? 'warn' : 'ok';
    const texte = mute ? t('replays.state.mute', { time }) : erring.length ? t('replays.state.error', { n: num(erring.length) }) : all.lost ? t('replays.state.lost', { n: num(all.lost) }) : t('replays.state.ok');
    return { niveau, texte, conseils };
  });
  const paused = $derived(cur?.state === 'paused');
  const stoppable = $derived(cur?.state === 'running' || paused);
  const share = (done: number, total: number) => (total > 0 ? Math.min(100, (done / total) * 100) : 100);

  async function command(what: 'pause' | 'resume' | 'cancel') {
    if (!cur || cur.id !== wanted) return;
    busy = true;
    failure = '';
    try {
      await api.replayCommand(cluster, cur.id, what);
    } catch (e) {
      failure = errorText(e);
    }
    asking = busy = false;
    poll.reload();
  }

  const to = (id: number) => keep(`${base}/replays`, { job: String(id) });
  const filters = (j: ReplayJob) => [j.spec.key ? `${t('messages.key')} ~ ${j.spec.key}` : '', j.spec.value ? `${t('messages.value')} ~ ${j.spec.value}` : ''].filter(Boolean).join(' · ');
</script>

{#snippet bar(done: number, total: number, cls = '')}
  <span class="bar {cls}" aria-hidden="true"><i style:width={`${share(done, total)}%`}></i></span>
{/snippet}

{#snippet acts()}
  <ActionBar items={barItems}>
    {#if cur}<ExportButton {cluster} view="replays" title={t('export.title.replays')} at={undefined} filters={{ job: cur.id }} formats={[{ id: 'csv' }, { id: 'json' }]} start={exportJob} what={t('export.what.replays')} />{/if}
  </ActionBar>
{/snippet}

{#snippet gestes(job: ReplayJob)}
  {#if canAct}
    {#if job.state === 'running'}
      <button class="act" class:closed={!!gestShut} aria-disabled={gestShut ? 'true' : undefined} title={gestShut} disabled={busy} onclick={() => !gestShut && command('pause')} data-testid="replay-pause"><Icon name="pause" size={14} /> {t('replay.pause')}</button>
    {:else if paused}
      <button class="act" class:closed={!!gestShut} aria-disabled={gestShut ? 'true' : undefined} title={gestShut} disabled={busy} onclick={() => !gestShut && command('resume')} data-testid="replay-resume"><Icon name="play" size={14} /> {t('replay.resume')}</button>
    {/if}
  {/if}
  {#if canCancel && stoppable}
    <button class="act danger" class:closed={!!gestShut} aria-disabled={gestShut ? 'true' : undefined} title={gestShut} aria-pressed={asking} disabled={busy} onclick={() => !gestShut && (asking = !asking)} data-testid="replay-cancel"><Icon name="stop" size={14} /> {t('replay.cancel')}</button>
  {/if}
  {#if asking && stoppable && !gestShut}
    <p class="ask" data-testid="replay-cancel-ask">
      <span>{t('replay.cancelAsk', { target: replayTarget(job.target, job.target_cluster) })}</span>
      <button class="act danger" disabled={busy} onclick={() => command('cancel')} data-testid="replay-cancel-yes">{t('replay.cancelYes')}</button>
      <button class="act" onclick={() => (asking = false)} data-testid="replay-cancel-no">{t('replay.cancelNo')}</button>
    </p>
  {/if}
  {#if failure}<p class="banner warn" role="alert" data-testid="replay-failure">{failure}</p>{/if}
{/snippet}

{#snippet side()}
  {#if wanted !== undefined && cur}
    {@const job = cur}
    {@const tc = job.target_cluster}
    <ReplaySheet
      {job}
      sourceHref={keep(`${base}/t/${enc(job.source)}`)}
      targetHref={keep(`${base}/t/${enc(job.target)}`)}
      advanceHref={keep(`${base}/replays`, { job: String(job.id), as: 'advance' })}
      targetMessagesHref={!tc ? href(`/c/${enc(cluster)}/t/${enc(job.target)}`, { tab: 'messages' }) : clusters.byId(tc) ? href(`/c/${enc(tc)}/t/${enc(job.target)}`, { tab: 'messages' }) : undefined}
      journalHref={href(`/c/${enc(cluster)}/journal`)}
      {gestes}
    />
  {:else if pickedNode}
    <ReplayTopicSheet node={pickedNode} jobs={pickedJobs} links={pickedLinks} onjob={(id) => router.set({ job: id })} onclose={() => (picked = null)} />
  {/if}
{/snippet}

<!-- The column holds the sheet of a replay only when the address names one (`job=`): else « Que faire ? » is the one open. The form of a replay is in the content, under the band. -->
<Screen id={screenId} {fil} {etat} actions={cur || startShut !== 'reader' ? acts : undefined} droite={(wanted !== undefined && cur) || pickedNode ? side : undefined}>
{@render banners?.()}

{#if poll.status === 'notfound'}
  <div class="banner warn" data-testid="replay-unknown">{t('replay.unknown', { id: wanted ?? '' })}</div>
{:else if poll.status === 'failed' && !jobs}
  <div class="banner warn">{t('common.error', { msg: poll.message })}</div>
{:else if !jobs}
  <p class="muted loading">{t('common.loading')}</p>
{:else}
  <Indicators items={band} testid="replays-indicators" />
  {#if starting}
    <ReplayStart {cluster} topic={starting} shut={hardShut} {mute} onclose={() => router.set({ start: null })} />
  {:else if choosing && startShut === null}
    <ReplayStart {cluster} topic={null} shut={null} mute={false} onclose={() => (choosing = false)} onpick={(n) => { choosing = false; router.set({ start: n }); }} />
  {/if}
  {#if jobs.length}<div class="fl"><FilterLine {groupes} {actifs} onchange={pick} testids={FILTER_TESTIDS} /></div>{/if}
  <div class="viewbar"><span class="spacer"></span><ViewSwitch items={views} valeur={view} onchange={(v) => router.set({ as: v === 'flow' ? null : v })} /></div>
{#if !job}
  <section class="panel empty" data-testid="replays-empty"><CurveIcon name="replay" size={28} /><p class="muted">{t('replay.empty')}</p></section>
{:else if view === 'advance'}
  <section class="panel zone" data-testid="replays-block-advance">
  <ReplayAdvance {job} {items} choices={shown.slice(0, 5)} {offset} page={PAGE} onjob={(id) => router.set({ job: id, offset: null })} onpage={(o) => router.set({ offset: o || null })} /></section>
{:else if view === 'flow'}
  <section class="panel zone" data-testid="replays-block-flow">
  {#if !shown.length}<p class="muted none" data-testid="replays-none">{t('replays.filter.none')}</p>{:else}<ReplaysSankey {flow} {picked} current={wanted} onjob={(id) => router.set({ job: id })} onpick={(id) => (picked = id)} />{/if}</section>
{:else}
  <section class="panel zone" aria-label={t('replay.detail', { source: job.source })} data-testid="replay-items">
    <header>
      <h2>{t('replay.detail', { source: job.source })}</h2>
    </header>
    {#if items.length}
      <table class="data dense" data-testid="replay-partition-list">
        <thead>
          <tr>
            <th class="num">{t('messages.partition')}</th>
            <th class="num">{t('replay.col.from')}</th>
            <th class="num">{t('replay.col.next')}</th>
            <th class="num">{t('replay.col.until')}</th>
            <th>{t('replay.col.messages')}</th>
            <th class="num">{t('replay.col.bytes')}</th>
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
              <td class="num mono">{bytes(it.done_bytes)} / {bytes(it.bytes)}</td>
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
  </section>

  <section class="panel zone" aria-label={t('replay.list')}>
    <header><h2>{t('replay.list')}</h2></header>
    {#if !shown.length}
      <p class="muted none" data-testid="replays-none">{t('replays.filter.none')}</p>
    {:else}
    <table class="data dense" data-testid="replays-list">
      <thead>
        <tr>
          <th>{t('journal.what')}</th>
          <th>{t('col.state')}</th>
          <th>{t('replay.messages')}</th>
          <th>{t('journal.who')}</th>
          <th>{t('journal.when')}</th>
        </tr>
      </thead>
      <tbody>
        {#each shown as j (j.id)}
          <tr class:open={j.id === job.id} data-testid={`replay-row-${j.id}`} data-state={j.state}>
            <td><a href={to(j.id)}>{t('replay.title', { source: j.source, target: replayTarget(j.target, j.target_cluster) })}</a></td>
            <td><span class="pill {j.state}">{t(`replay.state.${j.state}` as Key)}</span></td>
            <td class="progress">{@render bar(j.done_messages, j.messages, j.state)}<span>{t('replay.of', { done: num(j.done_messages), total: num(j.messages) })}</span></td>
            <td>{j.actor}</td>
            <td class="when">{dateTime(j.created)}</td>
          </tr>
        {/each}
      </tbody>
    </table>
    {/if}
  </section>
{/if}
{/if}
</Screen>

<style>
  .fl {
    margin-bottom: var(--s2);
  }
  .viewbar {
    display: flex;
    align-items: center;
    margin-bottom: var(--s2);
  }
  .viewbar .spacer {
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
    margin: 0 0 var(--s2);
  }
  .empty {
    display: flex;
    align-items: center;
    gap: var(--s3);
    padding: var(--s3) var(--s4);
  }
  .empty p {
    margin: 0;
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
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
</style>
