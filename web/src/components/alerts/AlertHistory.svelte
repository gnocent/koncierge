<script lang="ts">
  // The history of the alerts over a period (since my last visit by default), as bands. Read from the episodes the database keeps
  // (365 days); a failure of the read says its reason and offers to try again, for this zone alone.
  import { untrack } from 'svelte';
  import AlertBands from './AlertBands.svelte';
  import AlertHistoryTable from './AlertHistoryTable.svelte';
  import Blocks, { type Choice } from '../Blocks.svelte';
  import ViewSwitch from '../frame/ViewSwitch.svelte';
  import Info from '../Info.svelte';
  import { alertError, historyRows, periodRange, sixPmIsYesterday, type PeriodId, type Visits } from '../../lib/alerts';
  import { api, type AlertEpisode, type AlertHistory } from '../../lib/api';
  import { dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import { Poll } from '../../lib/poll.svelte';
  import { prefs } from '../../lib/prefs.svelte';
  import { snapshotJob, type Format, type Job } from '../../lib/export';

  let {
    cluster,
    visits,
    publicUrl,
    onopen,
    exporter = $bindable(null),
  }: { cluster: string; visits: Visits; publicUrl: string; onopen: (e: AlertEpisode) => void; /** The file of the history, given to the bar of the screen, which carries the export button; none while there is nothing to export. */ exporter?: ((as: Format, when: number) => Job) | null } = $props();

  let period = $state<PeriodId>('visit');
  let view = $state<'graph' | 'table'>('graph');
  let customFrom = $state('');
  let customTo = $state('');
  let failure = $state('');
  let data = $state.raw<AlertHistory | null>(null);
  const poll = new Poll();

  const range = $derived.by(() => {
    const now = Date.now();
    const f = customFrom ? new Date(customFrom).getTime() : NaN;
    const to = customTo ? new Date(customTo).getTime() : now;
    const custom = Number.isFinite(f) && to > f ? { from: f, to } : undefined;
    return periodRange(period, now, visits.previous, prefs.zone === 'utc', custom);
  });
  // A range is read when it is chosen and every minute: `now` is not a dependency of the read.
  const key = $derived(`${cluster}|${period}|${Math.floor(range.from / 60_000)}|${customTo}`);

  $effect(() => {
    key;
    untrack(() => {
      const [c, r] = [cluster, range];
      failure = '';
      poll.start(
        async (signal) => {
          try {
            const to = period === 'custom' ? r.to : Date.now();
            const h = await api.alertHistory(c, r.from, to, signal);
            if (!signal.aborted) data = h;
          } catch (e) {
            if (signal.aborted) return;
            failure = alertError(e);
          }
        },
        true,
        60_000,
      );
    });
    return () => poll.stop();
  });

  const periods = $derived<Choice<PeriodId>[]>([
    { value: 'visit', text: t('al.per.visit'), tag: visits.previous ? undefined : t('al.per.24h') },
    { value: 'yesterday', text: t(sixPmIsYesterday(Date.now(), prefs.zone === 'utc') ? 'al.per.yesterday' : 'al.per.sixpm') },
    { value: '24h', text: t('al.per.24h') },
    { value: '7d', text: t('al.per.7d') },
    { value: 'custom', text: t('al.per.custom') },
  ]);
  const views = $derived([
    { id: 'graph', titre: t('al.view.bands'), picto: 'events' as const, testid: 'alerts-view-graph' },
    { id: 'table', titre: t('al.view.table'), picto: 'configuration' as const, testid: 'alerts-view-table' },
  ]);
  const episodes = $derived(data?.episodes ?? []);
  // The file of the history, made in the browser from what is on the screen; the alerts going on keep their own export.
  const exportHistory = (as: Format, when: number) =>
    snapshotJob({ cluster, view: 'alerts-history', at: when, filters: { from: range.from, to: shownTo }, format: as === 'csv' ? 'csv' : 'json', items: () => historyRows(episodes, publicUrl, location.origin) });
  $effect(() => {
    exporter = episodes.length ? exportHistory : null;
    return () => (exporter = null);
  });
  const shownTo = $derived(period === 'custom' ? range.to : Math.max(range.to, data?.to ?? 0));
</script>

<section class="panel zone hist" aria-label={t('al.hist.title')} data-testid="alert-history" data-from={range.from} data-period={period}>
  <div class="hh">
    <h2>{t('al.hist.title')}<Info text={t('al.hist.tip')} /></h2>
    <Blocks label={t('al.per.label')} choices={periods} value={period} onchange={(v) => (period = v)} name="alerts-period" bare />
    {#if period === 'visit'}<Info text={t('al.per.visit.tip')} />{/if}
    {#if period === 'custom'}
      <span class="cust" data-testid="alerts-custom">
        <label>{t('al.per.from')} <input type="datetime-local" bind:value={customFrom} data-testid="alerts-custom-from" /></label>
        <label>{t('al.per.to')} <input type="datetime-local" bind:value={customTo} data-testid="alerts-custom-to" /></label>
      </span>
    {/if}
    <span data-testid="alerts-view"><ViewSwitch items={views} valeur={view} onchange={(v) => (view = v === 'table' ? 'table' : 'graph')} /></span>
    <span class="muted small" data-testid="alert-history-range">{t('al.per.range', { from: dateTime(range.from), to: dateTime(shownTo) })}</span>
  </div>

  {#if failure && !data}
    <p class="banner warn" data-testid="alert-history-failed">
      {t('al.hist.failed', { why: failure })}
      <button type="button" onclick={() => poll.reload()} data-testid="alert-history-retry">{t('al.hist.retry')}</button>
    </p>
  {:else if !data}
    <p class="muted">{t('al.hist.loading')}</p>
  {:else}
    {#if data.truncated}<p class="banner warn" data-testid="alert-history-truncated">{t('al.hist.truncated')}</p>{/if}
    {#if episodes.length}
      {#if view === 'graph'}
        <AlertBands {episodes} from={range.from} to={shownTo} visit={visits.previous || undefined} {onopen} />
      {:else}
        <AlertHistoryTable {episodes} {publicUrl} {cluster} {onopen} />
      {/if}
    {:else}
      <p class="muted none" data-testid="alert-history-empty">{t('al.hist.none')}</p>
    {/if}
  {/if}
</section>

<style>
  .zone {
    padding: var(--s2) var(--s3) var(--s2);
    margin-bottom: var(--s2);
  }
  .hh {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--s2) var(--s3);
    margin-bottom: var(--s2);
  }
  h2 {
    margin: 0;
    font-size: var(--t2);
  }
  .small {
    font-size: var(--t1);
  }
  .cust {
    display: inline-flex;
    gap: var(--s2);
    font-size: var(--t1);
    color: var(--muted);
  }
  .cust input {
    font-size: var(--t1);
    padding: var(--s1) var(--s1);
  }
  .none {
    margin: 0;
    font-size: var(--t1);
  }
</style>
