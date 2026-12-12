<script lang="ts">
  import { session } from '../../lib/session.svelte';
  // The band of the follow-up of a job: what it copies for real against the throttle, when it should end (said as an estimate,
  // with its range), how much is done, and what its preview estimated at the launch. Everything is read from the progress that the
  // server gives, itself read from the collection: nothing is asked of the cluster.
  import Info from '../Info.svelte';
  import { jobActive, throttle, toMib } from '../../lib/actions';
  import type { MoveJob, MoveProgress } from '../../lib/api';
  import { aboutClock, bytes, duration, num, shortTime } from '../../lib/format';
  import { href } from '../../lib/router.svelte';
  import { t, tn } from '../../lib/i18n';
  import { endClock, endRange, launchEnd, liveRate, stalledSince } from '../../lib/moves';

  let { job, progress, same }: { job: MoveJob; progress: MoveProgress | undefined; same?: number } = $props();

  const eta = $derived(progress?.eta);
  const samples = $derived(progress?.samples ?? []);
  const state = $derived(eta?.state ?? 'measuring');
  const moving = $derived(job.counts.moving ?? 0);
  const launch = $derived(launchEnd(job));
  const left = $derived(progress ? Math.max(0, progress.to_copy - progress.copied) : 0);
  const done = $derived(progress ? Math.min(100, Math.round((progress.copied / Math.max(1, progress.to_copy)) * 100)) : 0);
  const range = $derived(endRange(eta));
  const live = $derived(liveRate(samples));
  const since = $derived(stalledSince(samples) ?? job.updated);
  const held = $derived(eta && job.rate > 0 ? Math.min(100, Math.round((eta.rate_per_receiver / job.rate) * 100)) : 0);
  // Said once at each poll: the clock of the screen only tells how long is left, the hour of the end is the server's.
  const remaining = $derived(eta?.end_ms ? duration(Math.max(0, eta.end_ms - Date.now())) : '');
  // The range of the speeds of the last hour, said once when it differs as it is written.
  const hour = $derived.by(() => {
    if (!eta?.hour_low || !eta.hour_high) return undefined;
    const [low, high] = [Math.round(toMib(eta.hour_low)), Math.round(toMib(eta.hour_high))];
    return low === high ? undefined : { low: num(low), high: throttle(eta.hour_high) };
  });
  // The last reading of the sizes that the figures stand on: said when no reading has come for a while.
  const lastRead = $derived(eta?.sizes_at ?? progress?.sizes_at);
  // The launch estimate is one figure when its two bounds say the same.
  const launchOne = $derived(!!job.estimate_low_s && (!job.estimate_high_s || duration(job.estimate_high_s * 1000) === duration(job.estimate_low_s * 1000)));
</script>

{#if progress && jobActive(job)}
  <div class="band" data-testid="move-band" data-eta={state}>
    {#if state === 'interrupted'}
      <div class="stale" data-testid="move-interrupted" role="status">
        <b>{t('move.band.interrupted')}</b>
        {t('move.band.interruptedAt', { time: lastRead ? shortTime(lastRead) : '—' })}
      </div>
    {/if}
    <div class="bt" data-testid="move-speed">
      <div class="bb">
        <span class="bl">{t('move.band.rate')} <Info text={t('move.band.rateHelp')} /></span>
        {#if state === 'running'}
          <span class="bv" data-testid="move-speed-value">{throttle(eta!.rate_per_receiver)} <small>{t('move.band.on', { limit: throttle(job.rate) })}</small></span>
          <div class="rbar"><i style:width={`${held}%`}></i><u style:left="100%"></u></div>
          <span class="bd">{tn('move.band.total', eta!.receivers, { rate: throttle(eta!.rate) })}{#if hour} · <span data-testid="move-speed-hour">{t('move.band.hour', hour)}</span>{/if}</span>
        {:else if state === 'paused'}
          <span class="bv dim" data-testid="move-speed-value">{throttle(live?.perReceiver ?? 0)}</span>
          <span class="bd">{moving ? tn('move.band.pausedRate', moving) : ''}</span>
        {:else if state === 'stalled'}
          <span class="bv bad" data-testid="move-speed-value">{throttle(0)}</span>
          <span class="bd">{t('move.band.since', { time: shortTime(since) })}</span>
        {:else if state === 'interrupted'}
          <span class="bv dim" data-testid="move-speed-value">{t('move.band.interrupted')}</span>
        {:else if state === 'partial'}
          <span class="bv dim" data-testid="move-speed-value">{t('move.band.partial')}</span>
          <span class="bd" data-testid="move-muted">{tn('move.band.partialMuted', eta?.muted?.length ?? 1, { ids: (eta?.muted ?? []).join(', ') })}</span>
        {:else if state === 'bytes_unknown'}
          <span class="bv dim" data-testid="move-speed-value">{t('move.band.unknown')}</span>
          <span class="bd">{t('move.band.noSizes')} {#if session.info?.super}<a href={href('/koncierge/rights')}>{t('move.band.rights')} ↗</a>{/if}</span>
        {:else}
          <span class="bv dim" data-testid="move-speed-value">{t('move.band.measuring')}</span>
          <span class="bd">{tn('move.band.readings', Math.min(samples.length, 3))}</span>
        {/if}
      </div>
    </div>

    <div class="bt eta" data-testid="move-end" data-state={state}>
      <div class="bb">
        <span class="bl">{t('move.band.end')} <span class="estp" data-testid="move-estimate-pill">{t('move.band.estimate')}</span>
          {#if eta}<Info text={t('move.band.endHelp', { rate: throttle(eta.rate), left: bytes(left) })} />{/if}</span>
        {#if (state === 'running' || state === 'bytes_unknown') && eta?.end_ms}
          <span class="bv" data-testid="move-end-value">{endClock(eta)}</span>
          <span class="bd">{#if state === 'bytes_unknown'}{t('move.band.endRough')}{:else}{#if range}{t('move.band.endRange', range)} · {/if}{t('move.band.endLeft', { d: remaining })}{/if}</span>
        {:else if state === 'paused'}
          <span class="bv dim" data-testid="move-end-value">{t('move.band.suspended')}</span>
          <span class="bd">{t('move.band.suspendedHint', { time: shortTime(job.updated) })}</span>
        {:else if state === 'interrupted' || state === 'partial'}
          <span class="bv" data-testid="move-end-value">{t('move.band.endUnknown')}</span>
          <span class="bd">{state === 'interrupted' ? t('move.band.interruptedEnd') : t('move.band.partialEnd')}</span>
        {:else if state === 'stalled' || state === 'bytes_unknown'}
          <span class="bv" data-testid="move-end-value">{t('move.band.endUnknown')}</span>
          <span class="bd">{#if same !== undefined}{t('move.band.sameTarget', { id: same })} <a href={href(`/c/${job.cluster}/b/${same}`)}>{t('broker.title', { id: same })} ↗</a>{/if}</span>
        {:else if launch}
          <span class="bv" data-testid="move-end-value">{shortTime(launch.low)}{#if launch.high} {t('move.band.launchTo')} {shortTime(launch.high)}{/if}</span>
          <span class="bd">{t('move.band.endLaunch')}</span>
        {:else}
          <span class="bv dim" data-testid="move-end-value">{t('move.band.measuring')}</span>
        {/if}
      </div>
    </div>

    <div class="bt" data-testid="move-done">
      <div class="bb">
        <span class="bl">{t('move.band.done')}</span>
        <span class="bv">{bytes(progress.copied)} <small>{t('move.band.doneOf', { total: bytes(progress.to_copy), pct: num(done) })}</small></span>
        <span class="bd">{tn('move.band.doneDetail', Object.values(job.counts).reduce((n, v) => n + (v ?? 0), 0), { done: num(job.counts.done ?? 0), moving: num(moving), copied: bytes(Math.max(0, progress.copied - (job.bytes.done ?? 0))) })}</span>
      </div>
    </div>

    {#if launch}
      <div class="bt dim" data-testid="move-launch">
        <div class="bb">
          <span class="bl">{t('move.band.launch')}
            <Info text={t('move.band.launchHelp', { time: shortTime(job.created), low: duration(job.estimate_low_s! * 1000), high: job.estimate_high_s ? t('move.band.launchHigh', { high: duration(job.estimate_high_s * 1000) }) : '' })} /></span>
          <span class="bv" data-testid="move-launch-value">{launchOne && job.estimate_high_s ? t('move.band.launchOne', { low: duration(job.estimate_low_s! * 1000) }) : job.estimate_high_s ? t('move.band.launchValue', { low: duration(job.estimate_low_s! * 1000), high: duration(job.estimate_high_s * 1000) }) : t('move.band.launchLow', { low: duration(job.estimate_low_s! * 1000) })}</span>
          <span class="bd">{launchOne && job.estimate_high_s ? t('move.band.launchAbout', { from: aboutClock(launch.low, 0) }) : launch.high ? t('move.band.launchEnds', { from: shortTime(launch.low), to: shortTime(launch.high) }) : t('move.band.launchEnd', { from: shortTime(launch.low) })}
            {#if eta?.end_ms}· {t('move.band.atPace', { d: duration(eta.end_ms - job.created) })}{/if}</span>
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .band {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(100%, 12rem), 1fr));
    gap: var(--s2);
    margin: 0 0 var(--s1);
  }
  .stale {
    grid-column: 1 / -1;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-left: 4px solid var(--warn);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--warn) 8%, var(--panel));
    font-size: var(--t1);
  }
  .bt {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s2);
    border: 1px solid var(--tile-border);
    border-radius: var(--r2);
    background: var(--surface);
    min-width: 0;
  }
  .bb {
    min-width: 0;
    flex: 1;
    display: flex;
    flex-direction: column;
    gap: 0;
  }
  .bl {
    font-size: var(--t1);
    color: var(--muted);
    display: flex;
    align-items: center;
    gap: var(--s1);
    flex-wrap: wrap;
  }
  .bv {
    font-size: var(--t3);
    font-weight: 600;
    font-variant-numeric: tabular-nums;
    line-height: 1.25;
  }
  .bv small {
    font-size: var(--t1);
    font-weight: 500;
    color: var(--muted);
  }
  .bv.dim,
  .bt.dim .bv {
    color: var(--muted);
  }
  .bv.bad {
    color: var(--bad-ink);
  }
  .bd {
    font-size: var(--t1);
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .bt.eta {
    border-color: color-mix(in srgb, var(--accent) 48%, var(--border));
    background: linear-gradient(180deg, color-mix(in srgb, var(--accent) 9%, transparent), transparent);
  }
  .estp {
    display: inline-flex;
    align-items: center;
    padding: 0 var(--s1);
    border-radius: 999px;
    font-size: var(--t1);
    font-weight: 600;
    letter-spacing: 0.02em;
    border: 1px dashed var(--accent);
    color: var(--accent);
    background: var(--accent-soft);
    white-space: nowrap;
  }
  .rbar {
    position: relative;
    height: 8px;
    border-radius: var(--r1);
    background: color-mix(in srgb, var(--role-follower) 25%, transparent);
    margin-top: var(--s1);
  }
  .rbar i {
    position: absolute;
    inset: 0 auto 0 0;
    border-radius: var(--r1);
    background: var(--role-moving);
  }
  .rbar u {
    position: absolute;
    top: -3px;
    bottom: -3px;
    width: 2px;
    background: var(--text);
    opacity: 0.55;
  }
</style>
