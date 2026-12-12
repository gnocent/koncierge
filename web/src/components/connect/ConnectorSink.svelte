<script lang="ts">
  // The consumer group of a sink as the collection last read it (never read at the display): its lag, partition by partition as bars,
  // the task that holds each partition (from the member named connector-consumer-<connector>-<task> of the last assignment; a member
  // that does not follow this name leaves the task empty, never guessed), a way to the message at the position of the group for the
  // partitions of a task that failed, the format the connector expects and the subject registered for each topic.
  import type { Connector } from '../../lib/api';
  import { dateTime, num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { keep } from '../../lib/links';
  import CurveIcon from '../CurveIcon.svelte';

  let { connector, base }: { connector: Connector; base: string } = $props();

  const sink = $derived(connector.sink);
  const failed = $derived(new Set(connector.tasks.filter((x) => x.state === 'FAILED').map((x) => x.id)));
  const worst = $derived(Math.max(1, ...(sink?.partitions ?? []).map((p) => p.lag)));
  const around = (topic: string, partition: number, position: number) => href(`${base}/messages`, { topic, partition, around: position });
</script>

{#if sink}
  <section class="sink" data-testid="connector-sink" aria-label={t('connect.sink.title')}>
    <h3>
      {t('connect.sink.title')}
      <!-- A link only to a group the cluster has (connector.group), as the old panel did; the name alone otherwise. -->
      {#if connector.group}<a class="mono go" href={keep(`${base}/g/${enc(sink.group)}`)} data-testid="sink-group"><CurveIcon name="people" size={14} testid="sink-group-icon" /> {sink.group} ↗</a>{:else}<span class="mono" data-testid="sink-group-name">{sink.group}</span>{/if}
    </h3>
    {#if !sink.read}
      <p class="muted small" data-testid="sink-unread">{t('connect.sink.unread')}</p>
    {:else}
      <p class="small" data-testid="sink-lag" data-lag={sink.lag ?? 0}>
        {t('connect.sink.lag', { lag: num(sink.lag ?? 0), at: dateTime(sink.at, true) })}
      </p>
      {#if sink.partitions.length}
        <table class="data dense" data-testid="sink-partitions">
          <thead>
            <tr><th>{t('connect.sink.col.partition')}</th><th>{t('connect.sink.col.bars')}</th><th class="num">{t('connect.col.lag')}</th><th>{t('connect.task')}</th></tr>
          </thead>
          <tbody>
            {#each sink.partitions as p (p.topic + '/' + p.partition)}
              <tr data-testid="sink-partition" data-topic={p.topic} data-partition={p.partition} data-task={p.task ?? ''}>
                <td class="mono">{p.topic} · {p.partition}</td>
                <td class="bar"><i style="width:{(100 * p.lag) / worst}%" class:late={p.lag > 0}></i></td>
                <td class="num">{num(p.lag)}</td>
                <td>
                  {#if p.task !== undefined}
                    {t('connect.task')} {p.task}
                    {#if failed.has(p.task)}<a class="go" href={around(p.topic, p.partition, p.position)} title={t('connect.sink.readHelp')} data-testid="sink-read">↗</a>{/if}
                  {:else}<span class="muted">–</span>{/if}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
        <p class="muted small">{t('connect.sink.help', { client: `connector-consumer-${connector.name}-<n>` })}</p>
      {/if}
    {/if}
    <p class="small" data-testid="sink-converter">
      {t('connect.sink.converter')}
      {#if sink.converter}<span class="mono">{sink.converter}</span>{:else}<span class="muted">{t('connect.sink.converterWorker')}</span>{/if}
    </p>
    {#each sink.subjects as s (s.subject)}
      <p class="small" data-testid="sink-subject" data-topic={s.topic}>
        {t('connect.sink.subject')} <a class="mono" href={href(`${base}/schemas`, { subject: s.subject })}>{s.subject} ↗</a>
        {#if s.version}{t('connect.sink.version', { v: s.version, type: s.type ?? '' })}{/if}
      </p>
    {/each}
  </section>
{/if}

<style>
  .sink {
    margin: var(--s2) 0;
  }
  .small {
    font-size: var(--t1);
  }
  p {
    margin: var(--s1) 0;
  }
  .bar {
    width: 40%;
    min-width: 6rem;
  }
  .bar i {
    display: block;
    height: 0.55rem;
    border-radius: 0;
    background: var(--role-follower);
  }
  .bar i.late {
    background: var(--warn);
  }
</style>
