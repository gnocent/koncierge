<script lang="ts">
  // The job shown, in the right column: its name, state and figures, and its gestures. The gestures are the page's: this asks, the page sends.
  import type { Snippet } from 'svelte';
  import ObjectDetail from '../../components/group/draw/ObjectDetail.svelte';
  import Icon from '../../components/Icon.svelte';
  import Spark from '../../components/Spark.svelte';
  import Settings from './Settings.svelte';
  import { closed, jobActive, jobTitle, pauseReason } from '../../lib/actions';
  import type { MoveItemState, MoveJob, MoveProgress, MoveRow, MoveScope } from '../../lib/api';
  import { aboutClock, bytes, dateTime, duration, num } from '../../lib/format';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { footScope } from '../../lib/moves';
  import { codedOf, itemErrorText, originalOf } from '../../lib/refusals';
  import { curveCells, goingFor, hourRate } from './model';

  let {
    job,
    cluster,
    reorders,
    silent,
    drained,
    scope,
    failed,
    failedHref,
    canAct,
    canCancel,
    stoppable,
    busy,
    asking,
    undoing,
    retrying,
    failure,
    oncommand,
    onask,
    onundo,
    onretry,
    faster,
    typed,
    chosenPer,
    ontype,
    onrate,
    onpick,
    onper,
    pause,
    report,
    progress,
  }: {
    job: MoveJob;
    cluster: string;
    /** The last reading of a cluster that no longer answers (ms). */
    silent: number | undefined;
    /** A drain that is done says for itself what failed. */
    drained: string | undefined;
    scope: MoveScope | undefined;
    /** The first partition in failure, once the partitions of the job are read. */
    failed: MoveRow | undefined;
    /** The table, kept to the failures. */
    failedHref: string;
    /** A balance of the leaders: orders change, nothing is copied. */
    reorders: boolean;
    canAct: boolean;
    canCancel: boolean;
    stoppable: boolean;
    busy: boolean;
    asking: boolean;
    undoing: boolean;
    retrying: boolean;
    failure: string;
    oncommand: (what: 'pause' | 'resume' | 'cancel') => void;
    onask: (v: boolean) => void;
    onundo: () => void;
    onretry: () => void;
    faster: MoveProgress['faster'];
    typed: string | null;
    chosenPer: number | null;
    ontype: (v: string) => void;
    onrate: (e: SubmitEvent) => void;
    onpick: (n: number) => void;
    onper: () => void;
    /** What holds a paused job, when the server says it. */
    pause?: Snippet;
    /** How it ended: what was planned face to what happened. */
    report?: Snippet;
    progress?: MoveProgress;
  } = $props();

  const paused = $derived(job.state === 'paused');
  const states: MoveItemState[] = ['done', 'moving', 'failed', 'cancelled', 'pending'];
  const sum = (of: Partial<Record<MoveItemState, number>>) => states.reduce((n, s) => n + (of[s] ?? 0), 0);
  // `counts` holds the failed elections but not the done ones: read alone, a job of elections that succeeded would look like a total failure.
  const done = $derived({ ...job.counts, done: (job.counts.done ?? 0) + (job.elections?.done ?? 0) });

  // What holds the job or how it ends, the server's words first.
  const reason = $derived.by(() => {
    const said = job.reason;
    if (paused && said) return { text: t(reorders ? 'move.pausedLeaders' : 'move.paused', { reason: pauseReason(said) }), original: said };
    if (said?.startsWith('throttle_left:') || said === 'election_refused') return { text: pauseReason(said) };
    if (said) return { text: t('move.lastError', { msg: codedOf(said)?.code ? pauseReason(said) : said }), original: said };
    if (job.state === 'cancelling') return { text: t(reorders ? 'move.cancellingLeaders' : 'move.cancelling') };
    if (job.state === 'finishing') return { text: t(reorders ? 'move.finishingLeaders' : 'move.finishing') };
    if (job.state === 'cancelled') return { text: t(reorders ? 'move.cancelledLeaders' : 'move.cancelled') };
    return undefined;
  });
  const original = $derived.by(() => {
    const coded = reason?.original ? codedOf(reason.original) : undefined;
    return coded ? originalOf(coded) : undefined;
  });

  const estimate = $derived.by(() => {
    if (!job.estimate_low_s) return undefined;
    const low = duration(job.estimate_low_s * 1000);
    const high = job.estimate_high_s ? duration(job.estimate_high_s * 1000) : low;
    return high === low ? low : t('movesp.job.estimateRange', { low, high });
  });
  // The hour the estimate of the launch pointed to, in the bubble of its duration.
  const launchSaid = $derived(job.estimate_low_s ? t('movesp.job.estimateAbout', { time: aboutClock(job.created, job.estimate_low_s * 1000) }) : undefined);
  // The speed and the end are said of a job that runs and is read only.
  const live = $derived(job.state === 'running' && silent === undefined && !reorders ? progress : undefined);
  const rate = $derived.by(() => {
    if (!live) return undefined;
    const r = hourRate(live);
    const hour = r && r.span >= 3_600_000 && r.span <= 3_900_000;
    return { label: hour || !r ? t('movesp.job.rateHour') : t('movesp.job.rateSince', { d: duration(r.span) }), value: r ? `${bytes(r.rate)}/s` : '—', testid: 'move-rate-hour' };
  });
  const going = $derived(live?.eta?.state === 'running' ? goingFor(job, live.eta.end_ms) : null);
  const curve = $derived(progress && !reorders && progress.bytes_known ? curveCells(progress.samples, job.created) : null);
  let width = $state(0);
  const rows = $derived([
    { label: t('col.partitions'), value: t('move.of', { done: num(done.done ?? 0), total: num(sum(done)) }), testid: 'move-partitions' },
    ...(reorders ? [] : [{ label: t('move.bytes'), value: t('move.of', { done: bytes(job.bytes.done ?? 0), total: bytes(sum(job.bytes)) }), testid: 'move-bytes', whole: true }]),
    ...(estimate && !reorders ? [{ label: t('movesp.job.estimate'), value: estimate, title: launchSaid, testid: 'move-estimate' }] : []),
    ...(going ? [{ label: t('movesp.job.going'), value: duration(going.ms), tone: going.late ? ('warn' as const) : undefined, testid: 'move-going' }] : []),
    ...(rate ? [rate] : []),
    { label: t('movesp.job.who'), value: job.actor },
    { label: t('movesp.job.created'), value: dateTime(job.created), whole: true },
    ...(job.ended ? [{ label: t('movesp.job.ended'), value: dateTime(job.ended), whole: true }] : []),
  ]);
</script>

<div class="job" data-testid="move-sheet">
  <ObjectDetail icon="reassign" title={jobTitle(job.kind, job.target, job.request)} {rows} links={[]}>
    <span class="pill {job.state}" data-testid="move-state">{t(`move.state.${job.state}` as Key)}</span>
    {@render pause?.()}
    <!-- Gestures, failures and curve before the figures: they hold above the fold, under a machine too. -->
      <div class="gestures">
        {#if canAct}
          {#if job.state === 'running'}
            <button type="button" class="act" disabled={busy} onclick={() => oncommand('pause')} data-testid="move-pause"><Icon name="pause" size={14} /> {t('move.pause')}</button>
          {:else if paused}
            <button type="button" class="act" disabled={busy} onclick={() => oncommand('resume')} data-testid="move-resume"><Icon name="play" size={14} /> {t('move.resume')}</button>
          {/if}
          {#if !jobActive(job) && job.counts.failed && !reorders}
            <button type="button" class="act" aria-pressed={retrying} onclick={() => onretry()} data-testid="move-retry"><Icon name="replay" size={14} /> {t('move.retry')}</button>
          {/if}
          {#if !jobActive(job) && job.counts.done}
            <button type="button" class="act" aria-pressed={undoing} onclick={() => onundo()} data-testid="move-undo"><Icon name="undo" size={14} /> {t('move.undo')}</button>
          {/if}
        {/if}
        <!-- A cancel only undoes: an operator can still end a job of a cluster closed again to actions. -->
        {#if canCancel && stoppable}
          <button type="button" class="act danger" aria-pressed={asking} disabled={busy} onclick={() => onask(!asking)} data-testid="move-cancel"><Icon name="stop" size={14} /> {t('move.cancel')}</button>
        {/if}
      </div>
      {#if asking && stoppable}
        <div class="ask" data-testid="move-cancel-ask">
          <span>{t(reorders ? 'move.cancelAskLeaders' : 'move.cancelAsk')}</span>
          <button type="button" class="act danger" disabled={busy} onclick={() => oncommand('cancel')} data-testid="move-cancel-yes">{t('move.cancelYes')}</button>
          <button type="button" class="act" onclick={() => onask(false)} data-testid="move-cancel-no">{t('move.cancelNo')}</button>
        </div>
      {/if}
      {#if failure}<p class="banner warn" role="alert" data-testid="move-failure">{failure}</p>{/if}
      {#if job.counts.failed && !drained}
        <div class="failed" data-testid="move-failed">
          {#if failed}
            <h5>✗ {failed.t} p{failed.p}</h5>
            {#if failed.error}<p>{itemErrorText(failed.error)}</p>{/if}
            {#if jobActive(job) && !reorders}<p class="note">{t('movesp.job.retryLater')}</p>{/if}
            {#if job.counts.failed > 1}<a class="act" data-go href={failedHref}>{tn('movesp.job.failedMore', job.counts.failed - 1)}</a>{/if}
          {:else}
            <p>{tn('move.failedCount', job.counts.failed)}</p>
          {/if}
        </div>
      {/if}
      {#if curve && progress}
        <div class="curve" bind:clientWidth={width} data-testid="move-curve">
          <span>{t(progress.copied_at_least ? 'movesp.job.curveAtLeast' : 'movesp.job.curve')}</span>
          <Spark cells={curve.cells} from={curve.from} step={curve.step} max={progress.to_copy} w={width || 240} h={40} rich testid="move-curve-spark" name={t(progress.copied_at_least ? 'movesp.job.curveAtLeast' : 'movesp.job.curve')} read={(v) => bytes(v)} fmt={(v) => bytes(v)} />
        </div>
      {/if}
    {#if !reorders}
      <!-- A paused job, or a cluster not read, has no end to move. -->
      <Settings {job} {cluster} open={canAct && stoppable} {busy} faster={paused || job.state === 'cancelling' || silent !== undefined ? undefined : faster} {typed} {chosenPer} {ontype} {onrate} {onpick} {onper} />
    {/if}
    {#snippet below()}
      {#if job.elections}<p class="note" data-testid="move-elections">{t('move.elections.line', { done: tn('move.elections.done' as PluralKey, job.elections.done ?? 0), failed: tn('move.elections.failed' as PluralKey, job.elections.failed ?? 0) })}</p>{/if}
      {@render report?.()}
      {#if reason}
        <div class="why" data-testid="move-reason">
          {reason.text}
          {#if original}<details class="orig" data-testid="move-orig"><summary>{t('refusal.original')}</summary><pre>{original}</pre></details>{/if}
        </div>
      {/if}
      {#if silent !== undefined}
        <div class="banner warn" role="status" data-testid="move-silent">
          <b>{t('move.silent.title', { d: duration(Date.now() - silent) })}</b>
          <p>{t('move.silent.text', { time: dateTime(silent) })}</p>
        </div>
      {/if}
      {#if !canAct && jobActive(job) && closed(cluster, undefined) === 'reader'}
        <p class="note" data-testid="move-readonly"><Icon name="lock" size={14} /> {t('move.readonly')}</p>
      {/if}
      {#if job.kind === 'placement.rebalance' && job.request}<p class="note" data-testid="move-scope">{footScope(job, scope)}</p>{/if}
    {/snippet}
  </ObjectDetail>
</div>

<style>
  .job {
    min-width: 0;
  }
  .pill {
    display: inline-block;
    margin-bottom: var(--s2);
    padding: 0 var(--s2);
    border-radius: var(--r2);
    border: 1px solid var(--border);
    font-size: var(--t1);
    font-weight: 500;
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
  .curve {
    display: grid;
    min-width: 0;
    margin-bottom: var(--s2);
    color: var(--muted);
  }
  .note {
    margin: 0 0 var(--s2);
    color: var(--muted);
  }
  .gestures {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    margin: var(--s3) 0;
  }
  .gestures:empty {
    display: none;
  }
  .ask {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: 0 0 var(--s2);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--bad);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--bad) 6%, transparent);
  }
  .banner {
    margin: 0 0 var(--s2);
  }
  .banner p {
    margin: 0;
  }
  .why,
  .failed {
    margin: 0 0 var(--s2);
    overflow-wrap: anywhere;
  }
  .failed h5 {
    margin: var(--s3) 0 var(--s1);
    color: var(--bad-ink);
    font-size: var(--t2);
  }
  .failed p {
    margin: 0 0 var(--s1);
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
</style>
