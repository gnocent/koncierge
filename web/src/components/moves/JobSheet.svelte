<script lang="ts">
  // The sheet of the job shown, in the right column: what it is doing and why. Its gestures (pause, resume, retry, undo, cancel) are here; the commands stay in the page.
  import type { Snippet } from 'svelte';
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import { closed, jobActive, pauseReason, throttle, toMib } from '../../lib/actions';
  import { PER_BROKER_CHOICES, type MoveItemState, type MoveJob, type MoveProgress, type MoveScope } from '../../lib/api';
  import { bytes, dateTime, duration, num } from '../../lib/format';
  import { t, tn, type Key, type PluralKey } from '../../lib/i18n';
  import { footScope, perBrokerOf } from '../../lib/moves';
  import { codedOf } from '../../lib/refusals';

  let {
    job,
    cluster,
    progress,
    reorders,
    silent,
    canAct,
    drained,
    scope,
    orig,
    bar,
    sum,
    withElections,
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
    typed,
    chosenPer,
    ontype,
    onrate,
    onpick,
    onper,
  }: {
    job: MoveJob;
    cluster: string;
    progress: MoveProgress | undefined;
    reorders: boolean;
    silent: number | undefined;
    canAct: boolean;
    drained: string | undefined;
    scope: MoveScope | undefined;
    /** The original words of a refusal, folded. */
    orig: Snippet<[string]>;
    /** The bar of the states of a count. */
    bar: Snippet<[Partial<Record<MoveItemState, number>>]>;
    sum: (of: Partial<Record<MoveItemState, number>>) => number;
    withElections: (j: MoveJob) => Partial<Record<MoveItemState, number>>;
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
    /** What is typed in the rate field, null while untouched. */
    typed: string | null;
    /** The concurrency chosen and not yet applied. */
    chosenPer: number | null;
    ontype: (v: string) => void;
    onrate: (e: SubmitEvent) => void;
    onpick: (n: number) => void;
    onper: () => void;
  } = $props();

  const paused = $derived(job.state === 'paused');
  const lastError = (msg: string) => (codedOf(msg)?.code ? pauseReason(msg) : msg);
  const done = $derived(withElections(job));
  const wanted = $derived(Number(typed?.replace(',', '.')));
</script>

<div class="sheet" data-testid="move-sheet">
  <span class="pill {job.state}" data-testid="move-state">{t(`move.state.${job.state}` as Key)}</span>
  <div class="gestures">
    {#if canAct}
      {#if job.state === 'running'}
        <button class="act" disabled={busy} onclick={() => oncommand('pause')} data-testid="move-pause"><Icon name="pause" size={14} /> {t('move.pause')}</button>
      {:else if paused}
        <button class="act" disabled={busy} onclick={() => oncommand('resume')} data-testid="move-resume"><Icon name="play" size={14} /> {t('move.resume')}</button>
      {/if}
      {#if !jobActive(job) && job.counts.failed && !reorders}
        <button class="act" aria-pressed={retrying} onclick={() => onretry()} data-testid="move-retry"><Icon name="replay" size={14} /> {t('move.retry')}</button>
      {/if}
      {#if !jobActive(job) && job.counts.done}
        <button class="act" aria-pressed={undoing} onclick={() => onundo()} data-testid="move-undo"><Icon name="undo" size={14} /> {t('move.undo')}</button>
      {/if}
    {/if}
    <!-- A cancel only undoes: an operator can still end a job of a cluster closed again to actions. -->
    {#if canCancel && stoppable}
      <button class="act danger" aria-pressed={asking} disabled={busy} onclick={() => onask(!asking)} data-testid="move-cancel"><Icon name="stop" size={14} /> {t('move.cancel')}</button>
    {/if}
  </div>
  {#if asking && stoppable}
    <p class="ask" data-testid="move-cancel-ask">
      <span>{t(reorders ? 'move.cancelAskLeaders' : 'move.cancelAsk')}</span>
      <button class="act danger" disabled={busy} onclick={() => oncommand('cancel')} data-testid="move-cancel-yes">{t('move.cancelYes')}</button>
      <button class="act" onclick={() => onask(false)} data-testid="move-cancel-no">{t('move.cancelNo')}</button>
    </p>
  {/if}
  {#if failure}<p class="banner warn" role="alert" data-testid="move-failure">{failure}</p>{/if}
  {#if paused && job.reason}
    <div class="why" data-testid="move-reason">{t(reorders ? 'move.pausedLeaders' : 'move.paused', { reason: pauseReason(job.reason) })}{@render orig(job.reason)}</div>
  {:else if job.reason?.startsWith('throttle_left:') || job.reason === 'election_refused'}
    <p class="why" data-testid="move-reason">{pauseReason(job.reason)}</p>
  {:else if job.reason}
    <div class="why" data-testid="move-reason">{t('move.lastError', { msg: lastError(job.reason) })}{@render orig(job.reason)}</div>
  {:else if job.state === 'cancelling'}
    <p class="why" data-testid="move-reason">{t(reorders ? 'move.cancellingLeaders' : 'move.cancelling')}</p>
  {:else if job.state === 'finishing'}
    <p class="why" data-testid="move-reason">{t(reorders ? 'move.finishingLeaders' : 'move.finishing')}</p>
  {:else if job.state === 'cancelled'}
    <p class="why" data-testid="move-reason">{t(reorders ? 'move.cancelledLeaders' : 'move.cancelled')}</p>
  {/if}
  {#if job.counts.failed && !drained}<p class="why" data-testid="move-failed">{tn('move.failedCount', job.counts.failed)}</p>{/if}
  {#if silent !== undefined}
    <div class="banner warn" role="status" data-testid="move-silent">
      <b>{t('move.silent.title', { d: duration(Date.now() - silent) })}</b>
      <p>{t('move.silent.text', { time: dateTime(silent) })}</p>
    </div>
  {/if}
  {#if !canAct && jobActive(job) && closed(cluster, undefined) === 'reader'}
    <p class="muted small" data-testid="move-readonly"><Icon name="lock" size={14} /> {t('move.readonly')}</p>
  {/if}

  <div class="meters">
    <div class="meter" data-testid="move-partitions">
      <span class="muted">{t('col.partitions')}</span>
      {@render bar(done)}
      <b>{t('move.of', { done: num(done.done ?? 0), total: num(sum(done)) })}</b>
      {#if job.elections}<span class="muted small" data-testid="move-elections">{t('move.elections.line', { done: tn('move.elections.done' as PluralKey, job.elections.done ?? 0), failed: tn('move.elections.failed' as PluralKey, job.elections.failed ?? 0) })}</span>{/if}
    </div>
    <div class="meter" data-testid="move-bytes">
      <span class="muted">{t('move.bytes')}</span>
      {@render bar(job.bytes)}
      <b>{t('move.of', { done: bytes(job.bytes.done ?? 0), total: bytes(sum(job.bytes)) })}</b>
    </div>
  </div>

  <div class="foot">
    {#if canAct && stoppable && !reorders}
      <form class="rate" onsubmit={onrate}>
        <label>{t('placement.rate')}
          <input type="text" inputmode="decimal" autocomplete="off" value={typed ?? toMib(job.rate)} oninput={(e) => ontype(e.currentTarget.value)} data-testid="move-rate" />
        </label>
        <button type="submit" disabled={busy || !(wanted > 0)} data-testid="move-rate-apply">{t('move.rateApply')}</button>
      </form>
    {:else if !reorders}
      <span class="muted" data-testid="move-throttle">{t('move.throttle', { rate: throttle(job.rate) })}</span>
    {/if}
    {#if !reorders && jobActive(job)}
      {#if canAct && stoppable}
        <div class="conc" data-testid="move-concurrency">
          <span class="lab">{t('move.conc.label')} <Info text={t('move.conc.help')} /></span>
          <div class="blocks" role="group" aria-label={t('move.conc.label')}>
            {#each PER_BROKER_CHOICES as n (n)}
              <button type="button" aria-pressed={(chosenPer ?? perBrokerOf(job)) === n} disabled={busy} onclick={() => onpick(n)} data-testid={`move-conc-${n}`}>{n}</button>
            {/each}
          </div>
          <button type="button" disabled={busy || chosenPer === null || chosenPer === perBrokerOf(job)} onclick={onper} data-testid="move-conc-apply">{t('move.conc.apply')}</button>
        </div>
      {:else}
        <span class="muted" data-testid="move-conc-value">{' · '}{t('move.conc.value', { n: perBrokerOf(job) })}</span>
      {/if}
    {/if}
  </div>

  <p class="muted small">{t('move.by', { who: job.actor, date: dateTime(job.created) })}{#if !reorders && jobActive(job) && perBrokerOf(job) === 5}{' · '}{t('move.conc.since', { n: 5 })}{/if}</p>
  {#if job.ended}<p class="muted small">{t('move.ended', { date: dateTime(job.ended) })}</p>{/if}
  {#if job.kind === 'placement.rebalance' && job.request}<p class="muted small" data-testid="move-scope">{footScope(job, scope)}</p>{/if}
</div>

<style>
  .gestures {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .gestures:empty {
    display: none;
  }
  .ask {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
    margin: 0;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--bad);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--bad) 6%, transparent);
    font-size: var(--t2);
  }
  .sheet {
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  .sheet p,
  .sheet .why {
    margin: 0;
  }
  .why {
    font-size: var(--t2);
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .small {
    font-size: var(--t1);
  }
  .pill {
    justify-self: start;
    padding: 0 var(--s2);
    border-radius: var(--r2);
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
  .foot {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    font-size: var(--t2);
  }
  .conc {
    display: flex;
    align-items: flex-end;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  .conc .lab,
  .rate label {
    display: grid;
    gap: 0;
    font-size: var(--t1);
    color: var(--muted);
  }
  .blocks {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1);
  }
  .blocks button {
    min-width: 2.2rem;
    height: 1.9rem;
    padding: 0 var(--s2);
    border-radius: var(--r1);
    font-size: var(--t2);
  }
  .rate {
    display: flex;
    align-items: flex-end;
    gap: var(--s2);
  }
  .rate input {
    width: 10rem;
    padding-block: var(--s1);
    font-size: var(--t2);
    color: var(--text);
  }
  .rate button {
    padding-block: var(--s1);
    font-size: var(--t2);
  }
  .meters {
    display: grid;
    gap: var(--s2);
  }
  .meter {
    display: grid;
    gap: var(--s1);
    font-size: var(--t1);
    font-variant-numeric: tabular-nums;
  }
  .meter b {
    font-weight: 600;
  }
</style>
