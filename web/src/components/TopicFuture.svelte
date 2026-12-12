<script module lang="ts">
  import type { TopicDetail as Detail } from '../lib/api';
  /** What holds the purge back: the future of the summary, none for a topic that is only compacted (it deletes nothing by age). */
  export function futureOf(topic: Detail) {
    return topic.summary.policy && !topic.summary.policy.split(',').some((x: string) => x.trim() === 'delete') ? undefined : topic.summary.future;
  }
</script>

<script lang="ts">
  // v32 K-2: a message dated in the future holds back the purge by age of its segment and of the next ones. The sentence says the fact,
  // Kafka's rule and what is not touched; two preparations (a limit of the advance, the purge of one partition), never sent from here.
  import type { TopicDetail } from '../lib/api';
  import { duration, fullDate, num, shortTime, utc } from '../lib/format';
  import { tip } from '../lib/tip';
  import { t } from '../lib/i18n';
  import Icon from './Icon.svelte';

  const LIMIT = 'message.timestamp.after.max.ms';
  let {
    topic,
    canAct,
    onlimit,
    onpurge,
    canRead,
    readHref,
  }: {
    topic: TopicDetail;
    /** An operator, live, the cluster open: the preparations are offered. */
    canAct: boolean;
    onlimit: () => void;
    /** The purge of one partition, up to the position that follows the message. */
    onpurge: (partition: number, to: number) => void;
    /** The person may read messages here (an operator, or a reader where they are open to readers). */
    canRead: boolean;
    /** The messages of a partition around a position, read without a consumer group. */
    readHref: (partition: number, offset: number) => string;
  } = $props();

  // A topic that is only compacted deletes nothing by age: no purge to hold back, nothing to say.
  const future = $derived(futureOf(topic));
  const held = $derived(
    (future?.partitions ?? []).map((id: number) => {
      const p = topic.partitions?.find((x) => x.id === id);
      return { id, at: p?.newest?.at, offset: p?.newest?.offset, readAt: p?.newest?.read_at };
    }),
  );
  // The limit in force (the broker's included) when the server gave it, else what the topic sets.
  const limit = $derived(future?.limit_ms ?? (topic.config?.[LIMIT] !== undefined && topic.config[LIMIT] !== '' ? Number(topic.config[LIMIT]) : undefined));
  const limited = $derived(limit !== undefined && Number.isFinite(limit) && limit < 2 ** 62);
  const retentionMs = $derived(future?.retention_ms ?? (topic.config?.['retention.ms'] !== undefined ? Number(topic.config['retention.ms']) : undefined));
  const retention = $derived(retentionMs === undefined || !Number.isFinite(retentionMs) ? '?' : retentionMs < 0 ? t('retention.unlimited') : duration(retentionMs));
  const bytes = $derived(future?.retention_bytes);
  const clock = $derived(future?.clock === 'LogAppendTime' ? t('topic.newest.clock.broker') : future?.clock === 'CreateTime' ? t('topic.newest.clock.producer') : '');
  const stamp = (readAt: number | undefined) => (readAt ? t('topic.future.stamp', { read: shortTime(readAt), clock: clock ? ` (${clock})` : '' }) : '');
</script>

{#if future && held.length}
  <!-- The sentence that titles it is the advice of « Que faire ? » (`topic-future`): this is what follows it. -->
  <div class="future" data-testid="topic-future-detail">
    {#each held as h (h.id)}
      <p class="say" data-testid={`topic-future-${h.id}`} use:tip={h.at !== undefined && h.at >= 0 ? utc(h.at) : ''}>{t('topic.future.say', { p: h.id, at: h.at !== undefined && h.at >= 0 ? fullDate(h.at) : '?', offset: h.offset !== undefined && h.offset >= 0 ? num(h.offset) : '?' })} <span class="muted">{stamp(h.readAt)}</span></p>
    {/each}
    {#if future.until}
      <p class="say">{t(held.length > 1 ? 'topic.future.untilMany' : 'topic.future.until', { d: fullDate(future.until), r: retention })}{#if bytes !== undefined && bytes > 0} {t('topic.future.bytes', { b: num(bytes) })}{/if}</p>
    {/if}
    <p class="sayline">{limited ? t('topic.future.limited', { v: num(limit ?? 0) }) : t('topic.future.unlimited')}</p>
    {#if canAct}
      <div class="row">
        {#if !limited}<button class="act" onclick={onlimit} data-testid="topic-future-limit">{t('topic.future.prepareLimit')}</button>{/if}
        {#each held as h (h.id)}
          {#if h.offset !== undefined && h.offset >= 0}
            <button class="act" onclick={() => onpurge(h.id, (h.offset ?? 0) + 1)} data-testid={`topic-future-purge-${h.id}`}>{held.length > 1 ? t('topic.future.preparePurgeOf', { p: h.id }) : t('topic.future.preparePurge')}</button>
          {/if}
        {/each}
      </div>
    {/if}
    {#if canRead}
      <div class="row">
        {#each held as h (h.id)}
          {#if h.offset !== undefined && h.offset >= 0}
            <a data-go class="act" href={readHref(h.id, h.offset)} data-testid={`topic-future-read-${h.id}`}><Icon name="list" size={14} /> {held.length > 1 ? t('topic.future.readOf', { p: h.id }) : t('topic.future.read')} ↗</a>
          {/if}
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style>
  .future {
    display: grid;
    gap: var(--s1);
    margin-top: var(--s1);
  }
  .say,
  .sayline {
    margin: 0;
  }
  .sayline {
    color: var(--muted);
    font-size: var(--t1);
  }
  .row {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s2);
  }
</style>
