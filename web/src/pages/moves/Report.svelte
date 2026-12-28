<script lang="ts">
  import See from '../../components/frame/See.svelte';
  // How the job shown ended, in the right column: what was planned face to what happened, the failures by reason, and for a drain
  // whether the broker can be stopped, which stands on a reading of the broker and not on the job alone.
  import Icon from '../../components/Icon.svelte';
  import JobBilan from '../../components/moves/JobBilan.svelte';
  import { jobActive } from '../../lib/actions';
  import type { MoveJob, MoveSummary } from '../../lib/api';
  import { num } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';

  let {
    job,
    summary,
    canAct,
    onnext,
    failures,
    picked,
    pick,
    drained,
    left,
    brokerHref,
  }: {
    job: MoveJob;
    summary: MoveSummary | undefined;
    canAct: boolean;
    onnext: () => void;
    failures: { error: string; n: number }[];
    picked: string | undefined;
    pick: (error: string | undefined) => void;
    /** The broker a finished drain emptied. */
    drained: string | undefined;
    /** The replicas it still carries; null while it is not read. */
    left: number | null;
    brokerHref: (id: string) => string;
  } = $props();
</script>

{#if drained}
  {#if job.counts.failed}
    <p class="banner warn" data-testid="move-drained-failed">{t('move.drainedFailed', { id: drained, n: num(job.counts.failed) })}</p>
  {:else if left}
    <p class="banner warn" data-testid="move-drained-left">{tn('move.drainedLeft', left, { id: drained })}</p>
  {:else if left === 0}
    <div class="banner end" data-testid="move-drained"><p><Icon name="check" size={16} /> <span>{t('move.drained', { id: drained })}</span></p><See href={brokerHref(drained)} /></div>
  {/if}
{/if}
{#if (summary && !jobActive(job)) || failures.length}
  <JobBilan {job} summary={jobActive(job) ? undefined : summary} {canAct} {onnext} {failures} {picked} {pick} />
{/if}

<style>
  .banner {
    margin: 0 0 var(--s2);
  }
  .end {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s2);
    border-color: var(--ok);
    background: color-mix(in srgb, var(--ok) 10%, var(--surface));
    font-weight: 500;
  }
</style>
