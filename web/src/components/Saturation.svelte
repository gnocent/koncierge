<script lang="ts">
  // When the disks of a broker, or of a machine, will be full, by the trend of the last days:
  // one line a disk that fills, or a single word when it is too soon to say. A disk that is
  // steady or falling has no line. The colour is the state: red under two days, amber within
  // the delay of the alerts, plain beyond. Live only: the trend is that of now.
  import { untrack } from 'svelte';
  import { ApiError, api, type Saturation, type SaturationItem } from '../lib/api';
  import { ratio } from '../lib/metrics';
  import { Poll } from '../lib/poll.svelte';
  import { t } from '../lib/i18n';
  import { fillTone, fullDelay } from '../lib/saturation';
  import { clusters } from '../lib/clusters.svelte';
  import { dateTime } from '../lib/format';
  import CurveIcon from './CurveIcon.svelte';
  import Info from './Info.svelte';
  import { fullSoon } from '../lib/fullDay';
  import { fullDaysLeft, fullPace } from '../lib/diskFull';

  let {
    cluster,
    scope,
    name,
    at,
  }: {
    cluster: string;
    scope: 'broker' | 'host';
    /** The broker id, or the host name. */
    name: string;
    at: number | undefined;
  } = $props();

  // The server keeps its reading for five minutes: asking every minute is plenty.
  const EVERY_MS = 60_000;
  const poll = new Poll();
  let answer = $state.raw<Saturation | null>(null);

  $effect(() => {
    const [c, d] = [cluster, at];
    untrack(() => {
      answer = null;
      if (d !== undefined) return poll.stop();
      poll.start(async (signal) => {
        try {
          const r = await api.saturation(c, signal);
          if (!signal.aborted) answer = r;
        } catch (e) {
          if (!(e instanceof ApiError && e.code === 'no_projection')) throw e;
          answer = null;
        }
      }, true, EVERY_MS);
    });
    return () => poll.stop();
  });

  const mine = $derived((answer?.items ?? []).filter((i) => i.scope === scope && i.name === name));
  const fills = $derived(mine.filter((i) => i.status === 'full_in' && i.full_on !== undefined).map((i) => ({ ...i, days_left: fullDaysLeft(i, answer?.at ?? Date.now()) ?? 0 })));
  const tooShort = $derived(mine.some((i) => i.status === 'insufficient_history'));
  const tone = (i: { days_left: number }) => fillTone(i.days_left, answer?.days ?? 0) ?? 'calm';
  const target = $derived(Math.round(clusters.diskTarget(cluster) * 100));
  const words = (i: SaturationItem & { days_left: number }) => {
    if (scope === 'host') return t('sat.fullInMount', { mount: i.item ?? '', d: fullDelay(i.days_left) });
    // A broker: the objective of filling first, then the full disk.
    if (i.target_days === undefined) return t('sat.fullIn', { d: fullDelay(i.days_left) });
    return i.target_days === 0
      ? t('sat.targetOver', { pct: target, d: fullDelay(i.days_left) })
      : t('sat.targetIn', { pct: target, t: fullDelay(i.target_days), d: fullDelay(i.days_left) });
  };
</script>

{#if fills.length || tooShort}
  <div class="sat" data-testid="saturation" data-scope={scope}>
    {#each fills as i (i.item ?? '')}
      {@const pace = fullPace(i)}
      <p class="line {tone(i)}" data-testid="saturation-line" data-tone={tone(i)} title={fullSoon(i.full_on) ? dateTime(i.full_on!) : undefined}>
        <CurveIcon name="disk" size={18} testid="saturation-icon" />
        <strong>{words(i)}</strong>
        {#if pace}<span class="muted small">{t('sat.perDay', { n: ratio(pace) })}</span>{/if}
      </p>
    {/each}
    {#if tooShort}
      <p class="line calm muted small" data-testid="saturation-short"><CurveIcon name="disk" size={18} testid="saturation-icon" />{t('sat.tooShort')}</p>
    {/if}
    <Info text={t('sat.help')} />
  </div>
{/if}

<style>
  .sat {
    grid-column: 1 / -1;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s4);
    margin: var(--s1) 0 var(--s1);
  }
  .line {
    display: inline-flex;
    align-items: center;
    gap: var(--s1);
    margin: 0;
  }
  .small {
    font-size: var(--t1);
  }
  .severe strong {
    color: var(--bad-ink);
  }
  .warn strong {
    color: var(--warn-ink);
  }
</style>
