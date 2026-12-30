<script lang="ts">
  import See from '../frame/See.svelte';
  // The report of an operation, frozen when it ended: what was done, what was forgotten, the moments at risk, the alerts that were
  // expected (nothing sent), under a silence or sent, and the cluster at the end face to the cluster at the start.
  import type { Around, ClusterState, EpisodeRef, Operation, OperationReport, Risk } from '../../lib/api';
  import { duration, num, timeOfDay } from '../../lib/format';
  import { t, tk, type Key } from '../../lib/i18n';
  import { lineOf } from '../../lib/operations';
  import { save } from '../../lib/export';
  import OperationAround from './OperationAround.svelte';
  import OperationSequence from './OperationSequence.svelte';

  let {
    op,
    report,
    canAct,
    electable,
    onelect,
    onredo,
    alertsHref,
    around,
    eventsHref,
    groupHref,
    brokerHref,
    jobHref,
    operator,
  }: {
    op: Operation;
    report: OperationReport;
    /** An operator: the report can be declared again. */
    canAct: boolean;
    /** The cluster is open to actions: the preferred leaders can be elected. */
    electable: boolean;
    onelect: () => void;
    onredo: () => void;
    alertsHref: string;
    /** What happened nearby: absent for a report read without it. */
    around?: Around | undefined;
    eventsHref: (kind?: string) => string;
    groupHref?: (name: string) => string;
    brokerHref?: (id: number) => string;
    jobHref?: (id: number) => string;
    operator?: boolean;
  } = $props();

  const risks = $derived(report.risks ?? []);
  const when = (r: Risk) => (r.to ? t('operation.report.risk.range', { from: timeOfDay(r.from), to: timeOfDay(r.to) }) : t('operation.report.risk.open', { from: timeOfDay(r.from) }));
  // The alert is named as the Alerts page does: its kind, then the object.
  const episode = (e: EpisodeRef) => tk(`issue.${e.kind}`, { subject: e.subject ?? '', n: 1 }, tk(`issue.${e.kind}.other`, { subject: e.subject ?? '', n: 1 }, e.kind));
  const rows: { key: Key; field: keyof ClusterState }[] = [
    { key: 'operation.report.final.brokers', field: 'brokers' },
    { key: 'operation.report.final.offline', field: 'offline' },
    { key: 'operation.report.final.under', field: 'under_min_isr' },
    { key: 'operation.report.final.replicated', field: 'under_replicated' },
  ];
  const alertGroups = $derived<{ id: 'expected' | 'silenced' | 'sent' | 'unsent' | 'linked'; list: EpisodeRef[] }[]>([
    { id: 'expected', list: report.expected ?? [] },
    { id: 'silenced', list: report.silenced ?? [] },
    { id: 'sent', list: report.sent ?? [] },
    // Dated as told, received by no channel: shown only when there are some. An older report has no such list.
    ...((report.unsent ?? []).length ? [{ id: 'unsent' as const, list: report.unsent ?? [] }] : []),
    // Linked to a root and held back with it: nothing was sent for them, they belong to no other group.
    { id: 'linked', list: report.linked ?? [] },
  ]);
  const exported = () => save({ name: `operation-${op.id}-${op.cluster}.json`, blob: new Blob([JSON.stringify({ operation: op, report }, null, 2)], { type: 'application/json' }) });
  const by = $derived(report.ended_by === 'person' ? t('operation.endedBy.person', { who: op.closer ?? '' }) : t(`operation.endedBy.${report.ended_by}` as Key));
</script>

<section class="report" aria-label={t('operation.report.title')} data-testid="operation-report">
  <header>
    <h3>{t('operation.report.title')}</h3>
    <span class="muted small">{lineOf(op)}</span>
    <span class="spacer"></span>
    <button type="button" class="act" onclick={exported} data-testid="operation-export">{t('operation.report.export')}</button>
    {#if canAct}<button type="button" class="act" onclick={onredo} data-testid="operation-redo">{t('operation.report.reschedule')}</button>{/if}
  </header>

  <dl class="figures" data-testid="operation-figures">
    <div><dt>{t('operation.report.duration')}</dt><dd>{duration(report.duration)}</dd></div>
    <div><dt>{t('operation.report.units')}</dt><dd>{num(report.units?.length ?? 0)}</dd></div>
    <div><dt>{t('operation.report.restarts')}</dt><dd data-testid="operation-restarts">{num(report.restarts)}</dd></div>
    <div><dt>{t('operation.report.by')}</dt><dd>{by}</dd></div>
  </dl>

  <OperationSequence {op} {report} {electable} {onelect} />

  <div class="block" data-testid="operation-risks">
    <h4>{t('operation.report.risks')}</h4>
    {#if report.forgotten?.length}<p class="warn" data-testid="operation-forgotten">{t('operation.report.forgotten', { units: report.forgotten.join(', ') })}</p>{/if}
    {#if report.unseen?.length}<p class="warn" data-testid="operation-unseen">{t('operation.report.unseen', { units: report.unseen.join(', ') })}</p>{/if}
    {#if risks.length}
      <ul>
        {#each risks as r, i (i)}
          <li data-risk={r.kind}><b>{t(`operation.report.risk.${r.kind}` as Key)}</b>{r.unit ? ` · ${r.unit}` : ''} <span class="muted">{when(r)}</span></li>
        {/each}
      </ul>
    {:else if !report.forgotten?.length && !report.unseen?.length}
      <p class="muted">{t('operation.report.norisk')}</p>
    {/if}
  </div>

  <div class="block" data-testid="operation-alerts">
    <h4>{t('operation.report.alerts')}</h4>
    <See href={alertsHref} />
    <div class="cols">
      {#each alertGroups as g (g.id)}
        <div data-testid={`operation-alerts-${g.id}`} data-count={g.list.length}>
          <b>{t(`operation.report.alerts.${g.id}` as Key, { n: g.list.length })}</b>
          {#if g.list.length}
            <ul class="small">
              {#each g.list as e (e.id)}<li>{episode(e)} <span class="muted">{timeOfDay(e.from)}{e.to ? ` – ${timeOfDay(e.to)}` : ''}</span></li>{/each}
            </ul>
          {/if}
        </div>
      {/each}
    </div>
  </div>

  <div class="block" data-testid="operation-final">
    <h4>{t('operation.report.final')}</h4>
    <ul>
      {#each rows as r (r.field)}
        <li data-field={r.field}>{t('operation.report.final.row', { what: t(r.key), before: num(report.before[r.field]), after: num(report.after[r.field]) })}</li>
      {/each}
    </ul>
  </div>

  {#if around}<OperationAround {around} {eventsHref} {groupHref} {brokerHref} {jobHref} {operator} />{/if}
</section>

<style>
  .report {
    margin-top: var(--s2);
    display: flex;
    flex-direction: column;
    gap: var(--s2);
  }
  header {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: var(--s1) var(--s2);
  }
  h3,
  h4 {
    margin: 0;
    font-size: var(--t2);
  }
  h4 {
    font-size: var(--t1);
    margin-bottom: var(--s1);
  }
  .figures {
    display: flex;
    flex-wrap: wrap;
    gap: var(--s1) var(--s5);
    margin: 0;
  }
  dt {
    font-size: var(--t1);
    color: var(--muted);
  }
  dd {
    margin: 0;
    font-size: var(--t3);
    font-weight: 600;
  }
  ul {
    margin: var(--s1) 0;
    padding-left: var(--s4);
    font-size: var(--t1);
  }
  p {
    margin: var(--s1) 0;
    font-size: var(--t1);
  }
  .warn {
    color: var(--warn-ink);
  }
  .cols {
    display: grid;
    grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
    gap: var(--s2);
  }
</style>
