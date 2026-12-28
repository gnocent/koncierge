<script lang="ts">
  // A change that the collection saw on a cluster: Kafka does not say who made it, so the line says "author unknown" unless a gesture of
  // Koncierge explains it (then it says "by Koncierge" and links to the gesture). A correlation to check, never a proof.
  import type { AuditEntry, StoredEvent } from '../../lib/api';
  import { splitTarget } from '../../lib/audit';
  import { dateTime } from '../../lib/format';
  import { eventLabel, eventLink, eventText } from '../../lib/events';
  import { t } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import AuditObject from './AuditObject.svelte';

  let { e, showCluster = true, testid = 'audit', onobject, inSeries = false, sheet = false }: { e: AuditEntry; showCluster?: boolean; testid?: string; onobject?: (object: string) => void; inSeries?: boolean; sheet?: boolean } = $props();

  const type = $derived(e.action.replace(/^change\./, ''));
  const where = $derived(splitTarget(e.target));
  const event = $derived<StoredEvent>({ id: 0, ts_lo: e.ts, ts_hi: e.ts, type, severity: 'info', subject: where.object, details: (e.details ?? {}) as Record<string, unknown> });
  const link = $derived(eventLink(`/c/${enc(where.cluster)}`, type, where.object, event.details));
  // A change of replicas is explained by a job of Koncierge, or said to be outside it: it is never « author unknown » (Kafka does not say who).
  const replicas = $derived(type === 'replicas_changed');
  // An erasure of positions proved to be Kafka's own (the topic gone, the retention): « by Kafka », never « author unknown ».
  const kafka = $derived(!e.gesture && !e.job && event.details.by === 'kafka');
</script>

{#snippet by()}
    {#if e.gesture}
      <a href={href(`/c/${enc(where.cluster)}/journal`, { entry: e.gesture })} data-testid="audit-change-gesture">{t('audit.change.byKoncierge')}</a>
    {:else if e.job}
      <span>{t('audit.change.byKoncierge')}</span>
      <a href={href(`/c/${enc(where.cluster)}/moves`, { job: e.job })} data-testid="audit-change-job">{t('journal.job', { id: e.job })} ↗</a>
      <span class="way muted">{t(replicas ? 'audit.change.jobWay' : 'audit.change.jobSettingWay')}</span>
    {:else if kafka}
      <span data-testid="audit-change-kafka">{t('audit.change.byKafka')}</span>
      <span class="way muted">{t('audit.change.byKafkaWay')}</span>
    {:else if replicas}
      <span class="unknownby" data-testid="audit-change-outside">{t('audit.change.outside')}</span>
      <span class="way muted">{t('audit.change.outsideWay')}</span>
    {:else}
      <span class="unknownby" data-testid="audit-change-unknown">{t('audit.change.unknown')}</span>
      <span class="way muted">{t('audit.change.unexplained')}</span>
    {/if}
{/snippet}

{#if sheet}
  <!-- The sheet of the frieze: the author and the text of the change; its date and its object are the sheet's own. -->
  <div class="entry" data-testid="audit-sheet-change">
    <div>{@render by()}</div>
    <div class="what">{eventLabel(type)}</div>
    <div class="muted">{eventText(event)}</div>
  </div>
{:else}
<tr class="change" class:unknown={!e.gesture && !replicas && !kafka} class:series={inSeries} data-testid="audit-change" data-id={e.change_id} data-action={e.action} data-nature="change" data-gesture={e.gesture || undefined} data-job={e.job || undefined}>
  <td class="when">{dateTime(e.ts, true)}</td>
  <td class="nature"><span class="pill change">{t('audit.nature.change')}</span></td>
  <td>
    {@render by()}
  </td>
  <td class="what">{eventLabel(type)}</td>
  <td class="target mono">
    <AuditObject cluster={where.cluster} name={where.object} filter={where.object} path={link.path} extra={link.extra} onfilter={onobject} />
    {#if showCluster}<span class="muted cluster" data-testid="audit-cluster-of">{where.cluster}</span>{/if}
  </td>
  <td class="change muted">{eventText(event)}</td>
  <td></td>
</tr>
{/if}

<style>
  .entry {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t2);
    overflow-wrap: anywhere;
    overflow-x: auto;
  }
  .entry .what {
    font-weight: 500;
  }
  td {
    padding: var(--s1) var(--s2);
    font-size: var(--t1);
    vertical-align: top;
  }
  .when {
    white-space: nowrap;
    font-variant-numeric: tabular-nums;
  }
  .what {
    font-weight: 500;
  }
  .target {
    max-width: 18rem;
    overflow-wrap: anywhere;
  }
  .way,
  .cluster {
    display: block;
    font-size: var(--t1);
  }
  /* A change that nothing explains stands out by a rule and a word, not by colour alone. */
  .unknown td:first-child {
    box-shadow: inset 3px 0 0 var(--warn, orange);
  }
  .unknownby {
    font-weight: 600;
  }
  /* A change unfolded from a series: shifted, as the child of the line above. */
  .series td:nth-child(3) {
    padding-left: var(--s4);
  }
  .pill {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    border: 1px solid var(--border-strong);
    white-space: nowrap;
  }
</style>
