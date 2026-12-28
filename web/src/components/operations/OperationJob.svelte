<script lang="ts">
  import See from '../frame/See.svelte';
  // The report of a reassignment of Koncierge, seen from the operations: the report of the job as the reassignments give it (not
  // started again from here), whether its throttle was taken off, and what happened nearby. A job that left no report (failed,
  // cancelled) is said so, never shown as a success.
  import { jobActive, jobTitle, pauseReason } from '../../lib/actions';
  import type { Around, MoveJob, MoveSummary as Summary } from '../../lib/api';
  import { shortTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import MoveSummary from '../moves/MoveSummary.svelte';
  import OperationAround from './OperationAround.svelte';

  let {
    job,
    summary,
    around,
    movesHref,
    eventsHref,
    groupHref,
    brokerHref,
    operator,
  }: {
    job: MoveJob;
    summary?: Summary | undefined;
    /** Absent when it could not be read: said, not left out. */
    around?: Around | undefined;
    movesHref: string;
    eventsHref: (kind?: string) => string;
    groupHref: (name: string) => string;
    brokerHref: (id: number) => string;
    operator: boolean;
  } = $props();

  const left = $derived(!!job.reason?.startsWith('throttle_left:'));
  const over = $derived(!jobActive(job));
  // The nearness is in the window of the job: from its creation to its end.
</script>

<section class="panel zone current" data-testid="operation-job-report" data-job={job.id} data-state={job.state} aria-label={jobTitle(job.kind, job.target, job.request)}>
  <header>
    <h2>{jobTitle(job.kind, job.target, job.request)}</h2>
    <span class="spacer"></span>
    <See href={movesHref} testid="operation-job-moves" />
  </header>
  {#if !over}
    <p class="muted" data-testid="operation-job-running">{t('operation.job.running')}</p>
  {:else}
    {#if summary}
      <MoveSummary {job} {summary} canAct={false} onnext={() => {}} />
    {:else}
      <p class="muted" data-testid="operation-job-nosummary">{t(job.state === 'cancelled' ? 'operation.job.nosummary.cancelled' : 'operation.job.nosummary')}</p>
    {/if}
    {#if left}
      <p class="warn" data-testid="operation-job-throttle" data-left="true">{pauseReason(job.reason ?? '')}</p>
    {:else if job.rate > 0}
      <p class="muted" data-testid="operation-job-throttle" data-left="false">{t('operation.job.throttle.removed', { time: shortTime(job.ended ?? job.updated) })}</p>
    {/if}
    {#if around}
      <OperationAround around={{ ...around, jobs: around.jobs?.filter((j) => j !== job.id) }} of="job" {eventsHref} {groupHref} {brokerHref} {operator} />
    {:else}
      <p class="warn small" data-testid="operation-job-around-unread">{t('operation.job.around.unread')}</p>
    {/if}
  {/if}
</section>

<style>
  .warn {
    color: var(--warn-ink);
  }
</style>
