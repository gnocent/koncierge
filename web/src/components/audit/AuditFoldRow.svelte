<script lang="ts">
  // A series of changes of replicas that follow one another and say the same, as one line: the job of Koncierge that sent those partitions
  // (a correlation, to check by the link), or, with no job, what was moved outside Koncierge on the cluster. The changes unfold under it.
  import Icon from '../Icon.svelte';
  import Info from '../Info.svelte';
  import { jobTitle } from '../../lib/actions';
  import type { Series } from '../../lib/audit';
  import { foldCount, splitTarget } from '../../lib/audit';
  import { dateTime } from '../../lib/format';
  import { t, tn } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import type { AuditEntry } from '../../lib/api';
  import AuditChangeRow from './AuditChangeRow.svelte';

  // `sheet`: the series in the sheet of the frieze, with no line: it keeps its own unfolded state and lists its first 20 changes.
  let { e, series, open = false, ontoggle, showCluster = true, sheet = false }: { e: AuditEntry; series: Series; open?: boolean; ontoggle?: () => void; showCluster?: boolean; sheet?: boolean } = $props();
  const LISTED = 20;
  let unfolded = $state(false);

  const cluster = $derived(splitTarget(e.target).cluster);
  const first = $derived(series.changes[0]);
  const last = $derived(series.changes[series.changes.length - 1]);
  const n = $derived(series.changes.length);
  // The bar says the share of the page that the series takes.
  const share = $derived(Math.max(6, Math.min(100, Math.round((n / 50) * 100))));
  const what = $derived(series.topics.length === 1 ? t('audit.fold.ofTopic', { topic: series.topics[0] }) : t('audit.fold.ofTopics', { n: series.topics.length }));
</script>

{#if sheet}
  <div class="sfold" class:out={!series.job} data-testid="audit-sheet-fold" data-key={series.key} data-count={n}>
    {#if series.job}
      <b data-testid="audit-fold-job">{t('journal.job', { id: series.job })}&nbsp;: {jobTitle(first.job_kind ?? '', first.job_target ?? '', { away: first.job_away })}</b>, {t('audit.fold.by', { who: first.job_actor ?? '' })}
    {:else}
      <b data-testid="audit-fold-outside">{t('audit.fold.outside')}</b>
    {/if}
    <div class="cnt" data-testid="audit-fold-count">{foldCount(series, tn)}{#if series.replicas}{' '}({tn('unit.partitions', series.partitions)}{series.job ? '' : `, ${what}`}){/if}</div>
    <Info text={series.job ? t('audit.fold.jobHelp', { id: series.job }) : t('audit.change.outsideWay')} />
    {#if !series.job}<div class="muted small">{t('audit.fold.outsideText')}</div>{/if}
    <div class="acts2">
      <button type="button" class="link" onclick={() => (unfolded = !unfolded)} aria-expanded={unfolded} data-testid="audit-fold-toggle">{unfolded ? t('audit.fold.collapse') : t('audit.fold.expand', { n })}</button>
      {#if series.job}<a href={href(`/c/${enc(cluster)}/moves`, { job: series.job })} data-testid="audit-fold-link"><Icon name="move" size={13} /> {t('journal.job', { id: series.job })} ↗</a>{/if}
    </div>
    {#if unfolded}
      <ul data-testid="audit-fold-items">
        {#each series.changes.slice(0, LISTED) as x (x.change_id ?? x.id)}
          <li><span class="muted">{dateTime(x.ts, true)}</span><AuditChangeRow sheet e={x} showCluster={false} /></li>
        {/each}
      </ul>
      {#if n > LISTED}<p class="muted small" data-testid="audit-fold-more">{t('audit.sheet.more', { n: n - LISTED })}</p>{/if}
    {/if}
  </div>
{:else}
<tr class="change fold" class:out={!series.job} data-testid="audit-fold" data-key={series.key} data-count={n} data-open={open} data-nature="change">
  <td class="when">{dateTime(first.ts, true)}{#if last.ts !== first.ts}<br /><span class="muted">← {dateTime(last.ts, true)}</span>{/if}</td>
  <td class="nature"><span class="pill change">{t('audit.nature.change')}</span></td>
  <td colspan="4">
    {#if series.job}
      <b data-testid="audit-fold-job">{t('journal.job', { id: series.job })}&nbsp;: {jobTitle(first.job_kind ?? '', first.job_target ?? '', { away: first.job_away })}</b>, {t('audit.fold.by', { who: first.job_actor ?? '' })}
    {:else}
      <b data-testid="audit-fold-outside">{t('audit.fold.outside')}</b>
    {/if}
    · <span class="cnt"><i style:width={`${share}px`}></i>{foldCount(series, tn)}{#if series.replicas}{' '}({tn('unit.partitions', series.partitions)}{series.job ? '' : `, ${what}`}){/if}</span>
    <Info text={series.job ? t('audit.fold.jobHelp', { id: series.job }) : t('audit.change.outsideWay')} />
    {#if !series.job}<div class="muted small">{t('audit.fold.outsideText')}</div>{/if}
    <div class="acts2">
      <button type="button" class="link" onclick={ontoggle} aria-expanded={open} data-testid="audit-fold-toggle">{open ? t('audit.fold.collapse') : t('audit.fold.expand', { n })}</button>
      {#if series.job}<a href={href(`/c/${enc(cluster)}/moves`, { job: series.job })} data-testid="audit-fold-link"><Icon name="move" size={13} /> {t('journal.job', { id: series.job })} ↗</a>{/if}
    </div>
  </td>
  <td class="muted">{showCluster ? cluster : ''}</td>
</tr>
{/if}

<style>
  .sfold {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
    font-size: var(--t2);
  }
  .sfold ul {
    margin: 0;
    padding: 0;
    list-style: none;
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  .small {
    font-size: var(--t1);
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
  .pill {
    display: inline-block;
    padding: 0 var(--s2);
    border-radius: 999px;
    font-size: var(--t1);
    border: 1px solid var(--border-strong);
    white-space: nowrap;
  }
  .cnt i {
    display: inline-block;
    height: 6px;
    margin-right: var(--s1);
    border-radius: var(--r1);
    background: var(--accent-2);
    vertical-align: middle;
  }
  .out .cnt i {
    background: var(--warn);
  }
  .fold.out td:first-child {
    box-shadow: inset 3px 0 0 var(--warn, orange);
  }
  .acts2 {
    display: flex;
    gap: var(--s3);
    margin-top: var(--s1);
  }
  .link {
    padding: 0;
    border: 0;
    background: none;
    color: var(--accent);
    cursor: pointer;
    text-decoration: underline;
    font-family: inherit;
    font-size: inherit;
    font-weight: inherit;
    line-height: inherit;
  }
</style>
