<script lang="ts">
  // v34 C5.22: the detail of one event of the frise or of the journal of a connector, in the column on the right: what happened, when, who
  // made it, the trace (folded), the task and the worker it names, and the shortcuts to the screens where they are seen (pictogram of
  // the screen, then the arrow). Presentation only: it reads the line the journal gave.
  import { tip } from '../../lib/tip';
  import { seenBetween, type JournalLine } from '../../lib/connectHistory';
  import { bytes, dateTime } from '../../lib/format';
  import { t } from '../../lib/i18n';
  import ObjectMenu, { type Entree } from '../frame/ObjectMenu.svelte';

  let {
    line,
    taskHref,
    workerHref,
    onclose,
  }: {
    line: JournalLine;
    /** The tasks of the connector (its Summary), when the event names a task. */
    taskHref?: string;
    /** The workers of its Connect cluster, when the event names a worker. */
    workerHref?: string;
    onclose: () => void;
  } = $props();

  // Both shortcuts leave the screen: both go under « Open ».
  const ouvrir = $derived<Entree[]>([
    ...(line.task !== undefined && taskHref ? [{ key: 'task', picto: 'plug' as const, label: t('connector.ev.toTask'), href: taskHref, testid: 'connector-event-task', pictoTestid: 'connector-event-task-icon' }] : []),
    ...(line.worker && workerHref ? [{ key: 'worker', picto: 'broker' as const, label: t('connector.ev.toWorker'), href: workerHref, testid: 'connector-event-worker', pictoTestid: 'connector-event-worker-icon' }] : []),
  ]);
</script>

<div class="fiche" role="dialog" aria-label={line.title} data-testid="connector-event-sheet" data-event={line.key}>
  <div class="tete">
    <b class="titre" data-testid="connector-event-title">{line.title}</b>
    <button type="button" class="x" aria-label={t('connector.ev.close')} onclick={onclose} data-testid="connector-event-close">×</button>
  </div>
  <dl class="faits">
    <dt>{t('connector.ev.when')}</dt>
    <dd data-testid="connector-event-when" use:tip={seenBetween(line)}>{dateTime(line.at, true)}</dd>
    {#if line.sub}
      <dt>{t('connector.ev.what')}</dt>
      <dd>{line.sub}</dd>
    {/if}
    {#if line.author}
      <dt>{t('connector.ev.who')}</dt>
      <dd data-testid="connector-event-author">{line.author}</dd>
    {/if}
    {#if line.result}
      <dt>{t('connector.ev.result')}</dt>
      <dd>{line.result.text}</dd>
    {/if}
    {#if line.task !== undefined}
      <dt>{t('connector.ev.task')}</dt>
      <dd class="mono" data-testid="connector-event-task-id">{line.task}</dd>
    {/if}
    {#if line.worker}
      <dt>{t('connector.ev.worker')}</dt>
      <dd class="mono" data-testid="connector-event-worker-id">{line.worker}</dd>
    {/if}
  </dl>
  {#if line.trace}
    <details class="trace" data-testid="connector-event-trace">
      <summary>{t('connect.j.trace')}{#if line.traceCut} <span class="muted">({t('connect.j.traceStart')})</span>{/if}</summary>
      <pre class="code mono">{line.trace}</pre>
      {#if line.traceSize}<p class="muted" data-testid="journal-trace-cut">{t('connect.j.traceCut', { kept: bytes(4096), size: bytes(line.traceSize) })}</p>{/if}
    </details>
  {/if}
  {#if ouvrir.length}
    <div class="sorties"><ObjectMenu {ouvrir} cle={line.key} titre={line.title} testid="connector-event-menu" /></div>
  {/if}
</div>

<style>
  .fiche {
    display: flex;
    flex-direction: column;
    gap: var(--s2);
    min-width: 0;
  }
  .tete {
    display: flex;
    align-items: center;
    gap: var(--s2);
  }
  .titre {
    flex: 1;
    min-width: 0;
    overflow-wrap: anywhere;
  }
  .x {
    padding: 0 var(--s1);
    border-color: transparent;
    background: none;
    box-shadow: none;
    color: var(--muted);
    font-size: var(--t3);
    line-height: 1;
  }
  .faits {
    display: grid;
    grid-template-columns: auto minmax(0, 1fr);
    gap: var(--s1) var(--s3);
    margin: 0;
    font-size: var(--t1);
  }
  dt {
    color: var(--muted);
  }
  dd {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .trace summary {
    cursor: pointer;
    font-size: var(--t1);
  }
  .trace pre {
    max-height: 14rem;
    overflow: auto;
    margin: var(--s2) 0 0;
  }
  .sorties {
    display: flex;
    padding-top: var(--s2);
    border-top: 1px solid var(--border);
  }
</style>
