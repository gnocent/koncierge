<script lang="ts">
  // The view "Dans le temps" of the replicas of a broker: one line per partition it leads that receives the most, the write in messages
  // over the period of the band. The lines are read once the view opens; the drawing is `PartitionHeat`, as it was inside the broker.
  import { untrack } from 'svelte';
  import { api } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { enc, href, router } from '../../lib/router.svelte';
  import PartitionHeat from '../../components/PartitionHeat.svelte';

  let { cluster, id, at }: { cluster: string; id: number; at: number | undefined } = $props();

  const poll = new Poll();
  /** The partitions the broker leads that receive the most, the lines of the view. */
  let heatKeys = $state.raw<string[] | null>(null);

  $effect(() => {
    const [c, b, d] = [cluster, id, at];
    untrack(() => {
      poll.start(async (signal) => {
        const r = await api.brokerInside(c, b, { measure: 'msgs', at: d }, signal);
        if (!signal.aborted) heatKeys = r.heat_keys ?? [];
      }, false);
    });
    return () => poll.stop();
  });
</script>

<section class="panel zone" data-anchor="inside" data-testid="broker-inside-time">
  {#if heatKeys === null}
    {#if poll.status === 'failed'}
      <p class="failed" data-testid="inside-failed">
        {t('inside.failed', { msg: poll.message })}
        <button type="button" onclick={() => poll.reload()}>{t('inside.retry')}</button>
      </p>
    {:else}
      <p class="muted loading">{t('common.loading')}</p>
    {/if}
  {:else if heatKeys.length}
    <div class="time" data-testid="inside-time">
      <PartitionHeat {cluster} keys={heatKeys} label={t('inside.timeLabel', { id })} {at} win={router.query.get('win')} href={(p, topic) => href(`/c/${enc(cluster)}/t/${enc(topic)}`, { tab: 'activity', view: 'curves', partition: String(p), at: router.query.get('at'), win: router.query.get('win') })} />
      <p class="muted small">{t('inside.timeNote', { n: num(heatKeys.length) })}</p>
    </div>
  {:else}
    <p class="muted" data-testid="inside-time-none">{t('inside.timeNone')}</p>
  {/if}
</section>

<style>
  .small {
    font-size: var(--t1);
  }
  .failed {
    color: var(--bad);
  }
</style>
