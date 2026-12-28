<script lang="ts">
  // The band « Leaders retirés » (figures 4c to 4e): the demotions of leaders still open, the leaders their brokers still hold (do not
  // restart yet), and the way back, whole or only what is ready. Read from the last collection; when the state cannot be judged it says
  // so and gives no count.
  import { untrack } from 'svelte';
  import { api, type Demotion, type LeadershipAway } from '../../lib/api';
  import { timeOfDay } from '../../lib/format';
  import { t, tk, tn, type PluralKey } from '../../lib/i18n';
  import { LIVE_MS, Poll } from '../../lib/poll.svelte';
  import { enc } from '../../lib/router.svelte';
  import PlacementAction from '../PlacementAction.svelte';

  let { cluster, operates = true, shut, broker, quiet = false, onundo, reset = 0 }: {
    cluster: string;
    /** Display filter only: keeps the retirements that concern this broker. It changes nothing of what a gesture sends. */
    broker?: number;
    /** Says only that the removals could not be read, whole or in part: none is listed (another line of the screen is chosen). */
    quiet?: boolean;
    operates?: boolean;
    /** Why the gestures are closed (a reader, a cluster closed to actions): they stay in place, grey, and say it; without it, a closed cluster offers none. */
    shut?: string;
    /** Called when « Rendre » opens: the page closes its own write form (one form at a time). Without it nothing else moves. */
    onundo?: () => void;
    /** A new value closes the panel of « Rendre » (the page opened a gesture of its own). */
    reset?: number;
  } = $props();
  const ACTIVE = ['running', 'paused', 'cancelling', 'finishing'];

  const poll = new Poll();
  let read = $state.raw<{ cluster: string; a: LeadershipAway } | null>(null);
  // A reading that fails is said, with the hour: the last count is not shown as if it still held.
  let failed = $state.raw<{ cluster: string; at: number } | null>(null);
  let undoing = $state<{ job: number; ready: boolean } | null>(null);
  $effect(() => {
    const c = cluster;
    untrack(() =>
      poll.start(async (signal) => {
        try {
          const a = await api.leadershipAway(c, signal);
          if (!signal.aborted) [read, failed] = [{ cluster: c, a }, null];
        } catch (e) {
          if (!signal.aborted) failed = { cluster: c, at: Date.now() };
          throw e;
        }
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });
  // The panel of « Rendre » / « Reprendre » exists only while the gesture is open, and only for the cluster it was opened on.
  const open = $derived(operates);
  $effect(() => {
    cluster;
    untrack(() => (undoing = null));
  });
  $effect(() => {
    void reset;
    untrack(() => (undoing = null));
  });
  const ask = (job: number, ready: boolean) => {
    undoing = { job, ready };
    onundo?.();
  };
  $effect(() => {
    if (!open) untrack(() => (undoing = null));
  });
  const now = $derived(read && read.cluster === cluster ? read : null);
  const lost = $derived(failed && failed.cluster === cluster ? failed : null);
  const leaders = (b: number) => (lost ? undefined : now?.a.leaders?.[String(b)]);
  const list = $derived(quiet ? [] : broker === undefined ? (now?.a.demotions ?? []) : (now?.a.demotions ?? []).filter((d) => d.away.includes(broker)));
  const unknown = $derived(now?.a.unknown ?? '');
  const brokersOf = (d: Demotion) => [...d.away].sort((x, y) => x - y);
  const names = (d: Demotion) => brokersOf(d).join(', ');
  const top = $derived(Math.max(1, ...list.flatMap((d) => brokersOf(d).map((b) => leaders(b) ?? 0))));
  const why = (code: string) => tk(`leadership.why.${code}`, {}, t('leadership.why.other', { code }));
</script>

{#if lost || (now && (unknown || list.length || now.a.partial))}
  <section class="away" data-testid="leadership-away" data-unknown={unknown ? 'true' : 'false'}>
    <header><h3>{t('leadership.title')}</h3></header>
    {#if lost}<p class="said unknown" role="status" data-testid="leadership-away-failed">{t('leadership.failed', { at: timeOfDay(lost.at) })}</p>{/if}
    {#if unknown && !lost}
      <p class="said unknown" role="status" data-testid="leadership-away-unknown">{t('leadership.unknown', { why: why(unknown) })}</p>
    {/if}
    {#if now?.a.partial}
      <p class="said unknown" role="status" data-testid="leadership-away-partial">{t('leadership.partial')}</p>
    {/if}
    {#each lost && !now ? [] : list as d (d.job)}
      <div class="one" data-testid={`leadership-away-${d.job}`} data-state={d.state} data-held={d.held ?? ''}>
        <p class="said" class:hold={(d.held ?? 0) > 0} data-testid="leadership-away-held">
          {#if lost || d.held === undefined}
            {t('leadership.heldUnknown', { brokers: names(d) })}
          {:else if d.held > 0}
            {tn('leadership.held' as PluralKey, d.held, { brokers: names(d) })}
          {:else}
            {tn('leadership.ready' as PluralKey, d.open, { brokers: names(d) })}
          {/if}
        </p>
        <p class="muted small">{t('leadership.job', { job: d.job })} · {tk(`leadership.state.${d.state}`, {}, '')}{d.failed > 0 ? ` ${tn('leadership.refused' as PluralKey, d.failed)}` : ''}</p>
        <div class="chips">
          {#each brokersOf(d) as b (b)}
            {@const n = leaders(b)}
            <span class="chip" class:hold={(n ?? 0) > 0} data-broker={b} data-leaders={n ?? ''}>
              <b>{b}</b>
              {#if n !== undefined}<span class="bar" aria-hidden="true"><i style:width={`${Math.round((n / top) * 100)}%`}></i></span><span class="n">{tn('leadership.chip' as PluralKey, n)}</span>{:else}<span class="n muted">{lost ? t('leadership.chipUnknown') : t('leadership.retired')}</span>{/if}
            </span>
          {/each}
        </div>
        <div class="acts">
          {#if (operates || shut) && d.state === 'paused'}
            {#if shut && !operates}
              <button type="button" class="act closed" aria-disabled="true" title={shut} data-testid="leadership-away-resume">{t('leadership.resume')}</button>
            {:else}
              <a data-go class="act" href={`/c/${enc(cluster)}/moves?job=${d.job}`} data-testid="leadership-away-resume">{t('leadership.resume')}</a>
            {/if}
          {:else if (operates || shut) && !ACTIVE.includes(d.state) && !lost}
            {@const waiting = d.not_ready ?? 0}
            {@const ready = d.ready ?? 0}
            {#if shut && !operates}
              <button type="button" class="act closed" aria-disabled="true" title={shut} data-testid="leadership-away-back">{t('leadership.backAll')}</button>
              {#if ready > 0}
                <button type="button" class="act closed" aria-disabled="true" title={shut} data-testid="leadership-away-back-ready">{t('leadership.backReady', { n: ready })}</button>
              {/if}
              <span class="muted small" data-testid="leadership-away-back-closed">{shut}</span>
            {:else}
              <button type="button" class="act" disabled={waiting > 0} title={waiting > 0 ? tn('leadership.backWhy' as PluralKey, waiting) : undefined} onclick={() => ask(d.job, false)} data-testid="leadership-away-back">{t('leadership.backAll')}</button>
              {#if ready > 0}
                <button type="button" class="act" onclick={() => ask(d.job, true)} data-testid="leadership-away-back-ready">{t('leadership.backReady', { n: ready })}</button>
              {/if}
              {#if waiting > 0}<span class="muted small" data-testid="leadership-away-back-why">{tn((ready > 0 ? 'leadership.backWhy' : 'leadership.nothingReady') as PluralKey, waiting)}</span>{/if}
            {/if}
          {/if}
          <a href={`/c/${enc(cluster)}/moves?job=${d.job}`} data-testid="leadership-away-job">{t('leadership.see')} ↗</a>
        </div>
      </div>
    {/each}
    {#if !quiet && !lost && (now?.a.left ?? 0) > 0}<p class="muted small" data-testid="leadership-away-left">{tn('leadership.left' as PluralKey, now?.a.left ?? 0)}</p>{/if}
    {#if undoing && open}
      {#key `${undoing.job}-${undoing.ready}`}
        <PlacementAction {cluster} kind="undo" job={undoing.job} readyOnly={undoing.ready} onclose={() => (undoing = null)} />
      {/key}
    {/if}
  </section>
{/if}

<style>
  .act.closed {
    cursor: not-allowed;
  }
  .away {
    border: 1px solid var(--line, #8884);
    border-radius: var(--r1);
    padding: var(--s2) var(--s3) var(--s3);
    margin-bottom: var(--s2);
    display: grid;
    gap: var(--s2);
    min-width: 0;
  }
  h3 {
    margin: 0;
    font-size: var(--t2);
  }
  .said {
    margin: 0;
    font-weight: 600;
  }
  .said.hold,
  .said.unknown {
    color: var(--warn);
  }
  .one {
    display: grid;
    gap: var(--s1);
  }
  .one p {
    margin: 0;
  }
  .chips {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
  .chip {
    display: grid;
    grid-template-columns: auto 5.5rem auto;
    align-items: center;
    gap: var(--s1);
    padding: var(--s1) var(--s2);
    border: 1px solid var(--line, #8884);
    border-radius: var(--r1);
  }
  .chip.hold {
    border-color: var(--warn);
  }
  .bar {
    height: 0.4rem;
    background: var(--line, #8884);
    border-radius: var(--r1);
    overflow: hidden;
  }
  .bar i {
    display: block;
    height: 100%;
    background: var(--warn);
  }
  .acts {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
    align-items: center;
  }
</style>
