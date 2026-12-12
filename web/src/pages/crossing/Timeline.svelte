<script lang="ts">
  // The Timeline view of a crossing: the strip of the commits of the group on the partitions of the topic, and the link to the messages around a date.
  // Nothing is read here: the page gives the timeline and keeps what was picked on it.
  import Icon from '../../components/Icon.svelte';
  import Info from '../../components/Info.svelte';
  import TimeStrip from '../../components/TimeStrip.svelte';
  import type { Crossing, Position, TopicTimeline } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { isStopped } from '../../lib/lag';
  import type { Poll } from '../../lib/poll.svelte';

  let { base, keep, group, topic, at, data, reading, positions, worst, timeline, tlPoll, picked, onpick }: {
    base: string;
    keep: (path: string, extra?: Record<string, string | undefined>) => string;
    group: string;
    topic: string;
    at: number | undefined;
    data: Crossing | null;
    reading: Crossing['reading'] | undefined;
    positions: Position[];
    worst: Position | undefined;
    timeline: TopicTimeline | null;
    tlPoll: Poll;
    picked: { ms: number; partition?: number } | null;
    onpick: (ms: number, partition?: number) => void;
  } = $props();
</script>

<section class="panel zone" aria-label={t('crossing.view.timeline')} data-testid="crossing-timeline">
  <header><h2>{t('crossing.view.timeline')}</h2><Info text={t('crossing.timelineHelp')} /></header>
  {#if timeline}
    <TimeStrip
      tl={timeline}
      commits={at === undefined ? new Map([[group, new Map(timeline.items.map((it) => [it.partition, it.commit ?? null]))]]) : new Map()}
      colours={new Map([[group, 'var(--accent)']])}
      stateOf={(_, p) => {
        const lag = positions.find((x) => x.partition === p)?.lag;
        return lag === undefined ? undefined : lag > 0 ? (isStopped(data!) ? 'stopped' : 'late') : 'ok';
      }}
      lags={new Map([[group, reading?.lag ?? 0]])}
      aggregate={positions.length > 48}
      canRead={at === undefined}
      emphasis
      fixed={picked?.ms}
      onpick={(ms, p) => onpick(ms, p)} />
    <!-- A click picks a date and stays here; the messages are one link away, around where the group stands on the partition. -->
    {#if at === undefined}
      {@const part = positions.find((x) => x.partition === (picked?.partition ?? worst?.partition))}
      <p class="small picked" data-testid="crossing-picked">
        {#if picked}<span class="muted">{t('crossing.picked', { date: dateTime(picked.ms, true) })}</span>{/if}
        {#if part?.commit !== undefined}
          <a href={keep(`${base}/messages`, { topic, partition: String(part.partition), around: String(part.commit), group })} data-testid="crossing-read-around"><Icon name="list" size={13} /> {t('crossing.readAround')} ↗</a>
          <span class="muted">{t('crossing.readAroundOf', { p: part.partition })}</span>
        {/if}
      </p>
    {/if}
  {:else if tlPoll.status === 'failed'}
    <p class="banner warn" data-testid="time-error">{t('common.error', { msg: tlPoll.message })}</p>
  {:else}
    <p class="muted loading">{t('common.loading')}</p>
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    min-width: 0;
  }
  .zone header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
    margin-bottom: var(--s1);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
</style>
