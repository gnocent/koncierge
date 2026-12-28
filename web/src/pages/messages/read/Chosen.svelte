<script lang="ts">
  // Before « Lire », the column of the thing chosen in the boxes: a partition or a consumer group, from what the screen has already
  // loaded. Nothing is asked of the cluster, nothing is read.
  import Around from '../../../components/frame/Around.svelte';
  import CurveIcon from '../../../components/CurveIcon.svelte';
  import type { TopicLog } from '../../../lib/api/messages';
  import type { TopicDetail, TopicTimeline } from '../../../lib/api/topics';
  import { duration, num } from '../../../lib/format';
  import { t, tn } from '../../../lib/i18n';
  import { keep } from '../../../lib/links';
  import { choiceOf, groupFacts, partFacts } from './before';
  import { dayOf } from './what';

  let { cluster, lu, log, detail, timeline, at }: {
    cluster: string;
    lu: string;
    log: TopicLog;
    detail: TopicDetail | null;
    timeline: TopicTimeline | null | false;
    at: number | undefined;
  } = $props();

  const choice = $derived(choiceOf(lu));
  // A day of which no step was collected is not a day without a message.
  const producedOf = (id: number) => {
    const day = timeline ? dayOf(timeline, new Set([id])) : null;
    return day?.total.some((v) => v !== null) ? day.produced : null;
  };
  const part = $derived(choice?.kind === 'partition' ? partFacts(choice.id, log.partitions, detail?.partitions, producedOf(choice.id)) : null);
  const group = $derived(choice?.kind === 'group' ? groupFacts(log.partitions, choice.name, log.offsets_at) : null);
  const list = (ids: number[]) => ids.join(', ');
  const age = (ms: number | null) => (ms === null ? '–' : duration(ms));
</script>

{#if choice?.kind === 'partition' && part}
  <div class="pick" data-testid="messages-pick-partition">
    <h4>{t('mread.pick.partition', { n: part.partition })}</h4>
    {#if part.leader !== undefined}<p>{part.leader === null ? t('mread.pick.noLeader') : t('mread.pick.leader', { n: part.leader })}</p>{/if}
    {#if part.replicas.length}<p>{t('mread.pick.replicas', { list: list(part.replicas) })}</p>{/if}
    {#if part.outOfSync.length}<p class="bad">{t('mread.pick.outOfSync', { list: list(part.outOfSync) })}</p>{/if}
    {#if part.start !== undefined && part.end !== undefined}<p>{t('mread.pick.offsets', { start: num(part.start), end: num(part.end) })}</p>{/if}
    {#if part.kept !== undefined}<p>{tn('mread.pick.kept', part.kept, { n: num(part.kept) })}</p>{/if}
    {#if part.produced !== null}<p>{t('mread.pick.produced', { n: num(part.produced) })}</p>{/if}
  </div>
{:else if choice?.kind === 'group' && group}
  <div class="pick" data-testid="messages-pick-group">
    <h4><CurveIcon name="people" size={16} /> {choice.name}</h4>
    <p class="muted">{t('mread.pick.group')}</p>
    <p class={group.state}>{t(`mread.pick.state.${group.state}` as Parameters<typeof t>[0])}</p>
    {#if group.unread !== null}<p>{t('mread.pick.ahead', { n: num(group.unread) })}</p>{:else}<p class="muted">{t('mread.pick.noPosition')}</p>{/if}
    {#if group.since !== null && log.offsets_at !== undefined}<p>{t('mread.pick.oldest', { d: age(log.offsets_at - group.since) })}</p>{/if}
    {#if group.worst.length}
      <h5>{t('mread.pick.worst')}</h5>
      {#each group.worst as w (w.partition)}<p>{t('mread.pick.worstLine', { p: w.partition, n: num(w.lag), d: age(w.behind) })}</p>{/each}
    {/if}
    <Around {cluster} target={{ kind: 'group', name: choice.name }} {keep} {at} titled />
  </div>
{/if}

<style>
  .pick {
    display: flex;
    flex-direction: column;
    gap: var(--s1);
    margin-bottom: var(--s3);
  }
  h4,
  h5,
  p {
    margin: 0;
  }
  h5 {
    margin-top: var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .bad {
    color: var(--bad);
  }
  .warn {
    color: var(--warn);
  }
</style>
