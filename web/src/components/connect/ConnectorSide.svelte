<script lang="ts">
  // The summary of one connector, for the column on the right of the list (zone CO-6): its state, its tasks (running out of all, failed), the
  // probable causes in one line, and the way to its page. It reads the sheet already read by the page (the same figures as its band): no gesture here.
  import type { Connector } from '../../lib/api';
  import { connectorFigures } from '../../lib/connectorSummary';
  import { num } from '../../lib/format';
  import { t, tk, tn, type Key } from '../../lib/i18n';
  import { enc, href } from '../../lib/router.svelte';
  import CurveIcon from '../CurveIcon.svelte';

  let {
    cluster,
    connector,
    at,
    win,
  }: {
    cluster: string;
    connector: Connector;
    /** The instant of the band of dates, kept in the link. */
    at?: number;
    /** The window of the band of dates, kept in the link. */
    win?: string | null;
  } = $props();

  const figures = $derived(connectorFigures(connector));
  const tasks = $derived(figures.find((f) => f.id === 'tasks'));
  const failed = $derived(figures.find((f) => f.id === 'failed'));
  /** The state, in the page's own words (the same as the line of state of the page). */
  const etat = $derived.by(() => {
    const failedTasks = connector.task_states?.FAILED ?? 0;
    if (connector.state === 'FAILED') return { niveau: 'bad', texte: t('connector.etat.failed') };
    if (failedTasks > 0) return { niveau: 'bad', texte: tn('connector.etat.tasks', failedTasks) };
    if (connector.state === 'PAUSED') return { niveau: 'warn', texte: t('connector.etat.paused') };
    if (connector.state === 'RUNNING') return { niveau: 'ok', texte: t('connector.etat.running') };
    return { niveau: 'warn', texte: t('connector.etat.other', { state: tk(`connect.state.${connector.state}`, {}, connector.state) }) };
  });
  /** The deepest cause recognised of each target, once each, in one line. */
  const causes = $derived([...new Set((connector.causes ?? []).filter((c) => c.rank === 1).map((c) => t(`connect.cause.${c.code}` as Key)))].join(' · '));
  const open = $derived(href(`/c/${enc(cluster)}/connect/${enc(connector.connect)}/${enc(connector.name)}`, { at, win }));
</script>

<div class="side" data-testid="connector-side" data-state={connector.state}>
  <header data-testid="connector-detail">
    <h3 class="name mono" data-testid="connector-side-name">{connector.name}</h3>
    {#if connector.class}<p class="cls mono small" data-testid="connector-class">{connector.class}</p>{/if}
  </header>
  <p class="etat" data-niveau={etat.niveau} data-testid="connector-side-state"><span data-testid="connector-detail-state" data-state={connector.state}>{etat.texte}</span></p>
  <dl class="figures">
    <dt>{t('connector.ind.tasks')}</dt>
    <dd data-testid="connector-side-tasks">{tasks?.value === null || tasks === undefined ? '–' : `${num(tasks.value)} / ${num(tasks.of ?? 0)}`}</dd>
    <dt>{t('connector.ind.failed')}</dt>
    <dd data-testid="connector-side-failed" data-niveau={failed?.niveau}>{failed?.value === null || failed === undefined ? '–' : num(failed.value)}</dd>
  </dl>
  {#if causes}
    <p class="causes small" data-testid="connector-side-causes">{t('connect.causes.title')} : {causes}</p>
  {/if}
  {#if connector.group}
    <p class="small">{t('connect.group')} <a class="mono" href={href(`/c/${enc(cluster)}/g/${enc(connector.group)}`, { at, win })} data-testid="connector-group"><CurveIcon name="people" size={14} testid="connector-group-icon" /> {connector.group} ↗</a></p>
  {/if}
  <a class="open" href={open} data-testid="connector-side-open">{t('connector.side.open')}</a>
</div>

<style>
  .side {
    display: grid;
    gap: var(--s2);
    align-content: start;
    min-width: 0;
    padding: var(--s2);
    border: 1px solid var(--border);
    border-radius: var(--r1);
    background: var(--layer);
  }
  .name {
    margin: 0;
    font-size: var(--t3);
    overflow-wrap: anywhere;
  }
  .cls {
    margin: 0;
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .etat {
    margin: 0;
    font-size: var(--t2);
  }
  .etat[data-niveau='bad'] {
    color: var(--bad);
  }
  .etat[data-niveau='warn'] {
    color: var(--warn);
  }
  .figures {
    display: grid;
    grid-template-columns: auto 1fr;
    gap: var(--s1) var(--s2);
    margin: 0;
    font-size: var(--t2);
  }
  .figures dt {
    color: var(--muted);
  }
  .figures dd {
    margin: 0;
  }
  .figures dd[data-niveau='bad'] {
    color: var(--bad);
  }
  .causes {
    margin: 0;
    overflow-wrap: anywhere;
  }
  .small {
    font-size: var(--t1);
  }
  .open {
    justify-self: start;
    font-size: var(--t2);
  }
</style>
