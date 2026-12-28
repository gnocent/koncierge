<script lang="ts">
  import See from '../frame/See.svelte';
  import Ways from '../frame/Ways.svelte';
  // The column of a replay, under « Que faire ? »: why it stopped, what can be done about it, what it is, who reads its target and the ways
  // to its other screens. A topic picked in the drawing takes its place: the replays that read or write it, and its own screens. The commands
  // belong to the page, which gives the buttons as a snippet.
  import type { ComponentProps, Snippet } from 'svelte';
  import Around from '../frame/Around.svelte';
  import type { ReplayDetail, ReplayJob } from '../../lib/api/actions';
  import { replayReason, replayTarget } from '../../lib/actions';
  import { bytes, num } from '../../lib/format';
  import { when } from '../../lib/groupSay';
  import { t, tn, type Key } from '../../lib/i18n';
  import { href } from '../../lib/router.svelte';
  import { keptOf, stopOf } from '../../pages/replays/top';

  let {
    job,
    now,
    readers,
    sourceHref,
    targetBox,
    journalHref,
    topic,
    gestes,
  }: {
    job: ReplayJob;
    /** When it was read (ms). */
    now: number;
    /** The consumer groups of the target; absent when not known. */
    readers?: ReplayDetail['target_readers'];
    /** The topic read, a page of the cluster. */
    sourceHref: string;
    /** Where the box of the links of the topic written reads it; absent on a cluster the account cannot see. */
    targetBox?: { cluster: string; keep: ComponentProps<typeof Around>['keep'] };
    journalHref: string;
    /** The topic picked in the drawing; its screens are absent when it is on a cluster the account cannot see. */
    topic?: {
      side: 'source' | 'target';
      name: string;
      /** The replays that read it, or write it. */
      jobs: ReplayJob[];
      /** The past ones, filtered on this topic. */
      pastHref: string;
      /** Where the box of its links reads it; absent on a cluster the account cannot see. */
      box?: { cluster: string; keep: ComponentProps<typeof Around>['keep'] };
      onjob: (id: number) => void;
      onclose: () => void;
    };
    gestes: Snippet<[ReplayJob]>;
  } = $props();

  const target = $derived(replayTarget(job.target, job.target_cluster));
  const kept = $derived(keptOf(job, now));
  // Kafka refused for a missing right: the screen of the rights of Koncierge says which one.
  const denied = $derived(stopOf(job)?.why === 'error' && /authori[sz]/i.test(job.reason ?? ''));
  const filters = $derived([job.spec.key ? `${t('messages.key')} ~ ${job.spec.key}` : '', job.spec.value ? `${t('messages.value')} ~ ${job.spec.value}` : ''].filter(Boolean).join(' · '));
  const at = (ms: number) => when(ms / 1000, now / 1000);
  const share = (j: ReplayJob) => (j.messages > 0 ? Math.min(100, Math.round((j.done_messages / j.messages) * 100)) : 100);
</script>

{#snippet of(done: number, total: number, text: (n: number) => string)}
  <b data-done={done} data-total={total}>{t('replay.of', { done: text(done), total: text(total) })}</b>
{/snippet}

{#if topic}
  <section class="side" aria-label={t('replays.topic.title')} data-testid="replay-topic-sheet" data-topic={`${topic.side}:${topic.name}`}>
    <header>
      <h2>{t('replays.topic.title')}</h2>
      <button type="button" class="close" onclick={topic.onclose} data-testid="replay-topic-close">{t('common.close')}</button>
    </header>
    <span class="mono" data-testid="replay-topic-name">{topic.side === 'source' ? topic.name : target}</span>
    <b class="muted lab">{tn(topic.side === 'source' ? 'replays.topic.source' : 'replays.topic.target', topic.jobs.length)}</b>
    <ul data-testid="replay-topic-jobs">
      {#each topic.jobs as j (j.id)}
        <li>
          <button type="button" onclick={() => topic.onjob(j.id)} data-testid="replay-topic-job" data-job={j.id}>
            <span class="piste {j.state}" aria-hidden="true"><i style:width={`${share(j)}%`}></i></span>
            <span>{t('replays.topic.job', { id: j.id, state: t(`replay.state.${j.state}`) })}</span>
            <span class="muted last">{num(topic.side === 'source' ? j.messages : j.done_messages)}</span>
          </button>
        </li>
      {/each}
    </ul>
    <Ways
      ways={[
        { href: topic.pastHref, more: t('xway.ofTopic'), testid: 'replay-topic-go-past' },
      ]}
    />
    {#if topic.box}
      <Around cluster={topic.box.cluster} target={{ kind: 'topic', name: topic.side === 'source' ? topic.name : job.target }} keep={topic.box.keep} at={undefined} testids={{ selfTestid: 'replay-topic-go-topic', messagesTestid: 'replay-topic-go-messages', listTestid: 'replay-topic-go-consumers' }} />
    {/if}
  </section>
{:else}
  <section class="side" aria-label={t('replay.title', { source: job.source, target })} data-testid="replay-job" data-job={job.id} data-state={job.state}>
    <header>
      <h2>{t('rps.axis.job', { id: job.id })}</h2>
      <span class="pill {job.state}" class:lost={job.lost > 0} data-testid="replay-state">{t(`replay.state.${job.state}` as Key)}</span>
    </header>
    <p class="way"><span class="mono" data-testid="replay-source">{job.source}</span> → <span class="mono" data-testid="replay-target">{target}</span></p>

    {#if job.state === 'paused'}
      <!-- Stopped, it waits for a gesture: above the reason, which can be long. -->
      <div class="gestes">{@render gestes(job)}</div>
      <p data-testid="replay-reason">{t('replay.paused', { reason: replayReason(job.reason ?? 'operator') })}</p>
      <p class="muted" data-testid="replay-resume-note">{t('replay.resumeNote', { target })}</p>
      {#if kept}
        <p class="kept {kept}" data-testid="replay-kept" data-kept={kept}>{t(`rps.kept.${kept}` as Key, { time: (job.kept_until ?? 0) > 0 ? at(job.kept_until!) : '' })}</p>
      {/if}
    {:else if job.reason && job.state === 'running'}
      <p data-testid="replay-reason">{t('replay.lastError', { msg: job.reason })}</p>
    {:else if job.state === 'cancelled'}
      <p data-testid="replay-reason">{t('replay.cancelledNote', { target })}</p>
    {/if}
    {#if job.lost > 0}<p data-testid="replay-lost">{t('replay.lost', { n: num(job.lost) })}</p>{/if}
    {#if denied}<p><See href={href('/koncierge/rights')} /></p>{/if}

    <dl>
      <dt>{t('rps.side.started')}</dt>
      <dd>{t('rps.side.by', { time: at(job.created), actor: job.actor })}</dd>
      {#if job.spec.since !== undefined}<dt>{t('rps.side.since')}</dt><dd>{at(job.spec.since)}</dd>{/if}
      {#if job.spec.until !== undefined}<dt>{t('rps.side.until')}</dt><dd>{at(job.spec.until)}</dd>{/if}
      {#if job.ended}<dt>{t('rps.side.ended')}</dt><dd>{at(job.ended)}</dd>{/if}
      <dt>{t('replay.messages')}</dt>
      <dd data-testid="replay-messages">{@render of(job.done_messages, job.messages, num)}</dd>
      <dt>{t('replay.partitions')}</dt>
      <dd data-testid="replay-partitions">{@render of(job.partitions_done, job.partitions, num)}</dd>
      <dt>{t('replay.bytes')}</dt>
      <dd data-testid="replay-bytes">{@render of(job.done_bytes, job.bytes, bytes)}</dd>
    </dl>
    <p class="muted small" data-testid="replay-route">{t(job.spec.keep_partitions ? 'replay.route.keep' : 'replay.route.key')}</p>
    {#if filters}<p class="muted small" data-testid="replay-filters">{t('replay.filtered', { filters })}</p>{:else if job.filtered}<p class="muted small" data-testid="replay-filters">{t('replay.filtered', { filters: t('rps.draw.hidden') })}</p>{/if}

    {#if job.state !== 'paused'}<div class="gestes">{@render gestes(job)}</div>{/if}

    <h3>{t('rps.side.readers')}</h3>
    <p data-testid="replay-readers">{readers === undefined ? t('rps.side.unread') : readers.length ? readers.join(', ') : t('rps.side.noReader')}</p>

    <Ways
      ways={[
        { href: sourceHref, name: job.source, more: t('xway.source'), testid: 'replay-go-source' },
        { href: journalHref, testid: 'replay-go-journal' },
      ]}
    />
    {#if targetBox}
      <Around cluster={targetBox.cluster} target={{ kind: 'topic', name: job.target }} heading={t('rps.side.around')} keep={targetBox.keep} at={undefined} testids={{ selfTestid: 'replay-go-target', messagesTestid: 'replay-go-target-messages' }} />
    {/if}
  </section>
{/if}

<style>
  .side {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  h2,
  h3,
  p {
    margin: 0;
  }
  h2 {
    font-size: var(--t3);
  }
  h3 {
    font-size: var(--t2);
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
  .small,
  .lab {
    font-size: var(--t1);
  }
  .close {
    margin-left: auto;
    padding: 0 var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: inherit;
    font-size: var(--t1);
    cursor: pointer;
  }
  .kept.over {
    padding-left: var(--s2);
    border-left: 3px solid var(--warn);
  }
  .kept.unknown {
    color: var(--muted);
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
    border-color: var(--accent);
    background: var(--accent);
  }
  .pill.paused {
    color: var(--muted);
    border-color: var(--border-strong);
  }
  .pill.paused.lost {
    color: var(--text);
    border-color: var(--warn);
    background: color-mix(in srgb, var(--warn) 12%, transparent);
  }
  .pill.done {
    border-color: var(--ok);
  }
  dl {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-variant-numeric: tabular-nums;
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    text-align: right;
  }
  .gestes {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s1) var(--s2);
  }
  .gestes > :global(p) {
    flex-basis: 100%;
    margin: 0;
  }
  ul {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: var(--s1);
  }
  li button {
    display: flex;
    align-items: center;
    gap: var(--s2);
    width: 100%;
    padding: var(--s1) var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--surface);
    color: inherit;
    font-size: var(--t2);
    font-variant-numeric: tabular-nums;
    text-align: left;
    cursor: pointer;
  }
  .last {
    margin-left: auto;
  }
  .piste {
    display: flex;
    flex: none;
    width: 40px;
    height: 10px;
    overflow: hidden;
    border-radius: var(--r1);
    background: var(--border);
  }
  .piste i {
    display: block;
    background: var(--accent);
  }
  .piste.done i {
    background: var(--ok);
  }
  .piste.paused i {
    background: var(--warn);
  }
  .piste.cancelled i {
    background: var(--muted);
  }
</style>
