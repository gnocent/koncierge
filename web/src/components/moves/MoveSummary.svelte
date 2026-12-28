<script lang="ts">
  // How a job that is done went: its real duration face to what its preview estimated, its real speed for each broker that received,
  // and, for a rebalance, the spread left on each criterion face to its tolerance. A plan that stopped at the ceiling offers to prepare
  // the next one: the form of the same part and the same criteria, on the state of the cluster then, with its own preview and approval.
  import { throttle } from '../../lib/actions';
  import type { MoveJob, MoveSummary } from '../../lib/api';
  import { bytes, duration, num, pct, shortTime } from '../../lib/format';
  import { t, tk } from '../../lib/i18n';
  import { jobScope } from '../../lib/moves';
  import Icon from '../Icon.svelte';

  let { job, summary, canAct, onnext }: { job: MoveJob; summary: MoveSummary; canAct: boolean; onnext: () => void } = $props();

  const over = $derived((summary.criteria ?? []).filter((c) => c.spread > c.tolerance));
  const ran = $derived(Math.abs(summary.duration_ms - summary.running_ms) > 60_000 ? ` (${t('move.summary.ran', { d: duration(summary.running_ms) })})` : '');
  const scope = $derived(jobScope(job));
  const sameEstimate = $derived(!!job.estimate_high_s && duration(job.estimate_high_s * 1000) === duration((job.estimate_low_s ?? 0) * 1000));
  // What the job covered, named, when the cluster no longer has it.
  const goneName = $derived(job.request?.within?.family ?? job.request?.within?.team ?? '');
  const offerNext = $derived(job.partial && canAct && !!job.request && !summary.no_next);
</script>

<div class="co ok" data-testid="move-summary">
  <Icon name="check" size={16} />
  <div class="cob">
    <b data-testid="move-summary-title">{t('move.summary.title', { time: shortTime(job.ended ?? job.updated), n: num(job.counts.done ?? 0), size: bytes(job.bytes.done ?? 0), d: duration(summary.duration_ms) })}{ran}</b>
    <span class="muted">
      {#if job.estimate_low_s}{sameEstimate ? t('move.summary.estimatedOne', { low: duration(job.estimate_low_s * 1000) }) : job.estimate_high_s ? t('move.summary.estimated', { low: duration(job.estimate_low_s * 1000), high: duration(job.estimate_high_s * 1000) }) : t('move.summary.estimatedLow', { low: duration(job.estimate_low_s * 1000) })}{/if}
      {#if summary.rate_per_receiver}<span data-testid="move-summary-rate">{t('move.summary.rate', { rate: throttle(summary.rate_per_receiver), limit: throttle(job.rate) })}</span>{/if}
    </span>
    {#if summary.gone}
      <p data-testid="move-summary-gone" data-gone={summary.gone}>{t(`move.summary.gone.${summary.gone}`, { name: goneName })}</p>
    {/if}
    {#if summary.criteria?.length}
      <p class="muted small" data-testid="move-summary-when" data-today={!!summary.criteria_today}>
        {summary.criteria_today ? t('move.summary.today', { time: shortTime(summary.criteria_at ?? 0) }) : t('move.summary.at', { time: shortTime(summary.criteria_at ?? job.ended ?? job.updated) })}
      </p>
      <p data-testid="move-summary-left">
        {#if over.length}
          {job.partial ? t('move.summary.partial') : t('move.summary.leftOver')}
          {#each over as c (c.name)}{tk(`move.summary.spread.${c.name}`, { spread: pct(c.spread), tol: pct(c.tolerance) }, `${c.name} ${t('move.summary.spread', { spread: pct(c.spread), tol: pct(c.tolerance) })}`)}{' '}{/each}
        {:else}
          {t('move.summary.within')}
        {/if}
      </p>
      <ul class="criteria">
        {#each summary.criteria as c (c.name)}
          {@const out = c.spread > c.tolerance}
          <li data-out={out}>
            <span aria-hidden="true">{out ? '✗' : '✓'}</span>
            <span>{t(`placement.criterion.${c.name}`)}{#if c.before !== undefined}<small class="muted">{t('move.summary.before', { spread: pct(c.before) })}</small>{/if}</span>
            <b title={t('move.summary.tolerated', { tol: pct(c.tolerance) })}>{pct(c.spread)}</b>
          </li>
        {/each}
      </ul>
    {/if}
    {#if offerNext}
      <div class="acts">
        <button class="act" onclick={onnext} data-testid="move-next-plan">{t('move.followUp')}</button>
        <span class="muted small">{t('move.followUpHint', { scope })}</span>
      </div>
    {/if}
  </div>
</div>

<style>
  .co {
    display: flex;
    gap: var(--s2);
    align-items: flex-start;
    padding: var(--s2) var(--s3);
    border: 1px solid var(--border);
    border-left: 4px solid var(--ok);
    border-radius: var(--r2);
    background: color-mix(in srgb, var(--ok) 7%, var(--panel));
    font-size: var(--t1);
    min-width: 0;
    margin: var(--s1) 0 var(--s2);
  }
  .cob {
    min-width: 0;
    flex: 1;
  }
  .cob p {
    margin: var(--s1) 0;
  }
  .criteria {
    list-style: none;
    margin: var(--s2) 0;
    padding: 0;
    display: grid;
    gap: var(--s1);
  }
  .criteria li {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    gap: var(--s2);
    align-items: center;
    color: var(--ok-ink);
  }
  .criteria li[data-out='true'] {
    color: var(--bad-ink);
  }
  .criteria li > :nth-child(n + 2) {
    color: var(--ink, inherit);
  }
  .criteria small {
    display: block;
  }
  .acts {
    display: flex;
    gap: var(--s2);
    flex-wrap: wrap;
    align-items: center;
    margin-top: var(--s1);
  }
  .small {
    font-size: var(--t1);
  }
</style>
