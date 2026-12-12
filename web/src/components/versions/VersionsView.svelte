<script lang="ts">
  // The block « Versions » of the operations page: the cluster broker by broker now (1a), then the history by machine (1b).
  // Answered from the collection and the base, by the route `versions`.
  import { untrack } from 'svelte';
  import { windowMs } from '../TimeBand.svelte';
  import { api, type Versions } from '../../lib/api';
  import { t } from '../../lib/i18n';
  import { duration, timeOfDay } from '../../lib/format';
  import { LIVE_MS, Poll } from '../../lib/poll.svelte';
  import VersionsMap from './VersionsMap.svelte';
  import VersionsTimeline from './VersionsTimeline.svelte';

  let { cluster, at, win, brokerHref }: { cluster: string; at?: number | undefined; win: string | null; brokerHref: (id: number) => string } = $props();

  const poll = new Poll();
  let read = $state.raw<{ cluster: string; v: Versions; now: number } | null>(null);
  $effect(() => {
    const [c, d, w] = [cluster, at, win];
    untrack(() =>
      poll.start(async (signal) => {
        const to = d ?? Date.now();
        const v = await api.versions(c, to - windowMs(w), d === undefined ? 0 : to, signal);
        if (!signal.aborted) read = { cluster: c, v, now: to };
      }, true, LIVE_MS),
    );
    return () => poll.stop();
  });
  // The cluster that does not answer and has no reading: said, with the last contact the home screen shows, instead of waiting for ever.
  let lastContact = $state<number | undefined>(undefined);
  const unreadable = $derived(poll.status === 'waiting');
  $effect(() => {
    const c = cluster;
    if (!unreadable) return;
    const ctrl = new AbortController();
    api
      .fleet({ q: c }, ctrl.signal)
      .then((f) => {
        const x = f.items?.find((i) => i.id === c);
        if (!ctrl.signal.aborted) lastContact = x?.state === 'unreachable' ? x.last_contact : undefined;
      })
      .catch(() => {});
    return () => ctrl.abort();
  });
  const shown = $derived(read && read.cluster === cluster ? read : null);
</script>

{#if !shown}
  {#if poll.status === 'failed'}<div class="banner warn" data-testid="versions-failed">{t('versions.failed')}</div>{:else if unreadable}<div class="banner warn" data-testid="versions-unreadable">{lastContact ? t('versions.unreadable.last', { at: timeOfDay(lastContact) }) : t('versions.unreadable')}</div>{:else}<p class="muted loading">{t('common.loading')}</p>{/if}
{:else}
  <section class="panel zone" data-testid="versions-block">
    <header><h2>{t('versions.map.title')}</h2></header>
    <VersionsMap versions={shown.v} now={shown.now} {brokerHref} />
    <p class="small muted" data-testid="versions-read-at">{t('versions.readAt', { at: timeOfDay(shown.v.read_at || shown.now) })}{#if shown.v.partial} <span data-testid="versions-partial">{t('versions.partial')}</span>{/if}</p>
    {#if shown.v.stale && shown.v.read_at}<p class="banner warn" data-testid="versions-stale">{t('versions.stale', { at: timeOfDay(shown.v.read_at), age: duration(Math.max(0, shown.now - shown.v.read_at)) })}</p>{/if}
    {#if poll.status === 'failed'}<p class="banner warn" data-testid="versions-refailed">{t('versions.refail', { at: timeOfDay(shown.now) })}</p>{/if}
  </section>
  {#if (shown.v.brokers ?? []).length}
    <section class="panel zone" data-testid="versions-history">
      <header><h2>{t('versions.timeline.title')}</h2></header>
      <VersionsTimeline versions={{ ...shown.v, to: shown.v.to || shown.now }} {brokerHref} />
    </section>
  {/if}
{/if}

<style>
  .zone {
    padding: 0.55rem 0.8rem 0.7rem;
    margin-bottom: 0.6rem;
    min-width: 0;
  }
  h2 {
    margin: 0 0 0.45rem;
    font-size: 0.98rem;
  }
</style>
