<script lang="ts">
  // The dead letter queue of a sink (zone ③ of the sheet), as the collection counted it in the background: never read at the display.
  // Every state is a phrase: no queue set, entries not counted yet, topology not read (the existence of the topic is unknown, which is
  // not an absence), topic absent, no entry, entries, queue shared. The last entry is known to the end of its step of 5 minutes only.
  import type { Connector } from '../../lib/api';
  import { duration, num, timeOfDay, dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import { keep } from '../../lib/links';
  import CurveIcon from '../CurveIcon.svelte';

  let { connector, base }: { connector: Connector; base: string } = $props();

  const dlq = $derived(connector.dlq);
  const worst = $derived(Math.max(1, ...(dlq?.hourly ?? [])));
  // A problem is open while the last step with an entry ended 15 minutes ago at most (the rule of the server, from the reading).
  const entering = $derived(!!dlq?.last_by && connector.at - dlq.last_by <= 15 * 60_000);
</script>

{#if dlq}
  <section class="dlq" data-testid="connector-dlq" aria-label={t('connect.dlq.title')}>
    <h3>
      {t('connect.dlq.title')}
      {#if dlq.topic && dlq.exists === false}
        <span class="mono" data-testid="dlq-topic"><CurveIcon name="cylinder" size={14} testid="dlq-topic-icon" /> {dlq.topic}</span>
      {:else if dlq.topic}
        <a class="mono go" href={keep(`${base}/t/${enc(dlq.topic)}`)} title={t('connect.dlq.page')} data-testid="dlq-topic"><CurveIcon name="cylinder" size={14} testid="dlq-topic-icon" /> {dlq.topic} ↗</a>
      {/if}
      {#if entering}<span class="pill warn" data-testid="dlq-entering"><i></i>{t('connect.dlq.entering')}</span>{/if}
    </h3>
    {#if !dlq.topic}
      <p class="muted small" data-testid="dlq-none">{t('connect.dlq.none')}</p>
    {:else}
      {#if dlq.exists === undefined}
        <p class="muted small" data-testid="dlq-topology-unknown">{t('connect.dlq.topicUnknown')}</p>
      {:else if !dlq.exists}
        <p class="small" data-testid="dlq-absent">{t('connect.dlq.topicAbsent')}</p>
      {/if}
      {#if dlq.exists === false}
        <!-- The topic is not in the cluster: nothing is counted, neither "none" nor a series. -->
      {:else if !dlq.read}
        <p class="muted small" data-testid="dlq-unread">{t('connect.dlq.unread')}</p>
      {:else}
        <p class="small total" data-testid="dlq-counts" data-in24h={dlq.in_24h} data-in1h={dlq.in_1h}>
          {#if dlq.in_24h > 0}
            <b>{dlq.since ? t('connect.dlq.inSince', { n: num(dlq.in_24h), at: dateTime(dlq.since) }) : t('connect.dlq.in24h', { n: num(dlq.in_24h) })}</b>
            <span>{t('connect.dlq.in1h', { n: num(dlq.in_1h) })}</span>
          {:else}
            <b>{dlq.since ? t('connect.dlq.zeroSince', { at: dateTime(dlq.since) }) : t('connect.dlq.zero')}</b>
          {/if}
          {#if dlq.retention_ms}<span class="muted">{t('connect.dlq.retention', { d: duration(dlq.retention_ms) })}</span>{/if}
        </p>
        {#if dlq.since}<p class="muted small" data-testid="dlq-since">{t('connect.dlq.since', { at: dateTime(dlq.since) })}</p>{/if}
        <div class="hbars" role="img" aria-label={t('connect.dlq.title')} data-testid="dlq-hours">
          {#each dlq.hourly as n, i (i)}
            <i class:z={n === 0} style="height:{n === 0 ? 2 : Math.max(8, (100 * n) / worst)}%" title={num(n)}></i>
          {/each}
        </div>
        <div class="hax muted small"><span>{t('connect.dlq.axisStart')}</span><span>{t('connect.dlq.axisEnd')}</span></div>
        {#if dlq.last_by}<p class="small" data-testid="dlq-last">{t('connect.dlq.last', { at: timeOfDay(dlq.last_by) })}</p>{/if}
      {/if}
      {#if dlq.shared_with.length}
        <p class="small" data-testid="dlq-shared">{t('connect.dlq.shared', { names: dlq.shared_with.join(', ') })}</p>
      {/if}
      <p class="small">
        {t('connect.dlq.help')}
        <a class="go" href={href(`${base}/messages`, { topic: dlq.topic })} title={t('connect.dlq.readHelp')} data-testid="dlq-read">{t('connect.dlq.read')} ↗</a>
        <span class="muted">{t('connect.dlq.readHelp')}</span>
      </p>
    {/if}
  </section>
{/if}

<style>
  .dlq {
    margin: var(--s2) 0;
  }
  .small {
    font-size: var(--t1);
  }
  p {
    margin: var(--s1) 0;
  }
  .total {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s3);
  }
  .hbars {
    display: flex;
    align-items: flex-end;
    gap: var(--s1);
    height: 3rem;
    max-width: 28rem;
  }
  .hbars i {
    flex: 1;
    border-radius: 0;
    background: var(--warn);
  }
  .hbars i.z {
    background: var(--border);
  }
  .hax {
    display: flex;
    justify-content: space-between;
    max-width: 28rem;
  }
</style>
